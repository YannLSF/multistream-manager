package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSourceLiveLinksTokens(t *testing.T) {
	seen := make(map[string]bool)

	for i := 0; i < 1000; i++ {
		token, err := newSourceLiveToken()

		if err != nil {
			t.Fatal(err)
		}

		if !validSourceLiveToken(token) {
			t.Fatal("invalid generated token")
		}

		if seen[token] {
			t.Fatal("duplicate generated token")
		}

		seen[token] = true
	}

	for _, token := range []string{
		"",
		"primary",
		"../private",
		strings.Repeat("a", 42),
		strings.Repeat("a", 44),
		strings.Repeat("/", 43),
		strings.Repeat("=", 43),
		strings.Repeat("a", 42) + "b",
	} {
		if validSourceLiveToken(token) {
			t.Fatal("invalid token accepted")
		}
	}
}

func TestSourceLiveLinksPersistence(t *testing.T) {
	dir := t.TempDir()

	s, err := openSourceLiveLinkStore(dir)

	if err != nil {
		t.Fatal(err)
	}

	if len(s.list()) != 0 {
		t.Fatal("new store must be empty")
	}

	selections := []sourceLiveRequest{
		{
			SourceID:   "primary",
			VideoTrack: 1,
			AudioTrack: 2,
		},
		{
			SourceID:   "sources/obs-secondary",
			VideoTrack: 0,
			AudioTrack: -1,
		},
	}

	var created []sourceLiveLink

	for _, req := range selections {
		link, err := s.create(req)

		if err != nil {
			t.Fatal(err)
		}

		created = append(created, link)
	}

	if len(s.list()) != 2 {
		t.Fatal("expected two links")
	}

	path := filepath.Join(dir, "live-links.json")

	info, err := os.Stat(path)

	if err != nil {
		t.Fatal(err)
	}

	if runtime.GOOS != "windows" &&
		info.Mode().Perm()&0077 != 0 {
		t.Fatal("live links file is not private")
	}

	reloaded, err := openSourceLiveLinkStore(dir)

	if err != nil {
		t.Fatal(err)
	}

	for _, expected := range created {
		got, ok := reloaded.lookup(expected.Token)

		if !ok ||
			got.Selection != expected.Selection ||
			!got.CreatedAt.Equal(expected.CreatedAt) {
			t.Fatal("persisted link differs")
		}
	}

	removed, err := reloaded.revoke(created[0].Token)

	if err != nil || !removed {
		t.Fatal("cannot revoke link", err)
	}

	if _, ok := reloaded.lookup(created[0].Token); ok {
		t.Fatal("revoked link remains accessible")
	}

	reloaded, err = openSourceLiveLinkStore(dir)

	if err != nil {
		t.Fatal(err)
	}

	if _, ok := reloaded.lookup(created[0].Token); ok {
		t.Fatal("revoked link restored after restart")
	}

	if _, ok := reloaded.lookup(created[1].Token); !ok {
		t.Fatal("unrelated link was removed")
	}

	removed, err = reloaded.revoke(created[1].Token)

	if err != nil || !removed {
		t.Fatal("cannot revoke final link", err)
	}

	reloaded, err = openSourceLiveLinkStore(dir)

	if err != nil || len(reloaded.list()) != 0 {
		t.Fatal("empty store reload failed", err)
	}
}

func TestSourceLiveLinksInvalidSelection(t *testing.T) {
	s, err := openSourceLiveLinkStore(t.TempDir())

	if err != nil {
		t.Fatal(err)
	}

	for _, req := range []sourceLiveRequest{
		{SourceID: "", VideoTrack: 0, AudioTrack: 0},
		{SourceID: " ", VideoTrack: 0, AudioTrack: 0},
		{SourceID: "primary\n", VideoTrack: 0, AudioTrack: 0},
		{SourceID: "primary", VideoTrack: -1, AudioTrack: 0},
		{SourceID: "primary", VideoTrack: 0, AudioTrack: -2},
	} {
		if _, err := s.create(req); err == nil {
			t.Fatal("invalid selection accepted")
		}
	}

	if len(s.list()) != 0 {
		t.Fatal("invalid links were stored")
	}
}

func TestSourceLiveLinksCorruptFile(t *testing.T) {
	for _, data := range []string{
		"",
		"{",
		"null",
		`{"version":99,"links":[]}`,
		`{"version":1,"links":null}`,
		`{"version":1,"links":[{"token":"invalid"}]}`,
	} {
		dir := t.TempDir()

		path := filepath.Join(dir, "live-links.json")

		if err := os.WriteFile(
			path,
			[]byte(data),
			0600,
		); err != nil {
			t.Fatal(err)
		}

		if _, err := openSourceLiveLinkStore(dir); err == nil {
			t.Fatal("corrupt store accepted")
		}

		got, err := os.ReadFile(path)

		if err != nil || string(got) != data {
			t.Fatal("corrupt file was unexpectedly modified")
		}
	}
}

func TestSourceLiveLinksDuplicateToken(t *testing.T) {
	dir := t.TempDir()

	s, err := openSourceLiveLinkStore(dir)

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

	data, err := json.Marshal(sourceLiveLinksFile{
		Version: sourceLiveLinksSchema,
		Links:   []sourceLiveLink{link, link},
	})

	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(
		s.path,
		data,
		0600,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := openSourceLiveLinkStore(dir); err == nil {
		t.Fatal("duplicate persisted token accepted")
	}
}

func TestSourceLiveLinksCapacity(t *testing.T) {
	s, err := openSourceLiveLinkStore(t.TempDir())

	if err != nil {
		t.Fatal(err)
	}

	req := sourceLiveRequest{
		SourceID:   "primary",
		VideoTrack: 0,
		AudioTrack: 0,
	}

	for i := 0; i < sourceLiveMaxLinks; i++ {
		if _, err := s.create(req); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := s.create(req); err == nil {
		t.Fatal("link capacity exceeded")
	}

	if len(s.list()) != sourceLiveMaxLinks {
		t.Fatal("incorrect link count")
	}
}

func TestSourceLiveLinksWriteFailure(t *testing.T) {
	dir := t.TempDir()

	s, err := openSourceLiveLinkStore(dir)

	if err != nil {
		t.Fatal(err)
	}

	req := sourceLiveRequest{
		SourceID:   "primary",
		VideoTrack: 0,
		AudioTrack: 0,
	}

	link, err := s.create(req)

	if err != nil {
		t.Fatal(err)
	}

	originalPath := s.path

	s.path = filepath.Join(
		dir,
		"missing-directory",
		"live-links.json",
	)

	if _, err := s.create(req); err == nil {
		t.Fatal("expected persistence failure")
	}

	if len(s.list()) != 1 {
		t.Fatal("failed creation modified memory")
	}

	if removed, err := s.revoke(link.Token); err == nil || removed {
		t.Fatal("expected revocation persistence failure")
	}

	if _, ok := s.lookup(link.Token); !ok {
		t.Fatal("failed revocation modified memory")
	}

	s.path = originalPath

	reloaded, err := openSourceLiveLinkStore(dir)

	if err != nil {
		t.Fatal(err)
	}

	if _, ok := reloaded.lookup(link.Token); !ok {
		t.Fatal("persisted link was lost")
	}
}
