package media

import (
	"errors"
	"io"
	"net/http"
	"time"

	"educator/pkg/httpx"
	"educator/pkg/identity"
)

const (
	// maxBodyBytes allows the file plus the multipart framing around it.
	maxBodyBytes = MaxFileBytes + 1<<20
	// uploadTimeout replaces the server's short read and write timeouts for uploads:
	// 2 GiB in 2 hours needs about 300 KB/s.
	uploadTimeout = 2 * time.Hour
	fileField     = "file"
)

var (
	errNotMultipart     = &httpx.Problem{Status: http.StatusUnsupportedMediaType, Code: "unsupported_media_type", Message: "Content-Type must be multipart/form-data"}
	errMalformedRequest = &httpx.Problem{Status: http.StatusBadRequest, Code: "invalid_multipart", Message: "request body is not valid multipart/form-data"}
)

// Handler serves the media endpoints.
type Handler struct {
	svc  *Service
	resp httpx.Responder
}

// NewHandler returns a Handler backed by svc.
func NewHandler(svc *Service, resp httpx.Responder) *Handler {
	return &Handler{svc: svc, resp: resp}
}

// Register adds the media routes to mux. The gateway maps /api/v1/media/* to /*.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /upload", identity.RequireAdmin(h.resp, h.upload))
}

// upload reads a multipart/form-data body whose first part is the file. The part is
// streamed to storage as it arrives; ParseMultipartForm is not used because it would
// spool the whole file first.
func (h *Handler) upload(w http.ResponseWriter, r *http.Request) {
	// Errors mean the writer cannot change deadlines (as in tests); the server's own
	// timeouts then apply.
	rc := http.NewResponseController(w)
	deadline := time.Now().Add(uploadTimeout)
	_ = rc.SetReadDeadline(deadline)
	_ = rc.SetWriteDeadline(deadline)

	if r.ContentLength > maxBodyBytes {
		h.resp.Error(w, r, ErrFileTooLarge)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		h.reject(w, r, errNotMultipart)
		return
	}
	part, err := mr.NextPart()
	switch {
	case errors.Is(err, io.EOF):
		h.reject(w, r, ErrFileRequired)
		return
	case err != nil:
		// A bad header block, or the client stopped sending mid-way.
		h.reject(w, r, errMalformedRequest)
		return
	}
	if part.FormName() != fileField {
		h.reject(w, r, ErrFileRequired)
		return
	}

	it, err := h.svc.Upload(r.Context(), part)
	if err != nil {
		h.reject(w, r, bodyError(err))
		return
	}
	h.resp.JSON(w, http.StatusCreated, NewView(it))
}

// reject reads and discards the rest of the body, bounded by the MaxBytesReader, before
// writing err. Replying while the client is still uploading makes the server close the
// connection, and clients that read the response only after sending the body (browsers,
// curl, some proxies) then see a reset or hang instead of the error.
func (h *Handler) reject(w http.ResponseWriter, r *http.Request, err error) {
	_, _ = io.Copy(io.Discard, r.Body)
	h.resp.Error(w, r, err)
}

// bodyError turns errors from reading the request body into client errors; other
// errors pass through unchanged.
func bodyError(err error) error {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		return ErrFileTooLarge
	case errors.Is(err, io.ErrUnexpectedEOF):
		// The body ended before the part's closing boundary.
		return errMalformedRequest
	}
	return err
}
