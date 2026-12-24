package catalog

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/descoped/dkcp/trust"
)

const (
	// maxGitConfigBytes bounds the read of a checkout's configuration.
	maxGitConfigBytes = 1 << 20
	// maxGitLinkBytes bounds the read of a .git file and of commondir.
	maxGitLinkBytes = 4 << 10
	// maxParents bounds the walk from the manifest to the top of a checkout.
	maxParents = 64
)

// errOriginUnreadable means there is a checkout and its origin cannot be told.
var errOriginUnreadable = errors.New("the origin of the checkout cannot be read")

// checkoutOrigin returns the origin of the checkout that dir is in: the URL
// of the git remote named origin, read from the checkout's .git/config
// (SPEC.md §16.2). It is derived evidence, bytes that the producer of the
// directory controls. It is the unknown origin when dir is in no checkout or
// the checkout has no such remote.
//
// The file is read as a file. No program is run: git would read the
// configuration of the directory, which can name programs.
func checkoutOrigin(dir string) (trust.Origin, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return trust.Origin{}, errOriginUnreadable
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return trust.Origin{}, errOriginUnreadable
	}
	for range maxParents {
		config, found, err := gitConfigPath(dir)
		if err != nil {
			return trust.Origin{}, err
		}
		if found {
			data, _, err := readPath(config, maxGitConfigBytes)
			if errors.Is(err, fs.ErrNotExist) {
				return trust.OriginOf("", trust.EvidenceNone), nil
			}
			if err != nil {
				return trust.Origin{}, errOriginUnreadable
			}
			url, err := originURL(string(data))
			if err != nil {
				return trust.Origin{}, err
			}
			return trust.OriginOf(url, trust.EvidenceDerived), nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return trust.OriginOf("", trust.EvidenceNone), nil
}

// gitConfigPath returns the path of the configuration of the checkout whose
// top is dir. found is false when dir is not the top of a checkout. In a
// linked worktree and in a submodule .git is a file that names the git
// directory, and a linked worktree shares the configuration of the directory
// its commondir file names.
func gitConfigPath(dir string) (path string, found bool, err error) {
	gitDir, linked := filepath.Join(dir, ".git"), false
	info, err := os.Stat(gitDir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", false, nil
	case err != nil:
		return "", false, errOriginUnreadable
	case info.Mode().IsRegular():
		data, _, err := readPath(gitDir, maxGitLinkBytes)
		if err != nil {
			return "", false, errOriginUnreadable
		}
		target, ok := strings.CutPrefix(strings.TrimRight(string(data), "\r\n"), "gitdir: ")
		if !ok || target == "" {
			return "", false, errOriginUnreadable
		}
		gitDir, linked = joinPath(dir, target), true
	case !info.IsDir():
		return "", false, errOriginUnreadable
	}
	// git takes a directory for a repository only when it has a HEAD, and
	// goes on to the parent directory otherwise. A .git file that names no
	// repository is an error in git too.
	if _, err := os.Lstat(filepath.Join(gitDir, "HEAD")); errors.Is(err, fs.ErrNotExist) && !linked {
		return "", false, nil
	} else if err != nil {
		return "", false, errOriginUnreadable
	}
	data, _, err := readPath(filepath.Join(gitDir, "commondir"), maxGitLinkBytes)
	switch {
	case err == nil:
		gitDir = joinPath(gitDir, strings.TrimRight(string(data), "\r\n"))
	case !errors.Is(err, fs.ErrNotExist):
		return "", false, errOriginUnreadable
	}
	return filepath.Join(gitDir, "config"), true, nil
}

func joinPath(base, path string) string {
	path = filepath.FromSlash(path)
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(base, path)
}

// originURL returns the first remote.origin.url of a git configuration file,
// or "" when it has none. It reads the syntax of git-config(1) and refuses
// what it cannot read. A file that includes another one is refused too: the
// other file can hold or replace the URL.
func originURL(text string) (string, error) {
	text = strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
	url, inOrigin := "", false
	for text != "" {
		text = strings.TrimLeft(text, " \t\n")
		switch {
		case text == "":
		case text[0] == '#' || text[0] == ';':
			_, text, _ = strings.Cut(text, "\n")
		case text[0] == '[':
			name, sub, rest, ok := sectionHeader(text)
			if !ok || name == "include" || name == "includeif" {
				return "", errOriginUnreadable
			}
			inOrigin = name == "remote" && sub == "origin" || name == "remote.origin"
			text = rest
		default:
			key, value, rest, ok := variable(text)
			if !ok {
				return "", errOriginUnreadable
			}
			if inOrigin && key == "url" && url == "" {
				url = value
			}
			text = rest
		}
	}
	return url, nil
}

// sectionHeader reads [name], [name "subsection"] or the older [name.sub].
// The name is returned in lower case; a quoted subsection keeps its case.
func sectionHeader(text string) (name, sub, rest string, ok bool) {
	i := 1
	for i < len(text) && isNameByte(text[i], true) {
		i++
	}
	name = strings.ToLower(text[1:i])
	if name == "" || i == len(text) {
		return "", "", "", false
	}
	if text[i] == ']' {
		return name, "", text[i+1:], true
	}
	quoted := strings.TrimLeft(text[i:], " \t")
	if quoted == text[i:] || !strings.HasPrefix(quoted, `"`) {
		return "", "", "", false
	}
	var b strings.Builder
	for i = 1; i < len(quoted); i++ {
		switch quoted[i] {
		case '\n':
			return "", "", "", false
		case '\\':
			if i++; i == len(quoted) || quoted[i] == '\n' {
				return "", "", "", false
			}
			b.WriteByte(quoted[i])
		case '"':
			if !strings.HasPrefix(quoted[i+1:], "]") {
				return "", "", "", false
			}
			return name, b.String(), quoted[i+2:], true
		default:
			b.WriteByte(quoted[i])
		}
	}
	return "", "", "", false
}

// variable reads one "key = value" line, with its continuation lines, or a
// key alone. The key is returned in lower case.
func variable(text string) (key, value, rest string, ok bool) {
	i := 0
	for i < len(text) && isNameByte(text[i], false) {
		i++
	}
	key = strings.ToLower(text[:i])
	if key == "" {
		return "", "", "", false
	}
	for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	if i == len(text) {
		return key, "", "", true
	}
	switch text[i] {
	case '\n':
		return key, "", text[i+1:], true
	case '#', ';':
		_, rest, _ = strings.Cut(text[i:], "\n")
		return key, "", rest, true
	case '=':
	default:
		return "", "", "", false
	}

	var b strings.Builder
	keep := 0 // the length of b up to the last byte that is not a trailing space
	quoted, comment := false, false
	for i++; i < len(text) && text[i] != '\n'; i++ {
		c := text[i]
		switch {
		case comment:
			continue
		case c == '"':
			quoted = !quoted
			keep = b.Len()
			continue
		case c == '\\':
			if i++; i == len(text) {
				return "", "", "", false
			}
			switch text[i] {
			case '\n':
				continue
			case 'n':
				c = '\n'
			case 't':
				c = '\t'
			case 'b':
				c = '\b'
			case '\\', '"':
				c = text[i]
			default:
				return "", "", "", false
			}
			b.WriteByte(c)
			keep = b.Len()
			continue
		case !quoted && (c == '#' || c == ';'):
			comment = true
			continue
		case !quoted && (c == ' ' || c == '\t'):
			if b.Len() > 0 {
				b.WriteByte(c)
			}
			continue
		}
		b.WriteByte(c)
		keep = b.Len()
	}
	if quoted {
		return "", "", "", false
	}
	if i < len(text) {
		i++
	}
	return key, b.String()[:keep], text[i:], true
}

// isNameByte reports whether c may stand in a variable name, or in a section
// name, where a dot may stand too.
func isNameByte(c byte, section bool) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || section && c == '.'
}
