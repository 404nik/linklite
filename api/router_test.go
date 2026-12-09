package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/404nik/linklite/store"
)

func TestShortenAndRedirectRegression(t *testing.T) {
	st := newTestStore(t)
	router := NewRouter(st, "")

	code := shorten(t, router, "https://example.com/a")
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/"+code, nil)
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusFound {
		t.Fatalf("GET code status = %d, want 302", rr.Code)
	}
	if got := rr.Header().Get("Location"); got != "https://example.com/a" {
		t.Fatalf("Location = %q, want destination", got)
	}
}

func TestDeleteConfiguredTokenRemovesStatsAndRedirect(t *testing.T) {
	st := newTestStore(t)
	router := NewRouter(st, "secret-token")
	code := shorten(t, router, "https://example.com/delete")

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/"+code, nil)
	router.ServeHTTP(rr, req)
	if rr.Code != http.StatusFound {
		t.Fatalf("GET before delete status = %d, want 302", rr.Code)
	}

	deleteReq := httptest.NewRequest(http.MethodDelete, "/links/"+code, nil)
	deleteReq.Header.Set("Authorization", "Bearer secret-token")
	deleteRR := httptest.NewRecorder()
	router.ServeHTTP(deleteRR, deleteReq)
	if deleteRR.Code != http.StatusNoContent {
		t.Fatalf("DELETE status = %d, want 204; body %q", deleteRR.Code, deleteRR.Body.String())
	}
	if deleteRR.Body.Len() != 0 {
		t.Fatalf("DELETE body = %q, want empty", deleteRR.Body.String())
	}

	statsRR := httptest.NewRecorder()
	router.ServeHTTP(statsRR, httptest.NewRequest(http.MethodGet, "/stats", nil))
	if statsRR.Code != http.StatusOK {
		t.Fatalf("stats status = %d, want 200", statsRR.Code)
	}
	if strings.Contains(statsRR.Body.String(), code) || strings.Contains(statsRR.Body.String(), "delete") {
		t.Fatalf("stats still contain deleted link: %s", statsRR.Body.String())
	}

	getRR := httptest.NewRecorder()
	router.ServeHTTP(getRR, httptest.NewRequest(http.MethodGet, "/"+code, nil))
	if getRR.Code != http.StatusNotFound {
		t.Fatalf("GET deleted status = %d, want 404", getRR.Code)
	}
	if got := getRR.Header().Get("Location"); got != "" {
		t.Fatalf("GET deleted Location = %q, want empty", got)
	}

	retryRR := httptest.NewRecorder()
	retryReq := httptest.NewRequest(http.MethodDelete, "/links/"+code, nil)
	retryReq.Header.Set("Authorization", "Bearer secret-token")
	router.ServeHTTP(retryRR, retryReq)
	if retryRR.Code != http.StatusNoContent {
		t.Fatalf("repeat DELETE status = %d, want 204", retryRR.Code)
	}
}

func TestDeleteAuthorizationFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		auth string
	}{
		{name: "missing"},
		{name: "malformed", auth: "Basic secret-token"},
		{name: "wrong", auth: "Bearer wrong-token"},
		{name: "empty-bearer", auth: "Bearer "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := newTestStore(t)
			router := NewRouter(st, "secret-token")
			code := shorten(t, router, "https://example.com/keep")

			req := httptest.NewRequest(http.MethodDelete, "/links/"+code, nil)
			if tc.auth != "" {
				req.Header.Set("Authorization", tc.auth)
			}
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)

			if rr.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", rr.Code)
			}
			if got := rr.Header().Get("WWW-Authenticate"); got != "Bearer" {
				t.Fatalf("WWW-Authenticate = %q, want Bearer", got)
			}
			if links := st.All(); len(links) != 1 || links[0].Code != code {
				t.Fatalf("links after unauthorized delete = %+v, want original code", links)
			}
		})
	}
}

func TestDeleteFailsClosedWhenTokenUnconfigured(t *testing.T) {
	st := newTestStore(t)
	router := NewRouter(st, "")
	code := shorten(t, router, "https://example.com/available")

	req := httptest.NewRequest(http.MethodDelete, "/links/"+code, nil)
	req.Header.Set("Authorization", "Bearer ")
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("DELETE without configured token status = %d, want 503", rr.Code)
	}
	if links := st.All(); len(links) != 1 {
		t.Fatalf("links after unavailable delete len = %d, want 1", len(links))
	}

	getRR := httptest.NewRecorder()
	router.ServeHTTP(getRR, httptest.NewRequest(http.MethodGet, "/"+code, nil))
	if getRR.Code != http.StatusFound {
		t.Fatalf("redirect still available status = %d, want 302", getRR.Code)
	}
}

func TestDeletePersistenceErrorReturns500AndRestoresMemory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "links.json")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter(st, "secret-token")
	code := shorten(t, router, "https://example.com/rollback")

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodDelete, "/links/"+code, nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("DELETE persistence failure status = %d, want 500", rr.Code)
	}
	links := st.All()
	if len(links) != 1 || links[0].Code != code || links[0].URL != "https://example.com/rollback" {
		t.Fatalf("links after failed delete = %+v, want restored link", links)
	}
}

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "links.json"))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func shorten(t *testing.T, router http.Handler, url string) string {
	t.Helper()
	body := bytes.NewBufferString(`{"url":"` + url + `"}`)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/shorten", body))
	if rr.Code != http.StatusCreated {
		t.Fatalf("shorten status = %d, want 201; body %q", rr.Code, rr.Body.String())
	}
	var resp struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.Code == "" {
		t.Fatal("shorten returned empty code")
	}
	return resp.Code
}
