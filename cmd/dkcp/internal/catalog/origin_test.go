package catalog

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/trust"
)

const acmeConfig = "[core]\n\tbare = false\n[remote \"origin\"]\n\turl = git@github.com:Acme/lib.git\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n"

func TestOriginURL(t *testing.T) {
	tests := []struct {
		name, config, want string
		refused            bool
	}{
		{"a clone", acmeConfig, "git@github.com:Acme/lib.git", false},
		{"CRLF", "[remote \"origin\"]\r\n\turl = https://a.example/x\r\n", "https://a.example/x", false},
		{"no remote", "[core]\n\tbare = false\n", "", false},
		{"another remote", "[remote \"upstream\"]\nurl = https://a.example/x\n", "", false},
		{"a remote in another case is another remote", "[remote \"Origin\"]\nurl = https://a.example/x\n", "", false},
		{"names in any case", "[REMOTE \"origin\"]\nURL = https://a.example/x\n", "https://a.example/x", false},
		{"the older form", "[remote.origin]\nurl = https://a.example/x\n", "https://a.example/x", false},
		{"the first of two", "[remote \"origin\"]\nurl = https://a.example/x\nurl = https://b.example/x\n", "https://a.example/x", false},
		{"a comment is no value", "[remote \"origin\"]\n# url = https://b.example/x\nurl = https://a.example/x ; note\n", "https://a.example/x", false},
		{"quoted, with a comment character", "[remote \"origin\"]\nurl = \"https://a.example/x;y\"\n", "https://a.example/x;y", false},
		{"continued on the next line", "[remote \"origin\"]\nurl = https://a.example\\\n/x\n", "https://a.example/x", false},
		{"on the line of the section", "[remote \"origin\"] url = https://a.example/x", "https://a.example/x", false},
		{"a key without a value", "[remote \"origin\"]\nprune\nurl = https://a.example/x\n", "https://a.example/x", false},
		{"an include", acmeConfig + "[include]\n\tpath = other\n", "", true},
		{"a conditional include", acmeConfig + "[includeIf \"gitdir:/x\"]\n\tpath = other\n", "", true},
		{"a section that does not end", "[remote \"origin\"\nurl = https://a.example/x\n", "", true},
		{"a quote that does not end", "[remote \"origin\"]\nurl = \"https://a.example/x\n", "", true},
		{"an unknown escape", "[remote \"origin\"]\nurl = https://a.example/\\x\n", "", true},
		{"not a configuration", "\x00\x01\x02", "", true},
		{"empty", "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := originURL(tt.config)
			if got != tt.want || (err != nil) != tt.refused {
				t.Errorf("%q, %v; want %q, refused %v", got, err, tt.want, tt.refused)
			}
		})
	}
}

func FuzzOriginURL(f *testing.F) {
	f.Add(acmeConfig)
	f.Add("[remote \"origin\"]url=\"a\\")
	f.Add("[a \"\\")
	f.Fuzz(func(t *testing.T, text string) {
		if url, err := originURL(text); err != nil && url != "" {
			t.Errorf("a refused configuration gave %q", url)
		}
	})
}

// TestCheckoutOrigin: the origin is that of the checkout the manifest is in,
// always as derived evidence.
func TestCheckoutOrigin(t *testing.T) {
	repo := writeTree(t, map[string]string{
		".git/HEAD": "ref: refs/heads/main\n", ".git/config": acmeConfig, "docs/deep/x": "",
		// A directory named .git that is no repository does not end the walk.
		"docs/deep/.git/x": "",
		// A linked worktree and a submodule, each with a .git file.
		".git/worktrees/w/HEAD": "ref: refs/heads/w\n", ".git/worktrees/w/commondir": "../..\n",
		".git/modules/s/HEAD":   "ref: refs/heads/main\n",
		".git/modules/s/config": "[remote \"origin\"]\n\turl = https://github.com/Other/sub\n",
		"sub/.git":              "gitdir: ../.git/modules/s\n",
	})
	worktree := writeTree(t, map[string]string{".git": "gitdir: " + filepath.ToSlash(filepath.Join(repo, ".git/worktrees/w")) + "\n"})
	for name, tt := range map[string]struct{ dir, want string }{
		"the top":           {repo, "github.com/Acme/lib"},
		"a subdirectory":    {filepath.Join(repo, "docs/deep"), "github.com/Acme/lib"},
		"a submodule":       {filepath.Join(repo, "sub"), "github.com/Other/sub"},
		"a linked worktree": {worktree, "github.com/Acme/lib"},
	} {
		got, err := checkoutOrigin(tt.dir)
		if err != nil || got.Value != tt.want || got.Evidence != trust.EvidenceDerived {
			t.Errorf("%s: %+v, %v; want %s", name, got, err, tt.want)
		}
	}

	for name, files := range map[string]map[string]string{
		"a .git file that is none":         {".git": "nothing"},
		"a .git file to nowhere":           {".git": "gitdir: ./none\n"},
		"a configuration that is unusable": {".git/HEAD": "x", ".git/config": "[["},
		"a configuration that is large":    {".git/HEAD": "x", ".git/config": "#" + string(make([]byte, maxGitConfigBytes))},
	} {
		if got, err := checkoutOrigin(writeTree(t, files)); err == nil {
			t.Errorf("%s: %+v", name, got)
		}
	}

	plain := t.TempDir()
	if _, err := os.Stat(filepath.Join(filepath.Dir(plain), ".git")); err == nil {
		t.Skip("the temporary directory is in a checkout")
	}
	if got, err := checkoutOrigin(plain); err != nil || got.Known() {
		t.Errorf("no checkout: %+v, %v", got, err)
	}
}

// TestOriginDecidesTheTier: which evidence reaches trusted through a scope,
// and what a pin does.
func TestOriginDecidesTheTier(t *testing.T) {
	key := newKey(t)
	text := head + unitYAML("doc", "doc.md")
	scoped := allowlistFile(t, allowlistYAML("acme-2026", key, "github.com/Acme"))
	git := map[string]string{"knowledge.yaml": text, ".git/HEAD": "x", ".git/config": acmeConfig}
	tests := []struct {
		name    string
		signed  bool
		config  string
		opts    func(*Options)
		want    trust.Tier
		warning string
	}{
		{"derived evidence does not satisfy a scope", true, acmeConfig, nil, trust.TierKnown, ""},
		{"unless it is allowed to", true, acmeConfig, func(o *Options) { o.AllowDerivedOrigin = true }, trust.TierTrusted, ""},
		{"the operator names the origin", true, acmeConfig, func(o *Options) { o.Origin = "github.com/Acme/lib" }, trust.TierTrusted, ""},
		{"the operator wins over the checkout", false, acmeConfig, func(o *Options) { o.Origin = "github.com/Other/lib" }, trust.TierUnsigned, ""},
		{"derived evidence is enough for a pin", false, acmeConfig, nil, trust.TierFailed, "pinned_origin_unsigned"},
		{"an origin written as a URL is refused", true, acmeConfig, func(o *Options) { o.Origin = "https://github.com/Acme/lib" }, trust.TierFailed, "origin_not_normalized"},
		{"an origin that cannot be read could be pinned", false, "[include]\npath = x\n", nil, trust.TierFailed, CodeOriginUnreadable},
		{"and matters to no allowlist without scopes", false, "[include]\npath = x\n", func(o *Options) { o.Allowlist = "" }, trust.TierUnsigned, CodeOriginUnreadable},
		{"no remote: the pins are not applied", false, "[core]\n", nil, trust.TierUnsigned, trust.WarningOriginUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeTree(t, git)
			write(t, dir, ".git/config", tt.config)
			if tt.signed {
				write(t, dir, "knowledge.yaml.sig", signed(t, text, "acme-2026", key))
			}
			opts := options()
			opts.Allowlist = scoped
			if tt.opts != nil {
				tt.opts(&opts)
			}
			c := open(t, dir, opts)
			if c.decision.Tier != tt.want {
				t.Errorf("tier %s (%v), want %s", c.decision.Tier, c.decision.Reasons, tt.want)
			}
			if c.decision.Origin.Evidence == trust.EvidenceFetched {
				t.Error("the evidence is fetched, and nothing was")
			}
			if tt.warning != "" && !slices.ContainsFunc(c.Warnings(), func(w Warning) bool { return w.Code == tt.warning }) {
				t.Errorf("warnings %+v, want %s", c.Warnings(), tt.warning)
			}
		})
	}
}

// TestOriginIsNotRepeated: a remote or an --origin with a password is refused
// without the password in what the operator sees (finding TR19).
func TestOriginIsNotRepeated(t *testing.T) {
	const secret = "s3cr"
	for name, url := range map[string]string{"refused": "https://bot:s3cr%40t@github.com/Acme/lib.git", "readable": "https://bot:s3cret@github.com/Acme/lib"} {
		for _, asserted := range []bool{false, true} {
			dir := writeTree(t, map[string]string{"knowledge.yaml": head + unitYAML("doc", "doc.md"), ".git/HEAD": "x",
				".git/config": "[remote \"origin\"]\nurl = " + url + "\n"})
			opts := options()
			if asserted {
				opts.Origin = url
			}
			c := open(t, dir, opts)
			shown := fmt.Sprintf("%+v %+v %+v", c.Warnings(), c.desc, c.decision.Origin)
			if strings.Contains(shown, secret) {
				t.Errorf("%s, --origin %v: the password is shown: %s", name, asserted, shown)
			}
			refused := name == "refused" || asserted
			if refused != (c.decision.Tier == trust.TierFailed) || refused && !strings.Contains(shown, "github.com") {
				t.Errorf("%s, --origin %v: tier %s: %s", name, asserted, c.decision.Tier, shown)
			}
		}
	}
}
