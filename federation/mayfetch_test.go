package federation

import (
	"os"
	"testing"
)

// TestMayFetchKeepsTheNetworkClosed: the url of an entry whose declaring
// manifest may not fetch is never requested, and neither is its envelope; its
// mirror is read all the same (finding FD27).
func TestMayFetchKeepsTheNetworkClosed(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.WriteFile("m.yaml", []byte(doc("mirrored")), 0o644); err != nil {
		t.Fatal(err)
	}
	f := newFake(nil).serve("a", doc("a")).serve("m", doc("m")).serve("absent", doc("absent"))
	res := resolve(t, doc("hub", ref("a"), ref("m", "local_mirror: m.yaml"), ref("absent", "local_mirror: no.yaml")),
		Options{Fetcher: f, Root: root, Follow: FollowAll, MayFetch: func(s *Source) bool { return s != nil }})
	if got := f.asked(); len(got) != 0 {
		t.Errorf("requested %v", got)
	}
	want := []State{StateNotFetched, StateResolvedMirror, StateNotFetched}
	for i, s := range res.Sources {
		if s.State != want[i] {
			t.Errorf("%s: %s, want %s", s.Entry.ID, s.State, want[i])
		}
		if (s.Cause == CauseFetchNotAllowed) != (s.State == StateNotFetched) {
			t.Errorf("%s: cause %q", s.Entry.ID, s.Cause)
		}
	}
}

// TestMayFetchIsAskedForEachDeclaringManifest: a manifest that may not fetch
// declares the url first, and holds it from nobody: the one that may, later in
// the order, gets it.
func TestMayFetchIsAskedForEachDeclaringManifest(t *testing.T) {
	f := newFake(nil).
		serve("bad", doc("bad", ref("leaf"), ref("only"))).
		serve("good", doc("good", ref("leaf"))).
		serve("leaf", doc("leaf")).serve("only", doc("only"))
	asked := 0
	res := resolve(t, doc("hub", ref("bad"), ref("good")), Options{Fetcher: f, Follow: FollowAll,
		MayFetch: func(s *Source) bool {
			asked++
			return s == nil || s.Entry.ID != "bad"
		}})
	want := "1 -1 bad resolved_url\n1 -1 good resolved_url\n2 0 leaf not_fetched\n2 0 only not_fetched\n2 1 leaf resolved_url"
	got := ""
	for i, s := range res.Sources {
		if i > 0 {
			got += "\n"
		}
		got += string('0'+rune(s.Depth)) + " " + map[int]string{-1: "-1", 0: "0", 1: "1"}[s.Parent] + " " + s.Entry.ID + " " + string(s.State)
	}
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if asked != 3 {
		t.Errorf("asked %d times, want once for each of the 3 manifests that declare entries", asked)
	}
}
