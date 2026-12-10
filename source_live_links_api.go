package main

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
)

const sourceLiveLinksAPIPath = "/api/source-live/links"

const sourceLiveLinksRequestLimit = 4096

type sourceLiveLinksAPI struct {
	app   *App
	store *sourceLiveLinkStore
}

func registerSourceLiveLinksAPI(
	mux *http.ServeMux,
	app *App,
	store *sourceLiveLinkStore,
) {
	api := &sourceLiveLinksAPI{
		app:   app,
		store: store,
	}

	mux.HandleFunc(
		sourceLiveLinksAPIPath,
		api.collection,
	)

	mux.HandleFunc(
		sourceLiveLinksAPIPath+"/",
		api.item,
	)
}

// Never record a shared capability token in access logs.
func sourceLiveLogPath(path string) string {
	if strings.Contains(path, "/live/") {
		return "/live/[redacted]"
	}

	if strings.HasPrefix(
		path,
		sourceLiveLinksAPIPath+"/",
	) {
		return sourceLiveLinksAPIPath + "/[redacted]"
	}

	for _, segment := range strings.Split(path, "/") {
		if validSourceLiveToken(segment) {
			return "[redacted capability path]"
		}
	}

	return path
}

func decodeSourceLiveLinkRequest(
	w http.ResponseWriter,
	r *http.Request,
) (sourceLiveRequest, int, error) {
	var req sourceLiveRequest

	contentType, _, err := mime.ParseMediaType(
		r.Header.Get("Content-Type"),
	)

	if err != nil || contentType != "application/json" {
		return req,
			http.StatusUnsupportedMediaType,
			errors.New("application/json required")
	}

	r.Body = http.MaxBytesReader(
		w,
		r.Body,
		sourceLiveLinksRequestLimit,
	)

	defer r.Body.Close()

	// Pointer fields distinguish a missing track selection
	// from an explicitly selected track zero.
	var input struct {
		SourceID   *string `json:"source_id"`
		VideoTrack *int    `json:"video_track"`
		AudioTrack *int    `json:"audio_track"`
	}

	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	decodeError := func(err error) (
		sourceLiveRequest,
		int,
		error,
	) {
		var tooLarge *http.MaxBytesError

		if errors.As(err, &tooLarge) {
			return req,
				http.StatusRequestEntityTooLarge,
				errors.New("request too large")
		}

		return req,
			http.StatusBadRequest,
			errors.New("invalid live link JSON")
	}

	if err := dec.Decode(&input); err != nil {
		return decodeError(err)
	}

	var trailing any

	if err := dec.Decode(&trailing); err != io.EOF {
		return decodeError(err)
	}

	if input.SourceID == nil ||
		input.VideoTrack == nil ||
		input.AudioTrack == nil {
		return req,
			http.StatusBadRequest,
			errors.New("source_id, video_track and audio_track are required")
	}

	req = sourceLiveRequest{
		SourceID:   *input.SourceID,
		VideoTrack: *input.VideoTrack,
		AudioTrack: *input.AudioTrack,
	}

	if err := validateSourceLiveSelection(req); err != nil {
		return req, http.StatusBadRequest, err
	}

	return req, http.StatusOK, nil
}

func (api *sourceLiveLinksAPI) collection(
	w http.ResponseWriter,
	r *http.Request,
) {
	sourceLiveNoCache(w)

	if api.store == nil {
		writeError(
			w,
			http.StatusServiceUnavailable,
			"live link storage unavailable",
		)
		return
	}

	switch r.Method {
	case http.MethodGet:
		writeJSON(
			w,
			http.StatusOK,
			api.store.list(),
		)

	case http.MethodPost:
		api.create(w, r)

	default:
		w.Header().Set("Allow", "GET, POST")
		methodNotAllowed(w)
	}
}

func (api *sourceLiveLinksAPI) create(
	w http.ResponseWriter,
	r *http.Request,
) {
	req, status, err := decodeSourceLiveLinkRequest(w, r)

	if err != nil {
		writeError(w, status, err.Error())
		return
	}

	// Validate against the actual source catalogue.
	// No FFmpeg process is started by this operation.
	if _, err := api.app.sourceLiveInput(req); err != nil {
		writeError(
			w,
			http.StatusConflict,
			err.Error(),
		)
		return
	}

	link, err := api.store.create(req)

	if errors.Is(err, errSourceLiveLinkCapacity) {
		writeError(
			w,
			http.StatusTooManyRequests,
			"live link limit reached",
		)
		return
	}

	if err != nil {
		// Do not return filesystem paths or token values.
		writeError(
			w,
			http.StatusInternalServerError,
			"cannot persist live link",
		)
		return
	}

	writeJSON(w, http.StatusCreated, link)
}

func (api *sourceLiveLinksAPI) item(
	w http.ResponseWriter,
	r *http.Request,
) {
	sourceLiveNoCache(w)

	token := strings.TrimPrefix(
		r.URL.Path,
		sourceLiveLinksAPIPath+"/",
	)

	if !validSourceLiveToken(token) {
		writeError(
			w,
			http.StatusNotFound,
			"live link not found",
		)
		return
	}

	if r.Method != http.MethodDelete {
		w.Header().Set("Allow", "DELETE")
		methodNotAllowed(w)
		return
	}

	if api.store == nil {
		writeError(
			w,
			http.StatusServiceUnavailable,
			"live link storage unavailable",
		)
		return
	}

	removed, err := api.store.revoke(token)

	if err != nil {
		writeError(
			w,
			http.StatusInternalServerError,
			"cannot persist live link revocation",
		)
		return
	}

	if !removed {
		writeError(
			w,
			http.StatusNotFound,
			"live link not found",
		)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
