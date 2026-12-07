package main

import (
	"reflect"
	"strings"
	"testing"
)

func testSourceLiveTracks() []Track {
	return []Track{
		{
			Index:      0,
			CodecType:  "video",
			CodecName:  "h264",
			VideoOrder: 0,
			Width:      1920,
			Height:     1080,
		},
		{
			Index:      1,
			CodecType:  "video",
			CodecName:  "h264",
			VideoOrder: 1,
			Width:      1080,
			Height:     1920,
		},
		{
			Index:      2,
			CodecType:  "video",
			CodecName:  "hevc",
			VideoOrder: 2,
		},
		{
			Index:      3,
			CodecType:  "audio",
			CodecName:  "aac",
			AudioOrder: 0,
		},
		{
			Index:      4,
			CodecType:  "audio",
			CodecName:  "aac",
			AudioOrder: 1,
		},
		{
			Index:      5,
			CodecType:  "audio",
			CodecName:  "opus",
			AudioOrder: 2,
		},
	}
}

func TestSourceLiveArgsDirectCopy(t *testing.T) {
	src := "rtmp://127.0.0.1:1938/sources/test"

	got, err := sourceLiveArgs(
		src,
		testSourceLiveTracks(),
		1,
		1,
	)

	if err != nil {
		t.Fatal(err)
	}

	want := []string{
		"-nostdin",
		"-hide_banner",
		"-loglevel", "warning",
		"-rtmp_enhanced_codecs", enhancedCodecs,
		"-i", src,
		"-map", "0:v:1",
		"-c:v", "copy",
		"-map", "0:a:1",
		"-c:a", "copy",
		"-sn",
		"-dn",
		"-avoid_negative_ts", "make_zero",
		"-map_metadata", "-1",
		"-map_chapters", "-1",
		"-flush_packets", "1",
		"-flvflags", "no_duration_filesize",
		"-f", "flv",
		"pipe:1",
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf(
			"unexpected FFmpeg arguments:\ngot:  %v\nwant: %v",
			got,
			want,
		)
	}
}

func TestSourceLiveArgsWithoutAudio(t *testing.T) {
	args, err := sourceLiveArgs(
		"rtmp://127.0.0.1:1938/sources/test",
		testSourceLiveTracks(),
		0,
		-1,
	)

	if err != nil {
		t.Fatal(err)
	}

	joined := strings.Join(args, " ")

	if !strings.Contains(joined, " -an ") {
		t.Fatal("audio must be disabled")
	}

	if strings.Contains(joined, "0:a:") {
		t.Fatal("unexpected audio mapping")
	}

	if strings.Contains(joined, "-c:a") {
		t.Fatal("unexpected audio codec")
	}
}

func TestSourceLiveArgsInvalidSelection(t *testing.T) {
	tests := []struct {
		name  string
		video int
		audio int
	}{
		{"negative video", -1, 0},
		{"invalid negative audio", 0, -2},
		{"missing video", 99, 0},
		{"missing audio", 0, 99},
		{"unsupported HEVC", 2, 0},
		{"unsupported Opus", 0, 2},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := sourceLiveArgs(
				"rtmp://127.0.0.1:1938/app/private-key",
				testSourceLiveTracks(),
				tc.video,
				tc.audio,
			)

			if err == nil {
				t.Fatal("expected an error")
			}

			if strings.Contains(
				err.Error(),
				"private-key",
			) {
				t.Fatal("source key leaked in error")
			}
		})
	}
}

func TestSourceLiveArgsMissingURL(t *testing.T) {
	_, err := sourceLiveArgs(
		"",
		testSourceLiveTracks(),
		0,
		0,
	)

	if err == nil {
		t.Fatal("expected missing URL error")
	}
}

func TestSourceLiveInputOffline(t *testing.T) {
	app := &App{}

	for _, id := range []string{
		"primary",
		"sources/unknown",
	} {
		_, err := app.sourceLiveInput(
			sourceLiveRequest{
				SourceID:   id,
				VideoTrack: 0,
				AudioTrack: 0,
			},
		)

		if err == nil {
			t.Fatalf(
				"expected offline error for %s",
				id,
			)
		}
	}
}
