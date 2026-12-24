//go:build browser

package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

func TestRodPoolRequestPolicyAllowsGETReadonly(t *testing.T) {
	server := newBrowserTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><title>Policy GET</title><h1>allowed</h1>`))
	})
	pool := newBrowserPool(t, WithRequestPolicy(ReadOnlyRequestPolicy()))
	ctx := newBrowserTestContext(t, 20*time.Second)
	item, err := pool.FetchPage(ctx, PageRequest{URL: server.URL + "/page"})
	handleBrowserUnavailable(t, err)
	if err != nil {
		t.Fatalf("FetchPage(readonly GET) error = %v, want nil", err)
	}
	if item.Title != "Policy GET" {
		t.Fatalf("FetchPage(readonly GET) title = %q", item.Title)
	}
}

func TestRodPoolRequestPolicyBlocksPOSTReadonly(t *testing.T) {
	var postHits atomic.Int64
	server := newBrowserTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><title>POST policy</title>
<script>
fetch('/post', {method: 'POST'})
  .then(() => {})
  .catch(() => {});
</script>`))
		case "/post":
			postHits.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	})
	pool := newBrowserPool(t, WithRequestPolicy(ReadOnlyRequestPolicy()))
	ctx := newBrowserTestContext(t, 20*time.Second)
	if _, err := pool.FetchPage(ctx, PageRequest{URL: server.URL + "/page"}); err != nil {
		handleBrowserUnavailable(t, err)
		t.Fatalf("FetchPage(readonly POST) error = %v", err)
	}
	time.Sleep(time.Second)
	if postHits.Load() != 0 {
		t.Fatalf("readonly POST hits = %d, want 0", postHits.Load())
	}
}

func TestRodPoolRequestPolicyAllowsPOSTInteractive(t *testing.T) {
	var postHits atomic.Int64
	server := newBrowserTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><title>POST policy</title>
<script>
fetch('/post', {method: 'POST'})
  .then(() => {})
  .catch(() => {});
</script>`))
		case "/post":
			postHits.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	})
	pool := newBrowserPool(t, WithRequestPolicy(InteractiveRequestPolicy()))
	ctx := newBrowserTestContext(t, 20*time.Second)
	if _, err := pool.FetchPage(ctx, PageRequest{URL: server.URL + "/page"}); err != nil {
		handleBrowserUnavailable(t, err)
		t.Fatalf("FetchPage(interactive POST) error = %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for postHits.Load() != 1 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if postHits.Load() != 1 {
		t.Fatalf("interactive POST hits = %d, want 1", postHits.Load())
	}
}

func TestRodPoolReadonlyBlocksPageDownload(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	server := newBrowserTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><title>Download policy</title>
<a id="download" href="/fixture.txt" download="fixture.txt">Download</a>`))
		case "/fixture.txt":
			w.Header().Set("Content-Disposition", `attachment; filename="fixture.txt"`)
			_, _ = w.Write([]byte("fixture"))
		default:
			http.NotFound(w, r)
		}
	})
	pool := newBrowserPool(t, WithRequestPolicy(ReadOnlyRequestPolicy()))
	ctx := newBrowserTestContext(t, 20*time.Second)
	page, err := pool.OpenPage(ctx, OpenPageRequest{
		ProfileName: "readonly-download", SessionName: "live", URL: server.URL + "/page",
	})
	handleBrowserUnavailable(t, err)
	if err != nil {
		t.Fatalf("OpenPage() error = %v", err)
	}
	defer func() {
		_ = pool.ClosePage(context.Background(), PageSelection{
			ProfileName: "readonly-download", SessionName: "live", PageID: page.ID,
		})
	}()
	if err := pool.Click(ctx, InteractionRequest{
		ProfileName: "readonly-download", SessionName: "live", PageID: page.ID, Selector: "#download",
	}); err != nil {
		t.Fatalf("click download link: %v", err)
	}
	time.Sleep(500 * time.Millisecond)
	if err := filepath.Walk(home, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !info.IsDir() && info.Name() == "fixture.txt" {
			t.Fatalf("readonly download wrote %s", path)
		}
		return nil
	}); err != nil {
		t.Fatalf("walk home: %v", err)
	}
}

func TestRodPoolInteractiveAllowsPageDownload(t *testing.T) {
	server := newBrowserTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><title>Download policy</title>
<a id="download" href="/fixture.txt" download="fixture.txt">Download</a>`))
		case "/fixture.txt":
			w.Header().Set("Content-Disposition", `attachment; filename="fixture.txt"`)
			_, _ = w.Write([]byte("fixture"))
		default:
			http.NotFound(w, r)
		}
	})
	pool := newBrowserPool(t, WithRequestPolicy(InteractiveRequestPolicy()))
	ctx := newBrowserTestContext(t, 20*time.Second)
	page, err := pool.OpenPage(ctx, OpenPageRequest{URL: server.URL + "/page"})
	if err != nil {
		handleBrowserUnavailable(t, err)
		t.Fatalf("OpenPage(download page) error = %v", err)
	}
	path := filepath.Join(t.TempDir(), "fixture.txt")
	result, err := pool.Download(ctx, DownloadRequest{PageID: page.ID, Selector: "#download", Path: path})
	if err != nil {
		t.Fatalf("Download(interactive) error = %v", err)
	}
	requireFilePrefix(t, result.Path, "fixture")
}

func TestRodPoolReadonlyBlocksWebSocket(t *testing.T) {
	var handshakes atomic.Int64
	server := newBrowserTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><title>WebSocket readonly</title><body><script>
try {
  const socket = new WebSocket('ws://' + location.host + '/socket');
  socket.onopen = () => document.body.append('ws-open');
  socket.onerror = () => document.body.append('ws-error');
} catch (error) {
  document.body.append('ws-blocked');
}
</script>`))
		case "/socket":
			handshakes.Add(1)
			websocket.Handler(func(connection *websocket.Conn) {
				_ = connection.Close()
			}).ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	})
	pool := newBrowserPool(t, WithRequestPolicy(ReadOnlyRequestPolicy()))
	ctx := newBrowserTestContext(t, 20*time.Second)
	page, err := pool.OpenPage(ctx, OpenPageRequest{
		ProfileName: "websocket",
		SessionName: "readonly",
		URL:         server.URL + "/page",
	})
	handleBrowserUnavailable(t, err)
	if err != nil {
		t.Fatalf("OpenPage(readonly websocket) error = %v, want nil", err)
	}
	waitForAccessibilityText(t, ctx, pool, AccessibilityRequest{
		ProfileName: "websocket",
		SessionName: "readonly",
		PageID:      page.ID,
	}, "ws-blocked")
	if handshakes.Load() != 0 {
		t.Fatalf("readonly websocket handshakes = %d, want 0", handshakes.Load())
	}
}

func TestRodPoolInteractiveAllowsWebSocket(t *testing.T) {
	var handshakes atomic.Int64
	server := newBrowserTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><title>WebSocket interactive</title><body><script>
try {
  const socket = new WebSocket('ws://' + location.host + '/socket');
  socket.onopen = () => document.body.append('ws-open');
  socket.onerror = () => document.body.append('ws-error');
} catch (error) {
  document.body.append('ws-blocked');
}
</script>`))
		case "/socket":
			handshakes.Add(1)
			websocket.Handler(func(connection *websocket.Conn) {
				_ = connection.Close()
			}).ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	})
	pool := newBrowserPool(t, WithRequestPolicy(InteractiveRequestPolicy()))
	ctx := newBrowserTestContext(t, 20*time.Second)
	page, err := pool.OpenPage(ctx, OpenPageRequest{
		ProfileName: "websocket",
		SessionName: "interactive",
		URL:         server.URL + "/page",
	})
	handleBrowserUnavailable(t, err)
	if err != nil {
		t.Fatalf("OpenPage(interactive websocket) error = %v, want nil", err)
	}
	waitForAccessibilityText(t, ctx, pool, AccessibilityRequest{
		ProfileName: "websocket",
		SessionName: "interactive",
		PageID:      page.ID,
	}, "ws-open")
	deadline := time.Now().Add(5 * time.Second)
	for handshakes.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if handshakes.Load() != 1 {
		t.Fatalf("interactive websocket handshakes = %d, want 1", handshakes.Load())
	}
}

func TestRodPoolReadonlyBlocksServiceWorkerPOST(t *testing.T) {
	probe := newServiceWorkerPolicyProbe(t)
	pool := newBrowserPool(t, WithRequestPolicy(ReadOnlyRequestPolicy()))
	assertServiceWorkerFetch(t, pool, probe, "sw-blocked", 0)
}

func TestRodPoolInteractiveAllowsServiceWorkerPOST(t *testing.T) {
	probe := newServiceWorkerPolicyProbe(t)
	pool := newBrowserPool(t, WithRequestPolicy(InteractiveRequestPolicy()))
	assertServiceWorkerFetch(t, pool, probe, "sw-posted:204", 1)
}

type serviceWorkerPolicyProbe struct {
	server        *httptest.Server
	postHits      atomic.Int64
	scriptFetches atomic.Int64
}

func newServiceWorkerPolicyProbe(t *testing.T) *serviceWorkerPolicyProbe {
	t.Helper()
	probe := &serviceWorkerPolicyProbe{}
	probe.server = newBrowserTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><title>Service worker policy</title><body><script>
(async () => {
  try {
    const registration = await navigator.serviceWorker.register('/sw.js');
    await navigator.serviceWorker.ready;
    const channel = new MessageChannel();
    channel.port1.onmessage = (event) => document.body.append('sw-' + event.data);
    registration.active.postMessage('check', [channel.port2]);
  } catch (error) {
    document.body.append('sw-error');
  }
})();
</script>`))
		case "/sw.js":
			probe.scriptFetches.Add(1)
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = w.Write([]byte(`self.addEventListener('install', () => self.skipWaiting());
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()));
self.addEventListener('message', (event) => {
  if (event.data !== 'check') return;
  fetch('/post', {method: 'POST'})
    .then((response) => event.ports[0].postMessage('posted:' + response.status))
    .catch(() => event.ports[0].postMessage('blocked'));
});`))
		case "/post":
			probe.postHits.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	})
	return probe
}

func assertServiceWorkerFetch(
	t *testing.T,
	pool *Pool,
	probe *serviceWorkerPolicyProbe,
	wantStatus string,
	wantPostHits int64,
) {
	t.Helper()
	ctx := newBrowserTestContext(t, 30*time.Second)
	page, err := pool.OpenPage(ctx, OpenPageRequest{
		ProfileName: "service-worker",
		SessionName: "policy",
		URL:         probe.server.URL + "/page",
	})
	handleBrowserUnavailable(t, err)
	if err != nil {
		t.Fatalf("OpenPage(service worker) error = %v, want nil", err)
	}
	waitForAccessibilityText(t, ctx, pool, AccessibilityRequest{
		ProfileName: "service-worker",
		SessionName: "policy",
		PageID:      page.ID,
	}, wantStatus)
	if probe.scriptFetches.Load() == 0 {
		t.Fatal("service worker script was not fetched")
	}
	if probe.postHits.Load() != wantPostHits {
		t.Fatalf("service worker POST hits = %d, want %d", probe.postHits.Load(), wantPostHits)
	}
}
