package usage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/descoped/dkcp/cmd/dkcp/internal/sqlitefile"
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

// linkFile makes a hard link. It is a variable so that a test can stand in
// for a file system that has none.
var linkFile = os.Link

// saltWait is how long a salt file that another process is writing is
// waited for, and saltPoll the pause between two looks.
var (
	saltWait = 2 * time.Second
	saltPoll = 5 * time.Millisecond
)

// errSaltIncomplete is readSalt's answer for a file without its final line
// end: another process is writing it, or it is damaged.
var errSaltIncomplete = errors.New("the salt file does not end with a line break")

// loadOrCreateSalt reads the salt file at path, or creates it with random
// bytes and mode 0600. Processes that start at once agree on one salt: the
// file is created in a way that fails when the name exists, so one of them
// wins and the others read the winner's file.
func loadOrCreateSalt(ctx context.Context, path string) ([]byte, error) {
	salt, err := readWholeSalt(ctx, path)
	if !errors.Is(err, fs.ErrNotExist) {
		return salt, err
	}
	fresh := make([]byte, saltBytes)
	if _, err := rand.Read(fresh); err != nil {
		return nil, errorf(CodeConfigInvalid, err, "cannot generate a salt")
	}
	if err := createSalt(path, hex.EncodeToString(fresh)+"\n"); err != nil {
		return nil, err
	}
	salt, err = readWholeSalt(ctx, path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errorf(CodeConfigInvalid, err, "the salt file "+path+" was removed while it was being created")
	}
	return salt, err
}

// createSalt puts line in a new file at path, unless a file is there. It
// returns nil in both cases; the caller reads the file that is there.
//
// The file is written under a temporary name and linked to its name. A link
// fails when the name exists, and the file is whole from the moment it has
// its name. On a file system without hard links (FAT, some network shares)
// the file is created under its name instead, exclusively, and written
// then; readSalt tells a file that is still being written by its missing
// line end.
func createSalt(path, line string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return errorf(CodeConfigInvalid, err, "cannot create the salt file")
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.WriteString(line)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return errorf(CodeConfigInvalid, werr, "cannot write the salt file")
	}
	if err := linkFile(tmp.Name(), path); err == nil || errors.Is(err, fs.ErrExist) {
		return nil
	}

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, sqlitefile.FileMode)
	switch {
	case errors.Is(err, fs.ErrExist):
		return nil
	case err != nil:
		return errorf(CodeConfigInvalid, err, "cannot create the salt file")
	}
	_, werr = f.WriteString(line)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		// The name is taken by a file that will never be whole; give the
		// name back, so that the next start can create the salt.
		os.Remove(path)
		return errorf(CodeConfigInvalid, werr, "cannot write the salt file")
	}
	return nil
}

// readWholeSalt is readSalt that waits, for at most [saltWait], while the
// file lacks its final line end. A missing file is fs.ErrNotExist, without a
// code: the caller decides what that means.
func readWholeSalt(ctx context.Context, path string) ([]byte, error) {
	deadline, cancel := context.WithTimeout(ctx, saltWait)
	defer cancel()
	for {
		salt, err := readSalt(path)
		if !errors.Is(err, errSaltIncomplete) {
			return salt, err
		}
		timer := time.NewTimer(saltPoll)
		select {
		case <-timer.C:
		case <-deadline.Done():
			timer.Stop()
			if cerr := ctx.Err(); cerr != nil {
				return nil, cancelled(cerr)
			}
			return nil, errorf(CodeConfigInvalid, err, "the salt file "+path+" is incomplete")
		}
	}
}

// readSalt reads the salt file at path: hex digits of at least 16 bytes,
// then a line end. The line end is what tells a whole file from one that
// another process has created and not yet written.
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
		return nil, errorf(CodeConfigInvalid, nil, "the salt file "+path+" is too long for a salt")
	}
	if !bytes.HasSuffix(buf, []byte("\n")) {
		return nil, errSaltIncomplete
	}
	salt, err := hex.DecodeString(string(bytes.TrimSpace(buf)))
	if err != nil || len(salt) < minSaltBytes {
		return nil, errorf(CodeConfigInvalid, err, "the salt file "+path+" does not contain at least 16 bytes in hex")
	}
	return salt, nil
}
