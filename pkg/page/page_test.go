package page_test

import (
	"encoding/json"
	"errors"
	"net/url"
	"testing"

	"educator/pkg/page"
	"educator/pkg/validation"
)

func TestFromQuery(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		want       page.Request
		wantLimitE bool
	}{
		{name: "defaults", query: "", want: page.Request{Limit: 20}},
		{name: "cursor and limit", query: "cursor=abc&limit=5", want: page.Request{Cursor: "abc", Limit: 5}},
		{name: "lower bound", query: "limit=1", want: page.Request{Limit: 1}},
		{name: "upper bound", query: "limit=100", want: page.Request{Limit: 100}},
		{name: "above max", query: "limit=101", wantLimitE: true},
		{name: "zero", query: "limit=0", wantLimitE: true},
		{name: "negative", query: "limit=-1", wantLimitE: true},
		{name: "not a number", query: "limit=ten", wantLimitE: true},
		{name: "fraction", query: "limit=2.5", wantLimitE: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, err := url.ParseQuery(tt.query)
			if err != nil {
				t.Fatal(err)
			}
			got, err := page.FromQuery(q)
			if tt.wantLimitE {
				var ve *validation.Error
				if !errors.As(err, &ve) || ve.Fields["limit"] != "must be an integer between 1 and 100" {
					t.Fatalf("err = %v, want limit validation error", err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("FromQuery = %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}
}

func TestNewJSON(t *testing.T) {
	tests := []struct {
		name  string
		items []string
		next  string
		want  string
	}{
		{"last page", []string{"a"}, "", `{"data":["a"],"next_cursor":null}`},
		{"more pages", []string{"a"}, "c1", `{"data":["a"],"next_cursor":"c1"}`},
		{"empty is an array, not null", nil, "", `{"data":[],"next_cursor":null}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := json.Marshal(page.New(tt.items, tt.next))
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != tt.want {
				t.Errorf("json = %s, want %s", b, tt.want)
			}
		})
	}
}
