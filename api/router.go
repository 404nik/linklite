// Package api exposes the HTTP surface: shorten, redirect, stats, and owner-scoped deletion.
package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/404nik/linklite/store"
)

// NewRouter wires LinkLite's endpoints onto a fresh mux:
//
//	POST   /shorten        authenticated, owner-scoped creation
//	GET    /{code}         public redirect + click count
//	GET    /stats          authenticated, owner-scoped stats
//	DELETE /links          authenticated, owner-scoped delete-all handshake
func NewRouter(st *store.Store, auth AuthConfig, logger *slog.Logger) (*http.ServeMux, error) {
	if logger == nil {
		logger = slog.Default()
	}
	if err := auth.Validate(); err != nil {
		return nil, err
	}
	if st.HasLegacyLinks() && auth.LegacyToken == "" {
		return nil, errors.New("legacy links require LINKLITE_LEGACY_TOKEN")
	}

	mux := http.NewServeMux()

	mux.HandleFunc("POST /shorten", func(w http.ResponseWriter, r *http.Request) {
		owner, ok := requireOwner(w, r, auth)
		if !ok {
			return
		}
		var body struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			httpError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		parsed, err := url.ParseRequestURI(body.URL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			httpError(w, http.StatusUnprocessableEntity, "url must be absolute http(s)")
			return
		}
		link, err := st.Shorten(owner.OwnerID, body.URL)
		if err != nil {
			httpError(w, http.StatusInternalServerError, "could not persist link")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]string{
			"code":      link.Code,
			"short_url": "/" + link.Code,
		})
	})

	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, r *http.Request) {
		owner, ok := requireOwner(w, r, auth)
		if !ok {
			return
		}
		writeJSON(w, http.StatusOK, statsResponse(st.All(owner.OwnerID)))
	})

	mux.HandleFunc("DELETE /links", func(w http.ResponseWriter, r *http.Request) {
		owner, ok := requireOwner(w, r, auth)
		if !ok {
			return
		}
		var body struct {
			Confirmation  string `json:"confirmation"`
			ExpectedCount int    `json:"expected_count"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			logDelete(logger, owner, 0, "failure", "invalid_json")
			httpError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		if body.Confirmation != "DELETE ALL" || body.ExpectedCount < 0 {
			logDelete(logger, owner, body.ExpectedCount, "failure", "invalid_confirmation")
			httpError(w, http.StatusBadRequest, "confirmation must be DELETE ALL with a non-negative expected_count")
			return
		}
		deleted, err := st.DeleteAll(owner.OwnerID, body.ExpectedCount)
		switch {
		case errors.Is(err, store.ErrCountMismatch):
			logDelete(logger, owner, body.ExpectedCount, "failure", "count_mismatch")
			httpError(w, http.StatusConflict, "expected_count does not match current link count")
			return
		case err != nil:
			logDelete(logger, owner, body.ExpectedCount, "failure", "persist_failed")
			httpError(w, http.StatusInternalServerError, "could not delete links")
			return
		}
		logDelete(logger, owner, deleted, "success", "")
		writeJSON(w, http.StatusOK, map[string]int{"deleted": deleted})
	})

	mux.HandleFunc("GET /{code}", func(w http.ResponseWriter, r *http.Request) {
		code := strings.TrimPrefix(r.URL.Path, "/")
		target, err := st.Resolve(code)
		if errors.Is(err, store.ErrNotFound) {
			httpError(w, http.StatusNotFound, "unknown code")
			return
		}
		if err != nil {
			httpError(w, http.StatusInternalServerError, "could not resolve code")
			return
		}
		http.Redirect(w, r, target, http.StatusFound)
	})

	return mux, nil
}

type linkStats struct {
	Code   string `json:"code"`
	URL    string `json:"url"`
	Clicks int64  `json:"clicks"`
}

func statsResponse(links []*store.Link) []linkStats {
	out := make([]linkStats, 0, len(links))
	for _, l := range links {
		out = append(out, linkStats{Code: l.Code, URL: l.URL, Clicks: l.Clicks})
	}
	return out
}

func requireOwner(w http.ResponseWriter, r *http.Request, auth AuthConfig) (ownerIdentity, bool) {
	owner, err := authenticateBearer(r, auth)
	if err != nil {
		httpError(w, http.StatusUnauthorized, "unauthorized")
		return ownerIdentity{}, false
	}
	return owner, true
}

func logDelete(logger *slog.Logger, owner ownerIdentity, count int, outcome, reason string) {
	attrs := []any{
		"operation", "delete_links",
		"owner", owner.Fingerprint,
		"count", count,
		"outcome", outcome,
	}
	if reason != "" {
		attrs = append(attrs, "reason", reason)
	}
	logger.Info("link deletion audit", attrs...)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func httpError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
