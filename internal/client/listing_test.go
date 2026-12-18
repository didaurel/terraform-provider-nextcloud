package client

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"testing"
)

// Trimmed from a real /cloud/users/details response: keyed by user id.
const observedUserDetails = `{"users":{"tfshare-u2":{"id":"tfshare-u2","displayname":"tfshare-u2","email":null,"enabled":true,"groups":[],"backend":"Database","quota":{"quota":-3},"lastLogin":0}}}`

func TestListUsersDecodesKeyedObjectAndEmptyArray(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("offset") == "0" {
			_, _ = io.WriteString(w, okEnvelope(observedUserDetails))
			return
		}
		_, _ = io.WriteString(w, okEnvelope(`{"users":[]}`))
	})
	users, err := c.ListUsers(context.Background(), "tfshare")
	if err != nil || len(users) != 1 || users[0].ID != "tfshare-u2" || users[0].Backend != "Database" {
		t.Fatalf("got (%+v, %v)", users, err)
	}
}

func TestListGroupsPages(t *testing.T) {
	calls := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		n := listPageSize
		if offset > 0 {
			n = 2 // last, partial page
		}
		body := `{"groups":[`
		for i := 0; i < n; i++ {
			if i > 0 {
				body += ","
			}
			body += `{"id":"g` + strconv.Itoa(offset+i) + `","displayname":"G","usercount":1,"disabled":0}`
		}
		_, _ = io.WriteString(w, okEnvelope(body+`]}`))
	})
	groups, err := c.ListGroups(context.Background(), "")
	if err != nil || len(groups) != listPageSize+2 || calls != 2 {
		t.Fatalf("got %d groups in %d calls, err %v", len(groups), calls, err)
	}
}

func TestGetCapabilities(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, okEnvelope(`{"version":{"major":35,"minor":0,"micro":3,"string":"35.0.3","edition":"","extendedSupport":false},"capabilities":{"core":{"pollinterval":60}}}`))
	})
	caps, err := c.GetCapabilities(context.Background())
	if err != nil || caps.Version.Major != 35 || caps.Version.String != "35.0.3" || len(caps.Capabilities) == 0 {
		t.Fatalf("got (%+v, %v)", caps, err)
	}
}
