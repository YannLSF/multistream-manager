package main

import (
	"io/fs"
	"net/http"
	"strings"
)

type sourceLivePublic struct {
	store   *sourceLiveLinkStore
	streams *sourceLiveServer
	assets  fs.FS
}

// Handle the public namespace directly, before the
// authenticated ServeMux. Never allow arbitrary routes
// to bypass authentication through path normalization.
func (p *sourceLivePublic) wrap(
	private http.Handler,
) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path

			if path == "/live" ||
				strings.HasPrefix(path, "/live/") {
				p.serveHTTP(w, r)
				return
			}

			private.ServeHTTP(w, r)
		},
	)
}

func (p *sourceLivePublic) serveHTTP(
	w http.ResponseWriter,
	r *http.Request,
) {
	sourceLiveNoCache(w)

	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		methodNotAllowed(w)
		return
	}

	// All legitimate public paths consist of plain ASCII.
	// Reject alternate escaped representations.
	if r.URL.EscapedPath() != r.URL.Path {
		http.NotFound(w, r)
		return
	}

	switch r.URL.Path {
	case "/live/assets/live.js":
		p.serveAsset(
			w,
			"live.js",
			"application/javascript; charset=utf-8",
		)
		return

	case "/live/assets/mpegts.js":
		p.serveAsset(
			w,
			"mpegts.js",
			"application/javascript; charset=utf-8",
		)
		return

	case "/live/assets/mpegts.js.LICENSE.txt":
		p.serveAsset(
			w,
			"mpegts.js.LICENSE.txt",
			"text/plain; charset=utf-8",
		)
		return
	}

	if !strings.HasPrefix(r.URL.Path, "/live/") {
		http.NotFound(w, r)
		return
	}

	rest := strings.TrimPrefix(r.URL.Path, "/live/")
	parts := strings.Split(rest, "/")

	if len(parts) != 1 &&
		!(len(parts) == 2 && parts[1] == "stream.flv") {
		http.NotFound(w, r)
		return
	}

	token := parts[0]

	if !validSourceLiveToken(token) {
		http.NotFound(w, r)
		return
	}

	if p.store == nil {
		writeError(
			w,
			http.StatusServiceUnavailable,
			"live sharing unavailable",
		)
		return
	}

	if len(parts) == 1 {
		link, ok := p.store.lookup(token)

		if !ok {
			http.NotFound(w, r)
			return
		}

		p.servePage(w, link)
		return
	}

	p.serveStream(w, r, token)
}

func (p *sourceLivePublic) serveAsset(
	w http.ResponseWriter,
	name string,
	contentType string,
) {
	b, err := fs.ReadFile(p.assets, name)

	if err != nil {
		writeError(
			w,
			http.StatusInternalServerError,
			"live player asset unavailable",
		)
		return
	}

	w.Header().Set("Content-Type", contentType)

	_, _ = w.Write(b)
}

func (p *sourceLivePublic) servePage(
	w http.ResponseWriter,
	link sourceLiveLink,
) {
	b, err := fs.ReadFile(p.assets, "live.html")

	if err != nil {
		writeError(
			w,
			http.StatusInternalServerError,
			"live player unavailable",
		)
		return
	}

	page := string(b)

	audio := "0"
	if link.Selection.AudioTrack >= 0 {
		audio = "1"
	}

	const videoMarker = `<video id="liveVideo"`

	if strings.Count(page, videoMarker) != 1 ||
		strings.Count(page, `src="/live.js"`) != 1 ||
		strings.Count(page, `src="/mpegts.js"`) != 1 {
		writeError(
			w,
			http.StatusInternalServerError,
			"invalid live player template",
		)
		return
	}

	page = strings.Replace(
		page,
		videoMarker,
		videoMarker+
			` data-public="1"`+
			` data-has-audio="`+audio+`"`,
		1,
	)

	page = strings.Replace(
		page,
		`src="/live.js"`,
		`src="/live/assets/live.js"`,
		1,
	)

	page = strings.Replace(
		page,
		`src="/mpegts.js"`,
		`src="/live/assets/mpegts.js"`,
		1,
	)

	// Only a valid public player page is embeddable.
	// Keep DENY on private pages and error responses.
	w.Header().Del("X-Frame-Options")

	w.Header().Set(
		"Content-Security-Policy",
		"default-src 'none'; "+
			"script-src 'self'; "+
			"style-src 'unsafe-inline'; "+
			"connect-src 'self'; "+
			"media-src 'self' blob:; "+
			"base-uri 'none'; "+
			"form-action 'none'",
	)

	w.Header().Set(
		"Content-Type",
		"text/html; charset=utf-8",
	)

	_, _ = w.Write([]byte(page))
}

func (p *sourceLivePublic) serveStream(
	w http.ResponseWriter,
	r *http.Request,
	token string,
) {
	link, ctx, release, ok := p.store.beginSession(
		r.Context(),
		token,
	)

	if !ok {
		http.NotFound(w, r)
		return
	}

	defer release()

	// The selection comes exclusively from persistent
	// storage. URL query parameters cannot override it.
	//
	// Revocation cancels ctx, which in turn cancels
	// the shared FFmpeg command.
	p.streams.serveSelection(
		w,
		r.WithContext(ctx),
		link.Selection,
	)
}
