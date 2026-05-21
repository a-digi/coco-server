// Package fileserver serves bytes for a route pattern ending in the
// catch-all `**` segment. Callers provide a Resolver that turns the
// URL's path remainder into bytes + mime; the framework handles the
// routing, the response streaming, and the cache headers.
//
// Typical use in the consumer's wiring:
//
//   var mediaResolver fileserver.Resolver = &myapp.MediaResolver{…}
//   handlerMap["MediaFileServer"] = &fileserver.Handler{
//       Resolver:    mediaResolver,
//       CacheMaxAge: 600,
//   }
//
// And in the YAML route:
//
//   - path: /api/v1/public/media/**
//     method: GET
//     executor: MediaFileServer
//     security: public
package fileserver

// Resolver turns the URL's catch-all path remainder into the
// content to serve. What the remainder means is entirely up to the
// resolver — a disk dir, a DB lookup, an object store, anything.
//
// Returning an error causes the Handler to respond 404 by default.
// If the error is an HTTPError (see errors.go) the Handler honours
// its Status.
type Resolver interface {
	Resolve(remainingPath string) (data []byte, mimeType string, err error)
}
