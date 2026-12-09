// Package api exposes the HTTP surface: shorten, redirect, stats, and deletion.
package api

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"

	"github.com/404nik/linklite/store"
)

// NewRouter wires the endpoints onto a fresh mux:
//
//	POST   /shorten        {"url": "https://..."} -> {"code", "short_url"}
//	GET    /{code}         302 redirect + click count
//	GET    /stats          all links with click counters
//	DELETE /links/{code}   operator-only hard deletion
func NewRouter(st *store.Store, adminToken string) *http.ServeMux {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /shorten", func(w http.ResponseWriter, r *http.Request) {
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
		link, err := st.Shorten(body.URL)
		if err != nil {
			httpError(w, http.StatusInternalServerError, "could not persist link")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]string{
			"code":      link.Code,
			"short_url": "/" + link.Code,
		})
	})

	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, st.All())
	})

	mux.HandleFunc("DELETE /links/{code}", func(w http.ResponseWriter, r *http.Request) {
		if adminToken == "" {
			httpError(w, http.StatusServiceUnavailable, "deletion unavailable")
			return
		}
		if !authorizedBearer(r.Header.Get("Authorization"), adminToken) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			httpError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		code := r.PathValue("code")
		deleted, err := st.Delete(code)
		if err != nil {
			httpError(w, http.StatusInternalServerError, "could not delete code")
			return
		}
		if deleted {
			log.Printf("deleted link code=%s", code)
		}
		w.WriteHeader(http.StatusNoContent)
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

	return mux
}

func authorizedBearer(header, adminToken string) bool {
	if adminToken == "" || !strings.HasPrefix(header, "Bearer ") {
		return false
	}
	token := strings.TrimPrefix(header, "Bearer ")
	return subtle.ConstantTimeCompare([]byte(token), []byte(adminToken)) == 1
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func httpError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
