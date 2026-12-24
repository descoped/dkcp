package mcpserver

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// This file counts the bytes of an answer before the SDK encodes it. The
// texts, which are nearly all of a large answer, are counted without being
// encoded; the small rest is encoded, and only the rest. The count is never
// below the real size, so an answer over the limit cannot pass, and it is
// above it by partSlack for each part at most, besides a few bytes for each
// value of a list.

// partSlack covers the names, the quotes and the commas around the values of
// one part of an answer: a content block, a resource, the result itself.
const partSlack = 256

// answerSize is an upper bound of the bytes an answer takes as JSON.
func answerSize(res mcp.Result, err error) int64 {
	if err != nil {
		var coded *jsonrpc.Error
		if errors.As(err, &coded) && coded != nil {
			return partSlack + rawSize(coded.Data) + stringSize(coded.Message)
		}
		return partSlack + stringSize(err.Error())
	}
	switch r := res.(type) {
	case *mcp.CallToolResult:
		if r != nil {
			return toolResultSize(r)
		}
	case *mcp.ReadResourceResult:
		if r != nil {
			rest := *r
			rest.Contents = nil
			n := partSlack + encodedSize(&rest)
			for _, c := range r.Contents {
				n += contentsSize(c)
			}
			return n
		}
	case *mcp.ListResourcesResult:
		if r != nil {
			rest := *r
			rest.Resources = nil
			n := partSlack + encodedSize(&rest)
			for _, e := range r.Resources {
				n += resourceSize(e)
			}
			return n
		}
	}
	// The other results are small or constant, such as the list of tools.
	return encodedSize(res)
}

func toolResultSize(r *mcp.CallToolResult) int64 {
	rest := *r
	rest.Content, rest.StructuredContent = nil, nil
	n := partSlack + encodedSize(&rest) + valueSize(r.StructuredContent)
	for _, c := range r.Content {
		text, ok := c.(*mcp.TextContent)
		if !ok || text == nil {
			n += partSlack + encodedSize(c)
			continue
		}
		rest := *text
		rest.Text = ""
		n += partSlack + encodedSize(&rest) + stringSize(text.Text)
	}
	return n
}

func contentsSize(c *mcp.ResourceContents) int64 {
	if c == nil {
		return partSlack
	}
	rest := *c
	rest.Text, rest.Blob = "", nil
	return partSlack + encodedSize(&rest) + stringSize(c.Text) + int64(base64.StdEncoding.EncodedLen(len(c.Blob)))
}

func resourceSize(r *mcp.Resource) int64 {
	if r == nil {
		return partSlack
	}
	n := partSlack + stringSize(r.URI) + stringSize(r.Name) + stringSize(r.Title) + stringSize(r.Description) +
		stringSize(r.MIMEType) + valueSize(map[string]any(r.Meta))
	if a := r.Annotations; a != nil {
		n += partSlack + stringSize(a.LastModified)
		for _, role := range a.Audience {
			n += stringSize(string(role)) + 1
		}
	}
	if len(r.Icons) > 0 {
		n += encodedSize(r.Icons)
	}
	return n
}

// valueSize is the size of a value of unknown type: the kinds the server
// itself puts into an answer are counted, any other is encoded.
func valueSize(v any) int64 {
	switch v := v.(type) {
	case nil:
		return int64(len("null"))
	case string:
		return stringSize(v)
	case json.RawMessage:
		return rawSize(v)
	case map[string]any:
		n := int64(len("null"))
		for key, item := range v {
			n += stringSize(key) + valueSize(item) + int64(len(":,"))
		}
		return n
	}
	return encodedSize(v)
}

// encodedSize encodes v to learn its size. It is 0 for what cannot be
// encoded: the SDK cannot encode it either and answers with an error.
func encodedSize(v any) int64 {
	raw, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	return int64(len(raw))
}

// stringSize is the number of bytes json.Marshal writes for s, quotes
// included. A byte that is not UTF-8 is written as U+FFFD, which is three
// bytes or, as an escape, six, depending on the version of Go: six are
// counted.
func stringSize(s string) int64 {
	n := int64(len(s)) + 2
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			i++
			switch {
			case c == '"', c == '\\', c == '\b', c == '\f', c == '\n', c == '\r', c == '\t':
				n++
			case c < ' ', c == '<', c == '>', c == '&':
				n += int64(len(`\u0000`)) - 1
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if (r == utf8.RuneError && size == 1) || r == '\u2028' || r == '\u2029' {
			n += int64(len(`\u0000`) - size)
		}
	}
	return n
}

// rawSize is the most bytes that JSON text takes inside another document:
// json.Marshal removes white space from it, and escapes the characters that
// stand for something in HTML and the two line separators.
func rawSize(raw json.RawMessage) int64 {
	n := int64(len(raw))
	if n == 0 {
		return int64(len("null"))
	}
	for i, c := range raw {
		switch {
		case c == '<', c == '>', c == '&':
			n += int64(len(`\u0000`)) - 1
		case c == 0xe2 && i+2 < len(raw) && raw[i+1] == 0x80 && raw[i+2]&^1 == 0xa8:
			n += int64(len(`\u0000`)) - 3
		}
	}
	return n
}
