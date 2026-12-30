package server

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

// gzipCache keeps the compressed form of the embedded files, which never change while the
// process runs, so each is compressed once.
type gzipCache struct {
	mu    sync.Mutex
	files map[string][]byte
}

func (g *gzipCache) get(name string, data []byte) []byte {
	g.mu.Lock()
	defer g.mu.Unlock()
	if packed, ok := g.files[name]; ok {
		return packed
	}
	packed := gzipBytes(data, gzip.BestCompression)
	if g.files == nil {
		g.files = make(map[string][]byte)
	}
	g.files[name] = packed
	return packed
}

// gzipBytes compresses data. Writing to a buffer cannot fail, and level is a constant the
// package accepts.
func gzipBytes(data []byte, level int) []byte {
	var buf bytes.Buffer
	w, _ := gzip.NewWriterLevel(&buf, level)
	_, _ = w.Write(data)
	_ = w.Close()
	return buf.Bytes()
}

// writeText sends a text response, compressed by pack when the client accepts gzip.
func writeText(c *gin.Context, status int, mime string, data []byte, pack func([]byte) []byte) {
	c.Writer.Header().Add("Vary", "Accept-Encoding")
	if acceptsGzip(c.Request) {
		data = pack(data)
		c.Header("Content-Encoding", "gzip")
	}
	c.Header("Content-Length", strconv.Itoa(len(data)))
	c.Data(status, mime, data)
}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(strings.Join(r.Header.Values("Accept-Encoding"), ","), ",") {
		coding, params, _ := strings.Cut(part, ";")
		if strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			q, isQ := strings.CutPrefix(strings.ReplaceAll(params, " ", ""), "q=")
			weight, err := strconv.ParseFloat(q, 64)
			return !isQ || (err == nil && weight > 0)
		}
	}
	return false
}
