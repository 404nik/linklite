// Package store persists short-code -> URL mappings. Writes go to memory
// first and are flushed to a JSON file on every mutation, so restarts
// keep all links without needing a database.
package store

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// ErrNotFound is returned when a short code has no mapping.
var ErrNotFound = errors.New("store: code not found")

const codeAlphabet = "abcdefghijkmnpqrstuvwxyz23456789" // no 0/O/1/l lookalikes

var syncDirectory = syncDir

// Link is one shortened URL with its click counter.
type Link struct {
	Code   string `json:"code"`
	URL    string `json:"url"`
	Clicks int64  `json:"clicks"`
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
		s.links[l.Code] = l
	}
	return s, nil
}

// Shorten stores url under a fresh 6-char code and returns it.
func (s *Store) Shorten(url string) (*Link, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	code, err := s.freshCode()
	if err != nil {
		return nil, err
	}
	link := &Link{Code: code, URL: url}
	s.links[code] = link
	return link, s.flushLocked()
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
	return link.URL, s.flushLocked()
}

// Delete removes code and its click counter, then persists the remaining links.
// Missing codes are successful no-ops so callers can safely retry deletes.
func (s *Store) Delete(code string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	link, ok := s.links[code]
	if !ok {
		return false, nil
	}
	delete(s.links, code)
	if err := s.flushLocked(); err != nil {
		s.links[code] = link
		_ = s.flushLocked()
		return false, err
	}
	return true, nil
}

// All returns every link, for the stats endpoint.
func (s *Store) All() []*Link {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Link, 0, len(s.links))
	for _, l := range s.links {
		out = append(out, l)
	}
	return out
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
		list = append(list, l)
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}

	dir := filepath.Dir(s.path)
	base := filepath.Base(s.path)
	tmp, err := os.CreateTemp(dir, base+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return err
	}
	committed = true
	return syncDirectory(dir)
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
