package fileserver

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/a-digi/coco-server/server/request"
)

// HTTPError is an optional error type a Resolver can return to
// control the response status. Plain errors collapse to 404 (the
// safer default for public serving).
type HTTPError struct {
	Status  int
	Message string
}

func (e *HTTPError) Error() string { return e.Message }

// NotFound is a convenience for resolvers that want the default 404.
var NotFound = &HTTPError{Status: http.StatusNotFound, Message: "not found"}

// Handler implements the HTTP shim over a Resolver. It reads the
// catch-all remainder the router stashed on the request URI, asks
// the Resolver for bytes + mime, and streams the response.
type Handler struct {
	Resolver    Resolver
	CacheMaxAge int // seconds; 0 = no Cache-Control header.
}

// ServeHTTP satisfies coco-server's HandlerInterface.
func (h *Handler) ServeHTTP(reqCtx request.RequestContext) {
	w := reqCtx.GetWriter()
	remainder := reqCtx.GetURI().GetPathRemainder()
	if remainder == "" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if h.Resolver == nil {
		http.Error(w, "file server not configured", http.StatusInternalServerError)
		return
	}
	data, mime, err := h.Resolver.Resolve(remainder)
	if err != nil {
		var httpErr *HTTPError
		if errors.As(err, &httpErr) {
			http.Error(w, httpErr.Message, httpErr.Status)
			return
		}
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if mime != "" {
		w.Header().Set("Content-Type", mime)
	}
	if h.CacheMaxAge > 0 {
		w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", h.CacheMaxAge))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
