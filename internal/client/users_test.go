package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

// Response trimmed from a real GET /cloud/users/{id} (Nextcloud 35.0.3).
func TestGetUserDecodesObservedShape(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"ok","statuscode":200,"message":"OK"},"data":{"enabled":true,"id":"tfprobe1","backend":"Database","subadmin":[],"quota":{"free":1073741824,"used":0,"total":1073741824,"relative":0,"quota":1073741824},"email":null,"displayname":"TF Probe","display-name":"TF Probe","groups":[],"language":"fr","locale":"fr_FR","timezone":"Europe\/Paris"}}}`)
	})

	u, err := c.GetUser(context.Background(), "tfprobe1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if u.ID != "tfprobe1" || !u.Enabled || u.DisplayName != "TF Probe" || u.Email != nil ||
		u.Language != "fr" || u.Locale != "fr_FR" || u.Timezone != "Europe/Paris" {
		t.Errorf("unexpected user: %+v", u)
	}
	if b, err := u.Quota.Bytes(); err != nil || b != 1073741824 {
		t.Errorf("quota = %d, %v", b, err)
	}
}

func TestGetUserMissingIsNil(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"failure","statuscode":404,"message":"User does not exist"},"data":[]}}`)
	})
	u, err := c.GetUser(context.Background(), "nobody")
	if err != nil || u != nil {
		t.Fatalf("got (%+v, %v), want (nil, nil)", u, err)
	}
}

func TestDeleteUserMissingIsSuccess(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"failure","statuscode":998,"message":""},"data":[]}}`)
	})
	if err := c.DeleteUser(context.Background(), "gone"); err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

func TestCreateUserOmitsEmptyFields(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, k := range []string{"password", "displayName", "language"} {
			if _, ok := body[k]; ok {
				t.Errorf("unexpected key %q in %v", k, body)
			}
		}
		if body["userid"] != "alice" || body["email"] != "a@example.com" {
			t.Errorf("unexpected body %v", body)
		}
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"ok","statuscode":200,"message":"OK"},"data":{"id":"alice"}}}`)
	})
	if err := c.CreateUser(context.Background(), CreateUserRequest{UserID: "alice", Email: "a@example.com"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestUserQuotaBytes(t *testing.T) {
	cases := []struct {
		raw  string
		want int64
	}{
		{`-3`, -3},
		{`5368709120`, 5368709120},
		{`"none"`, -3},
		{`"1024"`, 1024},
		{`null`, -3},
	}
	for _, tc := range cases {
		got, err := UserQuota{Quota: json.RawMessage(tc.raw)}.Bytes()
		if err != nil || got != tc.want {
			t.Errorf("Bytes(%s) = %d, %v; want %d", tc.raw, got, err, tc.want)
		}
	}
	if _, err := (UserQuota{Quota: json.RawMessage(`{"x":1}`)}).Bytes(); err == nil {
		t.Error("expected an error for an object quota")
	}
}
