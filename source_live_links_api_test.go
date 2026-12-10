package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

const testSourceLiveLinkJSON = `{
	"source_id": "primary",
	"video_track": 0,
	"audio_track": 0
}`

func testSourceLiveLinksHandler(
	app *App,
	store *sourceLiveLinkStore,
) http.Handler {
	mux := http.NewServeMux()

	registerSourceLiveLinksAPI(mux, app, store)

	return loggingMiddleware(
		app.authMiddleware(mux),
	)
}

func testSourceLiveLinksAPIRequest(
	handler http.Handler,
	method string,
	path string,
	body string,
	contentType string,
) *httptest.ResponseRecorder {
	r := httptest.NewRequest(
		method,
		path,
		strings.NewReader(body),
	)

	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)

	return w
}

func TestSourceLiveLinksAPILifecycle(t *testing.T) {
	store, err := openSourceLiveLinkStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	handler := testSourceLiveLinksHandler(
		testLiveApp(),
		store,
	)

	request := func(
		method, path, body string,
	) *httptest.ResponseRecorder {
		return testSourceLiveLinksAPIRequest(
			handler,
			method,
			path,
			body,
			"application/json",
		)
	}

	w := request(
		http.MethodGet,
		sourceLiveLinksAPIPath,
		"",
	)

	if w.Code != http.StatusOK ||
		strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatal("expected empty list", w.Code)
	}

	w = request(
		http.MethodPost,
		sourceLiveLinksAPIPath,
		testSourceLiveLinkJSON,
	)

	if w.Code != http.StatusCreated {
		t.Fatal("creation failed", w.Code, w.Body.String())
	}

	var link sourceLiveLink

	if err := json.Unmarshal(
		w.Body.Bytes(),
		&link,
	); err != nil {
		t.Fatal(err)
	}

	if !validSourceLiveToken(link.Token) ||
		link.Selection.SourceID != "primary" ||
		link.Selection.VideoTrack != 0 ||
		link.Selection.AudioTrack != 0 {
		t.Fatal("invalid created link")
	}

	if strings.Contains(
		w.Body.String(),
		"private-test-key",
	) {
		t.Fatal("source key leaked")
	}

	if !strings.Contains(
		w.Header().Get("Cache-Control"),
		"no-store",
	) {
		t.Fatal("missing no-store header")
	}

	w = request(
		http.MethodGet,
		sourceLiveLinksAPIPath,
		"",
	)

	var links []sourceLiveLink

	if err := json.Unmarshal(
		w.Body.Bytes(),
		&links,
	); err != nil {
		t.Fatal(err)
	}

	if w.Code != http.StatusOK ||
		len(links) != 1 ||
		links[0].Token != link.Token {
		t.Fatal("invalid link list")
	}

	_, ctx, release, ok := store.beginSession(
		context.Background(),
		link.Token,
	)

	if !ok {
		t.Fatal("cannot create session")
	}
	defer release()

	path := sourceLiveLinksAPIPath + "/" + link.Token

	w = request(
		http.MethodDelete,
		path,
		"",
	)

	if w.Code != http.StatusNoContent {
		t.Fatal("revocation failed", w.Code)
	}

	if ctx.Err() != context.Canceled {
		t.Fatal("revocation did not cancel session")
	}

	if _, ok := store.lookup(link.Token); ok {
		t.Fatal("revoked link remains valid")
	}

	w = request(
		http.MethodDelete,
		path,
		"",
	)

	if w.Code != http.StatusNotFound {
		t.Fatal("revoked link accepted again", w.Code)
	}

	w = request(
		http.MethodGet,
		sourceLiveLinksAPIPath,
		"",
	)

	if w.Code != http.StatusOK ||
		strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatal("expected empty list after revocation")
	}
}

func TestSourceLiveLinksAPIAuthentication(t *testing.T) {
	store, link := testSourceLiveSessionStore(t)

	app := testLiveApp()

	app.auth = &AuthManager{
		enabled: true,
	}

	handler := testSourceLiveLinksHandler(app, store)

	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{
			http.MethodGet,
			sourceLiveLinksAPIPath,
			"",
		},
		{
			http.MethodPost,
			sourceLiveLinksAPIPath,
			testSourceLiveLinkJSON,
		},
		{
			http.MethodDelete,
			sourceLiveLinksAPIPath + "/" + link.Token,
			"",
		},
	} {
		w := testSourceLiveLinksAPIRequest(
			handler,
			tc.method,
			tc.path,
			tc.body,
			"application/json",
		)

		if w.Code != http.StatusUnauthorized {
			t.Fatal("unauthenticated request accepted", w.Code)
		}
	}

	if len(store.list()) != 1 {
		t.Fatal("unauthenticated request modified store")
	}

	if _, ok := store.lookup(link.Token); !ok {
		t.Fatal("unauthenticated revocation succeeded")
	}
}

func TestSourceLiveLinksAPIInvalidRequests(t *testing.T) {
	store, err := openSourceLiveLinkStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	handler := testSourceLiveLinksHandler(
		testLiveApp(),
		store,
	)

	tests := []struct {
		name        string
		body        string
		contentType string
		status      int
	}{
		{
			"missing content type",
			testSourceLiveLinkJSON,
			"",
			415,
		},
		{
			"invalid JSON",
			"{",
			"application/json",
			400,
		},
		{
			"missing audio",
			`{"source_id":"primary","video_track":0}`,
			"application/json",
			400,
		},
		{
			"missing video",
			`{"source_id":"primary","audio_track":0}`,
			"application/json",
			400,
		},
		{
			"unknown field",
			`{"source_id":"primary","video_track":0,"audio_track":0,"extra":true}`,
			"application/json",
			400,
		},
		{
			"trailing JSON",
			testSourceLiveLinkJSON + `{}`,
			"application/json",
			400,
		},
		{
			"negative video",
			`{"source_id":"primary","video_track":-1,"audio_track":0}`,
			"application/json",
			400,
		},
		{
			"invalid audio",
			`{"source_id":"primary","video_track":0,"audio_track":-2}`,
			"application/json",
			400,
		},
		{
			"unknown source",
			`{"source_id":"sources/unknown","video_track":0,"audio_track":0}`,
			"application/json",
			409,
		},
		{
			"raw primary path",
			`{"source_id":"app/private-test-key","video_track":0,"audio_track":0}`,
			"application/json",
			409,
		},
		{
			"unsupported video",
			`{"source_id":"primary","video_track":2,"audio_track":0}`,
			"application/json",
			409,
		},
		{
			"unsupported audio",
			`{"source_id":"primary","video_track":0,"audio_track":2}`,
			"application/json",
			409,
		},
		{
			"missing track",
			`{"source_id":"primary","video_track":99,"audio_track":0}`,
			"application/json",
			409,
		},
		{
			"oversized request",
			strings.Repeat(" ", 5000) + testSourceLiveLinkJSON,
			"application/json",
			413,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := testSourceLiveLinksAPIRequest(
				handler,
				http.MethodPost,
				sourceLiveLinksAPIPath,
				tc.body,
				tc.contentType,
			)

			if w.Code != tc.status {
				t.Fatalf(
					"got %d, want %d: %s",
					w.Code,
					tc.status,
					w.Body.String(),
				)
			}

			if strings.Contains(
				w.Body.String(),
				"private-test-key",
			) {
				t.Fatal("source key leaked")
			}
		})
	}

	if len(store.list()) != 0 {
		t.Fatal("invalid requests modified store")
	}
}

func TestSourceLiveLinksAPIWithoutAudio(t *testing.T) {
	store, err := openSourceLiveLinkStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	handler := testSourceLiveLinksHandler(
		testLiveApp(),
		store,
	)

	w := testSourceLiveLinksAPIRequest(
		handler,
		http.MethodPost,
		sourceLiveLinksAPIPath,
		`{"source_id":"primary","video_track":0,"audio_track":-1}`,
		"application/json",
	)

	if w.Code != http.StatusCreated {
		t.Fatal("silent link creation failed", w.Code)
	}

	links := store.list()

	if len(links) != 1 ||
		links[0].Selection.AudioTrack != -1 {
		t.Fatal("silent selection not preserved")
	}
}

func TestSourceLiveLinksAPIMethods(t *testing.T) {
	store, link := testSourceLiveSessionStore(t)

	handler := testSourceLiveLinksHandler(
		testLiveApp(),
		store,
	)

	for _, tc := range []struct {
		method string
		path   string
		status int
	}{
		{
			http.MethodPut,
			sourceLiveLinksAPIPath,
			405,
		},
		{
			http.MethodGet,
			sourceLiveLinksAPIPath + "/" + link.Token,
			405,
		},
		{
			http.MethodDelete,
			sourceLiveLinksAPIPath + "/invalid",
			404,
		},
		{
			http.MethodDelete,
			sourceLiveLinksAPIPath + "/" + link.Token + "/extra",
			404,
		},
	} {
		w := testSourceLiveLinksAPIRequest(
			handler,
			tc.method,
			tc.path,
			"",
			"",
		)

		if w.Code != tc.status {
			t.Fatal("unexpected status", w.Code, tc.status)
		}
	}

	if len(store.list()) != 1 {
		t.Fatal("invalid methods modified store")
	}
}

func TestSourceLiveLinksAPIUnavailableStore(t *testing.T) {
	handler := testSourceLiveLinksHandler(
		testLiveApp(),
		nil,
	)

	w := testSourceLiveLinksAPIRequest(
		handler,
		http.MethodGet,
		sourceLiveLinksAPIPath,
		"",
		"",
	)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatal("unavailable store accepted", w.Code)
	}
}

func TestSourceLiveLinksAPICapacity(t *testing.T) {
	store, err := openSourceLiveLinkStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// The persistence limit itself is tested separately.
	// Populate memory here to test HTTP error mapping.
	for i := 0; i < sourceLiveMaxLinks; i++ {
		token, err := newSourceLiveToken()
		if err != nil {
			t.Fatal(err)
		}

		store.links[token] = sourceLiveLink{
			Token: token,
		}
	}

	handler := testSourceLiveLinksHandler(
		testLiveApp(),
		store,
	)

	w := testSourceLiveLinksAPIRequest(
		handler,
		http.MethodPost,
		sourceLiveLinksAPIPath,
		testSourceLiveLinkJSON,
		"application/json",
	)

	if w.Code != http.StatusTooManyRequests {
		t.Fatal("unexpected capacity status", w.Code)
	}
}

func TestSourceLiveLinksAPIWriteFailure(t *testing.T) {
	store, link := testSourceLiveSessionStore(t)

	store.path = filepath.Join(
		t.TempDir(),
		"private-missing-directory",
		"live-links.json",
	)

	handler := testSourceLiveLinksHandler(
		testLiveApp(),
		store,
	)

	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{
			http.MethodPost,
			sourceLiveLinksAPIPath,
			testSourceLiveLinkJSON,
		},
		{
			http.MethodDelete,
			sourceLiveLinksAPIPath + "/" + link.Token,
			"",
		},
	} {
		w := testSourceLiveLinksAPIRequest(
			handler,
			tc.method,
			tc.path,
			tc.body,
			"application/json",
		)

		if w.Code != http.StatusInternalServerError {
			t.Fatal("unexpected write failure status", w.Code)
		}

		if strings.Contains(
			w.Body.String(),
			"private-missing-directory",
		) || strings.Contains(
			w.Body.String(),
			link.Token,
		) {
			t.Fatal("private information leaked")
		}
	}

	if len(store.list()) != 1 {
		t.Fatal("failed writes modified store")
	}

	if _, ok := store.lookup(link.Token); !ok {
		t.Fatal("failed revocation removed link")
	}
}

func TestSourceLiveLinksAPILogRedaction(t *testing.T) {
	token, err := newSourceLiveToken()
	if err != nil {
		t.Fatal(err)
	}

	path := sourceLiveLinksAPIPath + "/" + token

	got := sourceLiveLogPath(path)

	if got != sourceLiveLinksAPIPath+"/[redacted]" ||
		strings.Contains(got, token) {
		t.Fatal("token not redacted")
	}

	for _, path := range []string{
		"/api/status",
		"/api/source-live/stream",
		sourceLiveLinksAPIPath,
		"/index.html",
	} {
		if sourceLiveLogPath(path) != path {
			t.Fatal("unrelated log path modified")
		}
	}
}
