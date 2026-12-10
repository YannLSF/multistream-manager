package main

import (
	"context"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func testSourceLivePublicHandler(
	t *testing.T,
	app *App,
	store *sourceLiveLinkStore,
	streams *sourceLiveServer,
) http.Handler {
	t.Helper()

	assets, err := fs.Sub(webFS, "web")
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()

	registerSourceLiveLinksAPI(mux, app, store)

	mux.HandleFunc(
		"/api/source-live/stream",
		streams.serveHTTP,
	)

	mux.Handle("/", http.FileServer(http.FS(assets)))

	public := &sourceLivePublic{
		store:   store,
		streams: streams,
		assets:  assets,
	}

	return loggingMiddleware(
		public.wrap(app.authMiddleware(mux)),
	)
}

func testPublicRequest(
	handler http.Handler,
	method, path string,
) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()

	r := httptest.NewRequest(method, path, nil)

	handler.ServeHTTP(w, r)

	return w
}

func TestSourceLivePublicPage(t *testing.T) {
	store, link := testSourceLiveSessionStore(t)

	app := testLiveApp()
	app.auth = &AuthManager{enabled: true}

	streams := newSourceLiveServer(
		app,
		context.Background(),
	)
	defer streams.close()

	handler := testSourceLivePublicHandler(
		t, app, store, streams,
	)

	path := "/live/" + link.Token

	w := testPublicRequest(
		handler,
		http.MethodGet,
		path+"?audio_track=-1&debug=1",
	)

	if w.Code != http.StatusOK {
		t.Fatal("public page inaccessible", w.Code)
	}

	for _, expected := range []string{
		`data-public="1"`,
		`data-has-audio="1"`,
		`src="/live/assets/live.js"`,
		`src="/live/assets/mpegts.js"`,
	} {
		if !strings.Contains(
			w.Body.String(),
			expected,
		) {
			t.Fatal("missing player attribute", expected)
		}
	}

	for _, secret := range []string{
		"private-test-key",
		link.Token,
		"source_id=",
	} {
		if strings.Contains(w.Body.String(), secret) {
			t.Fatal("private data exposed")
		}
	}

	if w.Header().Get("X-Frame-Options") != "" {
		t.Fatal("public page cannot be embedded")
	}

	if w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("missing referrer protection")
	}

	if !strings.Contains(
		w.Header().Get("Cache-Control"),
		"no-store",
	) {
		t.Fatal("missing no-store header")
	}

	if w.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("missing content security policy")
	}

	if w.Header().Get("Set-Cookie") != "" {
		t.Fatal("public page unexpectedly sets a cookie")
	}

	if store.activeSessionCount() != 0 {
		t.Fatal("loading HTML started a stream")
	}
}

func TestSourceLivePublicSilentPage(t *testing.T) {
	store, _ := testSourceLiveSessionStore(t)

	link, err := store.create(sourceLiveRequest{
		SourceID:   "primary",
		VideoTrack: 0,
		AudioTrack: -1,
	})
	if err != nil {
		t.Fatal(err)
	}

	app := testLiveApp()
	app.auth = &AuthManager{enabled: true}

	streams := newSourceLiveServer(
		app,
		context.Background(),
	)
	defer streams.close()

	handler := testSourceLivePublicHandler(
		t, app, store, streams,
	)

	w := testPublicRequest(
		handler,
		http.MethodGet,
		"/live/"+link.Token+"?audio_track=0",
	)

	if w.Code != http.StatusOK ||
		!strings.Contains(
			w.Body.String(),
			`data-has-audio="0"`,
		) {
		t.Fatal("silent link selection overridden")
	}
}

func TestSourceLivePublicAssets(t *testing.T) {
	store, _ := testSourceLiveSessionStore(t)

	app := testLiveApp()
	app.auth = &AuthManager{enabled: true}

	streams := newSourceLiveServer(
		app,
		context.Background(),
	)
	defer streams.close()

	handler := testSourceLivePublicHandler(
		t, app, store, streams,
	)

	for _, name := range []string{
		"live.js",
		"mpegts.js",
		"mpegts.js.LICENSE.txt",
	} {
		w := testPublicRequest(
			handler,
			http.MethodGet,
			"/live/assets/"+name,
		)

		expected, err := fs.ReadFile(
			webFS,
			"web/"+name,
		)

		if err != nil {
			t.Fatal(err)
		}

		if w.Code != http.StatusOK ||
			w.Body.String() != string(expected) {
			t.Fatal("invalid public asset", name)
		}
	}
}

func TestSourceLivePublicAuthenticationIsolation(
	t *testing.T,
) {
	store, link := testSourceLiveSessionStore(t)

	app := testLiveApp()
	app.auth = &AuthManager{enabled: true}

	streams := newSourceLiveServer(
		app,
		context.Background(),
	)
	defer streams.close()

	handler := testSourceLivePublicHandler(
		t, app, store, streams,
	)

	for _, tc := range []struct {
		method string
		path   string
		status int
	}{
		{"GET", "/api/source-live/links", 401},
		{"POST", "/api/source-live/links", 401},
		{"GET", "/api/source-live/stream" + testLiveQuery, 401},
		{"GET", "/api/config/export", 401},
		{"GET", "/live.html", 303},
		{"GET", "/live.js", 303},
		{"GET", "/index.html", 303},
		{"GET", "/live/assets/index.html", 404},
		{"GET", "/live/assets/../index.html", 404},
		{"GET", "/live/../api/source-live/links", 404},
		{"GET", "/live/%2e%2e/api/source-live/links", 404},
		{"GET", "/live/" + link.Token + "/extra", 404},
		{"GET", "/live/invalid", 404},
		{"GET", "/live/invalid/stream.flv", 404},
		{"POST", "/live/" + link.Token, 405},
		{"DELETE", "/live/" + link.Token, 405},
	} {
		w := testPublicRequest(
			handler,
			tc.method,
			tc.path,
		)

		if w.Code != tc.status {
			t.Fatalf(
				"%s %s: got %d, want %d",
				tc.method,
				tc.path,
				w.Code,
				tc.status,
			)
		}

		if w.Header().Get("X-Frame-Options") != "DENY" {
			t.Fatal("frame protection unexpectedly removed")
		}
	}

	if _, ok := store.lookup(link.Token); !ok {
		t.Fatal("public request modified link store")
	}
}

func TestSourceLivePublicSelectionIsolation(t *testing.T) {
	store, _ := testSourceLiveSessionStore(t)

	// A persisted link may become invalid if the source
	// no longer publishes the originally selected track.
	link, err := store.create(sourceLiveRequest{
		SourceID:   "primary",
		VideoTrack: 99,
		AudioTrack: 0,
	})
	if err != nil {
		t.Fatal(err)
	}

	app := testLiveApp()
	app.auth = &AuthManager{enabled: true}

	streams := newSourceLiveServer(
		app,
		context.Background(),
	)
	defer streams.close()

	handler := testSourceLivePublicHandler(
		t, app, store, streams,
	)

	w := testPublicRequest(
		handler,
		http.MethodGet,
		"/live/"+link.Token+"/stream.flv"+
			"?source_id=primary&video_track=0&audio_track=-1",
	)

	if w.Code != http.StatusConflict {
		t.Fatal("stored selection overridden", w.Code)
	}

	if store.activeSessionCount() != 0 {
		t.Fatal("failed selection leaked a session")
	}
}

func TestSourceLivePublicSharedCapacity(t *testing.T) {
	store, link := testSourceLiveSessionStore(t)

	app := testLiveApp()

	streams := newSourceLiveServer(
		app,
		context.Background(),
	)
	defer streams.close()

	for i := 0; i < sourceLiveMaxReaders; i++ {
		if !streams.acquire() {
			t.Fatal("cannot reserve reader")
		}

		defer streams.release()
	}

	handler := testSourceLivePublicHandler(
		t, app, store, streams,
	)

	for _, path := range []string{
		"/api/source-live/stream" + testLiveQuery,
		"/live/" + link.Token + "/stream.flv",
	} {
		w := testPublicRequest(
			handler,
			http.MethodGet,
			path,
		)

		if w.Code != http.StatusTooManyRequests {
			t.Fatal("shared reader limit bypassed", w.Code)
		}
	}

	if store.activeSessionCount() != 0 {
		t.Fatal("capacity rejection leaked a session")
	}
}

func TestSourceLivePublicRevokedLink(t *testing.T) {
	store, link := testSourceLiveSessionStore(t)

	removed, err := store.revoke(link.Token)

	if err != nil || !removed {
		t.Fatal("revocation failed", err)
	}

	app := testLiveApp()

	streams := newSourceLiveServer(
		app,
		context.Background(),
	)
	defer streams.close()

	handler := testSourceLivePublicHandler(
		t, app, store, streams,
	)

	for _, suffix := range []string{"", "/stream.flv"} {
		w := testPublicRequest(
			handler,
			http.MethodGet,
			"/live/"+link.Token+suffix,
		)

		if w.Code != http.StatusNotFound {
			t.Fatal("revoked public link accepted")
		}
	}
}

func TestSourceLivePublicUnavailableStore(t *testing.T) {
	app := testLiveApp()

	streams := newSourceLiveServer(
		app,
		context.Background(),
	)
	defer streams.close()

	handler := testSourceLivePublicHandler(
		t, app, nil, streams,
	)

	token, err := newSourceLiveToken()
	if err != nil {
		t.Fatal(err)
	}

	w := testPublicRequest(
		handler,
		http.MethodGet,
		"/live/"+token,
	)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatal("unexpected unavailable-store status", w.Code)
	}

	// Sharing failure must not disable private routes.
	w = testPublicRequest(
		handler,
		http.MethodGet,
		"/live.html",
	)

	if w.Code != http.StatusOK {
		t.Fatal("private player disabled")
	}
}

func TestSourceLivePublicLogRedaction(t *testing.T) {
	token, err := newSourceLiveToken()
	if err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{
		"/live/" + token,
		"/live/" + token + "/stream.flv",
		"/live/" + token + "/extra",
		"/other/" + token,
		"/api/source-live/links/" + token,
	} {
		if strings.Contains(
			sourceLiveLogPath(path),
			token,
		) {
			t.Fatal("public token leaked in log")
		}
	}
}

func TestSourceLivePublicProcessRevocation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix process fixture")
	}

	store, first := testSourceLiveSessionStore(t)

	second, err := store.create(first.Selection)
	if err != nil {
		t.Fatal(err)
	}

	app := testLiveApp()
	app.auth = &AuthManager{enabled: true}

	fake := filepath.Join(
		t.TempDir(),
		"fake-ffmpeg",
	)

	script := "#!/bin/sh\n" +
		"printf 'FLV\\001\\005\\000\\000\\000\\011\\000\\000\\000\\000'\n" +
		"exec sleep 60\n"

	if err := os.WriteFile(
		fake,
		[]byte(script),
		0700,
	); err != nil {
		t.Fatal(err)
	}

	app.settings.FFmpegBin = fake

	streams := newSourceLiveServer(
		app,
		context.Background(),
	)

	handler := testSourceLivePublicHandler(
		t, app, store, streams,
	)

	server := httptest.NewServer(handler)

	defer server.Close()
	defer streams.close()

	client := &http.Client{
		Timeout: 10 * time.Second,
	}

	open := func(token string) *http.Response {
		t.Helper()

		resp, err := client.Get(
			server.URL +
				"/live/" + token +
				"/stream.flv",
		)

		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			resp.Body.Close()
		})

		if resp.StatusCode != http.StatusOK {
			t.Fatal("public stream failed", resp.StatusCode)
		}

		header := make([]byte, 13)

		if _, err := io.ReadFull(
			resp.Body,
			header,
		); err != nil {
			t.Fatal(err)
		}

		if string(header[:3]) != "FLV" {
			t.Fatal("invalid stream header")
		}

		return resp
	}

	respA := open(first.Token)
	defer respA.Body.Close()

	respB := open(second.Token)
	defer respB.Body.Close()

	if store.activeSessionCount() != 2 {
		t.Fatal("expected two registered sessions")
	}

	removed, err := store.revoke(first.Token)

	if err != nil || !removed {
		t.Fatal("revocation failed", err)
	}

	var buf [1]byte

	if _, err := respA.Body.Read(buf[:]); err != io.EOF {
		t.Fatal("revoked stream did not terminate", err)
	}

	deadline := time.Now().Add(5 * time.Second)

	for {
		streams.mu.Lock()
		active := streams.active
		streams.mu.Unlock()

		if active == 1 {
			break
		}

		if time.Now().After(deadline) {
			t.Fatal("revoked FFmpeg process not released")
		}

		time.Sleep(25 * time.Millisecond)
	}

	if store.activeSessionCount() != 1 {
		t.Fatal("unrelated session incorrectly cancelled")
	}

	if _, ok := store.lookup(second.Token); !ok {
		t.Fatal("unrelated link removed")
	}

	respB.Body.Close()
}
