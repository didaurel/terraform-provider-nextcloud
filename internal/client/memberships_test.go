package client

import (
	"context"
	"io"
	"net/http"
	"testing"
)

func TestGetGroupMembers(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/ocs/v2.php/cloud/groups/%25C3%2589quipe+Test/users" {
			t.Errorf("escaped path = %q", r.URL.EscapedPath())
		}
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"ok","statuscode":200,"message":"OK"},"data":{"users":["alice","bob"]}}}`)
	})
	members, found, err := c.GetGroupMembers(context.Background(), "Équipe Test")
	if err != nil || !found || len(members) != 2 || members[0] != "alice" {
		t.Fatalf("got (%v, %v, %v)", members, found, err)
	}
}

// Observed: GET of a missing group's users -> HTTP 404.
func TestGetGroupMembersMissingGroup(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"failure","statuscode":404,"message":"The requested group could not be found"},"data":[]}}`)
	})
	members, found, err := c.GetGroupMembers(context.Background(), "gone")
	if err != nil || found || members != nil {
		t.Fatalf("got (%v, %v, %v), want (nil, false, nil)", members, found, err)
	}
}

// Observed: removing a membership of a missing user -> HTTP 400 / OCS 103.
func TestRemoveUserFromGroupMissingUserIsSuccess(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"failure","statuscode":103,"message":""},"data":[]}}`)
	})
	if err := c.RemoveUserFromGroup(context.Background(), "gone", "g"); err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

// Observed on ADD: missing group -> 400 / 102. Must surface as an error.
func TestAddUserToGroupMissingGroupSurfaces(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"failure","statuscode":102,"message":""},"data":[]}}`)
	})
	err := c.AddUserToGroup(context.Background(), "alice", "nope")
	if !IsStatus(err, http.StatusBadRequest, 102) {
		t.Fatalf("expected a 400/102 error, got %v", err)
	}
}
