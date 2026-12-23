package integrity_test

import (
	"encoding/json"
	"testing"

	"github.com/descoped/dkcp/integrity"
)

// TestAlgorithmsAreTheSupportedOnes: the list and Supported agree, and
// every algorithm in the list computes a digest.
func TestAlgorithmsAreTheSupportedOnes(t *testing.T) {
	got := integrity.Algorithms()
	want := []integrity.Algorithm{integrity.SHA256, integrity.SHA384, integrity.SHA512}
	if len(got) != len(want) {
		t.Fatalf("Algorithms() = %v", got)
	}
	for i, a := range got {
		if a != want[i] || !a.Supported() {
			t.Errorf("Algorithms()[%d] = %q, supported %v", i, a, a.Supported())
		}
		d, err := integrity.Sum(a, []byte("content"))
		if err != nil || d.Algorithm != a || d.IsZero() {
			t.Errorf("Sum(%q) = %v, %v", a, d, err)
		}
	}
	for _, a := range []integrity.Algorithm{"", "md5", "SHA256", "sha1", "sha-256"} {
		if a.Supported() {
			t.Errorf("%q is supported and not in the list", a)
		}
	}
	// The caller owns the slice it gets.
	got[0] = "changed"
	if integrity.Algorithms()[0] != integrity.SHA256 {
		t.Error("a caller changed the list for the next caller")
	}
}

// TestDigestIsWrittenAsAContentHashBlock: the JSON members of a Digest are
// the two fields of a content_hash block, and it reads back as written.
func TestDigestIsWrittenAsAContentHashBlock(t *testing.T) {
	d, err := integrity.Sum(integrity.SHA256, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"algorithm":"sha256","value":"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"}`
	if string(data) != want {
		t.Errorf("got %s\nwant %s", data, want)
	}
	var back integrity.Digest
	if err := json.Unmarshal(data, &back); err != nil || back != d {
		t.Errorf("read back %+v, %v", back, err)
	}
}
