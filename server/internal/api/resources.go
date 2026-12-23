package api

import (
	"net/http"
	"strings"

	"github.com/orbipin/orbipin/skills"
)

func registerResources(m *http.ServeMux) {
	for _, path := range []string{"/references/{name}", "/examples/{name}"} {
		m.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			path := strings.TrimPrefix(r.URL.Path, "/")
			blob, err := skills.Resource(path)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			mime := "text/markdown"
			if strings.HasSuffix(path, ".json") {
				mime = "application/json"
			}
			w.Header().Set("Content-Type", mime+"; charset=utf-8")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, _ = w.Write(blob)
		})
	}
}
