package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const (
	ownerA = "owner-a"
	ownerB = "owner-b"
)

func TestShortenResolveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "links.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	link, err := s.Shorten(ownerA, "https://example.com/a")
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
	links := s2.All(ownerA)
	if len(links) != 1 {
		t.Fatalf("owner links = %d, want 1", len(links))
	}
	if links[0].Clicks != 2 {
		t.Fatalf("clicks = %d, want 2", links[0].Clicks)
	}
	if links[0].OwnerID != ownerA {
		t.Fatalf("owner = %q, want %q", links[0].OwnerID, ownerA)
	}
}

func TestShortenAndAllAreOwnerScoped(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "links.json"))
	if err != nil {
		t.Fatal(err)
	}
	linkA, err := s.Shorten(ownerA, "https://example.com/a")
	if err != nil {
		t.Fatal(err)
	}
	linkB, err := s.Shorten(ownerB, "https://example.com/b")
	if err != nil {
		t.Fatal(err)
	}

	assertOneLink(t, s.All(ownerA), linkA.Code, "https://example.com/a")
	assertOneLink(t, s.All(ownerB), linkB.Code, "https://example.com/b")
}

func TestOwnerPersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "links.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	link, err := s.Shorten(ownerA, "https://example.com/a")
	if err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	assertOneLink(t, reopened.All(ownerA), link.Code, "https://example.com/a")
	if got := reopened.All(ownerB); len(got) != 0 {
		t.Fatalf("owner B links = %d, want 0", len(got))
	}
}

func TestOpenLoadsLegacyOwnerlessJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "links.json")
	legacy := []byte(`[{"code":"abc123","url":"https://legacy.example","clicks":7}]`)
	if err := os.WriteFile(path, legacy, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if !s.HasLegacyLinks() {
		t.Fatal("HasLegacyLinks = false, want true")
	}
	links := s.All("")
	assertOneLink(t, links, "abc123", "https://legacy.example")
	if links[0].Clicks != 7 {
		t.Fatalf("clicks = %d, want 7", links[0].Clicks)
	}
}

func TestDeleteAllDeletesOwnerAndPersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "links.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	deletedLink, err := s.Shorten(ownerA, "https://example.com/delete")
	if err != nil {
		t.Fatal(err)
	}
	keptLink, err := s.Shorten(ownerB, "https://example.com/keep")
	if err != nil {
		t.Fatal(err)
	}

	deleted, err := s.DeleteAll(ownerA, 1)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 1 {
		t.Fatalf("deleted = %d, want 1", deleted)
	}
	if _, err := s.Resolve(deletedLink.Code); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted resolve err = %v, want ErrNotFound", err)
	}
	if got, err := s.Resolve(keptLink.Code); err != nil || got != "https://example.com/keep" {
		t.Fatalf("kept resolve = %q, %v", got, err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.All(ownerA); len(got) != 0 {
		t.Fatalf("reopened owner A links = %d, want 0", len(got))
	}
	assertOneLink(t, reopened.All(ownerB), keptLink.Code, "https://example.com/keep")
}

func TestDeleteAllEmptyNamespaceIsIdempotent(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "links.json"))
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := s.DeleteAll(ownerA, 0)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 0 {
		t.Fatalf("deleted = %d, want 0", deleted)
	}
}

func TestDeleteAllExpectedCountConflictDoesNotMutate(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "links.json"))
	if err != nil {
		t.Fatal(err)
	}
	link, err := s.Shorten(ownerA, "https://example.com/a")
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := s.DeleteAll(ownerA, 0)
	if !errors.Is(err, ErrCountMismatch) {
		t.Fatalf("err = %v, want ErrCountMismatch", err)
	}
	if deleted != 0 {
		t.Fatalf("deleted = %d, want 0", deleted)
	}
	assertOneLink(t, s.All(ownerA), link.Code, "https://example.com/a")
}

func TestDeleteAllPersistenceFailureRestoresMemoryAndDisk(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "links.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	link, err := s.Shorten(ownerA, "https://example.com/a")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	originalCreateTempFile := createTempFile
	createTempFile = func(string, string) (*os.File, error) {
		return nil, errors.New("forced create temp failure")
	}
	t.Cleanup(func() { createTempFile = originalCreateTempFile })

	deleted, err := s.DeleteAll(ownerA, 1)
	if err == nil {
		t.Fatal("DeleteAll err = nil, want persistence failure")
	}
	if deleted != 0 {
		t.Fatalf("deleted = %d, want 0", deleted)
	}
	assertOneLink(t, s.All(ownerA), link.Code, "https://example.com/a")
	if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
		t.Fatalf("disk changed after failed delete; err=%v\nbefore=%s\nafter=%s", err, before, after)
	}

	createTempFile = originalCreateTempFile
	if got, err := s.Resolve(link.Code); err != nil || got != "https://example.com/a" {
		t.Fatalf("resolve after rollback = %q, %v", got, err)
	}
}

func TestResolveUnknownCode(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "links.json"))
	if _, err := s.Resolve("nope42"); err != ErrNotFound {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func assertOneLink(t *testing.T, links []*Link, code, url string) {
	t.Helper()
	if len(links) != 1 {
		b, _ := json.Marshal(links)
		t.Fatalf("links = %s, want one link", b)
	}
	if links[0].Code != code || links[0].URL != url {
		t.Fatalf("link = %+v, want code %q url %q", links[0], code, url)
	}
}
