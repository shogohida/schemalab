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

// serveJapanese serves the Japanese frontend at the friendly /ja path; the
// file itself lives at web/index.ja.html in the embedded FS so the plain
// http.FileServer below can also reach it directly at /index.ja.html.
func serveJapanese(w http.ResponseWriter, r *http.Request) {
	http.ServeFileFS(w, r, web.Assets, "index.ja.html")
}

func main() {
	mux := http.NewServeMux()
	mux.Handle("/api/", api.New().Routes())
	mux.HandleFunc("GET /ja", serveJapanese)
	mux.HandleFunc("GET /ja/", serveJapanese)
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
