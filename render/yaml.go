package render

import (
	"bytes"
	"fmt"
	"strconv"
	"unicode"
	"unicode/utf8"
)

// The output is block YAML. Its keys are constants of this package. Every string value is written in double quotes
// with escapes, so no value of a manifest can end its own scalar, start a key or be read as another type.

// member is one key of a mapping of the output.
type member struct {
	key string
	// value is an object, a list, or a scalar: string, bool, int, int64, float64 or []string.
	value any
}

type object []member

type list []object

// writer builds the output and stops at its limit.
type writer struct {
	buf   bytes.Buffer
	limit int
	full  bool
}

func (w *writer) raw(s string) {
	if w.full || w.buf.Len()+len(s) > w.limit {
		w.full = true
		return
	}
	w.buf.WriteString(s)
}

func (w *writer) indent(n int) {
	for range n {
		w.raw("  ")
	}
}

func (w *writer) object(o object, depth int) {
	for i, m := range o {
		if w.full {
			return
		}
		// The first key of a list item stands behind its dash.
		if i > 0 || depth == 0 || !w.afterDash() {
			w.indent(depth)
		}
		w.raw(m.key + ":")
		switch v := m.value.(type) {
		case object:
			if len(v) == 0 {
				w.raw(" {}\n")
				continue
			}
			w.raw("\n")
			w.object(v, depth+1)
		case list:
			if len(v) == 0 {
				w.raw(" []\n")
				continue
			}
			w.raw("\n")
			for _, item := range v {
				w.indent(depth + 1)
				if len(item) == 0 {
					w.raw("- {}\n")
					continue
				}
				w.raw("- ")
				w.object(item, depth+2)
			}
		default:
			w.raw(" ")
			w.scalar(v)
			w.raw("\n")
		}
	}
}

func (w *writer) afterDash() bool { return bytes.HasSuffix(w.buf.Bytes(), []byte("- ")) }

func (w *writer) scalar(v any) {
	switch v := v.(type) {
	case string:
		w.raw(quote(v))
	case []string:
		w.raw("[")
		for i, s := range v {
			if i > 0 {
				w.raw(", ")
			}
			w.raw(quote(s))
		}
		w.raw("]")
	case bool:
		w.raw(strconv.FormatBool(v))
	case int:
		w.raw(strconv.Itoa(v))
	case int64:
		w.raw(strconv.FormatInt(v, 10))
	case float64:
		w.raw(strconv.FormatFloat(v, 'g', -1, 64))
	default:
		// Not reached: the package builds every value itself, and a test renders every field.
		panic(fmt.Sprintf("render: no scalar of type %T", v))
	}
}

// quote returns the text as a double-quoted YAML scalar on one line. Every character that is not shown is written
// as an escape, also one that the sanitizer would have withheld, because an origin or a file name comes here too.
func quote(s string) string {
	b := make([]byte, 0, len(s)+2)
	b = append(b, '"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		switch {
		case r == '"' || r == '\\':
			b = append(b, '\\', byte(r))
		case r == '\n':
			b = append(b, '\\', 'n')
		case r == '\t':
			b = append(b, '\\', 't')
		case unicode.IsPrint(r) && r != 0xFEFF:
			b = utf8.AppendRune(b, r)
		case r <= 0xFFFF:
			b = fmt.Appendf(b, `\u%04X`, r)
		default:
			b = fmt.Appendf(b, `\U%08X`, r)
		}
	}
	return string(append(b, '"'))
}
