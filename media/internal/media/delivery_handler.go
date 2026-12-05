package media

import (
	"io"
	"net/http"
	"strconv"
	"time"

	"educator/pkg/httpx"
	"educator/pkg/identity"
)

// Responses need a token (and enrollment), so they are private: a CDN or proxy in front
// of the gateway must not serve them to others. The gateway's own cache, which checks
// auth before every lookup, is allowed in by X-Accel-Expires (seconds), which only nginx
// reads and which it removes from the response.
const (
	// Segments and thumbnails never change under their URL.
	cacheImmutable = "private, max-age=31536000, immutable"
	accelImmutable = "31536000"
	// The playlist is the one file not marked immutable, so it can be replaced later
	// (say, by a new rendition) without clients holding a stale copy for a year.
	cachePlaylist = "private, max-age=60"
	accelPlaylist = "60"
	// deliveryWriteTimeout replaces the server's 15s write timeout: a segment is a few
	// MB, which a slow client may need longer for.
	deliveryWriteTimeout = 2 * time.Minute
)

// DeliveryHandler serves HLS files and thumbnails.
type DeliveryHandler struct {
	delivery *Delivery
	resp     httpx.Responder
}

// NewDeliveryHandler returns a DeliveryHandler backed by d.
func NewDeliveryHandler(d *Delivery, resp httpx.Responder) *DeliveryHandler {
	return &DeliveryHandler{delivery: d, resp: resp}
}

// Register adds the delivery routes to mux. The course ID in the stream path is what
// the gateway checks enrollment against (X-Enrollment-Verified); Media does not know
// which course a video belongs to (docs/adr/0006-admin-web-pages.md). Playlist and
// segments share the path, so the playlist's relative segment names resolve under it.
func (h *DeliveryHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /courses/{courseId}/{mediaId}/stream/{file}", identity.RequireEnrollment(h.resp, h.hls))
	mux.HandleFunc("GET /{id}/thumbnail", identity.RequireUser(h.resp, h.thumbnail))
}

func (h *DeliveryHandler) hls(w http.ResponseWriter, r *http.Request) {
	obj, err := h.delivery.HLSFile(r.Context(), r.PathValue("mediaId"), r.PathValue("file"))
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.send(w, r, obj)
}

func (h *DeliveryHandler) thumbnail(w http.ResponseWriter, r *http.Request) {
	obj, err := h.delivery.Thumbnail(r.Context(), r.PathValue("id"))
	if err != nil {
		h.resp.Error(w, r, err)
		return
	}
	h.send(w, r, obj)
}

func (h *DeliveryHandler) send(w http.ResponseWriter, r *http.Request, obj Object) {
	defer func() { _ = obj.Body.Close() }()
	// An error means the writer cannot change deadlines (as in tests).
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(deliveryWriteTimeout))
	cache, accel := cachePlaylist, accelPlaylist
	if obj.Immutable {
		cache, accel = cacheImmutable, accelImmutable
	}
	header := w.Header()
	header.Set("Content-Type", obj.ContentType)
	header.Set("Content-Length", strconv.FormatInt(obj.Size, 10))
	header.Set("Cache-Control", cache)
	header.Set("X-Accel-Expires", accel)
	header.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	// Headers are sent: a failure now can only cut the response short.
	_, _ = io.Copy(w, obj.Body)
}
