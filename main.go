// linklite is a minimal URL shortener: an HTTP API over an in-memory
// store with JSON-file persistence. Run it, POST a URL, share the code.
package main

import (
	"log"
	"log/slog"
	"net/http"
	"os"

	"github.com/404nik/linklite/api"
	"github.com/404nik/linklite/store"
)

func main() {
	dataFile := os.Getenv("LINKLITE_DATA")
	if dataFile == "" {
		dataFile = "links.json"
	}
	addr := os.Getenv("LINKLITE_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	st, err := store.Open(dataFile)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	mux, err := api.NewRouter(st, api.AuthConfig{LegacyToken: os.Getenv("LINKLITE_LEGACY_TOKEN")}, logger)
	if err != nil {
		log.Fatalf("configure router: %v", err)
	}
	log.Printf("linklite listening on %s (data: %s)", addr, dataFile)
	log.Fatal(http.ListenAndServe(addr, mux))
}
