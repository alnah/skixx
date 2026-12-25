package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestFixtureServerServesDeterministicRoutes(t *testing.T) {
	server, err := startFixtureServer("127.0.0.1")
	if err != nil {
		t.Fatalf("startFixtureServer() error = %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	base := server.BaseURL()
	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	tests := []struct {
		path        string
		status      int
		contentType string
		contains    []string
		location    string
		setCookie   string
	}{
		{
			path: "/static", status: 200, contentType: "text/html",
			contains: []string{"Static Fixture", "stable benchmark content"},
		},
		{
			path: "/spa", status: 200, contentType: "text/html",
			contains: []string{"SPA Fixture", "spa-root", "SPA rendered content"},
		},
		{
			path: "/layout", status: 200, contentType: "text/html",
			contains: []string{"CSS Layout Fixture", "layout-grid"},
		},
		{
			path: "/form", status: 200, contentType: "text/html",
			contains: []string{"Form Fixture", `id="name"`, `id="action"`},
		},
		{
			path: "/iframe", status: 200, contentType: "text/html",
			contains: []string{"Iframe Fixture", "<iframe"},
		},
		{path: "/slow?ms=1", status: 200, contentType: "text/html", contains: []string{"Slow Fixture"}},
		{path: "/missing", status: 404, contentType: "text/html", contains: []string{"Not Found Fixture"}},
		{path: "/redirect", status: 302, location: "/static"},
		{
			path: "/cookie", status: 200, contentType: "text/html", setCookie: "skixx_fixture=1",
			contains: []string{"Cookie Fixture"},
		},
		{
			path: "/accessibility", status: 200, contentType: "text/html",
			contains: []string{"Accessibility Fixture", "Email", "Submit fixture"},
		},
		{
			path: "/screenshot", status: 200, contentType: "text/html",
			contains: []string{"Screenshot Fixture", "screenshot-card"},
		},
		{
			path: "/pdf", status: 200, contentType: "text/html",
			contains: []string{"PDF Fixture", "printable PDF fixture"},
		},
		{
			path: "/download", status: 200, contentType: "text/html",
			contains: []string{"Download Fixture", "download-link"},
		},
		{
			path: "/download-file", status: 200, contentType: "text/plain",
			contains: []string{"skixx-benchmark-download"},
		},
	}
	for _, tt := range tests {
		t.Run(strings.ReplaceAll(tt.path, "/", "_"), func(t *testing.T) {
			request, requestErr := http.NewRequestWithContext(
				context.Background(), http.MethodGet, base+tt.path, nil,
			)
			if requestErr != nil {
				t.Fatalf("NewRequest(%s): %v", tt.path, requestErr)
			}
			response, getErr := client.Do(request)
			if getErr != nil {
				t.Fatalf("GET %s error = %v", tt.path, getErr)
			}
			defer func() { _ = response.Body.Close() }()
			body, readErr := io.ReadAll(response.Body)
			if readErr != nil {
				t.Fatalf("read %s body: %v", tt.path, readErr)
			}
			if response.StatusCode != tt.status {
				t.Fatalf("GET %s status = %d, want %d", tt.path, response.StatusCode, tt.status)
			}
			if tt.location != "" && response.Header.Get("Location") != tt.location {
				t.Fatalf("GET %s Location = %q, want %q", tt.path, response.Header.Get("Location"), tt.location)
			}
			if tt.setCookie != "" && !strings.Contains(response.Header.Get("Set-Cookie"), tt.setCookie) {
				t.Fatalf("GET %s Set-Cookie = %q, want %q",
					tt.path, response.Header.Get("Set-Cookie"), tt.setCookie)
			}
			if tt.contentType != "" && !strings.Contains(response.Header.Get("Content-Type"), tt.contentType) {
				t.Fatalf("GET %s Content-Type = %q, want %q",
					tt.path, response.Header.Get("Content-Type"), tt.contentType)
			}
			for _, want := range tt.contains {
				if !strings.Contains(string(body), want) {
					t.Fatalf("GET %s body missing %q:\n%s", tt.path, want, body)
				}
			}
		})
	}
}

func TestFixtureServerBodiesAreDeterministic(t *testing.T) {
	server, err := startFixtureServer("127.0.0.1")
	if err != nil {
		t.Fatalf("startFixtureServer() error = %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	if !strings.HasPrefix(server.BaseURL(), "http://127.0.0.1:") {
		t.Fatalf("BaseURL() = %q, want 127.0.0.1 host", server.BaseURL())
	}
	for _, path := range []string{"/static", "/spa", "/layout", "/accessibility", "/screenshot", "/pdf"} {
		first := fixtureBody(t, server.BaseURL()+path)
		second := fixtureBody(t, server.BaseURL()+path)
		if first != second {
			t.Fatalf("%s body changed between requests", path)
		}
	}
}

func TestFixtureServerSlowHonorsRequestContext(t *testing.T) {
	server, err := startFixtureServer("127.0.0.1")
	if err != nil {
		t.Fatalf("startFixtureServer() error = %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.BaseURL()+"/slow?ms=500", nil)
	if err != nil {
		t.Fatalf("NewRequestWithContext: %v", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err == nil {
		_ = response.Body.Close()
		t.Fatal("slow request error = nil, want context deadline")
	}
	if !strings.Contains(err.Error(), "context deadline exceeded") {
		t.Fatalf("slow request error = %v, want context deadline", err)
	}
}

func fixtureBody(t *testing.T, url string) string {
	t.Helper()
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatalf("NewRequestWithContext %s: %v", url, err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read %s: %v", url, err)
	}
	return string(body)
}
