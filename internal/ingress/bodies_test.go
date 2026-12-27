package ingress

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBodyAdmission(t *testing.T) {
	const url = "http://localhost/v1/sandboxes"
	req := func() *http.Request {
		r := httptest.NewRequest("POST", url, strings.NewReader("{}"))
		r.Header.Set("Authorization", "Bearer test")
		return r
	}
	entered := make(chan struct{}, 4)
	goOn := make(chan struct{})
	handler := LimitBodies(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength < 0 {
			entered <- struct{}{}
			<-goOn
		}
		w.WriteHeader(200)
	}))
	call := func(r *http.Request) int { w := httptest.NewRecorder(); handler.ServeHTTP(w, r); return w.Code }
	r := req()
	r.Header.Del("Authorization")
	if call(r) != 401 {
		t.Fatal("unauthenticated")
	}
	r = req()
	r.Header.Add("Authorization", "Bearer second")
	if call(r) != 401 {
		t.Fatal("ambiguous")
	}
	r = req()
	r.ContentLength = maxBody + 1
	if call(r) != 413 {
		t.Fatal("oversize")
	}
	done := make(chan int, 4)
	for range 4 {
		go func() { r := req(); r.ContentLength = -1; done <- call(r) }()
		<-entered
	}
	if call(req()) != 429 {
		t.Fatal("unbounded payloads")
	}
	close(goOn)
	for range 4 {
		if <-done != 200 {
			t.Fatal("reserved request lost")
		}
	}
	if call(req()) != 200 {
		t.Fatal("capacity leaked")
	}
}
