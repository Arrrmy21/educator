package media_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"educator/media/internal/apierr"
	"educator/media/internal/media"
	"educator/pkg/httpx"
)

// form is a multipart body with one part per field, in order.
func form(t *testing.T, fields ...[2]string) (body []byte, contentType string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, f := range fields {
		// The declared type is wrong on purpose: the service must sniff, not trust it.
		w, err := mw.CreateFormFile(f[0], "upload.bin")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, f[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), mw.FormDataContentType()
}

type uploadCall struct {
	name          string
	body          []byte
	contentType   string
	contentLength int64 // overrides the real length when set
	role          string
	storeErr      error
	wantStatus    int
	wantCode      string
	wantField     string
}

type errorBody struct {
	Error httpx.Problem `json:"error"`
}

func TestUploadHandler(t *testing.T) {
	pngBody, pngType := form(t, [2]string{"file", pngFile})
	mp4Body, mp4Type := form(t, [2]string{"file", mp4File})
	textBody, textType := form(t, [2]string{"file", textFile})
	otherFirstBody, otherFirstType := form(t, [2]string{"title", "x"}, [2]string{"file", pngFile})
	noPartsBody, noPartsType := form(t)
	// Ends inside the file part, before the closing boundary.
	truncated := pngBody[:bytes.LastIndex(pngBody, []byte("\r\n--"))-10]

	calls := []uploadCall{
		{name: "image", body: pngBody, contentType: pngType, role: "admin", wantStatus: http.StatusCreated},
		{name: "video", body: mp4Body, contentType: mp4Type, role: "admin", wantStatus: http.StatusCreated},
		{name: "no identity", body: pngBody, contentType: pngType, wantStatus: http.StatusUnauthorized, wantCode: "unauthenticated"},
		{name: "student", body: pngBody, contentType: pngType, role: "student", wantStatus: http.StatusForbidden, wantCode: "forbidden"},
		{name: "not multipart", body: []byte(`{}`), contentType: "application/json", role: "admin", wantStatus: http.StatusUnsupportedMediaType, wantCode: "unsupported_media_type"},
		{name: "unsupported type", body: textBody, contentType: textType, role: "admin", wantStatus: http.StatusBadRequest, wantCode: "validation_failed", wantField: "must be an MP4 video or a JPEG or PNG image"},
		{name: "file not first", body: otherFirstBody, contentType: otherFirstType, role: "admin", wantStatus: http.StatusBadRequest, wantCode: "validation_failed", wantField: "is required as the first part of the form"},
		{name: "no parts", body: noPartsBody, contentType: noPartsType, role: "admin", wantStatus: http.StatusBadRequest, wantCode: "validation_failed", wantField: "is required as the first part of the form"},
		{name: "declared too large", body: pngBody, contentType: pngType, contentLength: media.MaxFileBytes + 2<<20, role: "admin", wantStatus: http.StatusBadRequest, wantCode: "validation_failed", wantField: "must be at most 2 GB"},
		{name: "truncated body", body: truncated, contentType: pngType, role: "admin", wantStatus: http.StatusBadRequest, wantCode: "invalid_multipart"},
		{name: "store failure", body: pngBody, contentType: pngType, role: "admin", storeErr: errDB, wantStatus: http.StatusInternalServerError, wantCode: "internal"},
	}
	for _, c := range calls {
		t.Run(c.name, func(t *testing.T) {
			objects, store := newMemObjects(), &memStore{err: c.storeErr}
			mux := http.NewServeMux()
			resp := httpx.NewResponder(apierr.Map, slog.New(slog.NewTextHandler(io.Discard, nil)))
			media.NewHandler(newTestService(objects, store), resp).Register(mux)

			req := httptest.NewRequest(http.MethodPost, "/upload", bytes.NewReader(c.body))
			req.Header.Set("Content-Type", c.contentType)
			if c.contentLength != 0 {
				req.ContentLength = c.contentLength
			}
			if c.role != "" {
				req.Header.Set("X-User-ID", "11111111-1111-1111-1111-111111111111")
				req.Header.Set("X-User-Role", c.role)
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != c.wantStatus {
				t.Fatalf("status = %d, want %d; body: %s", rec.Code, c.wantStatus, rec.Body)
			}
			if c.wantStatus == http.StatusCreated {
				var v media.View
				if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
					t.Fatal(err)
				}
				if v.ID == "" || len(store.items) != 1 || media.NewView(store.items[0]) != v {
					t.Errorf("view = %+v, want the stored item %+v", v, store.items)
				}
				if strings.Contains(rec.Body.String(), "storage_key") {
					t.Error("response exposes the storage key")
				}
				return
			}
			var eb errorBody
			if err := json.Unmarshal(rec.Body.Bytes(), &eb); err != nil {
				t.Fatalf("decode error body %q: %v", rec.Body, err)
			}
			if eb.Error.Code != c.wantCode || eb.Error.Fields["file"] != c.wantField {
				t.Errorf("error = %+v, want code %q, file %q", eb.Error, c.wantCode, c.wantField)
			}
			if c.storeErr == nil && (len(objects.snapshot()) != 0 || len(store.items) != 0) {
				t.Errorf("rejected upload left %d objects and %d items", len(objects.snapshot()), len(store.items))
			}
		})
	}
}

// eofReader records whether its source was read to the end.
type eofReader struct {
	r       io.Reader
	reached bool
}

func (e *eofReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if errors.Is(err, io.EOF) {
		e.reached = true
	}
	return n, err
}

// A rejection must come after the whole body, or clients that read the response only
// once they have sent everything see the connection reset instead of the 400.
func TestUploadRejectionReadsWholeBody(t *testing.T) {
	padding := strings.Repeat("z", 1<<20)
	textBody, textType := form(t, [2]string{"file", textFile + padding})
	otherFirstBody, otherFirstType := form(t, [2]string{"title", padding}, [2]string{"file", pngFile})

	tests := []struct {
		name, contentType string
		body              []byte
		wantStatus        int
	}{
		{"unsupported type", textType, textBody, http.StatusBadRequest},
		{"file not first", otherFirstType, otherFirstBody, http.StatusBadRequest},
		{"not multipart", "application/octet-stream", []byte(padding), http.StatusUnsupportedMediaType},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			resp := httpx.NewResponder(apierr.Map, slog.New(slog.NewTextHandler(io.Discard, nil)))
			media.NewHandler(newTestService(newMemObjects(), &memStore{}), resp).Register(mux)

			body := &eofReader{r: bytes.NewReader(tt.body)}
			req := httptest.NewRequest(http.MethodPost, "/upload", body)
			req.Header.Set("Content-Type", tt.contentType)
			req.Header.Set("X-User-ID", "11111111-1111-1111-1111-111111111111")
			req.Header.Set("X-User-Role", "admin")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body: %s", rec.Code, tt.wantStatus, rec.Body)
			}
			if !body.reached {
				t.Error("handler replied before reading the whole request body")
			}
		})
	}
}
