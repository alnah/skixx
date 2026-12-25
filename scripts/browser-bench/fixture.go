package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	fixtureSlowDefaultMS = 50
	fixtureSlowMaxMS     = 2000
)

// fixtureServer serves deterministic HTML and download fixtures on loopback.
type fixtureServer struct {
	host     string
	port     int
	server   *http.Server
	listener net.Listener
}

var fixturePaths = []string{
	"/static", "/spa", "/layout", "/form", "/iframe", "/slow", "/missing",
	"/redirect", "/cookie", "/accessibility", "/screenshot", "/pdf",
	"/download", "/download-file",
}

// startFixtureServer starts a local fixture server. host only selects the URL
// host published by BaseURL; the listener always binds IPv4 loopback.
func startFixtureServer(host string) (*fixtureServer, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		host = "127.0.0.1"
	}
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen fixture server: %w", err)
	}
	address, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		_ = listener.Close()
		return nil, errors.New("fixture listener address is not TCP")
	}
	server := &http.Server{
		Handler:           fixtureMux(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	result := &fixtureServer{host: host, port: address.Port, server: server, listener: listener}
	go func() {
		_ = server.Serve(listener)
	}()
	return result, nil
}

// BaseURL returns the HTTP base URL used by benchmark commands.
func (server *fixtureServer) BaseURL() string {
	if server == nil {
		return ""
	}
	return "http://" + net.JoinHostPort(server.host, strconv.Itoa(server.port))
}

// Close shuts the fixture server down and releases its listener.
func (server *fixtureServer) Close() error {
	if server == nil || server.server == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return server.server.Shutdown(ctx)
}

func fixtureMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/static", staticFixture)
	mux.HandleFunc("/spa", spaFixture)
	mux.HandleFunc("/layout", layoutFixture)
	mux.HandleFunc("/form", formFixture)
	mux.HandleFunc("/iframe", iframeFixture)
	mux.HandleFunc("/slow", slowFixture)
	mux.HandleFunc("/missing", missingFixture)
	mux.HandleFunc("/redirect", redirectFixture)
	mux.HandleFunc("/cookie", cookieFixture)
	mux.HandleFunc("/accessibility", accessibilityFixture)
	mux.HandleFunc("/screenshot", screenshotFixture)
	mux.HandleFunc("/pdf", pdfFixture)
	mux.HandleFunc("/download", downloadFixture)
	mux.HandleFunc("/download-file", downloadFileFixture)
	mux.HandleFunc("/", func(writer http.ResponseWriter, _ *http.Request) {
		writeFixtureHTML(writer, http.StatusNotFound, "<!doctype html><title>Not Found</title><p>fixture route missing</p>")
	})
	return mux
}

func fixtureCaseTable() []string {
	result := append([]string(nil), fixturePaths...)
	return result
}

func fixtureRouteNames() []string {
	return fixtureCaseTable()
}

func writeFixtureHTML(writer http.ResponseWriter, status int, body string) {
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	writer.Header().Set("Cache-Control", "no-store")
	writer.WriteHeader(status)
	_, _ = writer.Write([]byte(body))
}

func staticFixture(writer http.ResponseWriter, _ *http.Request) {
	writeFixtureHTML(writer, http.StatusOK, `<!doctype html>
<html><head><title>Static Fixture</title></head>
<body><main><h1>Static Fixture</h1>
<p>stable benchmark content for the Skixx browser benchmark.</p>
<p>Second paragraph with deterministic words for text extraction.</p>
</main></body></html>`)
}

func spaFixture(writer http.ResponseWriter, _ *http.Request) {
	writeFixtureHTML(writer, http.StatusOK, `<!doctype html>
<html><head><title>SPA Fixture</title></head>
<body><main><h1>SPA Fixture</h1>
<div id="spa-root">loading</div>
<script>document.getElementById("spa-root").textContent = "SPA rendered content";</script>
</main></body></html>`)
}

func layoutFixture(writer http.ResponseWriter, _ *http.Request) {
	writeFixtureHTML(writer, http.StatusOK, `<!doctype html>
<html><head><title>CSS Layout Fixture</title>
<style>
body { margin: 16px; font-family: sans-serif; }
.layout-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
.layout-card { padding: 12px; border: 1px solid #456; background: #eef; }
</style></head>
<body><main><h1>CSS Layout Fixture</h1>
<div class="layout-grid"><div class="layout-card">left column</div>
<div class="layout-card">right column</div></div>
</main></body></html>`)
}

func formFixture(writer http.ResponseWriter, _ *http.Request) {
	writeFixtureHTML(writer, http.StatusOK, `<!doctype html>
<html><head><title>Form Fixture</title></head>
<body><main><h1>Form Fixture</h1>
<form><label for="name">Name</label>
<input id="name" name="name" type="text" value="">
<button id="action" type="button" onclick="document.title = 'Form action clicked'">Action</button>
</form><p id="result">idle</p></main></body></html>`)
}

func iframeFixture(writer http.ResponseWriter, _ *http.Request) {
	writeFixtureHTML(writer, http.StatusOK, `<!doctype html>
<html><head><title>Iframe Fixture</title></head>
<body><main><h1>Iframe Fixture</h1>
<iframe src="/static" title="Static Fixture Frame" width="320" height="180"></iframe>
</main></body></html>`)
}

func slowFixture(writer http.ResponseWriter, request *http.Request) {
	delayMS := fixtureSlowDefaultMS
	if raw := strings.TrimSpace(request.URL.Query().Get("ms")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 1 && parsed <= fixtureSlowMaxMS {
			delayMS = parsed
		}
	}
	timer := time.NewTimer(time.Duration(delayMS) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-request.Context().Done():
		return
	case <-timer.C:
	}
	writeFixtureHTML(writer, http.StatusOK, `<!doctype html>
<html><head><title>Slow Fixture</title></head>
<body><main><h1>Slow Fixture</h1><p>delayed response fixture</p></main></body></html>`)
}

func missingFixture(writer http.ResponseWriter, _ *http.Request) {
	writeFixtureHTML(writer, http.StatusNotFound, `<!doctype html>
<html><head><title>Not Found Fixture</title></head>
<body><main><h1>Not Found Fixture</h1><p>404 benchmark fixture</p></main></body></html>`)
}

func redirectFixture(writer http.ResponseWriter, request *http.Request) {
	http.Redirect(writer, request, "/static", http.StatusFound)
}

func cookieFixture(writer http.ResponseWriter, _ *http.Request) {
	http.SetCookie(writer, &http.Cookie{
		Name: "skixx_fixture", Value: "1", Path: "/",
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
	writeFixtureHTML(writer, http.StatusOK, `<!doctype html>
<html><head><title>Cookie Fixture</title></head>
<body><main><h1>Cookie Fixture</h1>
<p id="cookie-value">cookie fixture ready</p>
<script>document.getElementById("cookie-value").textContent = document.cookie;</script>
</main></body></html>`)
}

func accessibilityFixture(writer http.ResponseWriter, _ *http.Request) {
	writeFixtureHTML(writer, http.StatusOK, `<!doctype html>
<html><head><title>Accessibility Fixture</title></head>
<body><main><h1>Accessibility Fixture</h1>
<label for="email">Email</label>
<input id="email" type="email" value="bench@example.test">
<label><input id="subscribe" type="checkbox" checked> Subscribe</label>
<button id="submit" type="button" aria-label="Submit fixture">Submit</button>
</main></body></html>`)
}

func screenshotFixture(writer http.ResponseWriter, _ *http.Request) {
	writeFixtureHTML(writer, http.StatusOK, `<!doctype html>
<html><head><title>Screenshot Fixture</title>
<style>
body { margin: 0; padding: 24px; font-family: sans-serif; background: #f5f7fb; }
.screenshot-card { width: 640px; padding: 32px; color: #102a43;
  background: linear-gradient(135deg, #d9e2ec, #9fb3c8); border: 4px solid #102a43; }
</style></head>
<body><main class="screenshot-card"><h1>Screenshot Fixture</h1>
<p>Deterministic screenshot page for browser capture benchmarks.</p>
</main></body></html>`)
}

func pdfFixture(writer http.ResponseWriter, _ *http.Request) {
	writeFixtureHTML(writer, http.StatusOK, `<!doctype html>
<html><head><title>PDF Fixture</title></head>
<body><main><h1>PDF Fixture</h1>
<p>printable PDF fixture with a stable heading and paragraph.</p>
<p>Second line of text for the PDF capture benchmark.</p>
</main></body></html>`)
}

func downloadFixture(writer http.ResponseWriter, _ *http.Request) {
	writeFixtureHTML(writer, http.StatusOK, `<!doctype html>
<html><head><title>Download Fixture</title></head>
<body><main><h1>Download Fixture</h1>
<a id="download-link" href="/download-file" download>Download fixture</a>
</main></body></html>`)
}

func downloadFileFixture(writer http.ResponseWriter, _ *http.Request) {
	writer.Header().Set("Content-Type", "text/plain; charset=utf-8")
	writer.Header().Set("Content-Disposition", `attachment; filename="skixx-benchmark.txt"`)
	writer.Header().Set("Cache-Control", "no-store")
	writer.WriteHeader(http.StatusOK)
	_, _ = writer.Write([]byte("skixx-benchmark-download\n" + html.EscapeString("stable download fixture") + "\n"))
}
