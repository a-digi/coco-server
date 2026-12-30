package routing

import (
	"net/http"
	"strings"

	serverdi "github.com/a-digi/coco-server/server/di"
	"github.com/a-digi/coco-server/server/response"
	"github.com/a-digi/coco-server/server/security"
)

type RouteHandler struct {
	Method   string
	Pattern  string
	Security string
	Scopes   []string
	Handler  http.HandlerFunc
}

// CatchAllSegment is the pattern's final-segment marker that turns a
// route into a file-server style catch-all — it matches one or more
// real URL segments after the literal prefix.
const CatchAllSegment = "**"

// MatchPath returns true when `pattern` matches the real URL `path`.
//
// Rules:
//   - Literal segments must equal their counterpart.
//   - `{placeholder}` matches any single real segment (both plain
//     values and the IAM `{id:<value>}` wrapped convention), except
//     `{res:<name>}`.
//   - `{res:<name>}` names a resource and is a literal: it matches only
//     itself. Otherwise the scopes of one resource would open another.
//   - `**` is only valid as the pattern's final segment and greedily
//     matches one or more real segments. The consumed remainder is
//     recovered via PathRemainder(pattern, path).
func MatchPath(pattern, path string) bool {
	pSegs := strings.Split(strings.Trim(pattern, "/"), "/")
	rSegs := strings.Split(strings.Trim(path, "/"), "/")

	catchAll := len(pSegs) > 0 && pSegs[len(pSegs)-1] == CatchAllSegment

	if catchAll {
		// The prefix (every pattern segment except `**`) must be
		// present in the real URL, which must then have at least one
		// more segment for `**` to consume.
		prefix := pSegs[:len(pSegs)-1]
		if len(rSegs) < len(prefix)+1 {
			return false
		}
		for i := range prefix {
			if !matchSegment(prefix[i], rSegs[i]) {
				return false
			}
		}
		return true
	}

	if len(pSegs) != len(rSegs) {
		return false
	}
	for i := range pSegs {
		if !matchSegment(pSegs[i], rSegs[i]) {
			return false
		}
	}
	return true
}

// PathRemainder returns the tail of `path` that the `**` segment
// absorbed when the given pattern matched. For non-catch-all
// patterns (or mismatches) it returns "".
func PathRemainder(pattern, path string) string {
	pSegs := strings.Split(strings.Trim(pattern, "/"), "/")
	if len(pSegs) == 0 || pSegs[len(pSegs)-1] != CatchAllSegment {
		return ""
	}
	rSegs := strings.Split(strings.Trim(path, "/"), "/")
	prefixLen := len(pSegs) - 1
	if len(rSegs) <= prefixLen {
		return ""
	}
	return strings.Join(rSegs[prefixLen:], "/")
}

// LiteralPrefixLen counts the leading pattern segments that are pure
// literals (not `{placeholder}`, not `**`). Used as the tie-breaker
// when multiple patterns match the same URL — the route with the
// longest literal prefix wins, so `/public/media/files/{id}` beats
// `/public/media/**` for the URL `/public/media/files/abc`.
func LiteralPrefixLen(pattern string) int {
	pSegs := strings.Split(strings.Trim(pattern, "/"), "/")
	n := 0
	for _, s := range pSegs {
		if s == CatchAllSegment || (strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}")) {
			break
		}
		n++
	}
	return n
}

// matchSegment compares one pattern/real pair. `**` returns false
// here — it's only valid as a whole-route marker and handled by
// MatchPath's top level.
func matchSegment(pSeg, rSeg string) bool {
	if pSeg == rSeg {
		return true
	}
	if pSeg == CatchAllSegment {
		return false
	}
	if strings.HasPrefix(pSeg, "{res:") || strings.HasPrefix(rSeg, "{res:") {
		return false
	}
	if strings.HasPrefix(pSeg, "{") && strings.HasSuffix(pSeg, "}") {
		return true
	}
	return false
}

type RoutingBuilder struct {
	routes        []RouteHandler
	Context       serverdi.Context
	SecurityLayer security.SecurityLayer
}

func NewRoutingBuilder() *RoutingBuilder {
	return &RoutingBuilder{
		routes: make([]RouteHandler, 0),
	}
}

func (rb *RoutingBuilder) AddContext(ctx serverdi.Context) {
	rb.Context = ctx
}

func (rb *RoutingBuilder) SetSecurityLayer(layer security.SecurityLayer) {
	rb.SecurityLayer = layer
}

func (rb *RoutingBuilder) AddRoute(method, pattern, securityType string, scopes []string, handler http.HandlerFunc) {
	rb.routes = append(rb.routes, RouteHandler{Method: method, Pattern: pattern, Security: securityType, Scopes: scopes, Handler: handler})
}

func (rb *RoutingBuilder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		// Handle CORS preflight
		response.BuildHeaders(w)
		w.WriteHeader(http.StatusOK)
		return
	}

	for _, route := range rb.routes {
		if MatchPath(route.Pattern, r.URL.Path) && r.Method == route.Method {
			if rb.SecurityLayer != nil {
				secRoute := &security.Route{
					Path:          r.URL.Path,
					Method:        route.Method,
					Security:      route.Security,
					Scopes:        route.Scopes,
					PathVariables: nil,
				}
				if err := rb.SecurityLayer.Authorize(w, r, rb.Context, secRoute); err != nil {
					return
				}
			}
			route.Handler(w, r)
			return
		}
	}

	http.NotFound(w, r)
}

func (rb *RoutingBuilder) Build() http.Handler {
	return rb
}
