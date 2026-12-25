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
	// summary is one sentence on what the file is about, from its own
	// description or its first paragraph, as plain text on one line, or "".
	summary string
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
		front, rest := frontMatter(text)
		body := markdownBody(rest)
		var after string
		f.heading, after = markdownHeading(body)
		f.links = markdownLinks(name, body)
		title, description := describeFrontMatter(front)
		if f.heading == "" {
			f.heading = title
		}
		if f.summary = sentence(description); f.summary == "" {
			f.summary = markdownParagraph(after)
		}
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
	root := doc.Root()
	switch {
	case scalar(root.Get("openapi")) != "" || scalar(root.Get("swagger")) != "":
		info := root.Get("info")
		f.format, f.schema = "openapi", true
		f.heading = scalar(info.Get("title"))
		if f.summary = sentence(scalar(info.Get("summary"))); f.summary == "" {
			f.summary = sentence(scalar(info.Get("description")))
		}
	case strings.Contains(scalar(root.Get("$schema")), "json-schema.org/"):
		f.format, f.schema = "json-schema", true
		f.heading = scalar(root.Get("title"))
		f.summary = sentence(scalar(root.Get("description")))
	}
}

func scalar(n *document.Node) string {
	if n == nil || n.Kind != document.ScalarKind {
		return ""
	}
	return n.Text
}

// describeFrontMatter returns the title and the description that front
// matter in YAML has. Front matter that cannot be read says nothing.
func describeFrontMatter(front string) (title, description string) {
	if front == "" {
		return "", ""
	}
	doc, ds := document.Parse([]byte(front), document.Limits{})
	if doc == nil || diag.HasErrors(ds) {
		return "", ""
	}
	return scalar(doc.Root().Get("title")), scalar(doc.Root().Get("description"))
}

var (
	htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	htmlTag     = regexp.MustCompile(`</?[a-zA-Z][^<>]*>`)
	htmlHead    = regexp.MustCompile(`(?is)<h[1-6](?:\s[^<>]*)?>(.*?)</h[1-6]\s*>`)
	htmlHeadEnd = regexp.MustCompile(`(?i)</h[1-6]\s*>`)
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

// frontMatter splits a Markdown file into its front matter, without the
// lines around it, and the rest.
func frontMatter(text string) (front, rest string) {
	inner, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return "", text
	}
	if after, ok := strings.CutPrefix(inner, "---\n"); ok {
		return "", after
	}
	if front, after, ok := strings.Cut(inner, "\n---\n"); ok {
		return front + "\n", after
	}
	return "", text
}

// markdownBody returns the text without HTML comments and fenced code.
func markdownBody(text string) string {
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
// own. after is the text below it, or all of it when there is no heading.
func markdownHeading(body string) (heading, after string) {
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		if m := atxHeading.FindStringSubmatch(line); m != nil {
			if plain(m[1]) != "" {
				return m[1], strings.Join(lines[i+1:], "\n")
			}
			continue
		}
		if i+1 < len(lines) && strings.TrimSpace(line) != "" && !notAParagraph.MatchString(line) && setextUnderline.MatchString(lines[i+1]) && plain(line) != "" {
			return line, strings.Join(lines[i+2:], "\n")
		}
		if start := strings.TrimSpace(line); len(start) > 3 && strings.EqualFold(start[:2], "<h") && start[2] >= '1' && start[2] <= '6' {
			if h := htmlHeading(strings.Join(lines[i:min(i+10, len(lines))], "\n")); plain(h) != "" {
				for !htmlHeadEnd.MatchString(lines[i]) && i+1 < len(lines) {
					i++ // the text of the heading can have lines of its own
				}
				return h, strings.Join(lines[i+1:], "\n")
			}
		}
	}
	return "", body
}

// markdownParagraph returns the first sentence of the first paragraph that
// has a statement in it. The search ends at the next heading, because what
// stands below that is about a part of the document.
func markdownParagraph(text string) string {
	var block []string
	lines := append(strings.Split(text, "\n"), "")
	for i, line := range lines {
		if atxHeading.MatchString(line) {
			return statement(block)
		}
		if strings.TrimSpace(line) != "" {
			if len(block) > 0 && setextUnderline.MatchString(line) && !notAParagraph.MatchString(block[0]) {
				return ""
			}
			block = append(block, lines[i])
			continue
		}
		if s := statement(block); s != "" {
			return s
		}
		block = nil
	}
	return ""
}

// minStatement is the fewest words of a paragraph that says something. A
// line of badges, a date and a language switch have fewer.
const minStatement = 5

// statement returns the first sentence of a block of lines, or "" when the
// block is a list, a table, a quote, code or HTML, is too short, or only
// introduces what stands below it.
func statement(block []string) string {
	if len(block) == 0 || notAParagraph.MatchString(block[0]) || strings.HasPrefix(strings.TrimSpace(block[0]), "<") {
		return ""
	}
	s := sentence(strings.Join(block, "\n"))
	if strings.HasSuffix(s, ":") || len(strings.Fields(s)) < minStatement {
		return ""
	}
	return s
}

// sentence returns the first sentence of a text as plain text. An intent is
// one sentence (SPEC §4.4).
func sentence(text string) string {
	text, _, _ = strings.Cut(strings.TrimSpace(text), "\n\n")
	words := strings.Fields(cleaned(text))
	for i, w := range words[:max(len(words)-1, 0)] {
		next, _ := utf8.DecodeRuneInString(strings.TrimLeft(words[i+1], "\"'(“‘"))
		if endsSentence(w) && !unicode.IsLower(next) {
			words = words[:i+1]
			break
		}
	}
	return shortened(strings.Join(words, " "), maxSummary)
}

// endsSentence reports whether a word can be the last of a sentence. The
// full stop of an abbreviation, such as "e.g." or "J.", ends none.
func endsSentence(word string) bool {
	word = strings.TrimRight(word, "\"')”’")
	if strings.HasSuffix(word, "?") || strings.HasSuffix(word, "!") {
		return true
	}
	stem, ok := strings.CutSuffix(word, ".")
	if !ok || strings.HasSuffix(stem, ".") {
		return false
	}
	switch strings.ToLower(strings.TrimLeft(stem, "\"'(“‘")) {
	case "vs", "cf", "no", "approx", "incl", "dr", "mr", "ms", "mrs", "st":
		return false
	}
	return utf8.RuneCountInString(stem) > 1 && !strings.Contains(strings.TrimLeft(stem, "\"'(“‘"), ".") || hasDigit(stem)
}

func hasDigit(s string) bool { return strings.ContainsFunc(s, unicode.IsDigit) }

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

// The most characters of a heading and of a summary that go into an intent.
// With the ": " between them, an intent has at most 400.
const (
	maxHeading = 160
	maxSummary = 238
)

// plain returns the text of a heading.
func plain(s string) string { return shortened(cleaned(s), maxHeading) }

// cleaned returns a text without markup and without characters that are not
// shown, on one line.
func cleaned(s string) string {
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
	return strings.Join(strings.Fields(s), " ")
}

// shortened cuts a text between two words, and drops one without a word.
func shortened(s string, limit int) string {
	if runes := []rune(s); len(runes) > limit {
		s = string(runes[:limit])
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
