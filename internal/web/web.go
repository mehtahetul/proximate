// Package web holds the frontend: plain HTML, CSS and JavaScript, built into
// the binary and served from the same address as the API.
package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

//go:embed static
var files embed.FS

// contentPolicy lets the page load things only from this server. Even if
// someone gets a <script> into the page, the browser won't run it.
const contentPolicy = "default-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// Register adds one route per file: static/app.js is served at /app.js, and
// index.html at /.
func Register(r *gin.Engine) error {
	return fs.WalkDir(files, "static", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := files.ReadFile(name)
		if err != nil {
			return err
		}
		path := strings.TrimPrefix(name, "static")
		if path == "/index.html" {
			path = "/"
		}
		// The ETag is the file's fingerprint. "no-cache" makes the browser
		// ask every time, and it gets a tiny "not modified" reply until the
		// file really changes. So a deploy reaches everyone at once.
		etag := fmt.Sprintf(`"%x"`, sha256.Sum256(body))
		r.GET(path, func(c *gin.Context) {
			h := c.Writer.Header()
			h.Set("ETag", etag)
			h.Set("Cache-Control", "no-cache")
			h.Set("Content-Security-Policy", contentPolicy)
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "no-referrer")
			http.ServeContent(c.Writer, c.Request, name, time.Time{}, bytes.NewReader(body))
		})
		return nil
	})
}
