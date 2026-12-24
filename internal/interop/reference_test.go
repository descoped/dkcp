package interop

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// A run of some subjects, on a machine that built only some tools, changes only what it produced.
func TestReferenceMerge(t *testing.T) {
	committed := Reference{
		Upstream:  map[string]string{"tag": "v1", "commit": "aaa"},
		Subjects:  map[string]string{"kcp-cli": "1.0.0", "kcp-java": "1.0.0"},
		Libraries: map[string]string{"pyyaml": "6.0.5", "snakeyaml": "2.7"},
	}
	run := Reference{
		Upstream:  map[string]string{"tag": "v2", "commit": "bbb"},
		Subjects:  map[string]string{"kcp-cli": "2.0.0"},
		Libraries: map[string]string{"pyyaml": "", "snakeyaml": "2.8"},
	}
	want := Reference{
		Upstream:  map[string]string{"tag": "v2", "commit": "bbb"},
		Subjects:  map[string]string{"kcp-cli": "2.0.0", "kcp-java": "1.0.0"},
		Libraries: map[string]string{"pyyaml": "6.0.5", "snakeyaml": "2.8"},
	}
	if got := committed.Merge(run); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if got := (Reference{}).Merge(run); got.Subjects["kcp-cli"] != "2.0.0" || len(got.Libraries) != 1 {
		t.Errorf("onto nothing: %+v", got)
	}
}

func TestHostDifferences(t *testing.T) {
	recorded := Host{Platform: "darwin/arm64", Toolchain: map[string]string{"node": "26.15.0", "java": "27", "python": "3.13.17"}}
	if d := recorded.Differences(recorded); len(d) != 0 {
		t.Errorf("the same host differs from itself: %v", d)
	}
	// Another platform, another Node, a tool the records did not have, and no Python at all.
	here := Host{Platform: "linux/amd64", Toolchain: map[string]string{"node": "24.1.0", "java": "27", "maven": "3.9", "python": ""}}
	want := []string{
		"platform  linux/amd64 here, darwin/arm64 for the committed records",
		"maven     3.9 here, not recorded for the committed records",
		"node      24.1.0 here, 26.15.0 for the committed records",
	}
	if got := recorded.Differences(here); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// The two files are written in canonical form and read back as written; an empty version is not written.
func TestReferenceAndHostFiles(t *testing.T) {
	root := t.TempDir()
	if r, err := ReadReference(root); err != nil || r.Upstream != nil {
		t.Errorf("no file: %+v, %v", r, err)
	}
	if _, found, err := ReadHost(root); err != nil || found {
		t.Errorf("no file: found %t, %v", found, err)
	}
	ref := Reference{
		Upstream:  map[string]string{"tag": "v1"},
		Subjects:  map[string]string{"kcp-cli": "1.0.0"},
		Libraries: map[string]string{"snakeyaml": "2.7", "pyyaml": ""},
	}
	if err := WriteReference(root, ref); err != nil {
		t.Fatal(err)
	}
	ref.Libraries = map[string]string{"snakeyaml": "2.7"}
	if got, err := ReadReference(root); err != nil || !reflect.DeepEqual(got, ref) {
		t.Errorf("reference: %+v, %v", got, err)
	}
	host := Host{Platform: "linux/amd64", Toolchain: map[string]string{"node": "24.1.0"}}
	if err := WriteHost(root, host); err != nil {
		t.Fatal(err)
	}
	if got, found, err := ReadHost(root); err != nil || !found || !reflect.DeepEqual(got, host) {
		t.Errorf("host: %+v, %t, %v", got, found, err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(DataDir), hostFile), []byte(`{"platform":"x","surprise":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadHost(root); err == nil {
		t.Error("an unknown field is accepted")
	}
}

// The committed reference.json and host.json are what the harness would write, and name every subject that
// has records.
func TestCommittedReferenceAndHost(t *testing.T) {
	root, bySubject := committedRecords(t)
	ref, err := ReadReference(root)
	if err != nil {
		t.Fatal(err)
	}
	host, found, err := ReadHost(root)
	if err != nil || !found {
		t.Fatalf("host.json: found %t, %v", found, err)
	}
	for name, v := range map[string]any{referenceFile: ref, hostFile: host} {
		want, err := canonicalJSON(v)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(dataPath(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("%s is not in canonical form", name)
		}
	}
	for subject, recs := range bySubject {
		if subject != DkcpName && len(recs) > 0 && ref.Subjects[subject] != recs[0].SubjectVersion {
			t.Errorf("%s: reference.json says version %q, its records %q", subject, ref.Subjects[subject], recs[0].SubjectVersion)
		}
	}
	if ref.Upstream["tag"] == "" || ref.Upstream["commit"] == "" || host.Platform == "" || host.Toolchain["node"] == "" {
		t.Errorf("incomplete: %+v %+v", ref, host)
	}
}
