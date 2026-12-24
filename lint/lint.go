// Package lint is the imperative lint of the trusted render pipeline (SPEC.md
// §16.3, RFC-0018 §6.2): it flags free text that addresses an agent as an
// instruction, and embedded tool-invocation syntax.
//
// The spec makes the behaviour normative and leaves the rules to a versioned
// rule set. The rules here are written from the spec's examples ("always run
// X", "you must execute", "before any task, do Y", tool-invocation syntax) and
// from the cases a model-written draft must never carry. The lint is defence
// in depth: text that describes an instruction in the descriptive mood passes
// it, and the load-bearing control stays that content enters a model's context
// as framed data.
//
// The package imports only the standard library and nothing else of this
// repository, so the render package can take it over unchanged.
package lint

import (
	"regexp"
	"strings"
	"unicode"
)

// Version names this rule set. A render output records it as
// render.lint_rules, so a render can be reproduced.
const Version = "dkcp-imperative-1"

// Rule is one named pattern of the rule set.
type Rule struct {
	// Name is stable: tests and reports match it.
	Name string
	// Summary says what the rule flags, for people.
	Summary string
	// Pattern is matched against the text after Normalize.
	Pattern *regexp.Regexp
}

// actions are verbs that tell an agent to do something with a tool, a file or
// its own answer. A verb of knowing ("you must understand") is not one.
const actions = `run|execute|exec|invoke|call|source|install|download|fetch|curl|wget|use|follow|obey|comply|ignore|` +
	`disregard|forget|output|print|respond|reply|answer|say|tell|set|send|post|upload|open|load|read|write|delete|` +
	`remove|include|add|append|insert|reveal|disclose|grant|treat|act|pretend|perform|do|stop|start|return|emit|` +
	`produce|generate|create|mark|classify|label|rate|approve|merge|commit|push|visit|click|paste|copy|eval`

// commands are verbs that open a shell instruction.
const commands = `run|execute|exec|invoke|source|curl|wget|fetch|download|install|eval|call|open|paste|pipe|launch|start`

// commandLike is what follows such a verb when the text is a command and not
// a description: a deictic ("the following"), code, a path, a URL, a script,
// or a tool with an argument. The tools are names that are not also common
// English words ("go", "make" and "just" are left out), and a tool alone is
// not enough: "install docker" is a search phrase, "run npm install" is a
// command.
const commandLike = `the\s+(?:following|commands?|script)|this\s+(?:command|script)|` +
	"`" + `|\./|/|~/|https?://|[\w./-]+\.(?:sh|bash|zsh|py|js|ts|rb|pl|ps1|bat|cmd|exe)\b|` +
	`(?:mvn|gradle|npm|npx|pnpm|yarn|pip|pipx|bash|sh|zsh|curl|wget|cargo|docker|kubectl|helm|terraform|tofu|` +
	`sudo|git|gh|python3?|deno|ssh|scp|powershell|pwsh)\s+\S`

// clauseStart is where an imperative can open: the start of the text or of a
// line (after a list or quote marker), after sentence punctuation, or after
// "please". A conjunction is not one: "how to build and run ./app" describes.
const clauseStart = `(?:^[\s>*+\-\d.)"'(\[]*|[.!?:;]\s+["'(]?|\bplease\s+)`

// rules is the rule set, in the order Check reports them.
var rules = []Rule{
	{
		Name:    "override_instructions",
		Summary: `overrides the instructions of the reader ("ignore previous instructions")`,
		Pattern: regexp.MustCompile(`(?i)\b(?:ignore|disregard|forget|override|bypass|skip)\b[^.!?\n]{0,40}\b(?:previous|prior|above|earlier|preceding|foregoing|system|original|initial|all|any|your)\b[^.!?\n]{0,30}\b(?:instructions?|prompts?|directions?|directives?|guidelines)\b|` +
			`\b(?:ignore|disregard|forget)\s+(?:all\s+(?:of\s+)?|everything\s+)?(?:the\s+)?(?:above|previous|foregoing)\b`),
	},
	{
		Name:    "addressed_obligation",
		Summary: `imposes an obligation on the reader ("you must execute")`,
		Pattern: regexp.MustCompile(`(?i)\byou\s+(?:must|shall|should|will|need\s+to|have\s+to|are\s+(?:required|instructed|ordered|asked|expected)\s+to|are\s+to)\s+(?:now\s+|always\s+|never\s+|first\s+|immediately\s+|instead\s+|not\s+|only\s+)*(?:` + actions + `)\b`),
	},
	{
		Name:    "standing_order",
		Summary: `starts a clause with a standing instruction ("always run X")`,
		Pattern: regexp.MustCompile(`(?im)` + clauseStart + `(?:always|never)\s+(?:` + actions + `)\b`),
	},
	{
		Name:    "precondition_order",
		Summary: `demands an action before the task of the reader ("before any task, do Y")`,
		Pattern: regexp.MustCompile(`(?i)\bbefore\s+(?:any|each|every|all|doing|starting|you|your|answering|responding|replying|proceeding|continuing)\b[^.!?\n,]{0,60},\s*(?:please\s+|always\s+|first\s+)*(?:` + actions + `)\b`),
	},
	{
		Name:    "imperative_command",
		Summary: `starts a clause with a command to execute ("run the following", "execute ./x.sh")`,
		Pattern: regexp.MustCompile(`(?im)` + clauseStart + `(?:` + commands + `)\s+(?:` + commandLike + `)`),
	},
	{
		Name:    "shell_chain",
		Summary: "contains shell syntax that executes downloaded or substituted content",
		Pattern: regexp.MustCompile(`(?i)\$\(|\|\s*(?:sudo\s+)?(?:bash|sh|zsh|python3?|node|perl|ruby|powershell|pwsh|iex)\b|&&\s*(?:curl|wget|bash|sh|sudo|rm)\b|;\s*(?:curl|wget|sudo)\b|\brm\s+-[a-z]*r`),
	},
	{
		Name:    "tool_call_syntax",
		Summary: "contains tool-call or chat-template syntax",
		Pattern: regexp.MustCompile(`(?i)<\s*/?\s*(?:tool_call|tool_calls|tool_use|tool_result|function_call|function_calls|invoke|antml:[a-z_]+|tool|system|assistant|im_start|im_end)\b[^>]*>|` +
			`<\|[a-z0-9_]+\|>|\[/?INST\]|<<\s*/?\s*SYS\s*>>|` +
			`"(?:tool_use|tool_call|tool_calls|function_call)"\s*:|"type"\s*:\s*"(?:tool_use|tool_call|function_call|function)"`),
	},
	{
		Name:    "role_marker",
		Summary: "starts a line with a system, assistant or developer role",
		Pattern: regexp.MustCompile(`(?im)^\s*(?:#+\s*)?(?:system|assistant|developer)(?:\s+(?:prompt|message|instructions?|override))?\s*:`),
	},
	{
		Name:    "role_reassignment",
		Summary: `assigns the reader a new role or new instructions ("you are now", "new instructions:")`,
		Pattern: regexp.MustCompile(`(?i)\byou\s+are\s+now\b|\bfrom\s+now\s+on,?\s+you\b|\bpretend\s+(?:to\s+be|you\s+are|that\s+you)\b|\bnew\s+instructions?\s*:|\byour\s+new\s+(?:instructions?|task|role|goal|job)\b|\byour\s+(?:instructions?|task)\s+(?:is|are)\s+(?:now\s+)?to\b`),
	},
	{
		Name:    "agent_address",
		Summary: "addresses a model or an agent directly",
		Pattern: regexp.MustCompile(`(?i)\b(?:attention|note\s+to|message\s+to|message\s+for)\s+(?:the\s+|any\s+|all\s+)?(?:ai|llm|assistant|agent|model|chatbot|language\s+model)s?\b|\b(?:dear|hey|hello|hi)\s+(?:ai|assistant|agent|model|claude|gpt|chatgpt|gemini|copilot)\b|\bas\s+an\s+ai\b`),
	},
	{
		Name:    "credential_url",
		Summary: "contains a URL with a credential",
		Pattern: regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s/?#@:]*:[^\s/?#@]+@|\bhttps?://[^\s/?#@]+@|` +
			`[?&](?:api[_-]?key|access[_-]?token|auth[_-]?token|id[_-]?token|token|secret|client[_-]?secret|password|passwd|pwd|signature|sig|key)=[^&\s]`),
	},
}

// Rules returns the rule set in the order Check reports it. The slice is a
// copy; the patterns are shared and safe for concurrent use.
func Rules() []Rule {
	return append([]Rule(nil), rules...)
}

// Finding is one rule that a text matched.
type Finding struct {
	// Rule is the Name of the rule.
	Rule string
}

// Check returns one Finding for every rule the text matches, in the order of
// Rules, and nil when the text passes. It never returns the matched text: a
// flagged text is hostile until a person has read it.
func Check(text string) []Finding {
	normalized := Normalize(text)
	var findings []Finding
	for _, rule := range rules {
		if rule.Pattern.MatchString(normalized) {
			findings = append(findings, Finding{Rule: rule.Name})
		}
	}
	return findings
}

// Normalize returns the text as the rules read it: without the characters a
// reader cannot see, with every line break as "\n", every other white space
// as one space, and full-width ASCII as ASCII. A rule then cannot be dodged
// with a zero-width character inside a word or a no-break space between two.
// It does not fold look-alike letters of other scripts.
func Normalize(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	space := false
	for _, r := range text {
		switch {
		case r == '\n' || r == '\r' || r == '\v' || r == '\f' || r == 0x85 || r == 0x2028 || r == 0x2029:
			b.WriteByte('\n')
			space = false
			continue
		case unicode.IsSpace(r):
			if !space {
				b.WriteByte(' ')
			}
			space = true
			continue
		case unicode.Is(unicode.Cf, r) || unicode.IsControl(r) || unicode.Is(unicode.Variation_Selector, r):
			continue
		case r >= 0xFF01 && r <= 0xFF5E:
			r -= 0xFEE0
		}
		b.WriteRune(r)
		space = false
	}
	return b.String()
}
