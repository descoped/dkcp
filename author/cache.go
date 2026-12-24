package author

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
)

// maxCacheFile bounds one cache file when it is read.
const maxCacheFile = 1 << 20

// CacheKey says which answer a cache entry holds. The client sets Variant to a
// digest of the provider and of the whole request, so an answer is served again
// only for a request that is the same in every part and goes to the same
// address. The other fields repeat parts of the request in a form a
// person can read in a cache file. Unchanged content, asked the same way of
// the same model of the same provider, costs nothing the second time.
//
// Only Open knows the provider. Clients that are built as a literal and share a
// cache also share the answers of models with the same name.
type CacheKey struct {
	// Operation is the operation that asked.
	Operation Operation
	// PromptVersion is the version of its prompt and schema.
	PromptVersion string
	// Model is the chat model.
	Model string
	// ContentHash is the hex SHA-256 of the document.
	ContentHash string
	// Variant is a SHA-256 over the kind and the address of the provider and
	// the digest of the request (llm-client's RequestDigest, over the
	// canonical JSON of the request). It covers what the
	// other fields leave out: the unit's id and path, the project, the ids
	// and intents of the other units, the unit's current fields, the
	// reasoning setting, the output limit, the schema and how it is bound
	// (response format or tool use). A draft written before a unit was
	// added to the manifest is therefore not served after it.
	//
	// What only a check reads, such as the dependencies of the other
	// units, needs no place in the key: a cached answer goes through the
	// checks again.
	Variant string
}

// cacheEntry is the content of one cache file. The key is stored beside the
// answer so that a file is only ever served for the key it was written for.
type cacheEntry struct {
	Operation     Operation       `json:"operation"`
	PromptVersion string          `json:"prompt_version"`
	Model         string          `json:"model"`
	ContentHash   string          `json:"content_hash"`
	Variant       string          `json:"variant"`
	Output        json.RawMessage `json:"output"`
}

// Cache stores model answers as files in one directory, one file per key.
// Every access goes through an os.Root, so a symbolic link in the directory
// cannot lead a read or a write outside it. A cache file is not trusted: the
// client decodes and checks a cached answer exactly as a fresh one.
type Cache struct {
	root *os.Root
}

// OpenCache opens the cache in dir and creates the directory if it is not
// there. The answers are about the content of documents, so the command line
// passes a directory outside the project, that of the user's caches.
func OpenCache(dir string) (*Cache, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("author: create the cache directory: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("author: open the cache directory: %w", err)
	}
	return &Cache{root: root}, nil
}

// Close releases the directory.
func (c *Cache) Close() error {
	return c.root.Close()
}

// variant is CacheKey.Variant: the provider and what else the entry depends on.
func (c *Client) variant(rest string) string {
	source, _ := json.Marshal([]string{c.kind, c.baseURL, rest}) // strings always encode
	sum := sha256.Sum256(source)
	return hex.EncodeToString(sum[:])
}

// file returns the directory and the file name of a key. The name is a hash
// of the key, so nothing a manifest or a configuration says becomes a path.
func (k CacheKey) file() (dir, name string, err error) {
	if !slices.Contains(append(Operations(), OpIndex, OpQuestion), k.Operation) {
		return "", "", fmt.Errorf("author: cache: %q is not an operation", k.Operation)
	}
	canonical, err := json.Marshal([]string{string(k.Operation), k.PromptVersion, k.Model, k.ContentHash, k.Variant})
	if err != nil {
		return "", "", fmt.Errorf("author: cache: encode the key: %w", err)
	}
	sum := sha256.Sum256(canonical)
	return string(k.Operation), hex.EncodeToString(sum[:]) + ".json", nil
}

// Get returns the stored answer for the key. A file that is missing, too
// large, malformed or written for another key is a miss.
func (c *Cache) Get(key CacheKey) ([]byte, bool) {
	dir, name, err := key.file()
	if err != nil {
		return nil, false
	}
	f, err := c.root.Open(dir + "/" + name)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxCacheFile+1))
	if err != nil || len(raw) > maxCacheFile {
		return nil, false
	}
	var entry cacheEntry
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&entry); err != nil {
		return nil, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, false
	}
	stored := CacheKey{entry.Operation, entry.PromptVersion, entry.Model, entry.ContentHash, entry.Variant}
	if stored != key || len(entry.Output) == 0 || string(entry.Output) == "null" {
		return nil, false
	}
	return entry.Output, true
}

// Put stores the answer for the key. The file is written under another name
// and renamed, so a reader never sees half of it.
func (c *Cache) Put(key CacheKey, output []byte) error {
	dir, name, err := key.file()
	if err != nil {
		return err
	}
	if !json.Valid(output) {
		return errors.New("author: cache: the response is not JSON")
	}
	raw, err := json.Marshal(cacheEntry{key.Operation, key.PromptVersion, key.Model, key.ContentHash, key.Variant, output})
	if err != nil {
		return fmt.Errorf("author: cache: encode the entry: %w", err)
	}
	if len(raw) > maxCacheFile {
		return errors.New("author: cache: the response is too large to store")
	}
	if err := c.root.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("author: cache: %w", err)
	}
	temp := dir + "/" + name + "." + rand.Text() + ".tmp"
	f, err := c.root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("author: cache: %w", err)
	}
	_, err = f.Write(raw)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = c.root.Rename(temp, dir+"/"+name)
	}
	if err != nil {
		_ = c.root.Remove(temp)
		return fmt.Errorf("author: cache: %w", err)
	}
	return nil
}
