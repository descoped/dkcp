package scaffold

import (
	"bytes"
	"html"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
)

// The formats of SPEC §4.4a, by extension.
var formats = map[string]string{
	".md": "markdown", ".markdown": "markdown", ".mdx": "markdown", ".pdf": "pdf", ".html": "html", ".htm": "html",
	".adoc": "asciidoc", ".asciidoc": "asciidoc", ".rst": "rst", ".vtt": "vtt", ".yaml": "yaml", ".yml": "yaml",
	".json": "json", ".csv": "csv", ".txt": "text", ".ipynb": "jupyter",
}

// schemaExtensions are the interface descriptions §4.4a has no format for.
var schemaExtensions = map[string]bool{".proto": true, ".graphql": true, ".gql": true, ".avsc": true, ".xsd": true}

func extension(name string) string { return strings.ToLower(path.Ext(name)) }

// isReadme reports whether a file is a README without an extension.
func isReadme(name string) bool { return strings.EqualFold(path.Base(name), "readme") }

func knownType(name string) bool {
	ext := extension(name)
	return formats[ext] != "" || schemaExtensions[ext] || isReadme(name)
}

// facts is what a file says about itself.
type facts struct {
	format string
	schema bool
	// heading is the first heading as plain text on one line, or "".
	heading string
	// links are the targets of the relative links, relative to the root.
	links []string
}

// describe reads the facts from the name and the content of a file. Content
// that cannot be read as its type gives the facts of the name alone.
func describe(name string, content []byte) facts {
	ext := extension(name)
	f := facts{format: formats[ext], schema: schemaExtensions[ext]}
	switch {
	case isReadme(name):
		f.format = "text"
	case strings.EqualFold(path.Base(name), "llms.txt"):
		f.format = "markdown" // llms.txt is Markdown with a name of its own
	}
	// A byte order mark is no part of the text. It would hide a heading in
	// the first line.
	content = bytes.TrimPrefix(content, []byte("\ufeff"))
	if !utf8.Valid(content) {
		return f
	}
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	switch f.format {
	case "markdown":
		body := markdownBody(text)
		f.heading = markdownHeading(body)
		f.links = markdownLinks(name, body)
	case "html":
		f.heading = htmlHeading(text)
	case "asciidoc":
		if m := asciidocHeading.FindStringSubmatch(text); m != nil {
			f.heading = m[1]
		}
	case "rst":
		f.heading = rstHeading(text)
	case "yaml", "json":
		describeData(&f, content)
	}
	f.heading = plain(f.heading)
	return f
}

// whole leaves out the start of a character at the end of content that was
// cut at limit bytes. The text before the cut is text all the same.
func whole(content []byte, limit int64) []byte {
	if int64(len(content)) < limit {
		return content
	}
	for back := 1; back < utf8.UTFMax && back <= len(content); back++ {
		if at := len(content) - back; utf8.RuneStart(content[at]) {
			if !utf8.FullRune(content[at:]) {
				return content[:at]
			}
			break
		}
	}
	return content
}

// hasWord reports whether a text has a letter or a digit. A heading without
// one, such as "...", names nothing a question could be about.
func hasWord(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
}

// describeData recognises an OpenAPI description and a JSON Schema by the
// keys their own specifications require, and takes the title each of them
// has. JSON is read as the YAML it is.
func describeData(f *facts, content []byte) {
	doc, ds := document.Parse(content, document.Limits{})
	if doc == nil || diag.HasErrors(ds) {
		return
	}
	text := func(n *document.Node) string {
		if n == nil || n.Kind != document.ScalarKind {
			return ""
		}
		return n.Text
	}
	root := doc.Root()
	switch {
	case text(root.Get("openapi")) != "" || text(root.Get("swagger")) != "":
		f.format, f.schema = "openapi", true
		f.heading = text(root.Get("info").Get("title"))
	case strings.Contains(text(root.Get("$schema")), "json-schema.org/"):
		f.format, f.schema = "json-schema", true
		f.heading = text(root.Get("title"))
	}
}

var (
	htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	htmlTag     = regexp.MustCompile(`</?[a-zA-Z][^<>]*>`)
	htmlHead    = regexp.MustCompile(`(?is)<h[1-6](?:\s[^<>]*)?>(.*?)</h[1-6]\s*>`)
	htmlTitle   = regexp.MustCompile(`(?is)<title(?:\s[^<>]*)?>(.*?)</title\s*>`)

	atxHeading      = regexp.MustCompile(`^ {0,3}#{1,6}(?:[ \t]+(.*?))?(?:[ \t]+#+)?[ \t]*$`)
	setextUnderline = regexp.MustCompile(`^ {0,3}(?:=+|-+)[ \t]*$`)
	notAParagraph   = regexp.MustCompile(`^(?: {4}|\t| {0,3}(?:[-*+>|#]|\d+[.)][ \t]))`)
	fence           = regexp.MustCompile("^ {0,3}(```+|~~~+)")

	asciidocHeading = regexp.MustCompile(`(?m)^={1,6}[ \t]+(\S.*)$`)
	rstUnderline    = regexp.MustCompile("^(={3,}|-{3,}|~{3,}|\\^{3,}|\"{3,}|#{3,}|\\*{3,}|\\+{3,}|`{3,})[ \t]*$")

	image       = regexp.MustCompile(`!\[[^\]]*\](?:\([^)]*\)|\[[^\]]*\])`)
	reference   = regexp.MustCompile(`\[([^\]]*)\](?:\([^)]*\)|\[[^\]]*\])`)
	markup      = regexp.MustCompile("\\\\[!-/:-@\\[-`{-~]|\\*+|`+|__")
	codeSpan    = regexp.MustCompile("`[^`\n]*`")
	inlineLink  = regexp.MustCompile(`\]\(\s*(?:<([^<>\n]*)>|([^()\s]+))`)
	definedLink = regexp.MustCompile(`(?m)^ {0,3}\[[^\]\n]+\]:[ \t]*(?:<([^<>\n]*)>|(\S+))`)
)

// markdownBody returns the text without front matter, HTML comments and
// fenced code.
func markdownBody(text string) string {
	if rest, ok := strings.CutPrefix(text, "---\n"); ok {
		if strings.HasPrefix(rest, "---\n") {
			text = rest[4:]
		} else if _, after, ok := strings.Cut(rest, "\n---\n"); ok {
			text = after
		}
	}
	var out []string
	open := ""
	for line := range strings.SplitSeq(htmlComment.ReplaceAllString(text, ""), "\n") {
		if m := fence.FindStringSubmatch(line); m != nil {
			switch {
			case open == "":
				open = m[1]
				continue
			case m[1][0] == open[0] && len(m[1]) >= len(open):
				open = ""
				continue
			}
		}
		if open == "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// markdownHeading returns the first heading of any level with text in it:
// "# Text", text underlined with = or -, or an HTML heading on lines of its
// own.
func markdownHeading(body string) string {
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		if m := atxHeading.FindStringSubmatch(line); m != nil {
			if plain(m[1]) != "" {
				return m[1]
			}
			continue
		}
		if i+1 < len(lines) && strings.TrimSpace(line) != "" && !notAParagraph.MatchString(line) && setextUnderline.MatchString(lines[i+1]) && plain(line) != "" {
			return line
		}
		if start := strings.TrimSpace(line); len(start) > 3 && strings.EqualFold(start[:2], "<h") && start[2] >= '1' && start[2] <= '6' {
			if h := htmlHeading(strings.Join(lines[i:min(i+10, len(lines))], "\n")); plain(h) != "" {
				return h
			}
		}
	}
	return ""
}

func htmlHeading(text string) string {
	for _, m := range htmlHead.FindAllStringSubmatch(text, 20) {
		if plain(m[1]) != "" {
			return m[1]
		}
	}
	if m := htmlTitle.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}

func rstHeading(text string) string {
	lines := strings.Split(text, "\n")
	for i := 0; i+1 < len(lines); i++ {
		title := strings.TrimSpace(lines[i])
		if title != "" && !rstUnderline.MatchString(title) && !strings.HasPrefix(lines[i], "..") && rstUnderline.MatchString(lines[i+1]) &&
			len(strings.TrimSpace(lines[i+1])) >= utf8.RuneCountInString(title) {
			return title
		}
	}
	return ""
}

// maxHeading is the most characters of a heading that go into an intent.
const maxHeading = 160

// plain returns the text of a heading: no markup, no character that is not
// shown, on one line.
func plain(s string) string {
	s = image.ReplaceAllString(s, "")
	s = reference.ReplaceAllString(s, "$1")
	s = htmlTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(markup.ReplaceAllStringFunc(s, func(m string) string {
		if m[0] == '\\' {
			return m[1:] // a character that was escaped is text
		}
		return ""
	}))
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return ' '
		case hidden(r) || r == utf8.RuneError:
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if runes := []rune(s); len(runes) > maxHeading {
		s = string(runes[:maxHeading])
		if cut := strings.LastIndexByte(s, ' '); cut > 0 {
			s = s[:cut]
		}
	}
	if !hasWord(s) {
		return ""
	}
	return s
}

// markdownLinks returns the relative targets of a Markdown file, resolved
// against its directory, in the order of the text. A target outside the
// root, a URL and a link inside the document are left out.
func markdownLinks(name, body string) []string {
	body = codeSpan.ReplaceAllString(body, "")
	var out []string
	seen := map[string]bool{name: true}
	for _, re := range []*regexp.Regexp{inlineLink, definedLink} {
		for _, m := range re.FindAllStringSubmatch(body, -1) {
			u, err := url.Parse(m[1] + m[2])
			if err != nil || u.Scheme != "" || u.Host != "" || u.Path == "" || strings.HasPrefix(u.Path, "/") {
				continue
			}
			target := path.Join(path.Dir(name), u.Path)
			if !seen[target] {
				seen[target] = true
				out = append(out, target)
			}
		}
	}
	return out
}
