package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

// Trimmed from a real GET shares/{id} of a password-protected link
// (Nextcloud 35.0.3): data is an ARRAY, hide_download a number, password
// and share_with "redacted".
const observedLinkShare = `{"id":"4","share_type":3,"uid_owner":"admin","permissions":17,"expiration":"2027-12-31 23:59:59","token":"nXdoPJtLnZqyzyo","url":"https://nc.example/s/nXdoPJtLnZqyzyo","note":"","label":"tfacc-link","path":"/tfext/projet-a","share_with":"redacted","password":"redacted","hide_download":1}`

const observedUserShare = `{"id":"1","share_type":0,"uid_owner":"admin","permissions":15,"expiration":null,"token":null,"note":"","label":"","path":"/tfext/projet-a","share_with":"tfshare-u1","hide_download":0}`

func okEnvelope(data string) string {
	return `{"ocs":{"meta":{"status":"ok","statuscode":200,"message":"OK"},"data":` + data + `}}`
}

func TestGetShareDecodesOneElementArray(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ocs/v2.php/apps/files_sharing/api/v1/shares/4" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, okEnvelope(`[`+observedLinkShare+`]`))
	})
	s, err := c.GetShare(context.Background(), "4")
	if err != nil || s == nil {
		t.Fatalf("got (%+v, %v)", s, err)
	}
	if s.ShareType != ShareTypeLink || !bool(s.HideDownload) || s.Token == "" || s.Expiration != "2027-12-31 23:59:59" || s.Permissions != 17 {
		t.Errorf("unexpected share %+v", s)
	}
}

func TestGetShareNullsDecodeToEmpty(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, okEnvelope(`[`+observedUserShare+`]`))
	})
	s, err := c.GetShare(context.Background(), "1")
	if err != nil || s.Expiration != "" || s.Token != "" || bool(s.HideDownload) || s.ShareWith != "tfshare-u1" {
		t.Fatalf("got (%+v, %v)", s, err)
	}
}

func TestGetShareMissingIsNil(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"failure","statuscode":404,"message":"Wrong share ID, share does not exist"},"data":[]}}`)
	})
	if s, err := c.GetShare(context.Background(), "999"); err != nil || s != nil {
		t.Fatalf("got (%+v, %v), want (nil, nil)", s, err)
	}
}

func TestListSharesForPathEscapesQuery(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("path"); got != "/Projets/a & b" {
			t.Errorf("path query = %q", got)
		}
		_, _ = io.WriteString(w, okEnvelope(`[`+observedUserShare+`]`))
	})
	l, err := c.ListSharesForPath(context.Background(), "/Projets/a & b")
	if err != nil || len(l) != 1 {
		t.Fatalf("got (%+v, %v)", l, err)
	}
}

func TestCreateShareOmitsZeroValues(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, k := range []string{"permissions", "password", "expireDate", "note", "label", "shareWith"} {
			if _, ok := body[k]; ok {
				t.Errorf("%q must be omitted when empty (the API applies its own default): %v", k, body)
			}
		}
		if body["shareType"] != float64(ShareTypeLink) {
			t.Errorf("shareType = %v", body["shareType"])
		}
		_, _ = io.WriteString(w, okEnvelope(observedLinkShare))
	})
	if _, err := c.CreateShare(context.Background(), CreateShareRequest{Path: "/x", ShareType: ShareTypeLink}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeleteShareMissingIsSuccess(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"failure","statuscode":404,"message":"Wrong share ID, share does not exist"},"data":[]}}`)
	})
	if err := c.DeleteShare(context.Background(), "1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestFlexBool(t *testing.T) {
	for in, want := range map[string]bool{`1`: true, `0`: false, `true`: true, `false`: false, `"1"`: true, `null`: false} {
		var b FlexBool
		if err := json.Unmarshal([]byte(in), &b); err != nil || bool(b) != want {
			t.Errorf("%s: got (%v, %v), want %v", in, b, err, want)
		}
	}
	var b FlexBool
	if err := json.Unmarshal([]byte(`2`), &b); err == nil {
		t.Error("2 must be rejected")
	}
}
