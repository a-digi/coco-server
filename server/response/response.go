package response

import (
	"encoding/json"
	"net/http"
)

func SuccessResponse(w http.ResponseWriter, status int, resp interface{}) {
	buildHeaders(w)
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": resp,
	})
}

func ErrorResponse(w http.ResponseWriter, status int, message string) {
	buildHeaders(w)
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(ErrorBody{Error: true, Message: message})
}

func NotFoundResponse(w http.ResponseWriter, message string) {
	buildHeaders(w)
	w.WriteHeader(http.StatusNotFound)
	json.NewEncoder(w).Encode(ErrorBody{Error: true, Message: message})
}

// buildHeaders sets the CORS headers every JSON response gets. Origin
// is deliberately left as "*" — several surfaces in this API (the
// public multi-tenant application endpoints under /a/{org}/{ws}/{app}/...)
// are meant to be called from arbitrary third-party origins, and
// nothing in this stack's auth model relies on cookies (bearer
// tokens don't need credentialed CORS, and the one session cookie
// that exists is SameSite=Lax, never sent cross-site regardless).
// Access-Control-Allow-Credentials was previously hardcoded "true"
// alongside "*" — invalid per the Fetch/CORS spec (browsers reject
// credentialed requests against a wildcard origin) and unnecessary
// given the above, so it's been removed rather than "fixed" into an
// origin allowlist that would break the legitimate arbitrary-origin
// use case.
func buildHeaders(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS, PUT, DELETE, PATCH")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With, Accept")
	w.Header().Set("Access-Control-Max-Age", "0")
	w.Header().Set("Content-Type", "application/json")
	// no-store on every SuccessResponse/ErrorResponse/NotFoundResponse
	// call — this is the shared path admin/app login, admin/app token
	// renew, and every other JSON API response goes through, so this
	// one line covers every token-adjacent endpoint that was missing
	// it, plus every other authenticated response for good measure
	// (nothing about this API's data is meant to be cached by a
	// shared/browser cache). The discovery endpoint explicitly wants
	// public, max-age=300 and deliberately does NOT go through this
	// function, so it's unaffected. See
	// plan/todo/security/header-and-cache-poisoning.md.
	w.Header().Set("Cache-Control", "no-store")
	setBaselineSecurityHeaders(w)
}

// setBaselineSecurityHeaders sets the static, response-independent
// security headers every response should carry — harmless on plain
// HTTP (browsers ignore HSTS there) and on JSON responses (CSP/
// nosniff have no effect on a body nothing renders as HTML), and
// real protection on the one HTML surface this API does serve (the
// Swagger UI page). Exported (via BuildHeadersFor below and this
// package's other exported wrappers) so callers outside this
// package's own SuccessResponse/ErrorResponse/NotFoundResponse —
// e.g. api/config/routes/routes.go's stdShim, which duplicates CORS
// headers inline for the coco-observe aggregator — can apply the
// same baseline. See plan/todo/security/header-and-cache-poisoning.md.
func setBaselineSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'self'")
}

// SetBaselineSecurityHeaders is the exported form of
// setBaselineSecurityHeaders, for handlers that build their own
// headers instead of going through SuccessResponse/ErrorResponse
// (e.g. file/binary downloads, the Swagger UI page).
func SetBaselineSecurityHeaders(w http.ResponseWriter) {
	setBaselineSecurityHeaders(w)
}

// Exported function for CORS headers
func BuildHeaders(w http.ResponseWriter) {
	buildHeaders(w)
}
