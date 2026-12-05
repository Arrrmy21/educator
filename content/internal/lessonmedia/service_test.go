package lessonmedia_test

import (
	"context"
	"errors"
	"testing"

	"educator/content/internal/lessonmedia"
	"educator/pkg/events"
)

type recordStore struct {
	memStore
	got []events.MediaProcessed
}

func (r *recordStore) Record(_ context.Context, mediaID string, t lessonmedia.Type, s lessonmedia.Status) error {
	if r.err != nil {
		return r.err
	}
	r.got = append(r.got, events.MediaProcessed{MediaID: mediaID, Type: string(t), Status: string(s)})
	return nil
}

func TestHandleMediaProcessed(t *testing.T) {
	tests := []struct {
		name    string
		event   events.MediaProcessed
		wantErr bool
	}{
		{"ready video", events.MediaProcessed{MediaID: m1, Type: "video", Status: "ready"}, false},
		{"failed video", events.MediaProcessed{MediaID: m1, Type: "video", Status: "failed"}, false},
		{"ready image", events.MediaProcessed{MediaID: m1, Type: "image", Status: "ready"}, false},
		{"unknown type", events.MediaProcessed{MediaID: m1, Type: "audio", Status: "ready"}, true},
		{"status not final", events.MediaProcessed{MediaID: m1, Type: "video", Status: "processing"}, true},
		{"media ID not a UUID", events.MediaProcessed{MediaID: "m1", Type: "video", Status: "ready"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &recordStore{}
			err := lessonmedia.NewService(store).HandleMediaProcessed(context.Background(), events.Envelope{}, tt.event)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				if len(store.got) != 0 {
					t.Errorf("recorded %v for an invalid event", store.got)
				}
				return
			}
			if len(store.got) != 1 || store.got[0] != tt.event {
				t.Errorf("recorded %v, want [%v]", store.got, tt.event)
			}
		})
	}

	t.Run("store failure is returned for a retry", func(t *testing.T) {
		store := &recordStore{memStore: memStore{err: errors.New("db down")}}
		err := lessonmedia.NewService(store).HandleMediaProcessed(context.Background(), events.Envelope{}, events.MediaProcessed{MediaID: m1, Type: "video", Status: "ready"})
		if err == nil {
			t.Error("err = nil, want the store error")
		}
	})
}
