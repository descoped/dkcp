package truststate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/sqlitefile"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/trust"
)

// childEnv, when set, makes the test binary one process of TestProcessesAtTheSameTime. Its value is the directory
// with the state and the manifests, and childVersionsEnv the versions to decide.
const (
	childEnv         = "DKCP_TRUST_STATE_TEST_CHILD"
	childVersionsEnv = "DKCP_TRUST_STATE_TEST_VERSIONS"
)

func TestMain(m *testing.M) {
	if dir := os.Getenv(childEnv); dir != "" {
		os.Exit(childProcess(dir, strings.Fields(os.Getenv(childVersionsEnv))))
	}
	os.Unsetenv(EnvPath)
	os.Exit(m.Run())
}

const origin = "github.com/acme/handbook"

func manifestText(version string) string {
	text := "kcp_version: \"0.34\"\nproject: handbook\n"
	if version != "" {
		text += "version: \"" + version + "\"\nupdated: \"2026-06-01\"\n"
	}
	return text + "units: []\n"
}

func newKey(t testing.TB) *signature.PrivateKey {
	t.Helper()
	key, err := signature.GenerateKey(signature.EdDSA)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// input is a signed manifest from a known origin, with an empty allowlist: the tier known.
func input(text string, envelope trust.EnvelopeFile) trust.Input {
	doc, _ := document.Parse([]byte(text), document.Limits{})
	m, _ := manifest.FromDocument(doc)
	return trust.Input{Manifest: []byte(text), Envelope: envelope, Origin: trust.Origin{Value: origin, Evidence: trust.EvidenceAsserted}, Model: m}
}

func signed(t testing.TB, key *signature.PrivateKey, version string) trust.Input {
	t.Helper()
	text := manifestText(version)
	envelope, err := signature.Sign([]byte(text), signature.Signer{KeyID: "acme", Key: key})
	if err != nil {
		t.Fatal(err)
	}
	return input(text, trust.EnvelopeBytes(envelope))
}

func newStore(t testing.TB) Store {
	t.Helper()
	return Store{Path: filepath.Join(t.TempDir(), "kcp", FileName)}
}

func decide(t testing.TB, s Store, in trust.Input) Outcome {
	t.Helper()
	out, err := s.Decide(context.Background(), t.TempDir(), in, false)
	if err != nil {
		t.Fatalf("[%s] %v", CodeOf(err), err)
	}
	return out
}

// stored returns the versions in the state.
func stored(t testing.TB, s Store) []string {
	t.Helper()
	db, err := sql.Open(sqlitefile.Driver, s.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT version FROM histories ORDER BY version")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func wantStored(t testing.TB, s Store, want ...string) {
	t.Helper()
	if got := stored(t, s); !reflect.DeepEqual(got, append([]string{}, want...)) {
		t.Errorf("the state holds %v, want %v", got, want)
	}
}

func execSQL(t testing.TB, path string, statements ...string) {
	t.Helper()
	db, err := sql.Open(sqlitefile.Driver, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range statements {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// TestAnOlderManifestIsRefused: the first manifest is taken with the note that the state is new, a newer one replaces
// it, and an older one is refused and leaves the state as it was.
func TestAnOlderManifestIsRefused(t *testing.T) {
	s, key := newStore(t), newKey(t)
	for _, step := range []struct {
		version string
		created bool
		tier    trust.Tier
		recency trust.Recency
		stored  string
	}{
		{"1.0.0", true, trust.TierKnown, trust.RecencyFirstSeen, "1.0.0"},
		{"1.0.0", false, trust.TierKnown, trust.RecencyNotOlder, "1.0.0"},
		{"2.0.0", false, trust.TierKnown, trust.RecencyNotOlder, "2.0.0"},
		{"1.0.0", false, trust.TierFailed, trust.RecencyOlder, "2.0.0"},
		{"1.0.0", false, trust.TierFailed, trust.RecencyOlder, "2.0.0"},
		{"2.0.0", false, trust.TierKnown, trust.RecencyNotOlder, "2.0.0"},
	} {
		out := decide(t, s, signed(t, key, step.version))
		if out.Created != step.created || out.Decision.Tier != step.tier || out.Decision.Rollback != step.recency {
			t.Errorf("%s: created %t, tier %s, %s", step.version, out.Created, out.Decision.Tier, out.Decision.Rollback)
		}
		wantStored(t, s, step.stored)
	}
	advice := Advice(decide(t, s, signed(t, key, "1.0.0")).Decision, []byte(manifestText("1.0.0")))
	if !strings.Contains(advice, "--origin "+origin+" --accept-rollback "+Digest([]byte(manifestText("1.0.0")))) {
		t.Errorf("advice %q", advice)
	}
	if advice := Advice(decide(t, s, signed(t, key, "2.0.0")).Decision, nil); advice != "" {
		t.Errorf("advice for an accepted manifest: %q", advice)
	}
}

// TestOnlyAVerifiedManifestOpensTheState: a manifest that is unsigned, that does not verify, or whose origin is
// unknown leaves no file behind, and is never reported as checked.
func TestOnlyAVerifiedManifestOpensTheState(t *testing.T) {
	key := newKey(t)
	good := signed(t, key, "1.0.0")
	tampered := input(manifestText("9.0.0"), good.Envelope)
	unsigned := input(manifestText("1.0.0"), trust.NoEnvelope())
	unknown := good
	unknown.Origin = trust.Origin{}
	for name, c := range map[string]struct {
		in   trust.Input
		tier trust.Tier
	}{
		"tampered": {tampered, trust.TierFailed}, "unsigned": {unsigned, trust.TierUnsigned}, "unknown origin": {unknown, trust.TierKnown},
	} {
		s := newStore(t)
		out := decide(t, s, c.in)
		if out.Decision.Tier != c.tier || out.Created {
			t.Errorf("%s: tier %s, created %t", name, out.Decision.Tier, out.Created)
		}
		if out.Decision.Rollback != trust.RecencyNotChecked {
			t.Errorf("%s: rollback %s", name, out.Decision.Rollback)
		}
		if _, err := os.Stat(filepath.Dir(s.Path)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: something was written: %v", name, err)
		}
	}
	// The same holds for a state that exists.
	s := newStore(t)
	decide(t, s, good)
	decide(t, s, tampered)
	wantStored(t, s, "1.0.0")
}

// TestAcceptSetsTheHistoryBack: a downgrade that the user accepts is the newest from then on, and a manifest without
// anything to compare takes the history away.
func TestAcceptSetsTheHistoryBack(t *testing.T) {
	s, key, root := newStore(t), newKey(t), t.TempDir()
	decide(t, s, signed(t, key, "2.0.0"))
	out, err := s.Decide(context.Background(), root, signed(t, key, "1.0.0"), true)
	if err != nil || out.Decision.Tier != trust.TierKnown || out.Decision.Rollback != trust.RecencyNotOlder {
		t.Fatalf("%v, %+v", err, out.Decision)
	}
	wantStored(t, s, "1.0.0")
	// Accepting a newer manifest is the ordinary case.
	if _, err := s.Decide(context.Background(), root, signed(t, key, "3.0.0"), true); err != nil {
		t.Fatal(err)
	}
	wantStored(t, s, "3.0.0")
	out, err = s.Decide(context.Background(), root, signed(t, key, ""), true)
	if err != nil || out.Decision.Rollback != trust.RecencyNotChecked {
		t.Fatalf("%v, %s", err, out.Decision.Rollback)
	}
	wantStored(t, s)
	// Accept is no way around the other rules.
	tampered := input(manifestText("0.1.0"), signed(t, key, "1.0.0").Envelope)
	if out, err := s.Decide(context.Background(), root, tampered, true); err != nil || out.Decision.Tier != trust.TierFailed {
		t.Errorf("%v, tier %s", err, out.Decision.Tier)
	}
	wantStored(t, s)
}

// TestEverySignatureIsRemembered: taking one of two signatures away starts no new history.
func TestEverySignatureIsRemembered(t *testing.T) {
	s, a, b := newStore(t), newKey(t), newKey(t)
	both := signed(t, a, "2.0.0")
	envelope, err := signature.Sign([]byte(manifestText("2.0.0")), signature.Signer{KeyID: "acme", Key: a}, signature.Signer{KeyID: "acme-next", Key: b})
	if err != nil {
		t.Fatal(err)
	}
	both.Envelope = trust.EnvelopeBytes(envelope)
	decide(t, s, both)
	wantStored(t, s, "2.0.0", "2.0.0")
	for _, key := range []*signature.PrivateKey{a, b} {
		if out := decide(t, s, signed(t, key, "1.0.0")); out.Decision.Tier != trust.TierFailed {
			t.Errorf("tier %s", out.Decision.Tier)
		}
	}
}

// TestARefusedManifestStoresNothing: at a pinned origin the pinned key decides. When its signature is on an older
// manifest, the signature of a stranger beside it starts no history: the manifest as a whole was refused.
func TestARefusedManifestStoresNothing(t *testing.T) {
	s, pinned, stranger := newStore(t), newKey(t), newKey(t)
	list, ds := trust.ParseAllowlist([]byte("version: 1\nkeys:\n  - {key_id: acme, public_key: " + pinned.PublicKey() + ", scope: {domains: [github.com/acme]}}\n"))
	if !list.Valid() {
		t.Fatal(ds)
	}
	newest := signed(t, pinned, "2.0.0")
	newest.Allowlist = list
	decide(t, s, newest)
	text := manifestText("1.0.0")
	envelope, err := signature.Sign([]byte(text), signature.Signer{KeyID: "acme", Key: pinned}, signature.Signer{KeyID: "x", Key: stranger})
	if err != nil {
		t.Fatal(err)
	}
	older := input(text, trust.EnvelopeBytes(envelope))
	older.Allowlist = list
	if out := decide(t, s, older); out.Decision.Tier != trust.TierFailed || len(out.Decision.Histories()) != 2 {
		t.Fatalf("tier %s, %d histories", out.Decision.Tier, len(out.Decision.Histories()))
	}
	wantStored(t, s, "2.0.0")
}

// TestAStateThatCannotBeUsedRefuses: each state that is not one gives its own code and no decision, and the file is
// left as it was.
func TestAStateThatCannotBeUsedRefuses(t *testing.T) {
	key := newKey(t)
	in := signed(t, key, "1.0.0")
	valid := func(t *testing.T, s Store) {
		decide(t, s, in)
	}
	write := func(content string) func(*testing.T, Store) {
		return func(t *testing.T, s Store) {
			if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(s.Path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	change := func(statements ...string) func(*testing.T, Store) {
		return func(t *testing.T, s Store) {
			valid(t, s)
			execSQL(t, s.Path, statements...)
		}
	}
	for name, c := range map[string]struct {
		prepare func(*testing.T, Store)
		code    Code
	}{
		"no database": {write(strings.Repeat("not a database\n", 200)), CodeDamaged},
		"another database": {func(t *testing.T, s Store) {
			write("")(t, s)
			execSQL(t, s.Path, "CREATE TABLE usage_events (id INTEGER)")
		}, CodeDamaged},
		"another application": {change("PRAGMA application_id = 7"), CodeDamaged},
		"no application":      {change("PRAGMA application_id = 0"), CodeDamaged},
		"another table too":   {change("CREATE TABLE more (id INTEGER)"), CodeDamaged},
		"a trigger":           {change("CREATE TRIGGER x AFTER INSERT ON histories BEGIN DELETE FROM histories; END"), CodeDamaged},
		"the table replaced":  {change("DROP TABLE histories", "CREATE TABLE histories (history TEXT, version TEXT, updated TEXT)"), CodeDamaged},
		"the table gone":      {change("DROP TABLE histories"), CodeDamaged},
		"a version of 0":      {change("PRAGMA user_version = 0"), CodeDamaged},
		"a newer version":     {change("PRAGMA user_version = 2"), CodeNewer},
		"a value no version":  {change("UPDATE histories SET version = 'two'"), CodeDamaged},
		"a value no date":     {change("UPDATE histories SET updated = 'soon'"), CodeDamaged},
		"an empty row":        {change("UPDATE histories SET version = '', updated = ''"), CodeDamaged},
		"cut in half": {func(t *testing.T, s Store) {
			valid(t, s)
			if err := os.Truncate(s.Path, 4096); err != nil {
				t.Fatal(err)
			}
		}, CodeDamaged},
		"too large": {func(t *testing.T, s Store) {
			valid(t, s)
			if err := os.Truncate(s.Path, MaxFileSize+1); err != nil {
				t.Fatal(err)
			}
		}, CodeDamaged},
		"a directory": {func(t *testing.T, s Store) {
			if err := os.MkdirAll(s.Path, 0o700); err != nil {
				t.Fatal(err)
			}
		}, CodeDamaged},
		"a file as its directory": {func(t *testing.T, s Store) {
			if err := os.WriteFile(filepath.Dir(s.Path), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, CodeUnusable},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStore(t)
			c.prepare(t, s)
			before, _ := os.ReadFile(s.Path)
			out, err := s.Decide(context.Background(), t.TempDir(), in, true)
			if err == nil || CodeOf(err) != c.code || !reflect.DeepEqual(out, Outcome{}) {
				t.Fatalf("[%s] %v, want %s; tier %q", CodeOf(err), err, c.code, out.Decision.Tier)
			}
			if after, _ := os.ReadFile(s.Path); string(after) != string(before) {
				t.Error("the file was changed")
			}
		})
	}
}

// TestAStateWithoutPermissionRefuses: a state that can be read and not written is not used for reading only. The
// manifest would be accepted and not remembered.
func TestAStateWithoutPermissionRefuses(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("the permission bits do not keep this user out")
	}
	key := newKey(t)
	for name, mode := range map[string][2]os.FileMode{"file": {0o400, 0o700}, "unreadable": {0, 0o700}, "directory": {0o600, 0o500}} {
		s := newStore(t)
		decide(t, s, signed(t, key, "1.0.0"))
		if err := os.Chmod(s.Path, mode[0]); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Dir(s.Path), mode[1]); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(filepath.Dir(s.Path), 0o700) })
		_, err := s.Decide(context.Background(), t.TempDir(), signed(t, key, "2.0.0"), false)
		if err == nil || CodeOf(err) != CodeUnusable {
			t.Errorf("%s: [%s] %v", name, CodeOf(err), err)
		}
	}
}

// TestALockedStateRefuses: another process that holds the lock is waited for, and then the manifest is refused.
func TestALockedStateRefuses(t *testing.T) {
	s, key := newStore(t), newKey(t)
	decide(t, s, signed(t, key, "1.0.0"))
	db, err := sql.Open(sqlitefile.Driver, s.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(context.Background(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	s.BusyTimeout = 30 * time.Millisecond
	// Also for a manifest that would change nothing: the other process may be storing a newer one.
	for _, version := range []string{"2.0.0", "1.0.0"} {
		_, err := s.Decide(context.Background(), t.TempDir(), signed(t, key, version), false)
		if err == nil || CodeOf(err) != CodeBusy {
			t.Errorf("%s: [%s] %v", version, CodeOf(err), err)
		}
	}
	if _, err := conn.ExecContext(context.Background(), "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	decide(t, s, signed(t, key, "2.0.0"))
	wantStored(t, s, "2.0.0")
}

// TestAFullStateRefuses: no history is dropped to make room, and one that is there is still updated.
func TestAFullStateRefuses(t *testing.T) {
	s, a, b := newStore(t), newKey(t), newKey(t)
	s.maxHistories = 2
	decide(t, s, signed(t, a, "1.0.0"))
	if _, err := s.Decide(context.Background(), t.TempDir(), signed(t, b, "1.0.0"), false); CodeOf(err) != CodeFull {
		t.Errorf("[%s] %v", CodeOf(err), err)
	}
	decide(t, s, signed(t, a, "2.0.0"))
	wantStored(t, s, "2.0.0")
}

// TestStrangersLeaveRoomForTrustedKeys: keys without standing, which anyone can make, fill at most half of the state.
// A manifest from a key on the allowlist is still remembered then, up to the whole of it.
func TestStrangersLeaveRoomForTrustedKeys(t *testing.T) {
	s, trusted := newStore(t), []*signature.PrivateKey{newKey(t), newKey(t), newKey(t)}
	s.maxHistories = 4
	text := "version: 1\nkeys:\n"
	for i, key := range trusted {
		text += fmt.Sprintf("  - {key_id: acme-%d", i) + ", public_key: " + key.PublicKey() + ", scope: {domains: [github.com/acme]}}\n"
	}
	list, ds := trust.ParseAllowlist([]byte(text))
	if !list.Valid() {
		t.Fatal(ds)
	}
	for i := range 3 {
		_, err := s.Decide(context.Background(), t.TempDir(), signed(t, newKey(t), "1.0.0"), false)
		if full := err != nil && CodeOf(err) == CodeFull; full != (i == 2) || err != nil && !full {
			t.Fatalf("stranger %d: %v", i, err)
		}
	}
	for i, key := range trusted {
		envelope, err := signature.Sign([]byte(manifestText("1.0.0")), signature.Signer{KeyID: fmt.Sprintf("acme-%d", i), Key: key})
		if err != nil {
			t.Fatal(err)
		}
		in := input(manifestText("1.0.0"), trust.EnvelopeBytes(envelope))
		in.Allowlist = list
		out, err := s.Decide(context.Background(), t.TempDir(), in, false)
		if i < 2 && (err != nil || out.Decision.Tier != trust.TierTrusted) {
			t.Fatalf("trusted key %d: %v, tier %s", i, err, out.Decision.Tier)
		}
		if i == 2 && CodeOf(err) != CodeFull {
			t.Errorf("above the limit: %v", err)
		}
	}
	wantStored(t, s, "1.0.0", "1.0.0", "1.0.0", "1.0.0")
}

// TestALargestStateIsBelowTheSizeLimit: a state with every history it may hold can still be opened.
func TestALargestStateIsBelowTheSizeLimit(t *testing.T) {
	s, key := newStore(t), newKey(t)
	decide(t, s, signed(t, key, "1.0.0"))
	execSQL(t, s.Path, fmt.Sprintf(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < %d)
		INSERT INTO histories SELECT printf('%%064d', i), '1.0.0-' || printf('%%0%dd', 1), '2026-06-01T10:00:00.123456789+02:00' FROM n`,
		MaxHistories-1, trust.MaxVersionLength-len("1.0.0-")))
	info, err := os.Stat(s.Path)
	if err != nil || info.Size() > MaxFileSize/2 {
		t.Fatalf("%v, %d bytes", err, info.Size())
	}
	decide(t, s, signed(t, key, "2.0.0"))
}

// TestAStateInTheManifestTreeRefuses: a file that the user named must not come from whoever wrote the manifest, by
// its own path, through a link, or in a directory that does not exist yet. The default place is not looked at.
func TestAStateInTheManifestTreeRefuses(t *testing.T) {
	key, root, outside := newKey(t), t.TempDir(), t.TempDir()
	link := filepath.Join(outside, "link.db")
	target := filepath.Join(root, "state.db")
	paths := []string{target, filepath.Join(root, "a", "b", "state.db")}
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err == nil {
		paths = append(paths, link)
	}
	for _, path := range paths {
		_, err := Store{Path: path, Named: true}.Decide(context.Background(), root, signed(t, key, "1.0.0"), false)
		if err == nil || CodeOf(err) != CodeInManifestTree {
			t.Errorf("%s: [%s] %v", path, CodeOf(err), err)
		}
	}
	for _, s := range []Store{{Path: filepath.Join(outside, "new", "state.db"), Named: true}, {Path: filepath.Join(root, ".kcp", FileName)}} {
		if _, err := s.Decide(context.Background(), root, signed(t, key, "1.0.0"), false); err != nil {
			t.Errorf("%s: %v", s.Path, err)
		}
	}
}

// TestCancelledStoresNothing: an interrupted decision is no decision.
func TestCancelledStoresNothing(t *testing.T) {
	s, key := newStore(t), newKey(t)
	decide(t, s, signed(t, key, "1.0.0"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Decide(ctx, t.TempDir(), signed(t, key, "2.0.0"), false); CodeOf(err) != CodeCancelled || !errors.Is(err, context.Canceled) {
		t.Errorf("[%s] %v", CodeOf(err), err)
	}
	wantStored(t, s, "1.0.0")
}

// TestHalfAWriteIsUndone: a process that ends between its write and its commit leaves the state as it was. The copy
// of the file and its journal is what such a process leaves on the disk.
func TestHalfAWriteIsUndone(t *testing.T) {
	s, key := newStore(t), newKey(t)
	decide(t, s, signed(t, key, "1.0.0"))
	left := Store{Path: filepath.Join(t.TempDir(), "state.db")}

	db, err := sql.Open(sqlitefile.Driver, s.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	// With one page of cache the changed pages go to the file before the commit.
	for _, statement := range []string{"PRAGMA cache_size = 1", "PRAGMA cache_spill = 1", "BEGIN IMMEDIATE",
		"UPDATE histories SET version = '9.0.0'",
		"WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 5000) INSERT INTO histories SELECT printf('%064d', i), '9.0.0', '' FROM n"} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, suffix := range []string{"", "-journal"} {
		data, err := os.ReadFile(s.Path + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(left.Path+suffix, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.Stat(left.Path)
	if err != nil || before.Size() < 100_000 {
		t.Fatalf("%v: the half of the write is not in the file", err)
	}
	if out := decide(t, left, signed(t, key, "1.0.0")); out.Decision.Rollback != trust.RecencyNotOlder {
		t.Errorf("rollback %s", out.Decision.Rollback)
	}
	wantStored(t, left, "1.0.0")
}

// TestModes: the file and the directory are the user's only.
func TestModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no permission bits")
	}
	s := newStore(t)
	decide(t, s, signed(t, newKey(t), "1.0.0"))
	for path, want := range map[string]os.FileMode{s.Path: 0o600, filepath.Dir(s.Path): 0o700} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v, %v", path, err, info.Mode())
		}
	}
}

// TestTheStateHoldsNoTextOfTheManifest: the origin, the project and the key id are not in the file.
func TestTheStateHoldsNoTextOfTheManifest(t *testing.T) {
	s := newStore(t)
	decide(t, s, signed(t, newKey(t), "1.0.0"))
	data, err := os.ReadFile(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"handbook", "acme", "github"} {
		if strings.Contains(string(data), text) {
			t.Errorf("the state holds %q", text)
		}
	}
	if !strings.Contains(string(data), "1.0.0") {
		t.Error("the state does not hold the version")
	}
}

// TestDefault: the variable names the file, which must be absolute, and the home directory holds the default one.
func TestDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if s, err := Default(); err != nil || Enabled() || s != (Store{Path: filepath.Join(home, ".kcp", FileName)}) {
		t.Errorf("%+v, %v", s, err)
	}
	named := filepath.Join(home, "state.db")
	t.Setenv(EnvPath, named)
	if s, err := Default(); err != nil || !Enabled() || s != (Store{Path: named, Named: true}) {
		t.Errorf("%+v, %v", s, err)
	}
	t.Setenv(EnvPath, "state.db")
	if _, err := Default(); err == nil || CodeOf(err) != CodeUnusable {
		t.Errorf("a relative path: %v", err)
	}
	if _, err := (Store{}).Decide(context.Background(), home, signed(t, newKey(t), "1.0.0"), false); CodeOf(err) != CodeUnusable {
		t.Errorf("no path: %v", err)
	}
}

// childProcess decides the manifests of the given versions, which the parent has signed, and prints each version
// that was accepted.
func childProcess(dir string, versions []string) int {
	fmt.Println("ready")
	_, _ = io.Copy(io.Discard, os.Stdin)
	s := Store{Path: filepath.Join(dir, "state.db"), BusyTimeout: time.Minute}
	for _, version := range versions {
		envelope, err := os.ReadFile(filepath.Join(dir, version+".sig"))
		if err == nil {
			var out Outcome
			out, err = s.Decide(context.Background(), os.TempDir(), input(manifestText(version), trust.EnvelopeBytes(envelope)), false)
			if err == nil && out.Decision.Tier != trust.TierFailed {
				fmt.Println(version)
			}
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "[%s] %v\n", CodeOf(err), err)
			return 1
		}
	}
	return 0
}

// TestProcessesAtTheSameTime: processes that open a new state together and decide every version in their own order
// end with the highest one, whoever comes last, and each of them has accepted that one.
func TestProcessesAtTheSameTime(t *testing.T) {
	const processes, versions = 6, 12
	dir, key := t.TempDir(), newKey(t)
	names := make([]string, versions)
	for i := range names {
		names[i] = fmt.Sprintf("1.%d.0", i)
		envelope, err := signature.Sign([]byte(manifestText(names[i])), signature.Signer{KeyID: "acme", Key: key})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, names[i]+".sig"), envelope, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	highest := names[versions-1]
	type child struct {
		cmd      *exec.Cmd
		start    io.Closer
		out, err strings.Builder
	}
	children := make([]*child, processes)
	for i := range children {
		order := append(append([]string{}, names[i*2:]...), names[:i*2]...)
		c := &child{cmd: exec.Command(os.Args[0])}
		c.cmd.Env = append(os.Environ(), childEnv+"="+dir, childVersionsEnv+"="+strings.Join(order, " "))
		c.cmd.Stdout, c.cmd.Stderr = &c.out, &c.err
		stdin, err := c.cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		c.start = stdin
		if err := c.cmd.Start(); err != nil {
			t.Fatal(err)
		}
		children[i] = c
	}
	for _, c := range children {
		c.start.Close()
	}
	for i, c := range children {
		if err := c.cmd.Wait(); err != nil {
			t.Errorf("process %d: %v: %s", i, err, c.err.String())
		}
		if !strings.Contains(c.out.String(), "\n"+highest+"\n") {
			t.Errorf("process %d did not accept %s: %q", i, highest, c.out.String())
		}
	}
	wantStored(t, Store{Path: filepath.Join(dir, "state.db")}, highest)
}

// TestAdviceIsSafeToPaste: the origin of a checkout is text of the party that is judged, and the advice is a command.
func TestAdviceIsSafeToPaste(t *testing.T) {
	refused := trust.Decision{Tier: trust.TierFailed, Reasons: []trust.Reason{trust.ReasonRollbackSuspected}}
	for origin, want := range map[string]string{
		"github.com/Acme/lib":         "--origin github.com/Acme/lib ",
		"github.com/Acme/$(touch x)":  "--origin <origin> ",
		"github.com/Acme/lib;touch x": "--origin <origin> ",
		"--allowlist=evil/Acme/lib":   "--origin <origin> ",
	} {
		refused.Origin = trust.Origin{Value: origin, Evidence: trust.EvidenceDerived}
		if got := Advice(refused, []byte("m")); !strings.Contains(got, want) || strings.Contains(got, "touch") {
			t.Errorf("%q: %s", origin, got)
		}
	}
}
