// Package transcode turns a video file into HLS (a VOD playlist with 6-second MPEG-TS
// segments) and a JPEG thumbnail by running ffmpeg.
package transcode

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
)

const (
	// SegmentSeconds is the target HLS segment length (docs/adr/0003-chunked-video-streaming.md).
	SegmentSeconds = 6
	// Playlist, SegmentPattern and Thumbnail name the files Run writes into its output directory.
	Playlist       = "index.m3u8"
	SegmentPattern = "seg_%05d.ts"
	Thumbnail      = "thumbnail.jpg"

	// stderrLimit keeps the tail of ffmpeg's output for error messages.
	stderrLimit = 4 << 10
)

// The input is an uploaded file. Uploads are sniffed as MP4, so the demuxer is fixed to
// mov (the MP4 family) and only local files may be opened: a crafted file cannot make
// ffmpeg probe it as a playlist that fetches URLs or reads other files.
func inputArgs(input string) []string {
	return []string{"-f", "mov", "-protocol_whitelist", "file", "-i", input}
}

// ErrInvalidInput means ffmpeg could not transcode the file: it is not a playable video.
// Retrying will not help; the caller marks the media as failed.
var ErrInvalidInput = errors.New("transcode: input is not a usable video")

// FFmpeg runs the ffmpeg binary at Path.
type FFmpeg struct {
	Path string
}

// Run writes Playlist, the segments it lists and Thumbnail into outDir, which must exist.
// Video is re-encoded to H.264 (at most 720 lines) with a keyframe every segment, so
// every segment starts cleanly; audio, if any, becomes stereo AAC.
func (f FFmpeg) Run(ctx context.Context, input, outDir string) error {
	hls := append([]string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y"}, inputArgs(input)...)
	hls = append(hls,
		"-map", "0:v:0", "-map", "0:a:0?",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-pix_fmt", "yuv420p",
		// Height capped at 720 and kept even (H.264 needs even dimensions); width follows.
		"-vf", `scale=-2:trunc(min(720\,ih)/2)*2`,
		"-force_key_frames", "expr:gte(t,n_forced*"+strconv.Itoa(SegmentSeconds)+")",
		"-c:a", "aac", "-b:a", "128k", "-ac", "2",
		"-f", "hls", "-hls_time", strconv.Itoa(SegmentSeconds), "-hls_playlist_type", "vod",
		"-hls_segment_filename", filepath.Join(outDir, SegmentPattern),
		filepath.Join(outDir, Playlist),
	)
	if err := f.run(ctx, hls); err != nil {
		return err
	}
	// The thumbnail filter picks a representative frame among the first ones, which
	// avoids a black opening frame without seeking past the end of a short clip. It
	// buffers those frames, so they are scaled down first (100 4K frames are ~1.2 GB).
	thumb := append([]string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y"}, inputArgs(input)...)
	thumb = append(thumb, "-vf", "scale=-2:360,thumbnail", "-frames:v", "1", filepath.Join(outDir, Thumbnail))
	return f.run(ctx, thumb)
}

func (f FFmpeg) run(ctx context.Context, args []string) error {
	cmd := exec.CommandContext(ctx, f.Path, args...)
	stderr := &tailBuffer{limit: stderrLimit}
	cmd.Stderr = stderr
	err := cmd.Run()
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return fmt.Errorf("transcode: %w", ctx.Err())
	}
	var exitErr *exec.ExitError
	// ExitCode is -1 when ffmpeg was killed by a signal (the OOM killer, a container
	// stop): a problem of the machine, not of the video, so it stays retryable.
	if errors.As(err, &exitErr) && exitErr.ExitCode() >= 0 {
		return fmt.Errorf("%w: ffmpeg exited with %d: %s", ErrInvalidInput, exitErr.ExitCode(), bytes.TrimSpace(stderr.buf))
	}
	// ffmpeg could not be started at all: a broken image, not a bad video.
	return fmt.Errorf("transcode: run ffmpeg: %w", err)
}

// tailBuffer keeps the last limit bytes written to it.
type tailBuffer struct {
	buf   []byte
	limit int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - t.limit; over > 0 {
		t.buf = t.buf[over:]
	}
	return len(p), nil
}
