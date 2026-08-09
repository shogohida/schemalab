// Command server serves the schemalab demo: the embedded frontend and the
// /api/* endpoints on a single port — the same free-tier-friendly shape
// used by the sibling sqllab and routelab projects' demo servers. Unlike
// sqllab, there is no per-visitor session or mutable database: every
// request is analyzed statelessly against whatever DDL and sample data it
// carries, so there's nothing to evict or isolate between visitors.
package main

import (
	"log"
	"net/http"
	"os"

	"schemalab/internal/api"
	"schemalab/web"
)

func main() {
	mux := http.NewServeMux()
	mux.Handle("/api/", api.New().Routes())
	mux.Handle("/", http.FileServer(http.FS(web.Assets)))

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	addr := ":" + port
	log.Printf("schemalab: serving on %s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("HTTP server died: %v", err)
	}
}
