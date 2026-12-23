// Package yamledit changes a YAML file without re-serialising it.
//
// A KCP manifest is signed over its exact bytes, and people keep comments and
// their own formatting in it. Decoding a file to nodes and encoding it again
// changes almost every line. So an edit here is a splice: it replaces one span
// of the original bytes with new text and leaves every other byte as it was.
//
// The package parses with go.yaml.in/yaml/v4, which reports where each node
// starts but not where it ends. The end of a node is found by scanning the
// source from the start, and every scan is checked against what the parser
// decoded. A file or node the scanner cannot place exactly is refused with a
// stable [Code]; nothing is approximated.
//
// [File.Apply] plans all edits against the original positions, splices them,
// and then parses the result again. The parsed result must equal the original
// structure with the intended changes and nothing else. If it does not, Apply
// returns an error with [CodeVerificationFailed] and no bytes.
//
// Style is detected, not imposed: indentation width, whether sequence items
// are indented under their key, the quoting of sibling strings, flow or block
// collections and the line ending all follow the file.
package yamledit
