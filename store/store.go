// Package store persists short-code -> URL mappings. Writes go to memory
// first and are flushed to a JSON file on every mutation, so restarts
// keep all links without needing a database.
package store

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// ErrNotFound is returned when a short code has no mapping.
var ErrNotFound = errors.New("store: code not found")

// ErrCountMismatch is returned when DeleteAll's expected count is stale.
var ErrCountMismatch = errors.New("store: expected count mismatch")

const codeAlphabet = "abcdefghijkmnpqrstuvwxyz23456789" // no 0/O/1/l lookalikes

var (
	createTempFile = os.CreateTemp
	renameFile     = os.Rename
)

// Link is one shortened URL with its click counter.
type Link struct {
	Code    string `json:"code"`
	URL     string `json:"url"`
	Clicks  int64  `json:"clicks"`
	OwnerID string `json:"owner_id,omitempty"`
}

// Store is a concurrency-safe link table backed by a JSON file.
type Store struct {
	mu    sync.RWMutex
	path  string
	links map[string]*Link
}

// Open loads (or creates) the JSON file at path.
func Open(path string) (*Store, error) {
	s := &Store{path: path, links: map[string]*Link{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var list []*Link
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	for _, l := range list {
		if l == nil {
			continue
		}
		s.links[l.Code] = cloneLink(l)
	}
	return s, nil
}

// Shorten stores url under a fresh 6-char code for ownerID and returns it.
func (s *Store) Shorten(ownerID, url string) (*Link, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	code, err := s.freshCode()
	if err != nil {
		return nil, err
	}
	link := &Link{Code: code, URL: url, OwnerID: ownerID}
	s.links[code] = link
	if err := s.flushLocked(); err != nil {
		delete(s.links, code)
		return nil, err
	}
	return cloneLink(link), nil
}

// Resolve returns the URL for code and increments its click counter.
func (s *Store) Resolve(code string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	link, ok := s.links[code]
	if !ok {
		return "", ErrNotFound
	}
	link.Clicks++
	if err := s.flushLocked(); err != nil {
		link.Clicks--
		return "", err
	}
	return link.URL, nil
}

// All returns every link owned by ownerID, for the stats endpoint.
func (s *Store) All(ownerID string) []*Link {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Link, 0, len(s.links))
	for _, l := range s.links {
		if l.OwnerID == ownerID {
			out = append(out, cloneLink(l))
		}
	}
	return out
}

// HasLegacyLinks reports whether any loaded record has no owner identifier.
func (s *Store) HasLegacyLinks() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, l := range s.links {
		if l.OwnerID == "" {
			return true
		}
	}
	return false
}

// DeleteAll deletes all links owned by ownerID if expectedCount matches exactly.
// It returns ErrCountMismatch without mutation when expectedCount is stale.
func (s *Store) DeleteAll(ownerID string, expectedCount int) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	actual := 0
	removed := make(map[string]*Link)
	for code, l := range s.links {
		if l.OwnerID == ownerID {
			actual++
			removed[code] = cloneLink(l)
		}
	}
	if actual != expectedCount {
		return 0, ErrCountMismatch
	}
	for code := range removed {
		delete(s.links, code)
	}
	if err := s.flushLocked(); err != nil {
		for code, l := range removed {
			s.links[code] = l
		}
		return 0, err
	}
	return actual, nil
}

func (s *Store) freshCode() (string, error) {
	buf := make([]byte, 6)
	for {
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		for i, b := range buf {
			buf[i] = codeAlphabet[int(b)%len(codeAlphabet)]
		}
		code := string(buf)
		if _, taken := s.links[code]; !taken {
			return code, nil
		}
	}
}

func (s *Store) flushLocked() error {
	list := make([]*Link, 0, len(s.links))
	for _, l := range s.links {
		list = append(list, cloneLink(l))
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	dir := filepath.Dir(s.path)
	base := filepath.Base(s.path)
	tmp, err := createTempFile(dir, "."+base+"-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return fmt.Errorf("chmod temp store: %w", err)
	}
	if err := renameFile(tmpName, s.path); err != nil {
		return err
	}
	return nil
}

func cloneLink(l *Link) *Link {
	if l == nil {
		return nil
	}
	copy := *l
	return &copy
}
