// Command marketpreview serves both static generators and the real anonymous
// fleet handler on loopback for a private review. It has no database or writes.
package main

import (
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	markethttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/market/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/market/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/market/snapshot"
	"github.com/go-chi/chi/v5"
)

func main() {
	landing := flag.String("landing", "../landing/dist", "compiled landing")
	portal := flag.String("portal", "", "optional local price portal")
	port := flag.Int("port", 4178, "localhost port")
	flag.Parse()
	fleet, err := application.Open(snapshot.Files)
	if err != nil {
		log.Fatal(err)
	}
	router := chi.NewRouter()
	markethttp.Register(router, fleet)
	var roots []fs.FS
	for _, name := range []string{*landing, *portal} {
		if name == "" {
			continue
		}
		root, err := os.OpenRoot(name)
		if err != nil {
			log.Fatal(err)
		}
		defer root.Close()
		roots = append(roots, root.FS())
	}
	missing, err := fs.ReadFile(roots[0], "404.html")
	if err != nil {
		log.Fatal(err)
	}
	router.Get("/*", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; font-src 'self'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'; object-src 'none'")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Cache-Control", "no-cache")
		rel := strings.TrimPrefix(r.URL.Path, "/")
		if strings.HasSuffix(r.URL.Path, "/") {
			rel += "index.html"
		}
		if fs.ValidPath(rel) {
			for _, root := range roots {
				info, err := fs.Stat(root, rel)
				if err != nil {
					continue
				}
				if info.IsDir() {
					http.Redirect(w, r, path.Base(rel)+"/", http.StatusPermanentRedirect)
					return
				}
				if info.Mode().IsRegular() {
					http.ServeFileFS(w, r, root, rel)
					return
				}
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write(missing)
	})
	server := http.Server{Addr: fmt.Sprintf("127.0.0.1:%d", *port), Handler: router, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	log.Printf("Private preview at http://%s/mercado/", server.Addr)
	log.Fatal(server.ListenAndServe())
}
