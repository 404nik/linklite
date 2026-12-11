package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestShortenResolveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "links.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	link, err := s.Shorten("https://example.com/a")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Resolve(link.Code)
	if err != nil || got != "https://example.com/a" {
		t.Fatalf("resolve = %q, %v", got, err)
	}

	// Persistence survives a reopen.
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := s2.Resolve(link.Code); got != "https://example.com/a" {
		t.Fatalf("reopened resolve = %q", got)
	}
	if s2.All()[0].Clicks != 2 {
		t.Fatalf("clicks = %d, want 2", s2.All()[0].Clicks)
	}
}

func TestResolveUnknownCode(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "links.json"))
	if _, err := s.Resolve("nope42"); err != ErrNotFound {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestDeleteRemovesLinkClicksAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "links.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	link, err := s.Shorten("https://example.com/delete-me")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Resolve(link.Code); err != nil {
		t.Fatal(err)
	}
	if got := s.All()[0].Clicks; got != 1 {
		t.Fatalf("clicks before delete = %d, want 1", got)
	}

	deleted, err := s.Delete(link.Code)
	if err != nil {
		t.Fatal(err)
	}
	if !deleted {
		t.Fatal("deleted = false, want true")
	}
	if links := s.All(); len(links) != 0 {
		t.Fatalf("All len = %d, want 0", len(links))
	}
	if _, err := s.Resolve(link.Code); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Resolve err = %v, want ErrNotFound", err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if links := reopened.All(); len(links) != 0 {
		t.Fatalf("reopened All len = %d, want 0", len(links))
	}
	if _, err := reopened.Resolve(link.Code); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reopened Resolve err = %v, want ErrNotFound", err)
	}
}

func TestDeleteUnknownCodeIsNoop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "links.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	link, err := s.Shorten("https://example.com/keep")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	deleted, err := s.Delete("nope42")
	if err != nil {
		t.Fatal(err)
	}
	if deleted {
		t.Fatal("deleted = true, want false")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("unknown-code delete rewrote the data file")
	}
	if got, err := s.Resolve(link.Code); err != nil || got != "https://example.com/keep" {
		t.Fatalf("Resolve kept link = %q, %v", got, err)
	}
}

func TestDeleteRollbackOnPersistenceFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "links.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	link, err := s.Shorten("https://example.com/rollback")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Resolve(link.Code); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}

	deleted, err := s.Delete(link.Code)
	if err == nil {
		t.Fatal("Delete err = nil, want persistence error")
	}
	if deleted {
		t.Fatal("deleted = true, want false")
	}
	links := s.All()
	if len(links) != 1 {
		t.Fatalf("All len = %d, want 1", len(links))
	}
	if links[0].Code != link.Code || links[0].URL != link.URL || links[0].Clicks != 1 {
		t.Fatalf("restored link = %+v, want code=%s url=%s clicks=1", links[0], link.Code, link.URL)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	got, err := s.Resolve(link.Code)
	if err != nil || got != link.URL {
		t.Fatalf("Resolve after restoring path = %q, %v", got, err)
	}
}

func TestDeleteRollbackOnDirectorySyncFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "links.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	link, err := s.Shorten("https://example.com/dirsync")
	if err != nil {
		t.Fatal(err)
	}

	wantErr := errors.New("sync dir failed")
	originalSyncDirectory := syncDirectory
	syncDirectory = func(string) error { return wantErr }
	t.Cleanup(func() { syncDirectory = originalSyncDirectory })

	deleted, err := s.Delete(link.Code)
	if !errors.Is(err, wantErr) {
		t.Fatalf("Delete err = %v, want %v", err, wantErr)
	}
	if deleted {
		t.Fatal("deleted = true, want false")
	}
	links := s.All()
	if len(links) != 1 || links[0].Code != link.Code || links[0].URL != link.URL {
		t.Fatalf("links after failed directory sync = %+v, want restored link", links)
	}

	syncDirectory = originalSyncDirectory
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	links = reopened.All()
	if len(links) != 1 || links[0].Code != link.Code || links[0].URL != link.URL {
		t.Fatalf("reopened links after failed directory sync = %+v, want restored link", links)
	}
}

func TestFlushWritesValidAtomicSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "links.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	link, err := s.Shorten("https://example.com/valid-json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Resolve(link.Code); err != nil {
		t.Fatal(err)
	}
	other, err := s.Shorten("https://example.com/other")
	if err != nil {
		t.Fatal(err)
	}
	if deleted, err := s.Delete(other.Code); err != nil || !deleted {
		t.Fatalf("Delete = %v, %v", deleted, err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(data) {
		t.Fatalf("snapshot is not valid JSON: %q", data)
	}
	if reopened, err := Open(path); err != nil {
		t.Fatalf("Open snapshot: %v", err)
	} else if links := reopened.All(); len(links) != 1 || links[0].Code != link.Code || links[0].Clicks != 1 {
		t.Fatalf("reopened links = %+v, want one clicked link", links)
	}
}
