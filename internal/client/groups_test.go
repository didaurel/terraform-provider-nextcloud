package client

import (
	"context"
	"io"
	"net/http"
	"testing"
)

// Replays the observed substring behavior of /cloud/groups/details.
func TestGetGroupExactMatch(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("search"); got != "tfgroup2" {
			t.Errorf("search = %q", got)
		}
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"ok","statuscode":200,"message":"OK"},"data":{"groups":[`+
			`{"id":"tfgroup22","displayname":"Other","usercount":0,"disabled":0,"canAdd":true,"canRemove":true},`+
			`{"id":"tfgroup2","displayname":"Mine","usercount":0,"disabled":0,"canAdd":true,"canRemove":true}]}}}`)
	})

	g, err := c.GetGroup(context.Background(), "tfgroup2")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if g == nil || g.ID != "tfgroup2" || g.DisplayName != "Mine" {
		t.Fatalf("got %+v, want tfgroup2/Mine", g)
	}
}

func TestGetGroupOnlySubstringMatchesIsNotFound(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"ok","statuscode":200,"message":"OK"},"data":{"groups":[`+
			`{"id":"tfgroup22","displayname":"Other","usercount":0,"disabled":0,"canAdd":true,"canRemove":true}]}}}`)
	})

	g, err := c.GetGroup(context.Background(), "tfgroup2")
	if err != nil || g != nil {
		t.Fatalf("got (%+v, %v), want (nil, nil)", g, err)
	}
}

func TestGroupIDIsEscaped(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.EscapedPath(); got != "/ocs/v2.php/cloud/groups/%C3%89quipe%20Test" {
			t.Errorf("escaped path = %q", got)
		}
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"ok","statuscode":200,"message":"OK"},"data":[]}}`)
	})
	if err := c.SetGroupDisplayName(context.Background(), "Équipe Test", "x"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// Observed: deleting a missing group -> HTTP 400 / OCS 101 (not 404).
func TestDeleteGroupMissingIsSuccess(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"failure","statuscode":101,"message":""},"data":[]}}`)
	})
	if err := c.DeleteGroup(context.Background(), "gone"); err != nil {
		t.Fatalf("expected nil for an already-deleted group, got %v", err)
	}
}

// Any OTHER 400 on delete must still surface as an error. Synthetic case
// (statuscode/message not observed on a real instance): it only proves the
// 101 special-case is narrow, not what Nextcloud actually returns here.
func TestDeleteGroupOtherErrorSurfaces(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"failure","statuscode":102,"message":"synthetic failure"},"data":[]}}`)
	})
	if err := c.DeleteGroup(context.Background(), "some-group"); err == nil {
		t.Fatal("expected an error")
	}
}
