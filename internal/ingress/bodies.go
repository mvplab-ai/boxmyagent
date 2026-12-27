// Package ingress bounds the request data buffered by the two API services.
package ingress

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
)

const (
	maxBody = 64 << 20
	total   = 256 << 20
)

// LimitBodies reserves payload space through request processing. Handlers
// still verify the credential under their own storage transaction. A bare or
// ambiguous credential must not trigger a large read before that check.
func LimitBodies(next http.Handler) http.Handler {
	var reserved atomic.Int64
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil || r.Body == http.NoBody {
			next.ServeHTTP(w, r)
			return
		}
		reject := func(code int, reason string) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.WriteHeader(code)
			io.WriteString(w, `{"error":{"code":"`+reason+`","message":"request not admitted"}}`)
		}
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || strings.TrimSpace(token) == "" || len(r.Header.Values("Authorization")) != 1 {
			reject(http.StatusUnauthorized, "unauthorized")
			return
		}
		n := r.ContentLength
		if n > maxBody {
			reject(http.StatusRequestEntityTooLarge, "body_limit")
			return
		}
		if n <= 0 {
			n = maxBody
		}
		// The transport enforces declared lengths. For chunked bodies the whole
		// per-request allowance is reserved until the request finishes.
		n = max(n, 16<<10)
		defer reserved.Add(-n)
		if reserved.Add(n) > total {
			w.Header().Set("Retry-After", "1")
			reject(http.StatusTooManyRequests, "capacity")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, n)
		next.ServeHTTP(w, r)
	})
}
