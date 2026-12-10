package main

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
)

func testSourceLiveSessionStore(
	t *testing.T,
) (*sourceLiveLinkStore, sourceLiveLink) {
	t.Helper()

	s, err := openSourceLiveLinkStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	link, err := s.create(sourceLiveRequest{
		SourceID:   "primary",
		VideoTrack: 0,
		AudioTrack: 0,
	})
	if err != nil {
		t.Fatal(err)
	}

	return s, link
}

func TestSourceLiveSessionsRelease(t *testing.T) {
	s, link := testSourceLiveSessionStore(t)

	got, ctx, release, ok := s.beginSession(
		context.Background(),
		link.Token,
	)

	if !ok {
		t.Fatal("cannot create session")
	}
	defer release()

	if got.Selection != link.Selection {
		t.Fatal("incorrect session selection")
	}

	if ctx.Err() != nil {
		t.Fatal("unexpected cancellation")
	}

	if s.activeSessionCount() != 1 {
		t.Fatal("expected one session")
	}

	release()
	release()

	if ctx.Err() != context.Canceled {
		t.Fatal("released context still active")
	}

	if s.activeSessionCount() != 0 {
		t.Fatal("session remains registered")
	}

	if _, ok := s.lookup(link.Token); !ok {
		t.Fatal("session release revoked link")
	}
}

func TestSourceLiveSessionsParentCancellation(
	t *testing.T,
) {
	s, link := testSourceLiveSessionStore(t)

	parent, cancel := context.WithCancel(
		context.Background(),
	)
	defer cancel()

	_, ctx, release, ok := s.beginSession(
		parent,
		link.Token,
	)

	if !ok {
		t.Fatal("cannot create session")
	}
	defer release()

	cancel()

	if ctx.Err() != context.Canceled {
		t.Fatal("parent cancellation not propagated")
	}

	release()

	if s.activeSessionCount() != 0 {
		t.Fatal("session remains registered")
	}

	if _, _, release, ok := s.beginSession(
		parent,
		link.Token,
	); ok {
		release()
		t.Fatal("cancelled parent accepted")
	}
}

func TestSourceLiveSessionsRevocation(t *testing.T) {
	s, first := testSourceLiveSessionStore(t)

	second, err := s.create(sourceLiveRequest{
		SourceID:   "sources/secondary",
		VideoTrack: 0,
		AudioTrack: -1,
	})
	if err != nil {
		t.Fatal(err)
	}

	var contexts []context.Context

	for i := 0; i < 3; i++ {
		_, ctx, release, ok := s.beginSession(
			context.Background(),
			first.Token,
		)
		if !ok {
			t.Fatal("cannot create session")
		}
		defer release()

		contexts = append(contexts, ctx)
	}

	_, other, releaseOther, ok := s.beginSession(
		context.Background(),
		second.Token,
	)
	if !ok {
		t.Fatal("cannot create second-link session")
	}
	defer releaseOther()

	if s.activeSessionCount() != 4 {
		t.Fatal("expected four sessions")
	}

	removed, err := s.revoke(first.Token)
	if err != nil || !removed {
		t.Fatal("revocation failed", err)
	}

	for _, ctx := range contexts {
		if ctx.Err() != context.Canceled {
			t.Fatal("revoked session still active")
		}
	}

	if other.Err() != nil {
		t.Fatal("unrelated session cancelled")
	}

	if s.activeSessionCount() != 1 {
		t.Fatal("incorrect remaining session count")
	}

	if _, _, release, ok := s.beginSession(
		context.Background(),
		first.Token,
	); ok {
		release()
		t.Fatal("revoked link accepted")
	}

	if _, ok := s.lookup(second.Token); !ok {
		t.Fatal("unrelated link removed")
	}

	releaseOther()

	if s.activeSessionCount() != 0 {
		t.Fatal("remaining session not released")
	}
}

func TestSourceLiveSessionsInvalidToken(t *testing.T) {
	s, _ := testSourceLiveSessionStore(t)

	unknown, err := newSourceLiveToken()
	if err != nil {
		t.Fatal(err)
	}

	for _, token := range []string{
		"",
		"invalid",
		"../private",
		unknown,
	} {
		if _, _, release, ok := s.beginSession(
			context.Background(),
			token,
		); ok {
			release()
			t.Fatal("invalid or unknown token accepted")
		}
	}

	if s.activeSessionCount() != 0 {
		t.Fatal("invalid session registered")
	}
}

func TestSourceLiveSessionsRevocationWriteFailure(
	t *testing.T,
) {
	s, link := testSourceLiveSessionStore(t)

	_, ctx, release, ok := s.beginSession(
		context.Background(),
		link.Token,
	)
	if !ok {
		t.Fatal("cannot create session")
	}
	defer release()

	originalPath := s.path

	s.path = filepath.Join(
		t.TempDir(),
		"missing-directory",
		"live-links.json",
	)

	removed, err := s.revoke(link.Token)

	if err == nil || removed {
		t.Fatal("expected persistence failure")
	}

	if ctx.Err() != nil {
		t.Fatal("failed revocation cancelled session")
	}

	if s.activeSessionCount() != 1 {
		t.Fatal("failed revocation modified registry")
	}

	if _, ok := s.lookup(link.Token); !ok {
		t.Fatal("failed revocation removed link")
	}

	s.path = originalPath

	removed, err = s.revoke(link.Token)
	if err != nil || !removed {
		t.Fatal("second revocation failed", err)
	}

	if ctx.Err() != context.Canceled {
		t.Fatal("successful revocation did not cancel session")
	}
}

func TestSourceLiveSessionsConcurrentRevocation(
	t *testing.T,
) {
	s, link := testSourceLiveSessionStore(t)

	// Ensure at least one session exists before
	// concurrent attempts begin.
	_, initial, releaseInitial, ok := s.beginSession(
		context.Background(),
		link.Token,
	)
	if !ok {
		t.Fatal("cannot create initial session")
	}
	defer releaseInitial()

	const count = 64

	var wg sync.WaitGroup

	start := make(chan struct{})
	contexts := make(chan context.Context, count)
	releases := make(chan func(), count)

	for i := 0; i < count; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			<-start

			_, ctx, release, ok := s.beginSession(
				context.Background(),
				link.Token,
			)

			if ok {
				contexts <- ctx
				releases <- release
			}
		}()
	}

	close(start)

	removed, err := s.revoke(link.Token)

	wg.Wait()

	close(contexts)
	close(releases)

	for release := range releases {
		defer release()
	}

	if err != nil || !removed {
		t.Fatal("concurrent revocation failed", err)
	}

	if initial.Err() != context.Canceled {
		t.Fatal("initial session escaped revocation")
	}

	for ctx := range contexts {
		if ctx.Err() != context.Canceled {
			t.Fatal("concurrent session escaped revocation")
		}
	}

	if s.activeSessionCount() != 0 {
		t.Fatal("sessions escaped revocation")
	}

	if _, _, release, ok := s.beginSession(
		context.Background(),
		link.Token,
	); ok {
		release()
		t.Fatal("new session accepted after revocation")
	}
}
