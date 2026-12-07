package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const testLiveQuery = "?source_id=primary&video_track=0&audio_track=0"

func testLiveApp() *App {
	return &App{
		settings: Settings{
			MTXRTMPBase: "rtmp://127.0.0.1:1938",
		},
		sourcePath: "app/private-test-key",
		source: SourceState{
			Online: true,
		},
		tracks: testSourceLiveTracks(),
	}
}

func TestSourceLiveHTTPInvalidRequest(t *testing.T) {
	s := newSourceLiveServer(
		testLiveApp(),
		context.Background(),
	)
	defer s.close()

	tests := []struct {
		method string
		query  string
		status int
	}{
		{"POST", testLiveQuery, 405},
		{"GET", "", 400},
		{"GET", "?source_id=primary", 400},
		{"GET", "?source_id=primary&video_track=x&audio_track=0", 400},
		{"GET", "?source_id=primary&video_track=-1&audio_track=0", 400},
		{"GET", "?source_id=primary&video_track=0&audio_track=-2", 400},
		{"GET", "?source_id=primary&video_track=99&audio_track=0", 409},
		{"GET", "?source_id=primary&video_track=2&audio_track=0", 409},
		{"GET", "?source_id=sources/unknown&video_track=0&audio_track=0", 409},
	}

	for _, tc := range tests {
		r := httptest.NewRequest(
			tc.method,
			"/api/source-live/stream"+tc.query,
			nil,
		)

		w := httptest.NewRecorder()
		s.serveHTTP(w, r)

		if w.Code != tc.status {
			t.Fatalf(
				"%s %s: got %d, want %d",
				tc.method,
				tc.query,
				w.Code,
				tc.status,
			)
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
	}
}

func TestSourceLiveHTTPAuthentication(t *testing.T) {
	app := testLiveApp()

	app.auth = &AuthManager{
		enabled: true,
	}

	s := newSourceLiveServer(
		app,
		context.Background(),
	)

	defer s.close()

	mux := http.NewServeMux()

	mux.HandleFunc(
		"/api/source-live/stream",
		s.serveHTTP,
	)

	handler := app.authMiddleware(mux)

	r := httptest.NewRequest(
		http.MethodGet,
		"/api/source-live/stream"+testLiveQuery,
		nil,
	)

	w := httptest.NewRecorder()

	handler.ServeHTTP(w, r)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf(
			"unauthenticated stream returned %d",
			w.Code,
		)
	}
}

func TestSourceLiveHTTPCapacity(t *testing.T) {
	s := newSourceLiveServer(
		testLiveApp(),
		context.Background(),
	)

	defer s.close()

	for i := 0; i < sourceLiveMaxReaders; i++ {
		if !s.acquire() {
			t.Fatal("unexpected capacity rejection")
		}

		defer s.release()
	}

	r := httptest.NewRequest(
		http.MethodGet,
		"/api/source-live/stream"+testLiveQuery,
		nil,
	)

	w := httptest.NewRecorder()
	s.serveHTTP(w, r)

	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("unexpected status: %d", w.Code)
	}
}

// A small fake FFmpeg emits a valid FLV header and then
// remains alive. It allows testing the process lifecycle
// independently of MediaMTX and the real FFmpeg binary.
func TestSourceLiveHTTPProcessLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix process fixture")
	}

	for _, mode := range []string{
		"disconnect",
		"shutdown",
	} {
		t.Run(mode, func(t *testing.T) {
			app := testLiveApp()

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

			s := newSourceLiveServer(
				app,
				context.Background(),
			)

			server := httptest.NewServer(
				http.HandlerFunc(s.serveHTTP),
			)

			defer server.Close()
			defer s.close()

			client := &http.Client{
				Timeout: 10 * time.Second,
			}

			resp, err := client.Get(
				server.URL + testLiveQuery,
			)

			if err != nil {
				t.Fatal(err)
			}

			defer resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				t.Fatalf(
					"unexpected HTTP status: %d",
					resp.StatusCode,
				)
			}

			if resp.Header.Get("Content-Type") !=
				"video/x-flv" {
				t.Fatal("unexpected content type")
			}

			if resp.Header.Get("X-Accel-Buffering") != "no" {
				t.Fatal("missing buffering header")
			}

			if !strings.Contains(
				resp.Header.Get("Cache-Control"),
				"no-store",
			) {
				t.Fatal("missing no-store header")
			}

			header := make([]byte, 13)

			if _, err := io.ReadFull(
				resp.Body,
				header,
			); err != nil {
				t.Fatal(err)
			}

			if string(header[:3]) != "FLV" {
				t.Fatal("invalid FLV signature")
			}

			if mode == "disconnect" {
				_ = resp.Body.Close()
			} else {
				done := make(chan struct{})

				go func() {
					s.close()
					close(done)
				}()

				select {
				case <-done:
				case <-time.After(7 * time.Second):
					t.Fatal("stream shutdown timed out")
				}
			}

			deadline := time.Now().Add(
				5 * time.Second,
			)

			for time.Now().Before(deadline) {
				s.mu.Lock()
				active := s.active
				s.mu.Unlock()

				if active == 0 {
					return
				}

				time.Sleep(25 * time.Millisecond)
			}

			t.Fatal("live process still active")
		})
	}
}
