package httpapi

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/labstack/echo/v5"
)

const (
	indexFile = "index.html"
	// Vite puts a hash of the content into the names of the files in this directory.
	hashedFiles = "assets/"
)

// serveWeb serves the web application. Its pages have addresses that are not files; it
// finds out by itself what to show there, so all of them get its index page.
func serveWeb(files fs.FS) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			request := c.Request()
			isRead := request.Method == http.MethodGet || request.Method == http.MethodHead
			if !isRead || !isWebPath(request.URL.Path) {
				return next(c)
			}
			name := strings.TrimPrefix(path.Clean("/"+request.URL.Path), "/")
			info, err := fs.Stat(files, name)
			isFile := err == nil && !info.IsDir()
			isHashed := strings.HasPrefix(name, hashedFiles)
			if isHashed && !isFile {
				// From an older version of the application. The index page would be taken for
				// a broken script.
				return echo.ErrNotFound
			}
			if !isFile {
				name = indexFile
			}
			caching := "no-cache"
			if isHashed {
				caching = "public, max-age=31536000, immutable"
			}
			c.Response().Header().Set(echo.HeaderCacheControl, caching)
			http.ServeFileFS(c.Response(), request, files, name)
			return nil
		}
	}
}

// isWebPath reports whether an address belongs to the web application.
func isWebPath(address string) bool {
	for _, prefix := range []string{"/api", "/auth", "/webhooks", "/dev"} {
		if address == prefix || strings.HasPrefix(address, prefix+"/") {
			return false
		}
	}
	return true
}
