package main

import "net/http"

// sourceLivePrivatePage is registered behind authMiddleware.
// Only the exact private player page may be framed by the
// Manager's own origin. Other private pages retain DENY.
func sourceLivePrivatePage(
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			sourceLiveNoCache(w)

			if r.URL.Path != "/live.html" ||
				r.URL.EscapedPath() != "/live.html" {
				http.NotFound(w, r)
				return
			}

			if r.Method != http.MethodGet &&
				r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				methodNotAllowed(w)
				return
			}

			w.Header().Set(
				"X-Frame-Options",
				"SAMEORIGIN",
			)

			w.Header().Set(
				"Content-Security-Policy",
				"frame-ancestors 'self'",
			)

			next.ServeHTTP(w, r)
		},
	)
}
