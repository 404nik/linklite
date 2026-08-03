package store

import (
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
