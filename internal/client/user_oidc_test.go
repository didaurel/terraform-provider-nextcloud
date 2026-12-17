package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

// Shape trimmed from a real POST .../provider response (user_oidc 8.13.0).
const observedProvider = `{"id":1,"identifier":"tfprobe","clientId":"cid","discoveryEndpoint":"https:\/\/accounts.google.com\/.well-known\/openid-configuration","endSessionEndpoint":null,"postLogoutUri":null,"scope":"openid email profile","settings":{"mappingUid":"","uniqueUid":true,"groupProvisioning":false,"groupWhitelistRegex":""}}`

func TestCreateOIDCProviderDecodesObservedShape(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["clientSecret"] != "s3cret" || body["identifier"] != "tfprobe" {
			t.Errorf("unexpected body %v", body)
		}
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"ok","statuscode":200,"message":"OK"},"data":`+observedProvider+`}}`)
	})
	secret := "s3cret"
	p, err := c.CreateOIDCProvider(context.Background(), OIDCProviderRequest{Identifier: "tfprobe", ClientSecret: &secret})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.ID != 1 || p.EndSessionEndpoint != nil || p.Settings["uniqueUid"] != true {
		t.Errorf("unexpected provider %+v", p)
	}
}

func TestUpdateOIDCProviderOmitsNilSecret(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ocs/v2.php/apps/user_oidc/api/v1/provider/7" || r.Method != http.MethodPut {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if _, ok := body["clientSecret"]; ok {
			t.Errorf("clientSecret must be omitted when nil, got %v", body)
		}
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"ok","statuscode":200,"message":"OK"},"data":[]}}`)
	})
	if err := c.UpdateOIDCProvider(context.Background(), 7, OIDCProviderRequest{Identifier: "x"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestGetOIDCProviderFiltersList(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"ok","statuscode":200,"message":"OK"},"data":[`+observedProvider+`]}}`)
	})
	if p, err := c.GetOIDCProvider(context.Background(), 1); err != nil || p == nil || p.Identifier != "tfprobe" {
		t.Fatalf("got (%+v, %v)", p, err)
	}
	if p, err := c.GetOIDCProvider(context.Background(), 2); err != nil || p != nil {
		t.Fatalf("got (%+v, %v), want (nil, nil)", p, err)
	}
	if p, err := c.GetOIDCProviderByIdentifier(context.Background(), "tfprobe"); err != nil || p == nil || p.ID != 1 {
		t.Fatalf("got (%+v, %v)", p, err)
	}
}

// Observed: second DELETE of a provider -> HTTP 404.
func TestDeleteOIDCProviderMissingIsSuccess(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"failure","statuscode":404,"message":""},"data":[]}}`)
	})
	if err := c.DeleteOIDCProvider(context.Background(), 1); err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

// Observed: POST .../user returns the REAL (here hashed) Nextcloud id.
func TestCreateOIDCUserReturnsRealID(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["providerId"] != float64(1) || body["userId"] != "tfoidc1" {
			t.Errorf("unexpected body %v", body)
		}
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"ok","statuscode":200,"message":"OK"},"data":{"user_id":"f80399866de6e69715b622a1d8bdaa46a4d90dc747bdbebeae34630ee86c51ae"}}}`)
	})
	uid, err := c.CreateOIDCUser(context.Background(), 1, "tfoidc1")
	if err != nil || uid != "f80399866de6e69715b622a1d8bdaa46a4d90dc747bdbebeae34630ee86c51ae" {
		t.Fatalf("got (%q, %v)", uid, err)
	}
}

// Observed: DELETE .../user/{id} -> 404 "User not found" for a missing or
// non-user_oidc user.
func TestDeleteOIDCUserMissingIsSuccess(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"failure","statuscode":404,"message":""},"data":{"message":"User not found"}}}`)
	})
	if err := c.DeleteOIDCUser(context.Background(), "gone"); err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}
