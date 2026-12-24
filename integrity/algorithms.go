package integrity

// Algorithms returns the hash algorithms a content_hash may name, in the
// order of SPEC §4.21: sha256, sha384, sha512. Each one is Supported. A
// command lists them in its help and its error messages from here, so the
// list has one source.
func Algorithms() []Algorithm {
	return []Algorithm{SHA256, SHA384, SHA512}
}
