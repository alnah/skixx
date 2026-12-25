//go:build !windows

package supervisor_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/supervisor"
)

func TestServerBrowserStartUsesRequestEngine(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	launcher := &browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}}
	connection := newBrowserTestConnection()
	connector := newBrowserTestConnector(map[string]*browserTestConnection{"ws://owned": connection})
	var gotOptions browser.PersistentServiceOptions
	factory := func(options browser.PersistentServiceOptions) *browser.PersistentService {
		gotOptions = options
		options.Launcher = launcher
		options.Connector = connector
		return browser.NewPersistentService(options)
	}
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		BrowserEngine:            "moli",
		PersistentServiceFactory: factory,
	})
	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserStart, map[string]any{
		"scope":  "local",
		"engine": "chrome",
	}, browserRequestMetadata(t, cwd, dirs.Local, dirs.Global))
	if reply.Error != nil {
		t.Fatalf("browser.start with engine chrome error = %#v, want nil", reply.Error)
	}
	result := decodeBrowserResult[supervisor.BrowserStatusResult](t, reply)
	if gotOptions.Engine != browser.EngineChrome || result.Engine != "chrome" {
		t.Fatalf("factory engine = %q, result engine = %q, want chrome", gotOptions.Engine, result.Engine)
	}
}

func TestServerBrowserStartObscuraReportsCapabilityError(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	launcher := &browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}}
	connection := newBrowserTestConnection()
	connector := newBrowserTestConnector(map[string]*browserTestConnection{"ws://owned": connection})
	factory := func(options browser.PersistentServiceOptions) *browser.PersistentService {
		options.Launcher = launcher
		options.Connector = connector
		return browser.NewPersistentService(options)
	}
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: factory,
	})
	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserStart, map[string]any{
		"scope":  "local",
		"engine": "obscura",
	}, browserRequestMetadata(t, cwd, dirs.Local, dirs.Global))
	if reply.Error == nil || reply.Error.Code != "browser_capability_unsupported" {
		t.Fatalf("obscura browser.start error = %#v, want browser_capability_unsupported", reply.Error)
	}
	engineField := reflect.ValueOf(reply.Error).Elem().FieldByName("Engine")
	capabilityField := reflect.ValueOf(reply.Error).Elem().FieldByName("Capability")
	if !engineField.IsValid() || !capabilityField.IsValid() {
		t.Fatal("CallError has no Engine or Capability field")
	}
	if engineField.String() != "obscura" || capabilityField.String() != "persistent_sessions" {
		t.Fatalf("capability error details = %#v, want obscura persistent_sessions", reply.Error)
	}
}

func TestServerBrowserRequestRejectsUnknownEngine(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{})
	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserStart, map[string]any{
		"scope":  "local",
		"engine": "firefox",
	}, browserRequestMetadata(t, cwd, dirs.Local, dirs.Global))
	if reply.Error == nil || reply.Error.Code != "browser_engine_unknown" {
		t.Fatalf("unknown engine error = %#v, want browser_engine_unknown", reply.Error)
	}
}

func TestClientBrowserCallsPropagateEngine(t *testing.T) {
	client, daemon := newBrowserClient(t, func(call browserClientCall) supervisor.Reply {
		switch call.method {
		case supervisor.MethodBrowserStart:
			return browserClientReply(t, supervisor.BrowserStatusResult{Status: "running", Engine: "chrome"})
		case supervisor.MethodFetchRendered:
			return browserClientReply(t, supervisor.FetchRenderedResult{
				URL:  "https://example.test/page",
				HTML: "<html></html>",
			})
		default:
			return browserClientReply(t, struct{}{})
		}
	})

	startRequest := browser.StartRequest{Scope: "local"}
	setEngineReflect(t, &startRequest, browser.EngineChrome)
	if _, err := client.Start(context.Background(), startRequest); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	pageRequest := browser.PageRequest{URL: "https://example.test/page"}
	setEngineReflect(t, &pageRequest, browser.EngineObscura)
	if _, err := client.FetchRenderedPage(context.Background(), pageRequest); err != nil {
		t.Fatalf("FetchRenderedPage() error = %v", err)
	}

	daemon.mu.Lock()
	calls := append([]browserClientCall(nil), daemon.calls...)
	daemon.mu.Unlock()
	want := map[string]string{
		supervisor.MethodBrowserStart:  "chrome",
		supervisor.MethodFetchRendered: "obscura",
	}
	seen := map[string]bool{}
	for _, call := range calls {
		engine, ok := want[call.method]
		if !ok {
			continue
		}
		var params struct {
			Engine string `json:"engine"`
		}
		if err := json.Unmarshal(call.params, &params); err != nil {
			t.Fatalf("decode %s params %s: %v", call.method, call.params, err)
		}
		if params.Engine != engine {
			t.Fatalf("%s engine = %q, want %q; params: %s", call.method, params.Engine, engine, call.params)
		}
		seen[call.method] = true
	}
	for method := range want {
		if !seen[method] {
			t.Fatalf("missing client call %s", method)
		}
	}
}

func setEngineReflect(t *testing.T, target any, engine browser.Engine) {
	t.Helper()
	field := reflect.ValueOf(target).Elem().FieldByName("Engine")
	if !field.IsValid() || !field.CanSet() {
		t.Fatalf("%T has no settable Engine field", target)
	}
	field.SetString(string(engine))
}

func TestClientBrowserMapsEngineErrors(t *testing.T) {
	tests := []struct {
		code string
		want error
	}{
		{code: "browser_engine_unknown", want: browser.ErrEngineUnknown},
		{code: "browser_engine_not_installed", want: browser.ErrEngineNotInstalled},
		{code: "browser_engine_unavailable", want: browser.ErrEngineUnavailable},
		{code: "browser_capability_unsupported", want: browser.ErrCapabilityUnsupported},
		{code: "browser_engine_profile_mismatch", want: browser.ErrEngineProfileMismatch},
	}
	for _, test := range tests {
		t.Run(test.code, func(t *testing.T) {
			client, _ := newBrowserClient(t, func(browserClientCall) supervisor.Reply {
				return browserClientError(test.code, strings.TrimSpace(test.code))
			})
			_, err := client.OpenPage(context.Background(), browser.OpenPageRequest{URL: "https://example.test"})
			if !errors.Is(err, test.want) {
				t.Fatalf("OpenPage() error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestServerFetchRenderedSelectsRequestedEnginePool(t *testing.T) {
	worker := newFakePoolWorker("<html>obscura</html>")
	pool := newFakePool(worker)
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		BrowserEngine: "moli",
		Pools: map[browser.Engine]*browser.Pool{
			browser.EngineObscura: pool,
		},
	})
	reply := callBrowserServer(t, httpServer, supervisor.MethodFetchRendered, map[string]any{
		"url":    "https://example.test/page",
		"engine": "obscura",
	}, nil)
	if reply.Error != nil {
		t.Fatalf("fetch-rendered engine obscura error = %#v, want nil", reply.Error)
	}
	result := decodeBrowserResult[supervisor.FetchRenderedResult](t, reply)
	if !strings.Contains(result.HTML, "obscura") {
		t.Fatalf("fetch-rendered HTML = %q, want obscura worker output", result.HTML)
	}
	missing := callBrowserServer(t, httpServer, supervisor.MethodFetchRendered, map[string]any{
		"url":    "https://example.test/page",
		"engine": "chrome",
	}, nil)
	if missing.Error == nil || missing.Error.Code != supervisor.CodeMethodFailed {
		t.Fatalf("fetch-rendered missing pool error = %#v, want method failed", missing.Error)
	}
}

func TestServerBrowserHandlersRejectUnknownEngine(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)
	path := filepath.Join(cwd, "artifact.bin")
	cases := []struct {
		method string
		params map[string]any
	}{
		{supervisor.MethodBrowserStart, map[string]any{"engine": "firefox", "scope": "local"}},
		{supervisor.MethodBrowserStop, map[string]any{"engine": "firefox", "scope": "local"}},
		{supervisor.MethodBrowserStatus, map[string]any{"engine": "firefox", "scope": "local"}},
		{supervisor.MethodBrowserConnect, map[string]any{"engine": "firefox", "host_port": "127.0.0.1:9222"}},
		{supervisor.MethodBrowserOpen, map[string]any{"engine": "firefox", "url": "https://example.test/page"}},
		{supervisor.MethodBrowserPages, map[string]any{"engine": "firefox"}},
		{supervisor.MethodBrowserSwitch, map[string]any{"engine": "firefox", "page_id": "page-1"}},
		{supervisor.MethodBrowserClosePage, map[string]any{"engine": "firefox", "page_id": "page-1"}},
		{supervisor.MethodBrowserClick, map[string]any{"engine": "firefox", "selector": "#target"}},
		{supervisor.MethodBrowserInput, map[string]any{"engine": "firefox", "selector": "#target", "text": "hello"}},
		{supervisor.MethodBrowserWait, map[string]any{"engine": "firefox", "selector": "#target", "state": "visible"}},
		{supervisor.MethodBrowserAccessibility, map[string]any{"engine": "firefox"}},
		{supervisor.MethodBrowserChallenge, map[string]any{"engine": "firefox"}},
		{supervisor.MethodBrowserScreenshot, map[string]any{
			"engine": "firefox", "url": "https://example.test/page", "path": path,
		}},
		{supervisor.MethodBrowserPDF, map[string]any{"engine": "firefox", "url": "https://example.test/page", "path": path}},
		{supervisor.MethodBrowserDownload, map[string]any{"engine": "firefox", "selector": "#target", "path": path}},
		{supervisor.MethodBrowserMetadata, map[string]any{"engine": "firefox", "url": "https://example.test/page"}},
		{supervisor.MethodBrowserPrune, map[string]any{"engine": "firefox"}},
		{supervisor.MethodBrowserReap, map[string]any{"engine": "firefox", "all": true}},
		{supervisor.MethodFetchRendered, map[string]any{"engine": "firefox", "url": "https://example.test/page"}},
	}
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{})
	for _, test := range cases {
		t.Run(test.method, func(t *testing.T) {
			reply := callBrowserServer(t, httpServer, test.method, test.params, headers)
			if reply.Error == nil || reply.Error.Code != "browser_engine_unknown" {
				t.Fatalf("%s unknown engine error = %#v, want browser_engine_unknown", test.method, reply.Error)
			}
		})
	}
}
