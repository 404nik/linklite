// linklite is a minimal URL shortener: an HTTP API over an in-memory
// store with JSON-file persistence. Run it, POST a URL, share the code.
package main

import (
	"log"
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

	mux := api.NewRouter(st, os.Getenv("LINKLITE_ADMIN_TOKEN"))
	log.Printf("linklite listening on %s (data: %s)", addr, dataFile)
	log.Fatal(http.ListenAndServe(addr, mux))
}
