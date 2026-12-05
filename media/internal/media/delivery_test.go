package media_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"educator/media/internal/apierr"
	"educator/media/internal/media"
	"educator/media/internal/storage"
	"educator/pkg/httpx"
)

const (
	courseID       = "019aee5e-0000-7000-8000-0000000000c0"
	readyVideo     = "019aee5e-0000-7000-8000-0000000000c1"
	pendingVideo   = "019aee5e-0000-7000-8000-0000000000c2"
	readyImage     = "019aee5e-0000-7000-8000-0000000000c3"
	brokenVideo    = "019aee5e-0000-7000-8000-0000000000c4" // ready, but its files are gone
	missingMediaID = "019aee5e-0000-7000-8000-0000000000ff"
)

// memOpener serves objects from a map.
type memOpener map[string]string

func (m memOpener) Open(_ context.Context, key string) (io.ReadCloser, int64, error) {
	data, ok := m[key]
	if !ok {
		return nil, 0, fmt.Errorf("open %q: %w", key, storage.ErrNotFound)
	}
	return io.NopCloser(strings.NewReader(data)), int64(len(data)), nil
}

func newDeliveryMux(t *testing.T) *http.ServeMux {
	t.Helper()
	items := &memItems{items: map[string]media.Item{
		readyVideo:   {ID: readyVideo, Type: media.TypeVideo, StorageKey: readyVideo + "/original.mp4", Status: media.StatusReady},
		pendingVideo: {ID: pendingVideo, Type: media.TypeVideo, StorageKey: pendingVideo + "/original.mp4", Status: media.StatusProcessing},
		readyImage:   {ID: readyImage, Type: media.TypeImage, StorageKey: readyImage + "/original.png", ContentType: "image/png", Status: media.StatusReady},
		brokenVideo:  {ID: brokenVideo, Type: media.TypeVideo, StorageKey: brokenVideo + "/original.mp4", Status: media.StatusReady},
	}}
	objects := memOpener{
		media.PlaylistKey(readyVideo):                "#EXTM3U\nseg_00000.ts\n",
		media.HLSPrefix(readyVideo) + "seg_00000.ts": "segment-0",
		readyVideo + "/thumbnail.jpg":                "video-thumb",
		readyImage + "/original.png":                 "png-bytes",
	}
	mux := http.NewServeMux()
	resp := httpx.NewResponder(apierr.Map, slog.New(slog.NewTextHandler(io.Discard, nil)))
	media.NewDeliveryHandler(media.NewDelivery(items, objects), resp).Register(mux)
	return mux
}

func TestDelivery(t *testing.T) {
	stream := func(id, file string) string { return "/courses/" + courseID + "/" + id + "/stream/" + file }
	tests := []struct {
		name, method, path string
		user, enrolled     bool
		wantStatus         int
		wantCode           string
		wantType, wantBody string
		wantCache          string
	}{
		{name: "playlist", path: stream(readyVideo, "index.m3u8"), user: true, enrolled: true, wantStatus: 200,
			wantType: "application/vnd.apple.mpegurl", wantBody: "#EXTM3U\nseg_00000.ts\n", wantCache: "private, max-age=60"},
		{name: "segment", path: stream(readyVideo, "seg_00000.ts"), user: true, enrolled: true, wantStatus: 200,
			wantType: "video/mp2t", wantBody: "segment-0", wantCache: "private, max-age=31536000, immutable"},
		{name: "segment HEAD", method: http.MethodHead, path: stream(readyVideo, "seg_00000.ts"), user: true, enrolled: true, wantStatus: 200,
			wantType: "video/mp2t", wantCache: "private, max-age=31536000, immutable"},
		{name: "not enrolled", path: stream(readyVideo, "index.m3u8"), user: true, wantStatus: 403, wantCode: "not_enrolled"},
		{name: "no user", path: stream(readyVideo, "index.m3u8"), enrolled: true, wantStatus: 401, wantCode: "unauthenticated"},
		{name: "other file name", path: stream(readyVideo, "original.mp4"), user: true, enrolled: true, wantStatus: 404, wantCode: "media_not_found"},
		{name: "segment name with extra digits", path: stream(readyVideo, "seg_000000.ts"), user: true, enrolled: true, wantStatus: 404, wantCode: "media_not_found"},
		{name: "image is not streamable", path: stream(readyImage, "index.m3u8"), user: true, enrolled: true, wantStatus: 404, wantCode: "media_not_found"},
		{name: "video processing", path: stream(pendingVideo, "index.m3u8"), user: true, enrolled: true, wantStatus: 409, wantCode: "media_not_ready"},
		{name: "unknown media", path: stream(missingMediaID, "index.m3u8"), user: true, enrolled: true, wantStatus: 404, wantCode: "media_not_found"},
		{name: "missing segment", path: stream(readyVideo, "seg_00009.ts"), user: true, enrolled: true, wantStatus: 404, wantCode: "media_not_found"},
		{name: "files gone", path: stream(brokenVideo, "index.m3u8"), user: true, enrolled: true, wantStatus: 404, wantCode: "media_not_found"},

		{name: "image thumbnail", path: "/" + readyImage + "/thumbnail", user: true, wantStatus: 200,
			wantType: "image/png", wantBody: "png-bytes", wantCache: "private, max-age=31536000, immutable"},
		{name: "video thumbnail", path: "/" + readyVideo + "/thumbnail", user: true, wantStatus: 200,
			wantType: "image/jpeg", wantBody: "video-thumb", wantCache: "private, max-age=31536000, immutable"},
		{name: "thumbnail of a processing video", path: "/" + pendingVideo + "/thumbnail", user: true, wantStatus: 409, wantCode: "media_not_ready"},
		{name: "thumbnail of unknown media", path: "/" + missingMediaID + "/thumbnail", user: true, wantStatus: 404, wantCode: "media_not_found"},
		{name: "thumbnail without user", path: "/" + readyImage + "/thumbnail", wantStatus: 401, wantCode: "unauthenticated"},
	}
	mux := newDeliveryMux(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			method := tt.method
			if method == "" {
				method = http.MethodGet
			}
			req := httptest.NewRequest(method, tt.path, nil)
			if tt.user {
				req.Header.Set("X-User-ID", "11111111-1111-1111-1111-111111111111")
				req.Header.Set("X-User-Role", "student")
			}
			if tt.enrolled {
				req.Header.Set("X-Enrollment-Verified", "true")
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body: %s", rec.Code, tt.wantStatus, rec.Body)
			}
			if tt.wantCode != "" {
				var eb errorBody
				if err := json.Unmarshal(rec.Body.Bytes(), &eb); err != nil || eb.Error.Code != tt.wantCode {
					t.Errorf("error = %s, want code %q", rec.Body, tt.wantCode)
				}
				return
			}
			h := rec.Header()
			wantAccel := "31536000"
			if strings.Contains(tt.wantCache, "max-age=60") {
				wantAccel = "60"
			}
			if h.Get("Content-Type") != tt.wantType || h.Get("Cache-Control") != tt.wantCache || h.Get("X-Accel-Expires") != wantAccel ||
				h.Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("headers = %v, want type %q, cache %q, X-Accel-Expires %s, nosniff", h, tt.wantType, tt.wantCache, wantAccel)
			}
			if rec.Body.String() != tt.wantBody {
				t.Errorf("body = %q, want %q", rec.Body, tt.wantBody)
			}
		})
	}
}
