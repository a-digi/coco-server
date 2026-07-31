package routing

import (
	"bytes"
	"net/http"
	"strings"

	"github.com/a-digi/coco-logger/logger"
	serverdi "github.com/a-digi/coco-server/server/di"
	"github.com/a-digi/coco-server/server/request"
	"github.com/a-digi/coco-server/server/response"
	"github.com/a-digi/coco-server/server/security"
	"gopkg.in/yaml.v3"
)

type HandlerInterface interface {
	ServeHTTP(ctx request.RequestContext)
}

type RouteConfig struct {
	Path        string        `yaml:"path"`
	Method      string        `yaml:"method"`
	Executor    string        `yaml:"executor"`
	ContentType string        `yaml:"content_type"`
	Security    string        `yaml:"security"`
	Scopes      []string      `yaml:"scopes"`
	Children    []RouteConfig `yaml:"children"`
}

type RoutesYAML struct {
	APIPrefix string        `yaml:"api_prefix"`
	Routes    []RouteConfig `yaml:"routes"`
}

func flattenRoutes(currentItem RouteConfig, prefix string, parentConfig RouteConfig) []RouteConfig {
	var routes []RouteConfig

	currentPath := prefix
	if len(currentPath) > 0 && currentPath[len(currentPath)-1] == '/' {
		currentPath = currentPath[:len(currentPath)-1]
	}
	if len(currentItem.Path) > 0 && currentItem.Path[0] != '/' {
		currentPath += "/" + currentItem.Path
	} else {
		currentPath += currentItem.Path
	}

	currentContentType := currentItem.ContentType

	if currentContentType == "" {
		currentContentType = parentConfig.ContentType
	}

	var currentScopes []string
	if len(parentConfig.Scopes) > 0 {
		currentScopes = append(currentScopes, parentConfig.Scopes...)
	}
	if len(currentItem.Scopes) > 0 {
		currentScopes = append(currentScopes, currentItem.Scopes...)
	}

	currentSecurity := currentItem.Security
	if currentSecurity == "" {
		currentSecurity = parentConfig.Security
	}

	if currentItem.Method != "" && currentItem.Executor != "" {
		route := currentItem
		route.Path = currentPath
		route.ContentType = currentContentType
		route.Security = currentSecurity
		route.Scopes = currentScopes
		routes = append(routes, route)
	}

	if len(currentItem.Children) > 0 {
		for _, child := range currentItem.Children {
			// Pass currentItem as parentConfig to propagate inherited scopes
			childCopy := currentItem
			childCopy.Scopes = currentScopes
			childRoutes := flattenRoutes(child, currentPath, childCopy)
			routes = append(routes, childRoutes...)
		}
	}

	return routes
}

func createSecRoute(reqPath string, method string, flatRoutes []RouteConfig) *security.Route {
	for _, fRoute := range flatRoutes {
		if fRoute.Method == method && MatchPath(fRoute.Path, reqPath) {
			exact := true
			pSegs := strings.Split(fRoute.Path, "/")
			rSegs := strings.Split(reqPath, "/")
			for i := 0; i < len(pSegs) && i < len(rSegs); i++ {
				if pSegs[i] != rSegs[i] {
					if strings.HasPrefix(pSegs[i], "{res:") && strings.HasPrefix(rSegs[i], "{res:") {
						exact = false
						break
					}
				}
			}
			if exact {
				return &security.Route{
					Path:     fRoute.Path,
					Method:   fRoute.Method,
					Security: fRoute.Security,
					Scopes:   fRoute.Scopes,
				}
			}
		}
	}
	return nil
}

type Route struct {
	Path        string
	Method      string
	Executor    string
	ContentType string
}

type RouteBuilder struct {
	routes        []Routes
	HandlerMap    map[string]HandlerInterface
	Context       serverdi.Context
	SecurityLayer security.SecurityLayer
	// NotFoundHook, if set, is called for every request that matches no
	// route in any Routes source (the same fallthrough that logs
	// "Request not found" and returns 404 below) — before the log line
	// and before http.NotFound. Nil by default, so leaving it unset is
	// a complete no-op: callers observing this codebase from outside
	// see no behavior change. This is the only seam available for
	// observing an unmatched request's IP/method/path, since nothing
	// downstream of this fallthrough ever sees it.
	NotFoundHook func(r *http.Request)
}

func (rb *RouteBuilder) AddContext(ctx serverdi.Context) {
	rb.Context = ctx
}

func (rb *RouteBuilder) AddRoute(route Routes) {
	rb.routes = append(rb.routes, route)
}

func (rb *RouteBuilder) Build(log logger.Logger) http.Handler {
	return rb
}

func (rb *RouteBuilder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		response.BuildHeaders(w)
		w.WriteHeader(http.StatusOK)
		return
	}
	// Security check moved inside route match loop
	for _, route := range rb.routes {

		if len(route.YamlContent) == 0 || route.HandlerMap == nil {
			rb.Context.GetLogger().Warning("Route skipped: YamlContent empty or HandlerMap nil")
			continue
		}

		var yamlConfig RoutesYAML
		decoder := yaml.NewDecoder(bytes.NewReader(route.YamlContent))

		if err := decoder.Decode(&yamlConfig); err != nil {
			rb.Context.GetLogger().Warning("YAML could not be parsed: %v", err)
			continue
		}

		flatRoutes := []RouteConfig{}

		for _, parent := range yamlConfig.Routes {
			flatRoutes = append(flatRoutes, flattenRoutes(parent, "", parent)...)
		}

		// Collect every route that matches, then pick the one with
		// the longest literal prefix. That way a more-specific
		// `/public/media/files/{id}` beats a `/public/media/**`
		// catch-all when both would match the same URL.
		var best *RouteConfig
		bestScore := -1
		for i := range flatRoutes {
			rc := flatRoutes[i]
			if !MatchPath(rc.Path, r.URL.Path) || r.Method != rc.Method {
				continue
			}
			if _, ok := route.HandlerMap[rc.Executor]; !ok {
				continue
			}
			score := LiteralPrefixLen(rc.Path)
			if score > bestScore {
				best = &flatRoutes[i]
				bestScore = score
			}
		}
		if best == nil {
			continue
		}
		handler := route.HandlerMap[best.Executor]

		reqCtx := request.NewContext(w, r, rb.Context)
		reqCtx.GetURI().ExtractPathVariables(best.Path)
		// Stash the catch-all remainder for `**` routes so handlers
		// can read it via reqCtx.GetURI().GetPathRemainder().
		if rest := PathRemainder(best.Path, r.URL.Path); rest != "" {
			reqCtx.GetURI().SetPathRemainder(rest)
		}
		rb.Context.GetLogger().Info("Request success: %s %s -> %s", r.Method, r.URL.Path, best.Executor)
		if rb.SecurityLayer == nil {
			handler.ServeHTTP(reqCtx)
			return
		}

		// Build the security.Route directly from `best` — same route
		// we're about to dispatch to. Re-resolving via createSecRoute
		// risks picking a different match when `**` and literal
		// patterns overlap.
		secRoute := &security.Route{
			Path:     best.Path,
			Method:   best.Method,
			Security: best.Security,
			Scopes:   best.Scopes,
		}

		if err := rb.SecurityLayer.Authorize(w, r, rb.Context, secRoute); err != nil {
			rb.Context.GetLogger().Warning("Request denied: %s %s", r.Method, r.URL.Path)
			return
		}

		handler.ServeHTTP(reqCtx)
		return
	}

	if rb.NotFoundHook != nil {
		rb.NotFoundHook(r)
	}
	rb.Context.GetLogger().Warning("Request not found: %s %s", r.Method, r.URL.Path)
	http.NotFound(w, r)
}

func (rb *RouteBuilder) SetSecurityLayer(layer security.SecurityLayer) {
	rb.SecurityLayer = layer
}

type Routes struct {
	YamlContent []byte
	HandlerMap  map[string]HandlerInterface
}

var GlobalRouteBuilder = &RouteBuilder{}

func RegisterRoutes(routeConfigs Routes, log logger.Logger, ctx serverdi.Context) *RoutingBuilder {
	if len(routeConfigs.YamlContent) == 0 {
		log.Error("No YAML content provided for routes")
		return NewRoutingBuilder()
	}
	var yamlConfig RoutesYAML
	decoder := yaml.NewDecoder(bytes.NewReader(routeConfigs.YamlContent))

	if err := decoder.Decode(&yamlConfig); err != nil {
		log.Error("Failed to parse routes.yaml: %v", err)
		return NewRoutingBuilder()
	}

	rb := NewRoutingBuilder()
	rb.AddContext(ctx)

	for _, parent := range yamlConfig.Routes {
		flatRoutes := flattenRoutes(parent, "", parent)
		for _, route := range flatRoutes {
			handler, ok := routeConfigs.HandlerMap[route.Executor]
			if !ok {
				log.Error("Unknown executor: %s", route.Executor)
				continue
			}
			rb.AddRoute(route.Method, route.Path, route.Security, route.Scopes, func(w http.ResponseWriter, r *http.Request) {
				if route.ContentType != "" && r.Header.Get("Content-Type") != route.ContentType {
					http.Error(w, "Content-Type must be "+route.ContentType, http.StatusUnsupportedMediaType)
					return
				}
				reqCtx := request.NewContext(w, r, ctx)
				reqCtx.GetURI().ExtractPathVariables(route.Path)
				handler.ServeHTTP(reqCtx)
			})
		}
	}

	return rb
}
