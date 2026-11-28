// Package web serves the built React frontend embedded in the binary.
//
// The Vite build output is copied into internal/web/dist before `go build`
// (see the Dockerfile and `npm run build:embed`). The committed .gitkeep keeps
// the embed pattern valid when the frontend has not been built.
package web

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed all:dist
var embedded embed.FS

// DistFS returns the embedded build output.
func DistFS() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // "dist" is a compile-time constant; cannot fail
	}
	return sub
}

// SPA serves static files from fsys and falls back to index.html for
// client-side routes. Rules:
//   - an existing file is served as-is; files under /assets/ (content-hashed by
//     Vite) are cached for a year, everything else is revalidated
//   - a missing path with a file extension (e.g. /logo.png) is a real 404
//   - any other missing path gets index.html with no-cache, so the React
//     router can handle it
type SPA struct {
	fsys     fs.FS
	index    []byte
	notFound http.Handler
}

// NewSPA builds the handler. notFound is used for missing static files and
// when the frontend was not built into the binary.
func NewSPA(fsys fs.FS, notFound http.Handler) *SPA {
	index, _ := fs.ReadFile(fsys, "index.html") // nil if frontend not built
	return &SPA{fsys: fsys, index: index, notFound: notFound}
}

// Built reports whether index.html was found.
func (s *SPA) Built() bool { return s.index != nil }

func (s *SPA) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}

	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name != "" && name != "index.html" {
		if f, err := s.fsys.Open(name); err == nil {
			st, statErr := f.Stat()
			f.Close()
			if statErr == nil && !st.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				http.ServeFileFS(w, r, s.fsys, name)
				return
			}
		}
		if path.Ext(name) != "" {
			s.notFound.ServeHTTP(w, r)
			return
		}
	}

	if s.index == nil {
		s.notFound.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(s.index))
}
