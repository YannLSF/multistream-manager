package main

import "context"

type sourceLiveLinkSession struct {
	cancel context.CancelFunc
}

// beginSession validates the link and registers its
// cancellation context under the lock used by revoke.
func (s *sourceLiveLinkStore) beginSession(
	parent context.Context,
	token string,
) (
	sourceLiveLink,
	context.Context,
	func(),
	bool,
) {
	if !validSourceLiveToken(token) {
		return sourceLiveLink{}, nil, nil, false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if parent.Err() != nil {
		return sourceLiveLink{}, nil, nil, false
	}

	link, ok := s.links[token]

	if !ok {
		return sourceLiveLink{}, nil, nil, false
	}

	ctx, cancel := context.WithCancel(parent)

	session := &sourceLiveLinkSession{
		cancel: cancel,
	}

	if s.sessions == nil {
		s.sessions = make(
			map[string]map[*sourceLiveLinkSession]struct{},
		)
	}

	if s.sessions[token] == nil {
		s.sessions[token] = make(
			map[*sourceLiveLinkSession]struct{},
		)
	}

	s.sessions[token][session] = struct{}{}

	release := func() {
		cancel()

		s.mu.Lock()
		defer s.mu.Unlock()

		delete(s.sessions[token], session)

		if len(s.sessions[token]) == 0 {
			delete(s.sessions, token)
		}
	}

	return link, ctx, release, true
}

// cancelLinkSessionsLocked must be called with s.mu held.
// Persistent revocation has already succeeded.
func (s *sourceLiveLinkStore) cancelLinkSessionsLocked(
	token string,
) {
	sessions := s.sessions[token]

	delete(s.sessions, token)

	for session := range sessions {
		session.cancel()
	}
}

func (s *sourceLiveLinkStore) activeSessionCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	count := 0

	for _, sessions := range s.sessions {
		count += len(sessions)
	}

	return count
}
