// client.go - HTTP client core for the Nextcloud OCS API
//
// This file holds the client struct, its constructor, authentication, the
// OCS envelope handling and the error type shared by every object type.
// Per-object-type CRUD logic (users, groups, ...) lives in its own file so
// this stays a small, stable surface as more object types are added.
//
// Every behavior encoded here was confirmed empirically against a live
// Nextcloud 35.0.3 before being written down (see the comments below for
// the exact observation each one comes from) — the OCS API has several
// non-obvious quirks that "works like a normal REST API" would get wrong.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ocsBasePath is the OCS v2 entry point. v1 is deliberately never used:
// confirmed empirically that v1 answers HTTP 200 even for an error (e.g. a
// missing user returns HTTP 200 with ocs.meta.statuscode 404), whereas v2
// mirrors the real status in the HTTP status code (HTTP 404 for the same
// request) — so v2 lets every caller rely on the HTTP status first.
const ocsBasePath = "/ocs/v2.php"

// defaultTimeout bounds every HTTP request — without it, a stuck connection
// or an instance that stops responding mid-request would hang the provider
// (and therefore `tofu plan`/`apply`) indefinitely.
const defaultTimeout = 30 * time.Second

// maxBodyBytes caps how much of a response body is read. An OCS response is
// normally a small JSON object; without a cap, a misbehaving endpoint (or
// something other than Nextcloud answering on that URL) could return an
// unbounded body that gets read fully into memory.
const maxBodyBytes = 4 * 1024 * 1024

// maxErrorBodyBytes caps how much of a non-OCS error body is embedded in an
// error message, so a large HTML error page doesn't flood the diagnostics.
const maxErrorBodyBytes = 2 * 1024

// Retry tuning for do(): bounded exponential backoff with full jitter,
// capped, on a 429/5xx response.
const (
	maxRetries         = 3
	retryBaseDelay     = 500 * time.Millisecond
	maxRetryDelay      = 5 * time.Second
	maxRetryAfterDelay = 30 * time.Second
)

// Client is the client used to communicate with the Nextcloud OCS API.
type Client struct {
	// BaseURL is the instance's root URL (e.g. https://cloud.example.com),
	// without the /ocs/v2.php suffix and without a trailing slash.
	BaseURL string
	// Username/Password are sent as HTTP Basic auth on every request. An
	// app password (Settings > Security > Devices & sessions) is the
	// recommended credential rather than the account's real password.
	Username string
	Password string
	// UserAgent identifies this provider (and its version) to the server.
	UserAgent string
	// Headers are custom headers added to every request, after this
	// client's own headers (so they can intentionally override them).
	Headers map[string]string
	// HTTPClient is the reusable HTTP client.
	HTTPClient *http.Client
}

// New creates a new Nextcloud client using HTTP Basic authentication.
func New(baseURL, username, password string) *Client {
	return &Client{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		Username:   username,
		Password:   password,
		UserAgent:  "terraform-provider-nextcloud",
		Headers:    make(map[string]string),
		HTTPClient: newHTTPClient(),
	}
}

// newHTTPClient builds the http.Client used by New.
//
// CheckRedirect refuses to follow any redirect: the OCS API has no
// legitimate reason to issue one, and blindly following one would carry this
// client's credentials and custom headers to whatever host the Location
// points at. The caller's status check turns the resulting 3xx response into
// a clear *Error instead of it being followed silently.
func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout: defaultTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// AddHeader adds a custom header that will be sent with every request.
func (c *Client) AddHeader(key, value string) {
	if c.Headers == nil {
		c.Headers = make(map[string]string)
	}
	c.Headers[key] = value
}

// Error is returned for any non-successful OCS call. It carries both the
// HTTP status and the OCS statuscode because, confirmed empirically, the
// same OCS statuscode means different things on different endpoints (e.g.
// 102 is "group exists" on group creation but "group does not exist" when
// adding a user to a group, and deleting a missing group answers HTTP 400 /
// statuscode 101 rather than 404) — so each object-type file interprets the
// codes of its own endpoints, and nothing here keeps a global code table.
type Error struct {
	Method string
	Path   string
	// HTTPStatus is the response's HTTP status code.
	HTTPStatus int
	// StatusCode is ocs.meta.statuscode, or 0 when the body was not an OCS
	// envelope at all (e.g. the HTTP 412 "CSRF check failed" plain JSON
	// object returned when the OCS-APIRequest header is missing).
	StatusCode int
	// Message is ocs.meta.message — frequently empty (confirmed for an
	// invalid user field key, a missing group on delete, a missing user on
	// a second delete), which is why Error() always includes the
	// method/path/codes rather than relying on it.
	Message string
	// Body holds a truncated raw body when the response was not an OCS
	// envelope, so the diagnostic still shows what the server said.
	Body string
}

func (e *Error) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Nextcloud API error on %s %s: HTTP %d", e.Method, e.Path, e.HTTPStatus)
	if e.StatusCode != 0 {
		fmt.Fprintf(&b, ", OCS status %d", e.StatusCode)
	}
	switch {
	case e.Message != "":
		fmt.Fprintf(&b, ": %s", e.Message)
	case e.Body != "":
		fmt.Fprintf(&b, ": %s", e.Body)
	}
	return b.String()
}

// IsStatus reports whether err is an *Error with the given HTTP status and,
// when ocsStatus is non-zero, the given OCS statuscode as well.
func IsStatus(err error, httpStatus, ocsStatus int) bool {
	var e *Error
	if !errors.As(err, &e) {
		return false
	}
	if e.HTTPStatus != httpStatus {
		return false
	}
	return ocsStatus == 0 || e.StatusCode == ocsStatus
}

// unknownRouteMessage starts the message of the OCS answer to a path no app
// handles, e.g. any call to an app that isn't enabled (confirmed: HTTP 404 /
// OCS 998 "Invalid query, please check the syntax. ..."; not translated).
const unknownRouteMessage = "Invalid query"

// IsNotFound reports whether err is Nextcloud itself answering HTTP 404 in
// an OCS envelope — the "object does not exist" signal on endpoints that
// use one (e.g. GET/DELETE of a user). Endpoints that signal absence
// differently must be checked with IsStatus by their own object-type file.
//
// Any other 404 says nothing about the object, and treating it as "gone"
// would drop a live resource from the state or report a deletion that never
// happened: an HTML page from a web server or proxy (no OCS envelope, so no
// StatusCode), or Nextcloud not knowing the route at all. The 998 code alone
// can't tell the latter apart: deleting a missing user is a 998 too.
func IsNotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) &&
		e.HTTPStatus == http.StatusNotFound &&
		e.StatusCode != 0 &&
		!strings.HasPrefix(e.Message, unknownRouteMessage)
}

// ocsEnvelope is the {"ocs":{"meta":{...},"data":...}} wrapper around every
// OCS response. data is kept raw: confirmed empirically that it is an
// object on most successes but the empty ARRAY `[]` on every error and on
// several successes that return nothing — decoding it straight into a
// struct would fail on those.
type ocsEnvelope struct {
	OCS struct {
		Meta struct {
			Status     string `json:"status"`
			StatusCode int    `json:"statuscode"`
			Message    string `json:"message"`
		} `json:"meta"`
		Data json.RawMessage `json:"data"`
	} `json:"ocs"`
}

// ocs sends a request to an OCS v2 endpoint (path is relative to
// /ocs/v2.php, e.g. "/cloud/users/alice" — callers must url.PathEscape
// every path segment that comes from user input) and decodes
// ocs.data into out (skipped when out is nil). body, when non-nil, is
// encoded as JSON — confirmed empirically that every write endpoint used
// so far accepts a JSON body (including the body of a DELETE).
func (c *Client) ocs(ctx context.Context, method, path string, body, out any) error {
	return c.ocsWithTimeout(ctx, method, path, body, out, 0)
}

// ocsWithTimeout is ocs with a different overall timeout (0 keeps the
// client's), for calls known to be slow (e.g. installing an app from the
// app store, which downloads it).
func (c *Client) ocsWithTimeout(ctx context.Context, method, path string, body, out any, timeout time.Duration) error {
	var reqBody []byte
	if body != nil {
		var err error
		reqBody, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("error encoding request body for %s %s: %w", method, path, err)
		}
	}

	resp, err := c.doWithTimeout(ctx, method, ocsBasePath+path, reqBody, timeout)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return fmt.Errorf("error reading response of %s %s: %w", method, path, err)
	}

	var env ocsEnvelope
	isOCS := json.Unmarshal(raw, &env) == nil && env.OCS.Meta.Status != ""

	if !isOCS {
		apiErr := &Error{Method: method, Path: path, HTTPStatus: resp.StatusCode, Body: truncate(string(raw), maxErrorBodyBytes)}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			apiErr.Message = "response is not an OCS envelope (is the endpoint the Nextcloud root URL?)"
		}
		return apiErr
	}

	// OCS v2 success is HTTP 2xx with statuscode 200 (v1's legacy 100 is
	// accepted too, defensively). Anything else is an error even on a 2xx.
	meta := env.OCS.Meta
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || (meta.StatusCode != 200 && meta.StatusCode != 100) {
		message := meta.Message
		// Confirmed on the user_oidc app's OCS API: the real error text is
		// in data.message while meta.message is "" (e.g. a duplicate
		// provider -> 409, data {"message":"Provider with the given
		// identifier already exists"}). data is [] on most core errors, in
		// which case this decode simply fails and is ignored.
		if message == "" {
			var dataMsg struct {
				Message string `json:"message"`
			}
			if json.Unmarshal(env.OCS.Data, &dataMsg) == nil {
				message = dataMsg.Message
			}
		}
		return &Error{
			Method:     method,
			Path:       path,
			HTTPStatus: resp.StatusCode,
			StatusCode: meta.StatusCode,
			Message:    message,
		}
	}

	if out == nil {
		return nil
	}
	if err := json.Unmarshal(env.OCS.Data, out); err != nil {
		return fmt.Errorf("error decoding response data of %s %s: %w", method, path, err)
	}
	return nil
}

// do builds and sends a request against path (relative to BaseURL),
// applying authentication and the headers every call needs.
//
// It retries a 429 or 5xx response with bounded exponential backoff (full
// jitter, capped at maxRetryDelay, honoring a Retry-After header when
// present up to maxRetryAfterDelay). The policy is method-aware: a 429 or
// 503 is retried for every method, since both conventionally mean the
// request was rejected before being processed; a 500/502/504 is only
// retried for GET, since for a POST/PUT/DELETE it doesn't rule out the
// request having already taken effect server-side.
func (c *Client) do(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	return c.doWithTimeout(ctx, method, path, body, 0)
}

// doWithTimeout is do with a different overall timeout than the
// HTTPClient's (0 keeps it) — for the few endpoints known to be slow by
// design (e.g. an external storage write, which tests the storage's
// connectivity before answering).
func (c *Client) doWithTimeout(ctx context.Context, method, path string, body []byte, timeout time.Duration) (*http.Response, error) {
	hc := c.HTTPClient
	if timeout > 0 {
		custom := *c.HTTPClient
		custom.Timeout = timeout
		hc = &custom
	}
	for attempt := 0; ; attempt++ {
		var reqBody io.Reader
		if body != nil {
			reqBody = bytes.NewReader(body)
		}

		req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reqBody)
		if err != nil {
			return nil, fmt.Errorf("error creating request %s %s: %w", method, path, err)
		}

		req.SetBasicAuth(c.Username, c.Password)
		// Confirmed empirically: without this header every OCS call is
		// rejected with HTTP 412 {"message":"CSRF check failed"}.
		req.Header.Set("OCS-APIRequest", "true")
		// Confirmed empirically to be enough to get JSON back (no
		// ?format=json query parameter needed).
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if c.UserAgent != "" {
			req.Header.Set("User-Agent", c.UserAgent)
		}
		for key, value := range c.Headers {
			req.Header.Set(key, value)
		}

		resp, err := hc.Do(req)
		if err != nil {
			return nil, fmt.Errorf("error calling %s %s: %w", method, path, err)
		}

		if attempt >= maxRetries || !isRetryableStatus(method, resp.StatusCode) {
			return resp, nil
		}

		delay := retryDelay(resp, attempt)
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyBytes))
		resp.Body.Close()

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
	}
}

// isRetryableStatus reports whether a response is worth retrying — see
// do()'s doc comment for the method-aware reasoning.
func isRetryableStatus(method string, status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return true
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusGatewayTimeout:
		return method == http.MethodGet
	default:
		return false
	}
}

// retryDelay picks how long to wait before the next attempt: the
// response's Retry-After header if present and sane, otherwise a capped
// exponential backoff with full jitter.
func retryDelay(resp *http.Response, attempt int) time.Duration {
	if d, ok := parseRetryAfter(resp.Header.Get("Retry-After")); ok {
		return d
	}

	delay := retryBaseDelay * time.Duration(1<<attempt)
	if delay > maxRetryDelay {
		delay = maxRetryDelay
	}
	return time.Duration(rand.Int63n(int64(delay)))
}

// parseRetryAfter parses a Retry-After header value, either delay-seconds
// or an HTTP-date, capped at maxRetryAfterDelay so a misbehaving endpoint
// can't stall an apply for an arbitrary amount of time.
func parseRetryAfter(value string) (time.Duration, bool) {
	if value == "" {
		return 0, false
	}

	var delay time.Duration
	if seconds, err := strconv.Atoi(value); err == nil {
		if seconds < 0 {
			return 0, false
		}
		delay = time.Duration(seconds) * time.Second
	} else if t, err := http.ParseTime(value); err == nil {
		delay = time.Until(t)
		if delay < 0 {
			return 0, false
		}
	} else {
		return 0, false
	}

	if delay > maxRetryAfterDelay {
		delay = maxRetryAfterDelay
	}
	return delay, true
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "...(truncated)"
}
