package routing_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/a-digi/coco-server/server/routing"
)

func TestRoutingBuilder_AddRouteAndServe(t *testing.T) {
	rb := routing.NewRoutingBuilder()
	rb.AddRoute("GET", "/test", "", nil, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(201)
		w.Write([]byte("ok"))
	})
	r := httptest.NewRequest("GET", "/test", nil)
	rw := httptest.NewRecorder()
	rb.ServeHTTP(rw, r)
	if rw.Code != 201 || rw.Body.String() != "ok" {
		t.Errorf("unexpected response: %d, %s", rw.Code, rw.Body.String())
	}
}

func TestRoutingBuilder_NotFound(t *testing.T) {
	rb := routing.NewRoutingBuilder()
	r := httptest.NewRequest("GET", "/notfound", nil)
	rw := httptest.NewRecorder()
	rb.ServeHTTP(rw, r)
	if rw.Code != 404 {
		t.Errorf("expected 404, got %d", rw.Code)
	}
}

func TestMatchPath_ResourceIsALiteral(t *testing.T) {
	for _, tc := range []struct {
		pattern, path string
		want          bool
	}{
		{"/organizations/{res:organizations}", "/organizations/{res:organizations}", true},
		{"/organizations/{res:organizations}/{id}", "/organizations/{res:organizations}/{id:1}", true},
		{"/organizations/{res:organizations}", "/organizations/{res:admin_acl}", false},
		{"/organizations/{res:organizations}", "/organizations/anything", false},
		{"/organizations/{id}", "/organizations/{res:admin_acl}", false},
		{"/organizations/{id}", "/organizations/{id:1}", true},
		{"/organizations/{id}", "/organizations/1", true},
	} {
		if got := routing.MatchPath(tc.pattern, tc.path); got != tc.want {
			t.Errorf("%s with %s: want %v, got %v", tc.pattern, tc.path, tc.want, got)
		}
	}
}
