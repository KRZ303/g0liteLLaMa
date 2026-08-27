package server

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
)

const (
	desktopCSP    = "default-src 'self'; base-uri 'none'; frame-ancestors 'none'; object-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'"
	desktopDevCSP = "default-src 'self'; base-uri 'none'; frame-ancestors 'none'; object-src 'none'; script-src 'self' 'unsafe-inline'; style-src 'self'; img-src 'self' data:; connect-src 'self'"
)

type spaHandler struct {
	assets          fs.FS
	allowDevScripts bool
}

func (h spaHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if isAPIPath(r.URL.Path) {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h.assets == nil {
		http.Error(w, "desktop UI assets are not installed", http.StatusServiceUnavailable)
		return
	}
	if strings.Contains(r.URL.Path, "..") || strings.Contains(r.URL.Path, `\`) {
		http.NotFound(w, r)
		return
	}

	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "." || name == "" {
		name = "index.html"
	}
	if !fs.ValidPath(name) {
		http.NotFound(w, r)
		return
	}
	if info, err := fs.Stat(h.assets, name); err == nil && !info.IsDir() {
		h.serveFile(w, r, name)
		return
	}
	if name == "assets" || strings.HasPrefix(name, "assets/") || path.Ext(name) != "" {
		http.NotFound(w, r)
		return
	}
	h.serveFile(w, r, "index.html")
}

func (h spaHandler) serveFile(w http.ResponseWriter, r *http.Request, name string) {
	servedName, encoding := h.compressedVariant(r, name)
	data, err := fs.ReadFile(h.assets, servedName)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	info, err := fs.Stat(h.assets, servedName)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	digest := sha256.Sum256(data)
	etag := fmt.Sprintf(`"%x"`, digest)
	w.Header().Set("ETag", etag)
	if contentType := mime.TypeByExtension(path.Ext(name)); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	if encoding != "" {
		w.Header().Set("Content-Encoding", encoding)
	}
	w.Header().Add("Vary", "Accept-Encoding")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	switch {
	case name == "index.html":
		w.Header().Set("Cache-Control", "no-cache")
		if h.allowDevScripts {
			w.Header().Set("Content-Security-Policy", desktopDevCSP)
		} else {
			w.Header().Set("Content-Security-Policy", desktopCSP)
		}
	case strings.HasPrefix(name, "assets/"):
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	default:
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
	http.ServeContent(w, r, name, info.ModTime(), bytes.NewReader(data))
}

func (h spaHandler) compressedVariant(r *http.Request, name string) (string, string) {
	for _, candidate := range []struct {
		encoding string
		suffix   string
	}{{"br", ".br"}, {"gzip", ".gz"}} {
		if !acceptsEncoding(r.Header.Get("Accept-Encoding"), candidate.encoding) {
			continue
		}
		if info, err := fs.Stat(h.assets, name+candidate.suffix); err == nil && !info.IsDir() {
			return name + candidate.suffix, candidate.encoding
		}
	}
	return name, ""
}

func acceptsEncoding(header string, encoding string) bool {
	wildcard := false
	for _, entry := range strings.Split(header, ",") {
		parts := strings.Split(entry, ";")
		name := strings.TrimSpace(parts[0])
		if name != encoding && name != "*" {
			continue
		}
		allowed := true
		for _, parameter := range parts[1:] {
			parameter = strings.TrimSpace(parameter)
			if !strings.HasPrefix(parameter, "q=") {
				continue
			}
			quality, err := strconv.ParseFloat(strings.TrimPrefix(parameter, "q="), 64)
			if err != nil || quality <= 0 {
				allowed = false
			}
		}
		if name == encoding {
			return allowed
		}
		wildcard = allowed
	}
	return wildcard
}

func isAPIPath(requestPath string) bool {
	return requestPath == "/v1" || strings.HasPrefix(requestPath, "/v1/") ||
		requestPath == "/g0litellama/v1" || strings.HasPrefix(requestPath, "/g0litellama/v1/")
}
