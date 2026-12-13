package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"sort"
	"strings"
)

// staticFiles serves the embedded web/ folder. Every file is read and gzip-compressed once at start-up
// and served from memory with an ETag, so the first byte is fast (docs/12 section 2).
type staticFiles struct {
	files map[string]*staticFile
	build string // id of this set of web files
}

type staticFile struct {
	raw, gz []byte
	ctype   string
	etag    string
}

func newStatic(fsys fs.FS) *staticFiles {
	s := &staticFiles{files: map[string]*staticFile{}}
	fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil
		}
		s.files["/"+p] = s.prep(b, path.Ext(p))
		return nil
	})
	// The build id changes whenever any file the browser runs changes. It is put in the page so the browser
	// knows which build it loaded, and the server reports it on /api/ping, so an old tab can tell it is stale.
	keys := make([]string, 0, len(s.files))
	for k := range s.files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	hs := sha256.New()
	for _, k := range keys {
		hs.Write([]byte(k + s.files[k].etag))
	}
	s.build = hex.EncodeToString(hs.Sum(nil))[:12]
	if f := s.files["/index.html"]; f != nil {
		raw := string(f.raw)
		if strings.Contains(raw, "<head>") {
			raw = strings.Replace(raw, "<head>", `<head><meta name="basana-build" content="`+s.build+`">`, 1)
			s.files["/index.html"] = s.prep([]byte(raw), ".html")
		}
	}
	return s
}

func (s *staticFiles) prep(b []byte, ext string) *staticFile {
	sum := sha256.Sum256(b)
	f := &staticFile{raw: b, etag: `"` + hex.EncodeToString(sum[:8]) + `"`}
	f.ctype = mime.TypeByExtension(ext)
	if f.ctype == "" {
		f.ctype = "application/octet-stream"
	}
	if compressible(f.ctype) {
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		zw.Write(b)
		zw.Close()
		if buf.Len() < len(b) {
			f.gz = buf.Bytes()
		}
	}
	return f
}

func compressible(ct string) bool {
	return strings.HasPrefix(ct, "text/") || strings.Contains(ct, "javascript") ||
		strings.Contains(ct, "json") || strings.Contains(ct, "svg") || strings.Contains(ct, "manifest")
}

func (s *staticFiles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := path.Clean(r.URL.Path)
	f := s.files[p]
	if f == nil && p == "/" {
		f = s.files["/index.html"]
	}
	if f == nil {
		// Unknown paths fall back to the app shell so deep links like /p/12 work (client-side routing).
		// Paths that look like files are real 404s.
		if path.Ext(p) == "" && r.Method == http.MethodGet && !strings.HasPrefix(p, "/api/") {
			f = s.files["/index.html"]
		} else {
			http.NotFound(w, r)
			return
		}
	}
	h := w.Header()
	h.Set("Content-Type", f.ctype)
	h.Set("ETag", f.etag)
	h.Set("Vary", "Accept-Encoding")
	if strings.HasSuffix(path.Base(p), ".html") || f == s.files["/index.html"] || p == "/sw.js" {
		h.Set("Cache-Control", "no-cache")
	} else if ext := path.Ext(p); ext == ".png" || ext == ".woff2" || ext == ".ico" {
		h.Set("Cache-Control", "public, max-age=86400")
	} else {
		h.Set("Cache-Control", "no-cache") // code revalidates with its ETag, so a deploy takes effect on the next load
	}
	if r.Header.Get("If-None-Match") == f.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	body := f.raw
	if f.gz != nil && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		body = f.gz
	}
	h.Set("Content-Length", itoa(len(body)))
	if r.Method != http.MethodHead {
		w.Write(body)
	}
}

func itoa(n int) string {
	var b [20]byte
	i := len(b)
	if n == 0 {
		return "0"
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
