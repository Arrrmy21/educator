package transcode_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"educator/media/internal/transcode"
)

// ffmpegPath skips the test when ffmpeg is not installed (see AGENTS.md for a container
// that has it).
func ffmpegPath(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: runs ffmpeg")
	}
	path, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	return path
}

// sampleVideo generates a 13-second test clip with audio, so no binary fixture is needed.
func sampleVideo(t *testing.T, ffmpeg string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sample.mp4")
	out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=duration=13:size=320x240:rate=25",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=13",
		"-c:v", "libx264", "-c:a", "aac", "-shortest", path).CombinedOutput()
	if err != nil {
		t.Fatalf("generate sample: %v: %s", err, out)
	}
	return path
}

var extinf = regexp.MustCompile(`#EXTINF:([0-9.]+),`)

func TestRun(t *testing.T) {
	ffmpeg := ffmpegPath(t)
	input := sampleVideo(t, ffmpeg)
	out := t.TempDir()

	if err := (transcode.FFmpeg{Path: ffmpeg}).Run(context.Background(), input, out); err != nil {
		t.Fatalf("Run: %v", err)
	}

	playlist, err := os.ReadFile(filepath.Join(out, transcode.Playlist))
	if err != nil {
		t.Fatal(err)
	}
	text := string(playlist)
	if !strings.Contains(text, "#EXT-X-PLAYLIST-TYPE:VOD") || !strings.Contains(text, "#EXT-X-ENDLIST") {
		t.Errorf("playlist is not a complete VOD playlist:\n%s", text)
	}
	durations := extinf.FindAllStringSubmatch(text, -1)
	// 13 s in 6 s segments: 6 + 6 + 1.
	if len(durations) != 3 {
		t.Fatalf("got %d segments, want 3:\n%s", len(durations), text)
	}
	for i, d := range durations[:2] {
		if sec, _ := strconv.ParseFloat(d[1], 64); sec < 5.9 || sec > 6.1 {
			t.Errorf("segment %d lasts %ss, want 6", i, d[1])
		}
	}
	for i := range durations {
		name := filepath.Join(out, "seg_0000"+strconv.Itoa(i)+".ts")
		if !strings.Contains(text, filepath.Base(name)) {
			t.Errorf("playlist does not reference %s", filepath.Base(name))
		}
		if fi, err := os.Stat(name); err != nil || fi.Size() == 0 {
			t.Errorf("segment %s missing or empty: %v", name, err)
		}
	}
	thumb, err := os.ReadFile(filepath.Join(out, transcode.Thumbnail))
	if err != nil || len(thumb) < 3 || string(thumb[:3]) != "\xff\xd8\xff" {
		t.Errorf("thumbnail is not a JPEG (err = %v)", err)
	}
}

func TestRunInvalidInput(t *testing.T) {
	ffmpeg := ffmpegPath(t)
	input := filepath.Join(t.TempDir(), "broken.mp4")
	// Passes the upload's MP4 sniffing but holds no media.
	if err := os.WriteFile(input, []byte("\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isommp41garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := (transcode.FFmpeg{Path: ffmpeg}).Run(context.Background(), input, t.TempDir())
	if !errors.Is(err, transcode.ErrInvalidInput) {
		t.Fatalf("Run: err = %v, want ErrInvalidInput", err)
	}
}

func TestRunCancelled(t *testing.T) {
	ffmpeg := ffmpegPath(t)
	input := sampleVideo(t, ffmpeg)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := (transcode.FFmpeg{Path: ffmpeg}).Run(ctx, input, t.TempDir())
	if !errors.Is(err, context.Canceled) || errors.Is(err, transcode.ErrInvalidInput) {
		t.Fatalf("Run: err = %v, want context.Canceled and not ErrInvalidInput", err)
	}
}

func TestRunMissingBinary(t *testing.T) {
	err := (transcode.FFmpeg{Path: filepath.Join(t.TempDir(), "no-ffmpeg")}).Run(context.Background(), "in.mp4", t.TempDir())
	if err == nil || errors.Is(err, transcode.ErrInvalidInput) {
		t.Fatalf("Run: err = %v, want a start error that is not ErrInvalidInput", err)
	}
}

// fakeFFmpeg writes a shell script standing in for ffmpeg.
func fakeFFmpeg(t *testing.T, script string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	path := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunExitClassification(t *testing.T) {
	tests := []struct {
		name        string
		script      string
		wantInvalid bool
	}{
		{"rejects the input", "echo 'moov atom not found' >&2; exit 1", true},
		// The OOM killer or a container stop: the video may be fine, so it must stay retryable.
		{"killed by a signal", "kill -9 $$", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := (transcode.FFmpeg{Path: fakeFFmpeg(t, tt.script)}).Run(context.Background(), "in.mp4", t.TempDir())
			if err == nil || errors.Is(err, transcode.ErrInvalidInput) != tt.wantInvalid {
				t.Fatalf("Run: err = %v, want ErrInvalidInput = %v", err, tt.wantInvalid)
			}
			if tt.wantInvalid && !strings.Contains(err.Error(), "moov atom not found") {
				t.Errorf("error %q does not carry ffmpeg's message", err)
			}
		})
	}
}
