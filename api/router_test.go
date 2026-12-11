package api

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/404nik/linklite/store"
)

func TestManagementRoutesRequireBearerTokenAndRedirectStaysPublic(t *testing.T) {
	st := newStore(t)
	link, err := st.Shorten(deriveOwnerID(tokenA), "https://example.com/public")
	if err != nil {
		t.Fatal(err)
	}
	mux := newTestRouter(t, st, AuthConfig{}, nil)

	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/shorten", `{"url":"https://example.com"}`},
		{http.MethodGet, "/stats", ""},
		{http.MethodDelete, "/links", `{"confirmation":"DELETE ALL","expected_count":0}`},
	} {
		rr := doRequest(mux, tc.method, tc.path, tc.body, "")
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s status = %d, want 401", tc.method, tc.path, rr.Code)
		}
	}

	rr := doRequest(mux, http.MethodGet, "/"+link.Code, "", "")
	if rr.Code != http.StatusFound {
		t.Fatalf("public redirect status = %d, want 302; body=%s", rr.Code, rr.Body.String())
	}
	if loc := rr.Header().Get("Location"); loc != "https://example.com/public" {
		t.Fatalf("Location = %q", loc)
	}
}

func TestShortenStatsAndDeleteAreOwnerScoped(t *testing.T) {
	st := newStore(t)
	mux := newTestRouter(t, st, AuthConfig{}, nil)

	codeA := shorten(t, mux, tokenA, "https://example.com/a")
	codeB := shorten(t, mux, tokenB, "https://example.com/b")

	statsA := stats(t, mux, tokenA)
	if len(statsA) != 1 || statsA[0].Code != codeA || statsA[0].URL != "https://example.com/a" {
		t.Fatalf("stats A = %+v", statsA)
	}
	if statsContainsOwnerField(t, mux, tokenA) {
		t.Fatal("stats response leaked owner_id")
	}
	statsB := stats(t, mux, tokenB)
	if len(statsB) != 1 || statsB[0].Code != codeB || statsB[0].URL != "https://example.com/b" {
		t.Fatalf("stats B = %+v", statsB)
	}

	rr := doRequest(mux, http.MethodDelete, "/links", `{"confirmation":"DELETE ALL","expected_count":1}`, tokenA)
	assertStatus(t, rr, http.StatusOK)
	var deleted map[string]int
	decodeJSON(t, rr, &deleted)
	if deleted["deleted"] != 1 {
		t.Fatalf("deleted response = %+v", deleted)
	}

	assertStatus(t, doRequest(mux, http.MethodGet, "/"+codeA, "", ""), http.StatusNotFound)
	assertStatus(t, doRequest(mux, http.MethodGet, "/"+codeB, "", ""), http.StatusFound)
	if got := stats(t, mux, tokenA); len(got) != 0 {
		t.Fatalf("post-delete stats A = %+v, want empty", got)
	}
	if got := stats(t, mux, tokenB); len(got) != 1 || got[0].Code != codeB {
		t.Fatalf("post-delete stats B = %+v", got)
	}
}

func TestDeleteRequiresExactConfirmationAndCurrentCount(t *testing.T) {
	st := newStore(t)
	mux := newTestRouter(t, st, AuthConfig{}, nil)
	code := shorten(t, mux, tokenA, "https://example.com/a")

	badPhrase := doRequest(mux, http.MethodDelete, "/links", `{"confirmation":"delete all","expected_count":1}`, tokenA)
	assertStatus(t, badPhrase, http.StatusBadRequest)
	assertStatus(t, doRequest(mux, http.MethodGet, "/"+code, "", ""), http.StatusFound)

	staleCount := doRequest(mux, http.MethodDelete, "/links", `{"confirmation":"DELETE ALL","expected_count":0}`, tokenA)
	assertStatus(t, staleCount, http.StatusConflict)
	assertStatus(t, doRequest(mux, http.MethodGet, "/"+code, "", ""), http.StatusFound)

	invalidJSON := doRequest(mux, http.MethodDelete, "/links", `{`, tokenA)
	assertStatus(t, invalidJSON, http.StatusBadRequest)
}

func TestDeleteEmptyNamespaceIsIdempotent(t *testing.T) {
	mux := newTestRouter(t, newStore(t), AuthConfig{}, nil)
	rr := doRequest(mux, http.MethodDelete, "/links", `{"confirmation":"DELETE ALL","expected_count":0}`, tokenA)
	assertStatus(t, rr, http.StatusOK)
	var body map[string]int
	decodeJSON(t, rr, &body)
	if body["deleted"] != 0 {
		t.Fatalf("deleted = %d, want 0", body["deleted"])
	}
}

func TestLegacyStartupConfigurationAndAccess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "links.json")
	if err := os.WriteFile(path, []byte(`[{"code":"legacy","url":"https://legacy.example","clicks":0}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewRouter(st, AuthConfig{}, nil); err == nil {
		t.Fatal("NewRouter without legacy token err = nil, want error")
	}
	if _, err := NewRouter(st, AuthConfig{LegacyToken: "short"}, nil); err == nil {
		t.Fatal("NewRouter with weak legacy token err = nil, want error")
	}
	mux := newTestRouter(t, st, AuthConfig{LegacyToken: legacyToken}, nil)

	legacyStats := stats(t, mux, legacyToken)
	if len(legacyStats) != 1 || legacyStats[0].Code != "legacy" {
		t.Fatalf("legacy stats = %+v", legacyStats)
	}
	ordinaryStats := stats(t, mux, tokenA)
	if len(ordinaryStats) != 0 {
		t.Fatalf("ordinary stats = %+v, want empty", ordinaryStats)
	}
	assertStatus(t, doRequest(mux, http.MethodGet, "/legacy", "", ""), http.StatusFound)
}

func TestDeletePersistenceFailureReturns500AndKeepsRecords(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "links.json")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	link, err := st.Shorten(deriveOwnerID(tokenA), "https://example.com/a")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	mux := newTestRouter(t, st, AuthConfig{}, nil)

	backupDir := dir + "-backup"
	if err := os.Rename(dir, backupDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(backupDir, dir) })

	rr := doRequest(mux, http.MethodDelete, "/links", `{"confirmation":"DELETE ALL","expected_count":1}`, tokenA)
	assertStatus(t, rr, http.StatusInternalServerError)
	if got := stats(t, mux, tokenA); len(got) != 1 || got[0].Code != link.Code {
		t.Fatalf("stats after failure = %+v", got)
	}
	if after, err := os.ReadFile(filepath.Join(backupDir, "links.json")); err != nil || string(after) != string(before) {
		t.Fatalf("disk changed after failed delete; err=%v", err)
	}
}

func TestDeleteAuditLogIsRedacted(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	st := newStore(t)
	mux := newTestRouter(t, st, AuthConfig{}, logger)
	shorten(t, mux, tokenA, "https://secret.example/path")

	rr := doRequest(mux, http.MethodDelete, "/links", `{"confirmation":"DELETE ALL","expected_count":1}`, tokenA)
	assertStatus(t, rr, http.StatusOK)

	out := logs.String()
	if !strings.Contains(out, "delete_links") || !strings.Contains(out, "success") || !strings.Contains(out, "count") {
		t.Fatalf("audit log missing expected fields: %s", out)
	}
	for _, secret := range []string{tokenA, "https://secret.example/path"} {
		if strings.Contains(out, secret) {
			t.Fatalf("audit log leaked %q: %s", secret, out)
		}
	}
}

type statLink struct {
	Code   string `json:"code"`
	URL    string `json:"url"`
	Clicks int64  `json:"clicks"`
}

func newStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "links.json"))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func newTestRouter(t *testing.T, st *store.Store, auth AuthConfig, logger *slog.Logger) http.Handler {
	t.Helper()
	mux, err := NewRouter(st, auth, logger)
	if err != nil {
		t.Fatal(err)
	}
	return mux
}

func shorten(t *testing.T, handler http.Handler, token, url string) string {
	t.Helper()
	rr := doRequest(handler, http.MethodPost, "/shorten", `{"url":"`+url+`"}`, token)
	assertStatus(t, rr, http.StatusCreated)
	var body struct {
		Code string `json:"code"`
	}
	decodeJSON(t, rr, &body)
	if body.Code == "" {
		t.Fatal("shorten response code is empty")
	}
	return body.Code
}

func stats(t *testing.T, handler http.Handler, token string) []statLink {
	t.Helper()
	rr := doRequest(handler, http.MethodGet, "/stats", "", token)
	assertStatus(t, rr, http.StatusOK)
	var body []statLink
	decodeJSON(t, rr, &body)
	return body
}

func statsContainsOwnerField(t *testing.T, handler http.Handler, token string) bool {
	t.Helper()
	rr := doRequest(handler, http.MethodGet, "/stats", "", token)
	assertStatus(t, rr, http.StatusOK)
	var body []map[string]any
	decodeJSON(t, rr, &body)
	if len(body) == 0 {
		t.Fatal("stats response empty")
	}
	_, ok := body[0]["owner_id"]
	return ok
}

func doRequest(handler http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}

func assertStatus(t *testing.T, rr *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rr.Code != want {
		t.Fatalf("status = %d, want %d; body=%s", rr.Code, want, rr.Body.String())
	}
}

func decodeJSON(t *testing.T, rr *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.NewDecoder(rr.Body).Decode(v); err != nil {
		t.Fatalf("decode JSON: %v; body=%s", err, rr.Body.String())
	}
}
