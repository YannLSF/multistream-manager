package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSourceLivePrivatePageSecurity(t *testing.T) {
	assets, err := fs.Sub(webFS, "web")

	if err != nil {
		t.Fatal(err)
	}

	app := testLiveApp()

	const session = "private-player-test-session"

	app.auth = &AuthManager{
		enabled: true,
		sessions: map[string]authSession{
			session: {
				ExpiresAt: time.Now().Add(time.Hour),
			},
		},
	}

	files := http.FileServer(http.FS(assets))

	mux := http.NewServeMux()

	mux.Handle(
		"/live.html",
		sourceLivePrivatePage(files),
	)

	mux.Handle("/", files)

	handler := loggingMiddleware(
		app.authMiddleware(mux),
	)

	tests := []struct {
		name   string
		method string
		path   string
		auth   bool
		status int
		frame  string
	}{
		{
			"anonymous player",
			"GET", "/live.html", false,
			303, "DENY",
		},
		{
			"authenticated player",
			"GET", "/live.html", true,
			200, "SAMEORIGIN",
		},
		{
			"authenticated embedded player",
			"GET", "/live.html?embed=1&muted=1", true,
			200, "SAMEORIGIN",
		},
		{
			"head request",
			"HEAD", "/live.html", true,
			200, "SAMEORIGIN",
		},
		{
			"invalid method",
			"POST", "/live.html", true,
			405, "DENY",
		},
		{
			"private dashboard",
			"GET", "/", true,
			200, "DENY",
		},
		{
			"private player script",
			"GET", "/live.js", true,
			200, "DENY",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(
				tc.method,
				tc.path,
				nil,
			)

			if tc.auth {
				r.AddCookie(&http.Cookie{
					Name:  sessionCookieName,
					Value: session,
				})
			}

			w := httptest.NewRecorder()

			handler.ServeHTTP(w, r)

			if w.Code != tc.status {
				t.Fatalf(
					"HTTP %d, expected %d",
					w.Code,
					tc.status,
				)
			}

			if got := w.Header().Get(
				"X-Frame-Options",
			); got != tc.frame {
				t.Fatalf(
					"frame policy %q, expected %q",
					got,
					tc.frame,
				)
			}

			if tc.frame == "SAMEORIGIN" {
				if !strings.Contains(
					w.Header().Get("Content-Security-Policy"),
					"frame-ancestors 'self'",
				) {
					t.Fatal("missing same-origin CSP")
				}

				if !strings.Contains(
					w.Header().Get("Cache-Control"),
					"no-store",
				) {
					t.Fatal("missing no-store")
				}
			}
		})
	}
}
