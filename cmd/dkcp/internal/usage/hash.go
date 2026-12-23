package usage

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"unicode/utf8"
)

// HashPrefix starts a query that is stored as a keyed hash and not as text.
// The rest of the value is the HMAC-SHA-256 of the query's bytes under the
// salt, as 64 lower-case hex digits.
const HashPrefix = "hmac-sha256:"

const (
	saltBytes    = 32
	minSaltBytes = 16
	// maxSaltFileBytes is the most that is read of a salt file.
	maxSaltFileBytes = 1024
	// SaltSuffix is appended to the database path to name the salt file.
	SaltSuffix = ".salt"
)

// hashQuery returns the stored form of query in hashed mode. Equal queries
// give equal values under one salt, so a reader can still count repeats.
func hashQuery(salt []byte, query string) string {
	mac := hmac.New(sha256.New, salt)
	mac.Write([]byte(query))
	return HashPrefix + hex.EncodeToString(mac.Sum(nil))
}

// truncateQuery cuts query to at most limit bytes without splitting a
// character.
func truncateQuery(query string, limit int) string {
	if len(query) <= limit {
		return query
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(query[cut]) {
		cut--
	}
	return query[:cut]
}

// loadOrCreateSalt reads the salt file at path, or creates it with random
// bytes and mode 0600. Two processes that start at once agree on one salt:
// each writes its file under a temporary name and links it into place. A
// link fails when the name exists, so one of them wins, and the file is
// whole from the moment it has its name; the others read the winner's.
func loadOrCreateSalt(path string) ([]byte, error) {
	salt, err := readSalt(path)
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return salt, err
	}
	fresh := make([]byte, saltBytes)
	if _, err := rand.Read(fresh); err != nil {
		return nil, errorf(CodeConfigInvalid, err, "cannot generate a salt")
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return nil, errorf(CodeConfigInvalid, err, "cannot create the salt file")
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.WriteString(hex.EncodeToString(fresh) + "\n")
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return nil, errorf(CodeConfigInvalid, werr, "cannot write the salt file")
	}
	if err := os.Link(tmp.Name(), path); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, errorf(CodeConfigInvalid, err, "cannot create the salt file")
	}
	return readSalt(path)
}

func readSalt(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		return nil, errorf(CodeConfigInvalid, err, "cannot read the salt file")
	}
	defer f.Close()
	// A salt is 64 hex digits; anything much longer is not a salt file.
	buf, err := io.ReadAll(io.LimitReader(f, maxSaltFileBytes+1))
	if err != nil {
		return nil, errorf(CodeConfigInvalid, err, "cannot read the salt file")
	}
	if len(buf) > maxSaltFileBytes {
		return nil, errorf(CodeConfigInvalid, nil, "the salt file "+path+" is too long to be a salt")
	}
	salt, err := hex.DecodeString(string(bytes.TrimSpace(buf)))
	if err != nil || len(salt) < minSaltBytes {
		return nil, errorf(CodeConfigInvalid, err, "the salt file "+path+" does not hold at least 16 bytes of hex")
	}
	return salt, nil
}
