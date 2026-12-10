package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	sourceLiveTokenBytes  = 32
	sourceLiveMaxLinks    = 128
	sourceLiveLinksLimit  = 1 << 20
	sourceLiveLinksSchema = 1
)

var errSourceLiveLinkCapacity = errors.New(
	"live link limit reached",
)

type sourceLiveLink struct {
	Token     string            `json:"token"`
	Selection sourceLiveRequest `json:"selection"`
	CreatedAt time.Time         `json:"created_at"`
}

type sourceLiveLinksFile struct {
	Version int              `json:"version"`
	Links   []sourceLiveLink `json:"links"`
}

type sourceLiveLinkStore struct {
	sessions map[string]map[*sourceLiveLinkSession]struct{}
	mu       sync.Mutex
	path     string
	links    map[string]sourceLiveLink
}

func validSourceLiveToken(token string) bool {
	if len(token) != 43 {
		return false
	}

	raw, err := base64.RawURLEncoding.DecodeString(token)

	return err == nil &&
		len(raw) == sourceLiveTokenBytes &&
		base64.RawURLEncoding.EncodeToString(raw) == token
}

func newSourceLiveToken() (string, error) {
	raw := make([]byte, sourceLiveTokenBytes)

	if _, err := rand.Read(raw); err != nil {
		return "", err
	}

	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func validateSourceLiveSelection(
	req sourceLiveRequest,
) error {
	if req.SourceID == "" ||
		len(req.SourceID) > 1024 ||
		strings.TrimSpace(req.SourceID) != req.SourceID ||
		strings.ContainsAny(req.SourceID, "\x00\r\n") {
		return fmt.Errorf("invalid source identifier")
	}

	if req.VideoTrack < 0 || req.AudioTrack < -1 {
		return fmt.Errorf("invalid track selection")
	}

	return nil
}

func openSourceLiveLinkStore(
	dataDir string,
) (*sourceLiveLinkStore, error) {
	s := &sourceLiveLinkStore{
		path:  filepath.Join(dataDir, "live-links.json"),
		links: make(map[string]sourceLiveLink),
	}

	f, err := os.Open(s.path)

	if os.IsNotExist(err) {
		return s, nil
	}

	if err != nil {
		return nil, err
	}

	defer f.Close()

	data, err := io.ReadAll(
		io.LimitReader(f, sourceLiveLinksLimit+1),
	)

	if err != nil {
		return nil, err
	}

	if len(data) > sourceLiveLinksLimit {
		return nil, fmt.Errorf("live links file too large")
	}

	var stored sourceLiveLinksFile

	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("invalid live links file")
	}

	if stored.Version != sourceLiveLinksSchema ||
		stored.Links == nil ||
		len(stored.Links) > sourceLiveMaxLinks {
		return nil, fmt.Errorf("invalid live links schema")
	}

	for _, link := range stored.Links {
		if !validSourceLiveToken(link.Token) ||
			link.CreatedAt.IsZero() {
			return nil, fmt.Errorf("invalid stored live link")
		}

		if err := validateSourceLiveSelection(
			link.Selection,
		); err != nil {
			return nil, err
		}

		if _, exists := s.links[link.Token]; exists {
			return nil, fmt.Errorf("duplicate live link")
		}

		s.links[link.Token] = link
	}

	return s, nil
}

func sortedSourceLiveLinks(
	links map[string]sourceLiveLink,
) []sourceLiveLink {
	out := make([]sourceLiveLink, 0, len(links))

	for _, link := range links {
		out = append(out, link)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].Token < out[j].Token
		}

		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})

	return out
}

func cloneSourceLiveLinks(
	links map[string]sourceLiveLink,
) map[string]sourceLiveLink {
	out := make(map[string]sourceLiveLink, len(links))

	for token, link := range links {
		out[token] = link
	}

	return out
}

// saveLocked writes a replacement file before the
// in-memory store is updated.
func (s *sourceLiveLinkStore) saveLocked(
	links map[string]sourceLiveLink,
) error {
	stored := sourceLiveLinksFile{
		Version: sourceLiveLinksSchema,
		Links:   sortedSourceLiveLinks(links),
	}

	data, err := json.MarshalIndent(stored, "", "  ")

	if err != nil {
		return err
	}

	data = append(data, '\n')

	if len(data) > sourceLiveLinksLimit {
		return fmt.Errorf("live links file too large")
	}

	f, err := os.CreateTemp(
		filepath.Dir(s.path),
		".live-links-*.tmp",
	)

	if err != nil {
		return err
	}

	name := f.Name()

	defer os.Remove(name)
	defer f.Close()

	if _, err := f.Write(data); err != nil {
		return err
	}

	if err := f.Sync(); err != nil {
		return err
	}

	if err := f.Close(); err != nil {
		return err
	}

	return os.Rename(name, s.path)
}

func (s *sourceLiveLinkStore) create(
	req sourceLiveRequest,
) (sourceLiveLink, error) {
	if err := validateSourceLiveSelection(req); err != nil {
		return sourceLiveLink{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.links) >= sourceLiveMaxLinks {
		return sourceLiveLink{}, errSourceLiveLinkCapacity
	}

	token, err := newSourceLiveToken()

	if err != nil {
		return sourceLiveLink{}, err
	}

	if _, exists := s.links[token]; exists {
		return sourceLiveLink{}, fmt.Errorf("live token collision")
	}

	link := sourceLiveLink{
		Token:     token,
		Selection: req,
		CreatedAt: time.Now().UTC(),
	}

	next := cloneSourceLiveLinks(s.links)
	next[token] = link

	if err := s.saveLocked(next); err != nil {
		return sourceLiveLink{}, err
	}

	s.links = next

	return link, nil
}

func (s *sourceLiveLinkStore) lookup(
	token string,
) (sourceLiveLink, bool) {
	if !validSourceLiveToken(token) {
		return sourceLiveLink{}, false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	link, ok := s.links[token]

	return link, ok
}

func (s *sourceLiveLinkStore) list() []sourceLiveLink {
	s.mu.Lock()
	defer s.mu.Unlock()

	return sortedSourceLiveLinks(s.links)
}

func (s *sourceLiveLinkStore) revoke(
	token string,
) (bool, error) {
	if !validSourceLiveToken(token) {
		return false, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.links[token]; !exists {
		return false, nil
	}

	next := cloneSourceLiveLinks(s.links)
	delete(next, token)

	if err := s.saveLocked(next); err != nil {
		return false, err
	}

	s.links = next
	s.cancelLinkSessionsLocked(token)

	return true, nil
}
