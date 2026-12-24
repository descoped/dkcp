package catalog

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/gob"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
)

// marker is in every field of the hidden units of these tests.
const marker = "hidden-4417"

// visibleUnits are served in every variant of the tree.
var visibleUnits = []string{
	unitYAML("a-unit", "a.md"),
	unitYAML("z-unit", "z.md", "hints: {token_estimate: 40}"),
}

// hiddenUnits are the ways a unit is hidden under --agent-only,
// --sensitivity-max internal and --no-deprecated. Each would change a search
// if the query engine saw it: it matches every term, stands first, is small,
// and so takes a place under a limit and tokens under a budget.
var hiddenUnits = map[string]string{
	"by audience": unitYAML("m-"+marker, "m.md", "audience: [human]", "sensitivity: public",
		"aliases: [alias-"+marker+"]", "triggers: [handbook, "+marker+"]", "hints: {token_estimate: 1}"),
	"by sensitivity": unitYAML("m-"+marker, "m.md", "sensitivity: restricted",
		"aliases: [alias-"+marker+"]", "triggers: [handbook, "+marker+"]", "hints: {token_estimate: 1}"),
	"by an undeclared sensitivity": unitYAML("m-"+marker, "m.md",
		"aliases: [alias-"+marker+"]", "triggers: [handbook, "+marker+"]", "hints: {token_estimate: 1}"),
	"by deprecation": unitYAML("m-"+marker, "m.md", "sensitivity: public", "deprecated: true",
		"aliases: [alias-"+marker+"]", "triggers: [handbook, "+marker+"]", "hints: {token_estimate: 1}"),
}

func hidingConfig() mcpserver.Config {
	return mcpserver.Config{AgentOnly: true, SensitivityMax: "internal", NoDeprecated: true}
}

// rawConn writes the lines it is given to a server over the stdio framing,
// so that a test can send what no client library sends.
type rawConn struct {
	t     *testing.T
	in    *io.PipeWriter
	lines chan string
	id    int
}

func openRaw(t *testing.T, srv *mcpserver.Server) *rawConn {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	c := &rawConn{t: t, in: inW, lines: make(chan string, 256)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.RunIO(ctx, inR, outW)
		_ = outW.Close()
	}()
	go func() {
		defer close(c.lines)
		sc := bufio.NewScanner(outR)
		sc.Buffer(make([]byte, 64<<10), 16<<20)
		for sc.Scan() {
			c.lines <- sc.Text()
		}
	}()
	t.Cleanup(func() {
		_ = inW.Close()
		cancel()
		for range c.lines {
		}
		<-done
	})
	return c
}

// send writes one message and returns everything the server wrote up to the
// answer. A notification has no answer.
func (c *rawConn) send(method, params string) string {
	c.t.Helper()
	if strings.HasPrefix(method, "notifications/") {
		c.write(fmt.Sprintf(`{"jsonrpc":"2.0","method":%q,"params":%s}`, method, params))
		return ""
	}
	c.id++
	c.write(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`, c.id, method, params))
	var all []string
	for deadline := time.After(10 * time.Second); ; {
		select {
		case line, ok := <-c.lines:
			if !ok {
				c.t.Fatalf("%s: the server ended the session", method)
			}
			all = append(all, line)
			var msg struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
			}
			if json.Unmarshal([]byte(line), &msg) == nil && msg.Method == "" && string(msg.ID) == strconv.Itoa(c.id) {
				return strings.Join(all, "\n")
			}
		case <-deadline:
			c.t.Fatalf("%s: no answer", method)
		}
	}
}

func (c *rawConn) write(line string) {
	c.t.Helper()
	if _, err := io.WriteString(c.in, line+"\n"); err != nil {
		c.t.Fatal(err)
	}
}

// cursor is a page cursor as the SDK writes it, with a name of the test's
// choice inside.
func cursor(t *testing.T, name string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(struct{ LastUID string }{name}); err != nil {
		t.Fatal(err)
	}
	return base64.URLEncoding.EncodeToString(buf.Bytes())
}

// newProtocol is the _meta of a request of protocol 2026-07-28, which has no
// handshake.
const newProtocol = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
	`"io.modelcontextprotocol/clientInfo":{"name":"raw","version":"0"},"io.modelcontextprotocol/clientCapabilities":{}}`

// subscriptionID is a number the SDK gives out.
var subscriptionID = regexp.MustCompile(`("io\.modelcontextprotocol/subscriptionId":)\d+`)

// probes are requests that name the hidden unit in every place a method
// takes a name, and requests that name nothing. %[1]s is the unit's URI,
// %[2]s its id, %[3]s its alias, %[4]s and %[5]s cursors with the URI and the
// id.
var probes = [][2]string{
	{"ping", ``},
	{"server/discover", ``},
	{"tools/list", ``},
	{"tools/list", `"cursor":"%[5]s"`},
	{"prompts/list", ``},
	{"prompts/get", `"name":"%[2]s"`},
	{"logging/setLevel", `"level":"%[2]s"`},
	{"completion/complete", `"ref":{"type":"ref/resource","uri":"%[1]s"},"argument":{"name":"unit_id","value":"%[2]s"}`},
	{"resources/list", ``},
	{"resources/list", `"cursor":"%[4]s"`},
	{"resources/list", `"cursor":"%[5]s"`},
	{"resources/templates/list", ``},
	{"resources/templates/list", `"cursor":"%[4]s"`},
	{"resources/read", `"uri":"%[1]s"`},
	{"resources/read", `"uri":"%[2]s"`},
	{"resources/read", `"uri":"knowledge://catalog-test/%[3]s"`},
	{"resources/read", `"uri":"knowledge://catalog-test/manifest"`},
	{"resources/read", `"uri":"knowledge://catalog-test/a-unit"`},
	{"resources/subscribe", `"uri":"%[1]s"`},
	{"resources/unsubscribe", `"uri":"%[1]s"`},
	{"subscriptions/listen", `"notifications":{"resourcesListChanged":true,"resourceSubscriptions":["%[1]s"]}`},
	{"notifications/cancelled", `"requestId":"%[2]s","reason":"%[1]s"`},
	{"notifications/progress", `"progressToken":"%[2]s","progress":1`},
	{"tools/call", `"name":"get_unit","arguments":{"unit_id":"%[2]s"}`},
	{"tools/call", `"name":"get_unit","arguments":{"unit_id":"%[3]s"}`},
	{"tools/call", `"name":"get_unit","arguments":{"unit_id":"%[2]s","attestation":"x"}`},
	{"tools/call", `"name":"search_knowledge","arguments":{"query":"%[2]s","limit":0,"include_all_temporal":true,"exclude_deprecated":false}`},
	{"tools/call", `"name":"search_knowledge","arguments":{"terms":["%[2]s","%[3]s","what"],"limit":0}`},
	{"tools/call", `"name":"search_knowledge","arguments":{"query":"handbook","limit":1}`},
	{"tools/call", `"name":"search_knowledge","arguments":{"query":"handbook","max_token_budget":40}`},
	{"tools/call", `"name":"search_knowledge","arguments":{"query":"","audience":"human","limit":0}`},
	{"tools/call", `"name":"list_manifests","arguments":{}`},
	{"tools/call", `"name":"%[2]s","arguments":{"unit_id":"%[2]s"}`},
}

// TestHiddenUnitIsAUnitThatDoesNotExist sends the same requests to a server
// whose manifest has a hidden unit and to one whose manifest lacks it. Every
// answer must be the same, byte for byte, in both protocols.
func TestHiddenUnitIsAUnitThatDoesNotExist(t *testing.T) {
	serve := func(t *testing.T, units ...string) *mcpserver.Server {
		text := head + strings.Join(units, "")
		dir := writeTree(t, map[string]string{"knowledge.yaml": text, "a.md": "a", "z.md": "z", "m.md": "content " + marker})
		return newServer(t, open(t, dir, options()), hidingConfig())
	}
	visible := make([]string, len(visibleUnits))
	for i, u := range visibleUnits {
		visible[i] = u + "    sensitivity: public\n"
	}
	id, alias := "m-"+marker, "alias-"+marker
	uri := "knowledge://catalog-test/" + id

	for name, hidden := range hiddenUnits {
		t.Run(name, func(t *testing.T) {
			with := serve(t, hidden, visible[0], visible[1])
			without := serve(t, visible...)
			for _, protocol := range []string{"2025-06-18", "2026-07-28"} {
				a, b := openRaw(t, with), openRaw(t, without)
				if protocol == "2025-06-18" {
					init := `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"raw","version":"0"}}`
					if x, y := a.send("initialize", init), b.send("initialize", init); x != y || strings.Contains(x, marker) {
						t.Errorf("initialize:\n%s\n%s", x, y)
					}
					a.send("notifications/initialized", "{}")
					b.send("notifications/initialized", "{}")
				}
				for _, p := range probes {
					inner := p[1]
					if strings.Contains(inner, "%[") {
						inner = strings.NewReplacer("%[1]s", uri, "%[2]s", id, "%[3]s", alias,
							"%[4]s", cursor(t, uri), "%[5]s", cursor(t, id)).Replace(inner)
					}
					if protocol == "2026-07-28" {
						inner = strings.TrimPrefix(inner+","+newProtocol, ",")
					}
					x := subscriptionID.ReplaceAllString(a.send(p[0], "{"+inner+"}"), "${1}0")
					y := subscriptionID.ReplaceAllString(b.send(p[0], "{"+inner+"}"), "${1}0")
					if x != y {
						t.Errorf("%s %s tells a hidden unit from none\nrequest: %s\nhidden: %.800s\nabsent: %.800s", protocol, p[0], inner, x, y)
					}
				}
			}
		})
	}
}

// TestNoAnswerNamesAHiddenUnit: the served units refer to the hidden one in
// every field that can name a unit. No answer to a request that does not name
// it may, matched_alias included.
func TestNoAnswerNamesAHiddenUnit(t *testing.T) {
	id := "m-" + marker
	dir := writeTree(t, map[string]string{
		"knowledge.yaml": head +
			unitYAML("a-unit", "a.md", "aliases: ["+id+", a-name]", "depends_on: ["+id+"]", "hints: {token_estimate: 500, summary_unit: "+id+"}") +
			unitYAML("z-unit", "z.md", "temporal: {superseded_by: "+id+"}") +
			unitYAML(id, "m.md", "audience: [human]", "aliases: [alias-"+marker+"]", "triggers: [handbook, "+marker+"]", "hints: {token_estimate: 1}") +
			"relationships:\n  - {from: a-unit, to: " + id + ", type: context}\n",
		"a.md": "a", "z.md": "z", "m.md": "content " + marker,
	})
	c := open(t, dir, options())
	conn := openRaw(t, newServer(t, c, mcpserver.Config{AgentOnly: true}))
	for _, p := range probes {
		if strings.Contains(p[1], "%[") || strings.HasPrefix(p[0], "notifications/") {
			continue
		}
		answer := conn.send(p[0], "{"+strings.TrimPrefix(p[1]+","+newProtocol, ",")+"}")
		if strings.Contains(answer, marker) {
			t.Errorf("%s %s names the hidden unit: %.800s", p[0], p[1], answer)
		}
	}
	// "hidden" is a part of the hidden id and of the dropped alias, so a
	// request with that term would show either.
	for _, args := range []string{`"terms":["hidden"]`, `"query":"hidden"`, `"query":"m","limit":0`, `"query":"handbook","max_token_budget":10`} {
		answer := conn.send("tools/call", `{"name":"search_knowledge","arguments":{`+args+`},`+newProtocol+`}`)
		if strings.Contains(answer, marker) || !strings.Contains(answer, `"results":`) {
			t.Errorf("search %s: %.800s", args, answer)
		}
	}
	// The catalog itself keeps the promise too, whatever the server drops.
	resp, err := c.Search(context.Background(), mcpserver.SearchRequest{
		Terms: []string{"hidden", "handbook"}, Now: testNow, ExcludeDeprecated: true, IncludeSummaries: true,
		Candidates: []mcpserver.UnitRef{{Unit: "a-unit"}, {Unit: "z-unit"}, {Unit: "no-such"}, {Manifest: "other", Unit: id}},
	})
	if text := fmt.Sprintf("%+v", resp); err != nil || strings.Contains(text, marker) || len(resp.Results) != 2 {
		t.Errorf("Search: %s, %v", text, err)
	}
}
