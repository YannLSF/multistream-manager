package main

import (
	"fmt"
	"strings"
)

// sourceLiveRequest selects one video rendition and one
// audio track from an existing MediaMTX source.
//
// AudioTrack -1 disables audio.
type sourceLiveRequest struct {
	SourceID   string `json:"source_id"`
	VideoTrack int    `json:"video_track"`
	AudioTrack int    `json:"audio_track"`
}

// sourceLiveArgs builds a continuous FLV output without
// transcoding, HLS segments or temporary media files.
func sourceLiveArgs(
	src string,
	tracks []Track,
	videoOrder int,
	audioOrder int,
) ([]string, error) {
	if strings.TrimSpace(src) == "" {
		return nil, fmt.Errorf("source URL unavailable")
	}

	if videoOrder < 0 || audioOrder < -1 {
		return nil, fmt.Errorf("invalid track selection")
	}

	video := findTrackByOrder(
		tracks,
		"video",
		videoOrder,
	)

	if video == nil {
		return nil, fmt.Errorf(
			"selected video track is unavailable",
		)
	}

	if !strings.EqualFold(video.CodecName, "h264") {
		return nil, fmt.Errorf(
			"live preview currently requires H.264 video",
		)
	}

	if audioOrder >= 0 {
		audio := findTrackByOrder(
			tracks,
			"audio",
			audioOrder,
		)

		if audio == nil {
			return nil, fmt.Errorf(
				"selected audio track is unavailable",
			)
		}

		if !strings.EqualFold(audio.CodecName, "aac") {
			return nil, fmt.Errorf(
				"live preview currently requires AAC audio",
			)
		}
	}

	args := []string{
		"-nostdin",
		"-hide_banner",
		"-loglevel", "warning",

		"-rtmp_enhanced_codecs", enhancedCodecs,
		"-i", src,

		"-map", fmt.Sprintf("0:v:%d", videoOrder),
		"-c:v", "copy",
	}

	if audioOrder >= 0 {
		args = append(
			args,
			"-map", fmt.Sprintf("0:a:%d", audioOrder),
			"-c:a", "copy",
		)
	} else {
		args = append(args, "-an")
	}

	args = append(
		args,
		"-sn",
		"-dn",
		"-avoid_negative_ts", "make_zero",
		"-map_metadata", "-1",
		"-map_chapters", "-1",
		"-flush_packets", "1",
		"-flvflags", "no_duration_filesize",
		"-f", "flv",
		"pipe:1",
	)

	return args, nil
}

// sourceLiveInput resolves the source internally.
//
// The actual MediaMTX path must never be exposed
// through a public player URL or an API error.
func (a *App) sourceLiveInput(
	req sourceLiveRequest,
) ([]string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	id := normalizedSourceID(req.SourceID)

	path, state, tracks, ok :=
		a.sourceSelectionLocked(id)

	if !ok || !state.Online || path == "" {
		return nil, fmt.Errorf("source is offline")
	}

	if state.ProbeError != "" {
		return nil, fmt.Errorf(
			"source tracks are not available",
		)
	}

	return sourceLiveArgs(
		a.sourceURL(path),
		tracks,
		req.VideoTrack,
		req.AudioTrack,
	)
}
