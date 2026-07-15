// Command localserver is a tiny, single-binary HTTP file server for local
// project directories. It serves index.html/index.htm when present, and
// otherwise falls back to a simple embedded file browser. Hidden files and
// folders (anything starting with a dot, e.g. .git, .env) are never served
// or listed.
package main

import (
	"embed"
	"flag"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

//go:embed templates/*.html
var templatesFS embed.FS

var (
	browseTmpl   *template.Template
	notFoundTmpl *template.Template
)

type entry struct {
	Name    string
	IsDir   bool
	Size    string
	ModTime string
}

type browseData struct {
	Path    string
	Parent  string
	Entries []entry
}

type notFoundData struct {
	Path string
}

type loggingResponseWriter struct {
	http.ResponseWriter
	statusCode int
}


func init() {
	browseTmpl = template.Must(template.ParseFS(templatesFS, "templates/browse.html"))
	notFoundTmpl = template.Must(template.ParseFS(templatesFS, "templates/404.html"))
}

// loggingMiddleware wraps a handler and logs each request's method, path,
// status code, and duration to the console.
func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		lrw := &loggingResponseWriter{ResponseWriter: w, statusCode: http.StatusOK}

		next.ServeHTTP(lrw, r)

		log.Printf("%s %s %d %s", r.Method, r.URL.Path, lrw.statusCode, time.Since(start))
	})
}

func (lrw *loggingResponseWriter) WriteHeader(code int) {
	lrw.statusCode = code
	lrw.ResponseWriter.WriteHeader(code)
}

// isHidden reports whether any path segment starts with a dot, e.g.
// ".git", ".env", ".well-known" (yes, that one too - keep it simple).
func isHidden(relPath string) bool {
	parts := strings.Split(filepath.ToSlash(relPath), "/")
	for _, p := range parts {
		if p == "" || p == "." {
			continue
		}
		if strings.HasPrefix(p, ".") {
			return true
		}
	}
	return false
}

func serve404(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_ = notFoundTmpl.Execute(w, notFoundData{Path: r.URL.Path})
}

func formatSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for n2 := n / unit; n2 >= unit; n2 /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func makeHandler(root string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cleanPath := path.Clean("/" + r.URL.Path)
		relPath := strings.TrimPrefix(cleanPath, "/")

		if isHidden(relPath) {
			serve404(w, r)
			return
		}

		fsPath := filepath.Join(root, filepath.FromSlash(relPath))

		// Belt-and-braces path traversal guard, in addition to the
		// hidden-segment check above (path.Clean already collapses
		// "..", but we double check the resolved path stays under root).
		absRoot, err := filepath.Abs(root)
		if err != nil {
			http.Error(w, "server error", http.StatusInternalServerError)
			return
		}
		absPath, err := filepath.Abs(fsPath)
		if err != nil || (absPath != absRoot && !strings.HasPrefix(absPath, absRoot+string(os.PathSeparator))) {
			serve404(w, r)
			return
		}

		info, err := os.Stat(absPath)
		if err != nil {
			serve404(w, r)
			return
		}

		if info.IsDir() {
			handleDir(w, r, absPath, cleanPath)
			return
		}

		http.ServeFile(w, r, absPath)
	}
}

func handleDir(w http.ResponseWriter, r *http.Request, absPath, cleanPath string) {
	for _, idx := range []string{"index.html", "index.htm"} {
		idxPath := filepath.Join(absPath, idx)
		if fi, err := os.Stat(idxPath); err == nil && !fi.IsDir() {
			http.ServeFile(w, r, idxPath)
			return
		}
	}

	// Normalize to a trailing slash so relative links in the listing
	// (e.g. "subdir/") resolve correctly against the current page.
	if !strings.HasSuffix(r.URL.Path, "/") {
		http.Redirect(w, r, r.URL.Path+"/", http.StatusMovedPermanently)
		return
	}

	dirEntries, err := os.ReadDir(absPath)
	if err != nil {
		serve404(w, r)
		return
	}

	var entries []entry
	for _, de := range dirEntries {
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		fi, err := de.Info()
		if err != nil {
			continue
		}
		sz := ""
		if !de.IsDir() {
			sz = formatSize(fi.Size())
		}
		entries = append(entries, entry{
			Name:    name,
			IsDir:   de.IsDir(),
			Size:    sz,
			ModTime: fi.ModTime().Format("2006-01-02 15:04"),
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	parent := ""
	if trimmed := strings.TrimSuffix(cleanPath, "/"); trimmed != "" {
		p := path.Dir(trimmed)
		if p == "." {
			p = "/"
		}
		if !strings.HasSuffix(p, "/") {
			p += "/"
		}
		parent = p
	}

	displayPath := cleanPath
	if displayPath == "" {
		displayPath = "/"
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = browseTmpl.Execute(w, browseData{
		Path:    displayPath,
		Parent:  parent,
		Entries: entries,
	})
}

func main() {
	port := flag.Int("p", 8080, "port to listen on")
	dir := flag.String("d", "./", "directory to serve")
	flag.Parse()

	root, err := filepath.Abs(*dir)
	if err != nil {
		log.Fatalf("invalid directory: %v", err)
	}
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		log.Fatalf("directory does not exist: %s", root)
	}

	addr := fmt.Sprintf(":%d", *port)
	log.Printf("http-server: serving %s on http://localhost%s", root, addr)

	mux := http.NewServeMux()
	mux.HandleFunc("/", makeHandler(root))

	if err := http.ListenAndServe(addr, loggingMiddleware(mux)); err != nil {
		log.Fatal(err)
	}
}
