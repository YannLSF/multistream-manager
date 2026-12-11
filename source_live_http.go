package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	sourceLiveMaxReaders   = 4
	sourceLiveIdleTimeout  = 15 * time.Second
	sourceLiveWriteTimeout = 5 * time.Second
)

type sourceLiveServer struct {
	app    *App
	ctx    context.Context
	cancel context.CancelFunc

	mu     sync.Mutex
	wg     sync.WaitGroup
	active int
	closed bool
}

func newSourceLiveServer(
	app *App,
	parent context.Context,
) *sourceLiveServer {
	ctx, cancel := context.WithCancel(parent)

	return &sourceLiveServer{
		app:    app,
		ctx:    ctx,
		cancel: cancel,
	}
}

func (s *sourceLiveServer) acquire() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed ||
		s.ctx.Err() != nil ||
		s.active >= sourceLiveMaxReaders {
		return false
	}

	s.active++
	s.wg.Add(1)

	return true
}

func (s *sourceLiveServer) release() {
	s.mu.Lock()
	s.active--
	s.mu.Unlock()

	s.wg.Done()
}

func (s *sourceLiveServer) close() {
	s.mu.Lock()
	s.closed = true
	s.cancel()
	s.mu.Unlock()

	s.wg.Wait()
}

func sourceLiveNoCache(w http.ResponseWriter) {
	w.Header().Set(
		"Cache-Control",
		"no-store, no-cache, must-revalidate, max-age=0",
	)
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
	w.Header().Set("X-Accel-Buffering", "no")
}

func parseSourceLiveRequest(
	r *http.Request,
) (sourceLiveRequest, error) {
	q := r.URL.Query()

	req := sourceLiveRequest{
		SourceID: strings.TrimSpace(
			q.Get("source_id"),
		),
	}

	if req.SourceID == "" {
		return req, fmt.Errorf("source_id is required")
	}

	video, err := strconv.Atoi(q.Get("video_track"))

	if err != nil || video < 0 {
		return req, fmt.Errorf("invalid video_track")
	}

	audio, err := strconv.Atoi(q.Get("audio_track"))

	if err != nil || audio < -1 {
		return req, fmt.Errorf("invalid audio_track")
	}

	req.VideoTrack = video
	req.AudioTrack = audio

	return req, nil
}

func (s *sourceLiveServer) serveHTTP(
	w http.ResponseWriter,
	r *http.Request,
) {
	sourceLiveNoCache(w)

	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		methodNotAllowed(w)
		return
	}

	req, err := parseSourceLiveRequest(r)

	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.serveSelection(w, r, req)
}

func (s *sourceLiveServer) serveSelection(
	w http.ResponseWriter,
	r *http.Request,
	req sourceLiveRequest,
) {
	sourceLiveNoCache(w)

	if r.Context().Err() != nil {
		return
	}

	args, err := s.app.sourceLiveInput(req)

	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}

	if !s.acquire() {
		writeError(
			w,
			http.StatusTooManyRequests,
			"live preview capacity unavailable",
		)
		return
	}

	defer s.release()

	controller := http.NewResponseController(w)

	if err := controller.SetWriteDeadline(
		time.Time{},
	); err != nil {
		writeError(
			w,
			http.StatusInternalServerError,
			"streaming response unavailable",
		)
		return
	}

	defer controller.SetWriteDeadline(time.Time{})

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	stopParent := context.AfterFunc(s.ctx, cancel)
	defer stopParent()

	cmd := newChildCommandContext(
		ctx,
		s.app.settings.FFmpegBin,
		args...,
	)

	cmd.WaitDelay = 2 * time.Second

	// FFmpeg diagnostics can contain the real input URL.
	// Never return raw stderr to a live HTTP client.
	cmd.Stderr = io.Discard

	stdout, err := cmd.StdoutPipe()

	if err != nil {
		writeError(
			w,
			http.StatusBadGateway,
			"cannot prepare live stream",
		)
		return
	}

	defer stdout.Close()

	if err := cmd.Start(); err != nil {
		writeError(
			w,
			http.StatusBadGateway,
			"cannot start live stream",
		)
		return
	}

	untrack := s.app.sourceLiveProcesses.track(
		cmd.Process.Pid,
	)

	defer func() {
		cancel()
		_ = stdout.Close()
		_ = cmd.Wait()
		untrack()
	}()

	watchdog := time.AfterFunc(
		sourceLiveIdleTimeout,
		cancel,
	)

	defer watchdog.Stop()

	// Wait for an actual FLV header before returning HTTP 200.
	// This prevents a failed FFmpeg startup from looking
	// like a valid media stream.
	header := make([]byte, 13)

	if _, err := io.ReadFull(
		stdout,
		header,
	); err != nil ||
		string(header[:3]) != "FLV" ||
		header[3] != 1 {

		if r.Context().Err() == nil && s.ctx.Err() == nil {
			writeError(
				w,
				http.StatusBadGateway,
				"live stream unavailable",
			)
		}

		return
	}

	watchdog.Reset(sourceLiveIdleTimeout)

	w.Header().Set(
		"Content-Type",
		"video/x-flv",
	)

	writeChunk := func(p []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}

		if err := controller.SetWriteDeadline(
			time.Now().Add(sourceLiveWriteTimeout),
		); err != nil {
			return err
		}

		if _, err := w.Write(p); err != nil {
			return err
		}

		if err := controller.Flush(); err != nil {
			return err
		}

		// The write deadline applies only to a write,
		// not to the interval before the next packet.
		return controller.SetWriteDeadline(time.Time{})
	}

	if err := writeChunk(header); err != nil {
		return
	}

	buf := make([]byte, 32*1024)

	for {
		n, readErr := stdout.Read(buf)

		if n > 0 {
			watchdog.Reset(sourceLiveIdleTimeout)

			if err := writeChunk(buf[:n]); err != nil {
				return
			}
		}

		if readErr != nil {
			return
		}
	}
}
