// Copyright (c) Anecdotes AI
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// shortBackoff makes the retry waits negligible for the duration of a test.
func shortBackoff(t *testing.T) {
	t.Helper()
	original := retryBackoffBase
	retryBackoffBase = time.Millisecond
	t.Cleanup(func() { retryBackoffBase = original })
}

// dropAfterHandlingServer serves the token exchange normally. Every other
// request is read in full, counted, and then answered by closing the
// connection without a response: the server has acted on the request, but the
// client sees only a transport error.
func dropAfterHandlingServer(t *testing.T, handled *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/apikey/exchange") {
			_, _ = w.Write([]byte("test-token"))
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		handled.Add(1)
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Error("response writer does not support hijacking")
			return
		}
		conn, _, err := hj.Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)
			return
		}
		_ = conn.Close()
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A POST whose response is lost after the server handled it must not be sent
// again: the first attempt may already have created the object, and a second
// one either duplicates it or fails on a uniqueness check, leaving the first
// object outside Terraform state.
func TestDoRequest_DoesNotResendNonIdempotentAfterTransportError(t *testing.T) {
	shortBackoff(t)
	for _, method := range []string{http.MethodPost, http.MethodPatch} {
		t.Run(method, func(t *testing.T) {
			var handled atomic.Int32
			c := newTestClient(t, dropAfterHandlingServer(t, &handled))

			_, err := c.doRequest(context.Background(), method, "/api/v1/framework", map[string]string{"framework_name": "x"})
			if err == nil {
				t.Fatal("expected an error, got none")
			}
			if got := handled.Load(); got != 1 {
				t.Errorf("server handled the %s %d times, want 1", method, got)
			}
			if !errors.Is(err, ErrOutcomeUnknown) {
				t.Errorf("expected ErrOutcomeUnknown, got: %v", err)
			}
		})
	}
}

// Idempotent methods keep their retries after a transport error.
func TestDoRequest_ResendsIdempotentAfterTransportError(t *testing.T) {
	shortBackoff(t)
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			var handled atomic.Int32
			c := newTestClient(t, dropAfterHandlingServer(t, &handled))

			_, err := c.doRequest(context.Background(), method, "/api/v1/framework", nil)
			if err == nil {
				t.Fatal("expected an error, got none")
			}
			// Go's transport may add one retry of its own for a GET on a reused
			// connection, so count at least every attempt this client makes.
			if got, want := handled.Load(), int32(maxRetries+1); got < want {
				t.Errorf("server handled the %s %d times, want at least %d", method, got, want)
			}
			if errors.Is(err, ErrOutcomeUnknown) {
				t.Errorf("an idempotent request should not report an unknown outcome: %v", err)
			}
		})
	}
}

// A POST that marks itself safe to re-send (a read or a delete sent as POST)
// keeps its retries.
func TestDoRequest_ResendsSafePostAfterTransportError(t *testing.T) {
	shortBackoff(t)
	var handled atomic.Int32
	c := newTestClient(t, dropAfterHandlingServer(t, &handled))

	_, err := c.doSafeToResendRequest(context.Background(), http.MethodPost, "/controls/control/read", map[string]string{})
	if err == nil {
		t.Fatal("expected an error, got none")
	}
	if got, want := handled.Load(), int32(maxRetries+1); got != want {
		t.Errorf("server handled the POST %d times, want %d", got, want)
	}
}

// When the connection could not be opened at all, the request never reached
// the server, so even a POST is retried.
func TestDoRequest_RetriesPostWhenConnectionNeverOpened(t *testing.T) {
	shortBackoff(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/apikey/exchange") {
			_, _ = w.Write([]byte("test-token"))
			return
		}
		calls.Add(1)
		_, _ = w.Write([]byte(`"fw-1"`))
	}))
	c := newTestClient(t, srv)

	// Close the listener so every attempt fails while dialling, then count the
	// dials through a wrapping transport.
	srv.Close()
	var dials atomic.Int32
	c.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		dials.Add(1)
		return http.DefaultTransport.RoundTrip(r)
	})

	_, err := c.doRequest(context.Background(), http.MethodPost, "/api/v1/framework", map[string]string{})
	if err == nil {
		t.Fatal("expected an error, got none")
	}
	if errors.Is(err, ErrOutcomeUnknown) {
		t.Errorf("a refused connection proves the request was not sent: %v", err)
	}
	if got, want := dials.Load(), int32(maxRetries+1); got != want {
		t.Errorf("POST attempted %d times, want %d", got, want)
	}
	if calls.Load() != 0 {
		t.Errorf("server unexpectedly handled %d requests", calls.Load())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Every create that recovers by lookup after a server error must not do so
// after an unknown outcome: the POST is sent once and nothing is looked up.
func TestCreate_UnknownOutcomeIsNotRecoveredByLookup(t *testing.T) {
	shortBackoff(t)
	creates := map[string]func(*AnecdotesClient) error{
		"CreateFramework": func(c *AnecdotesClient) error {
			_, err := c.CreateFramework(context.Background(), &FrameworkCreateRequest{FrameworkName: "tf-fw"})
			return err
		},
		"CreateControlCategory": func(c *AnecdotesClient) error {
			_, err := c.CreateControlCategory(context.Background(), &ControlCategoryCreateRequest{CategoryName: "tf-cat", FrameworkID: "fw-1"})
			return err
		},
		"CreateRequirement": func(c *AnecdotesClient) error {
			_, _, err := c.CreateRequirement(context.Background(), &RequirementCreateRequest{RequirementDescription: "tf-req"})
			return err
		},
		"CreateRole": func(c *AnecdotesClient) error {
			_, err := c.CreateRole(context.Background(), &RoleCreateRequest{Name: "tf-role"})
			return err
		},
		"CreateSamlConfiguration": func(c *AnecdotesClient) error {
			_, err := c.CreateSamlConfiguration(context.Background(), &SamlCreateRequest{DisplayName: "tf-saml"})
			return err
		},
	}
	for name, create := range creates {
		t.Run(name, func(t *testing.T) {
			var posts, others atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.HasSuffix(r.URL.Path, "/apikey/exchange"):
					_, _ = w.Write([]byte("test-token"))
				case r.Method == http.MethodPost:
					_, _ = io.Copy(io.Discard, r.Body)
					posts.Add(1)
					conn, _, _ := w.(http.Hijacker).Hijack()
					_ = conn.Close()
				default:
					others.Add(1)
					_, _ = w.Write([]byte(`[]`))
				}
			}))
			t.Cleanup(srv.Close)
			c := newTestClient(t, srv)

			err := create(c)
			if !errors.Is(err, ErrOutcomeUnknown) {
				t.Errorf("expected ErrOutcomeUnknown, got: %v", err)
			}
			if posts.Load() != 1 {
				t.Errorf("create POST sent %d times, want 1", posts.Load())
			}
			if others.Load() != 0 {
				t.Errorf("%d lookup requests after the unknown outcome, want 0", others.Load())
			}
		})
	}
}

// The response can also be lost after its headers arrive. The create was then
// most likely applied, so it is reported as an unknown outcome too. A 4xx is
// the exception: the status alone shows the server refused the request.
func TestDoRequest_TruncatedResponseBody(t *testing.T) {
	shortBackoff(t)
	cases := map[string]struct {
		method      string
		status      string
		wantUnknown bool
	}{
		"POST 200":  {http.MethodPost, "200 OK", true},
		"PATCH 200": {http.MethodPatch, "200 OK", true},
		"POST 500":  {http.MethodPost, "500 Internal Server Error", true},
		"POST 409":  {http.MethodPost, "409 Conflict", false},
		"GET 200":   {http.MethodGet, "200 OK", false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var handled atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/apikey/exchange") {
					_, _ = w.Write([]byte("test-token"))
					return
				}
				_, _ = io.Copy(io.Discard, r.Body)
				handled.Add(1)
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Errorf("hijack: %v", err)
					return
				}
				_, _ = io.WriteString(conn, "HTTP/1.1 "+tc.status+"\r\nContent-Length: 100\r\n\r\n\"fw")
				_ = conn.Close()
			}))
			t.Cleanup(srv.Close)
			c := newTestClient(t, srv)

			_, err := c.doRequest(context.Background(), tc.method, "/api/v1/framework", nil)
			if err == nil {
				t.Fatal("expected an error, got none")
			}
			if got := errors.Is(err, ErrOutcomeUnknown); got != tc.wantUnknown {
				t.Errorf("ErrOutcomeUnknown = %v, want %v: %v", got, tc.wantUnknown, err)
			}
			if got := handled.Load(); got != 1 {
				t.Errorf("server handled the request %d times, want 1", got)
			}
		})
	}
}

// A connection can also fail before the request is written: at the proxy, or
// during the TLS handshake. The server never saw the request, so a create is
// retried and is not reported as possibly applied.
func TestDoRequest_RetriesPostWhenConnectionSetupFails(t *testing.T) {
	shortBackoff(t)
	closedServer := httptest.NewServer(http.NotFoundHandler())
	closedServer.Close()
	refusingProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(refusingProxy.Close)

	// Accepts connections and closes them, so the TLS handshake never completes.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()

	proxyVia := func(raw string) *http.Transport {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Transport{Proxy: http.ProxyURL(u)}
	}
	cases := map[string]struct {
		apiURL    string
		transport *http.Transport
	}{
		"proxy unreachable":     {"https://api.example.com", proxyVia(closedServer.URL)},
		"proxy refuses CONNECT": {"https://api.example.com", proxyVia(refusingProxy.URL)},
		"TLS handshake cut off": {"https://" + ln.Addr().String(), &http.Transport{}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var handled, attempts atomic.Int32
			c := newTestClient(t, dropAfterHandlingServer(t, &handled))
			c.apiURL = tc.apiURL
			c.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				attempts.Add(1)
				return tc.transport.RoundTrip(r)
			})

			_, err := c.doRequest(context.Background(), http.MethodPost, "/api/v1/framework", nil)
			if err == nil {
				t.Fatal("expected an error, got none")
			}
			if errors.Is(err, ErrOutcomeUnknown) {
				t.Errorf("the request was never sent, but the outcome is reported as unknown: %v", err)
			}
			if got, want := attempts.Load(), int32(maxRetries+1); got != want {
				t.Errorf("POST attempted %d times, want %d", got, want)
			}
		})
	}
}

// Cancelling before the request is sent is a plain cancellation. Cancelling
// while waiting for the response leaves the outcome unknown.
func TestDoRequest_CancelledPost(t *testing.T) {
	shortBackoff(t)
	received := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/apikey/exchange") {
			_, _ = w.Write([]byte("test-token"))
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		close(received)
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	c := newTestClient(t, srv)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := c.doRequest(ctx, http.MethodPost, "/api/v1/framework", nil)
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrOutcomeUnknown) {
		t.Errorf("cancelled before sending: want a plain cancellation, got: %v", err)
	}

	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-received
		cancel()
	}()
	_, err = c.doRequest(ctx, http.MethodPost, "/api/v1/framework", nil)
	if !errors.Is(err, ErrOutcomeUnknown) {
		t.Errorf("cancelled while waiting for the response: want ErrOutcomeUnknown, got: %v", err)
	}
}

// Only a create can leave an object outside state, so only a POST suggests
// importing one.
func TestOutcomeUnknownError_AdviceMatchesMethod(t *testing.T) {
	post := (&OutcomeUnknownError{Method: http.MethodPost, Path: "/x", Err: io.EOF}).Error()
	if !strings.Contains(post, "import") {
		t.Errorf("a create should suggest importing the object: %s", post)
	}
	patch := (&OutcomeUnknownError{Method: http.MethodPatch, Path: "/x", Err: io.EOF}).Error()
	if strings.Contains(patch, "import") {
		t.Errorf("an update should not suggest importing the object: %s", patch)
	}
}
