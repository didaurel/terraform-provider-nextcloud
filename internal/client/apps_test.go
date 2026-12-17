package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestGetAppInfoNotInstalledIsNil(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"failure","statuscode":998,"message":"The request app was not found"},"data":[]}}`)
	})
	if info, err := c.GetAppInfo(context.Background(), "calendar"); err != nil || info != nil {
		t.Fatalf("got (%+v, %v), want (nil, nil)", info, err)
	}
}

func TestIsAppEnabledUsesEnabledFilter(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("filter") != "enabled" {
			t.Errorf("filter = %q", r.URL.Query().Get("filter"))
		}
		_, _ = io.WriteString(w, okEnvelope(`{"apps":["files","calendar"]}`))
	})
	for id, want := range map[string]bool{"calendar": true, "tasks": false} {
		if got, err := c.IsAppEnabled(context.Background(), id); err != nil || got != want {
			t.Errorf("%s: got (%v, %v), want %v", id, got, err, want)
		}
	}
}

func TestAppConfigValueRoundTrip(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ocs/v2.php/apps/provisioning_api/api/v1/config/apps/core/shareapi_allow_links" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		switch r.Method {
		case http.MethodPost:
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["value"] != "no" {
				t.Errorf("body = %v", body)
			}
			_, _ = io.WriteString(w, okEnvelope(`[]`))
		case http.MethodGet:
			// Observed shape: data is {"data": "<value>"}.
			_, _ = io.WriteString(w, okEnvelope(`{"data":"no"}`))
		}
	})
	if err := c.SetAppConfigValue(context.Background(), "core", "shareapi_allow_links", "no"); err != nil {
		t.Fatal(err)
	}
	if v, err := c.GetAppConfigValue(context.Background(), "core", "shareapi_allow_links"); err != nil || v != "no" {
		t.Fatalf("got (%q, %v)", v, err)
	}
}
