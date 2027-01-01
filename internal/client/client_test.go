// client_test.go - unit tests for the OCS client core, against an
// httptest server replaying response shapes observed on a real
// Nextcloud 35.0.3 (no live instance needed, so these run in CI).
package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return New(srv.URL+"/", "admin", "secret") // trailing slash must be trimmed
}

func TestOCSSuccessDecodesDataAndSendsHeaders(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ocs/v2.php/cloud/users" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		if got := r.Header.Get("OCS-APIRequest"); got != "true" {
			t.Errorf("OCS-APIRequest = %q, want true", got)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q, want application/json", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}
		if u, p, ok := r.BasicAuth(); !ok || u != "admin" || p != "secret" {
			t.Errorf("basic auth = %q/%q/%v", u, p, ok)
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"userid":"alice"}` {
			t.Errorf("body = %s", body)
		}
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"ok","statuscode":200,"message":"OK"},"data":{"id":"alice"}}}`)
	})

	var out struct {
		ID string `json:"id"`
	}
	if err := c.ocs(context.Background(), http.MethodPost, "/cloud/users", map[string]string{"userid": "alice"}, &out); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.ID != "alice" {
		t.Errorf("id = %q, want alice", out.ID)
	}
}

func TestOCSNoContentTypeWithoutBody(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Content-Type"); got != "" {
			t.Errorf("Content-Type = %q, want none on a bodyless request", got)
		}
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"ok","statuscode":200,"message":"OK"},"data":[]}}`)
	})
	if err := c.ocs(context.Background(), http.MethodPut, "/cloud/users/alice/disable", nil, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// Observed: invalid user field key -> HTTP 400, statuscode 113, empty message.
func TestOCSErrorWithEmptyMessage(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"failure","statuscode":113,"message":""},"data":[]}}`)
	})

	err := c.ocs(context.Background(), http.MethodPut, "/cloud/users/alice", map[string]string{"key": "x", "value": "y"}, nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *Error, got %T: %v", err, err)
	}
	if apiErr.HTTPStatus != 400 || apiErr.StatusCode != 113 || apiErr.Message != "" {
		t.Errorf("unexpected error fields: %+v", apiErr)
	}
	want := "Nextcloud API error on PUT /cloud/users/alice: HTTP 400, OCS status 113"
	if err.Error() != want {
		t.Errorf("Error() = %q, want %q", err.Error(), want)
	}
	if !IsStatus(err, 400, 113) || IsStatus(err, 400, 101) || IsNotFound(err) {
		t.Error("IsStatus/IsNotFound mismatch")
	}
}

// Observed on user_oidc: meta.message is "", the text is in data.message.
func TestOCSErrorMessageFallsBackToData(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"failure","statuscode":409,"message":""},"data":{"message":"Provider with the given identifier already exists"}}}`)
	})
	err := c.ocs(context.Background(), http.MethodPost, "/apps/user_oidc/api/v1/provider", map[string]string{}, nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Message != "Provider with the given identifier already exists" {
		t.Fatalf("unexpected error: %v", err)
	}
}

// Observed: missing OCS-APIRequest header -> HTTP 412 with a plain JSON body
// that is NOT an OCS envelope.
func TestOCSNonEnvelopeError(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPreconditionFailed)
		_, _ = io.WriteString(w, `{"message":"CSRF check failed"}`)
	})

	err := c.ocs(context.Background(), http.MethodGet, "/cloud/users", nil, nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *Error, got %T: %v", err, err)
	}
	if apiErr.HTTPStatus != 412 || apiErr.StatusCode != 0 {
		t.Errorf("unexpected error fields: %+v", apiErr)
	}
	if !strings.Contains(err.Error(), "CSRF check failed") {
		t.Errorf("raw body missing from error: %q", err.Error())
	}
}

// Observed: GET of a missing user -> HTTP 404 with an OCS envelope.
func TestOCSNotFound(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"failure","statuscode":404,"message":"User does not exist"},"data":[]}}`)
	})

	err := c.ocs(context.Background(), http.MethodGet, "/cloud/users/nobody", nil, nil)
	if !IsNotFound(err) {
		t.Fatalf("expected IsNotFound, got %v", err)
	}
	if !strings.HasSuffix(err.Error(), ": User does not exist") {
		t.Errorf("message missing from error: %q", err.Error())
	}
}

// A 2xx whose body isn't an OCS envelope (e.g. the endpoint was set to a
// path in front of Nextcloud, or a login page) must not be treated as success.
func TestOCSNonEnvelopeSuccessIsAnError(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<html>login</html>`)
	})
	if err := c.ocs(context.Background(), http.MethodGet, "/cloud/users", nil, nil); err == nil {
		t.Fatal("expected an error for a non-OCS 2xx body")
	}
}

func TestRedirectIsNotFollowed(t *testing.T) {
	var hits int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		http.Redirect(w, r, "https://elsewhere.example/", http.StatusFound)
	})
	err := c.ocs(context.Background(), http.MethodGet, "/cloud/users", nil, nil)
	if !IsStatus(err, http.StatusFound, 0) {
		t.Fatalf("expected an HTTP 302 *Error, got %v", err)
	}
	if n := atomic.LoadInt32(&hits); n != 1 {
		t.Errorf("server hit %d times, want 1", n)
	}
}

func TestRetryPolicy(t *testing.T) {
	cases := []struct {
		name     string
		method   string
		status   int
		wantHits int32
	}{
		{"503 retried on POST", http.MethodPost, http.StatusServiceUnavailable, maxRetries + 1},
		{"500 retried on GET", http.MethodGet, http.StatusInternalServerError, maxRetries + 1},
		{"500 NOT retried on POST", http.MethodPost, http.StatusInternalServerError, 1},
		{"400 never retried", http.MethodGet, http.StatusBadRequest, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var hits int32
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				atomic.AddInt32(&hits, 1)
				w.Header().Set("Retry-After", "0") // keep the test fast
				w.WriteHeader(tc.status)
			})
			_ = c.ocs(context.Background(), tc.method, "/cloud/users", nil, nil)
			if n := atomic.LoadInt32(&hits); n != tc.wantHits {
				t.Errorf("server hit %d times, want %d", n, tc.wantHits)
			}
		})
	}
}

func TestCustomHeadersOverride(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Bypass"); got != "token" {
			t.Errorf("X-Bypass = %q", got)
		}
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"ok","statuscode":200,"message":"OK"},"data":[]}}`)
	})
	c.AddHeader("X-Bypass", "token")
	if err := c.ocs(context.Background(), http.MethodGet, "/cloud/users", nil, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// Only Nextcloud saying "no such object" counts as not found. All bodies
// below were observed on a real instance.
func TestNotFoundOnlyFromNextcloud(t *testing.T) {
	const (
		html    = `<!DOCTYPE HTML><html><head><title>404 Not Found</title></head></html>`
		noRoute = `{"ocs":{"meta":{"status":"failure","statuscode":998,"message":"Invalid query, please check the syntax. API specifications are here: http://www.freedesktop.org/wiki/Specifications/open-collaboration-services.\n"},"data":[]}}`
		missing = `{"ocs":{"meta":{"status":"failure","statuscode":998,"message":""},"data":[]}}`
		storage = `{"message":"Storage with ID \"999\" not found"}`
	)
	ctx := context.Background()
	ocsCalls := map[string]func(*Client) error{
		"GetUser":            func(c *Client) error { _, err := c.GetUser(ctx, "x"); return err },
		"DeleteUser":         func(c *Client) error { return c.DeleteUser(ctx, "x") },
		"GetGroupMembers":    func(c *Client) error { _, _, err := c.GetGroupMembers(ctx, "x"); return err },
		"GetShare":           func(c *Client) error { _, err := c.GetShare(ctx, "1"); return err },
		"DeleteShare":        func(c *Client) error { return c.DeleteShare(ctx, "1") },
		"GetAppInfo":         func(c *Client) error { _, err := c.GetAppInfo(ctx, "x"); return err },
		"DeleteOIDCProvider": func(c *Client) error { return c.DeleteOIDCProvider(ctx, 1) },
		"DeleteOIDCUser":     func(c *Client) error { return c.DeleteOIDCUser(ctx, "x") },
	}
	storageCalls := map[string]func(*Client) error{
		"DeleteExternalStorage": func(c *Client) error { return c.DeleteExternalStorage(ctx, 999) },
	}
	for _, tc := range []struct {
		name    string
		body    string
		calls   map[string]func(*Client) error
		wantErr bool
	}{
		{"missing object", missing, ocsCalls, false},
		{"HTML page", html, ocsCalls, true},
		{"app not enabled", noRoute, ocsCalls, true},
		{"missing storage", storage, storageCalls, false},
		{"HTML page", html, storageCalls, true},
	} {
		for name, call := range tc.calls {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(http.StatusNotFound)
					_, _ = io.WriteString(w, tc.body)
				})
				if err := call(c); (err != nil) != tc.wantErr {
					t.Errorf("error = %v, want an error: %v", err, tc.wantErr)
				}
			})
		}
	}
}
