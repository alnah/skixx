package browser_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
)

type fakeMoliCommand struct {
	ID        int64           `json:"id"`
	SessionID string          `json:"sessionId,omitempty"`
	Method    string          `json:"method"`
	Params    json.RawMessage `json:"params,omitempty"`
}

type fakeMoliServer struct {
	t                      *testing.T
	url                    string
	http                   *httptest.Server
	mu                     sync.Mutex
	next                   int
	cmds                   []fakeMoliCommand
	urls                   map[string]string
	titles                 map[string]string
	sessions               map[string]string // sessionId -> targetId
	targetSessions         map[string]string
	downloadPath           string
	html                   string
	title                  string
	status                 int
	axNodes                []any
	onFetchEnable          func(ctx context.Context, conn *websocket.Conn)
	domResolveError        string
	callFunctionValue      any
	omitNavigationStatus   bool
	emitNavigationResponse bool
	networkEnabled         map[string]bool
	dropMethod             string
}

func startFakeMoliServer(t *testing.T) *fakeMoliServer {
	t.Helper()
	return startFakeMoliServerWith(t, nil)
}

func startFakeMoliServerWith(t *testing.T, configure func(*fakeMoliServer)) *fakeMoliServer {
	t.Helper()
	server := &fakeMoliServer{
		t:              t,
		urls:           make(map[string]string),
		titles:         make(map[string]string),
		sessions:       make(map[string]string),
		targetSessions: make(map[string]string),
		networkEnabled: make(map[string]bool),
		html: "<!doctype html><html><head><title>Moli Test</title></head><body>" +
			`<button id="go">Go</button><a id="dl" download>file</a></body></html>`,
		title:  "Moli Test",
		status: 201,
		axNodes: []any{map[string]any{
			"nodeId": "ax-1", "ignored": false,
			"role":             map[string]any{"type": "role", "value": "button"},
			"name":             map[string]any{"type": "computedString", "value": "Go"},
			"backendDOMNodeId": 7,
		}},
	}
	if configure != nil {
		configure(server)
	}
	server.http = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			t.Errorf("accept fake Moli WebSocket: %v", err)
			return
		}
		defer func() { _ = conn.CloseNow() }()
		server.serve(r.Context(), conn)
	}))
	t.Cleanup(server.http.Close)
	server.url = "ws" + strings.TrimPrefix(server.http.URL, "http")
	return server
}

func (server *fakeMoliServer) serve(ctx context.Context, conn *websocket.Conn) {
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var command fakeMoliCommand
		if unmarshalErr := json.Unmarshal(data, &command); unmarshalErr != nil {
			server.t.Errorf("decode fake Moli command: %v", unmarshalErr)
			return
		}
		server.mu.Lock()
		server.cmds = append(server.cmds, command)
		server.mu.Unlock()
		server.handleCommand(ctx, conn, command)
	}
}

func (server *fakeMoliServer) handleCommand(
	ctx context.Context,
	conn *websocket.Conn,
	command fakeMoliCommand,
) {
	if server.shouldDropCommand(command.Method) {
		_ = conn.CloseNow()
		return
	}
	server.noteNetworkEnabled(command)
	if command.Method == "DOM.resolveNode" && server.domResolveError != "" {
		if err := writeMoliProtocolError(ctx, conn, command.ID, server.domResolveError); err != nil {
			server.t.Errorf("write fake Moli protocol error for %s: %v", command.Method, err)
		}
		return
	}
	if command.Method == "Runtime.callFunctionOn" {
		server.mu.Lock()
		value := server.callFunctionValue
		server.mu.Unlock()
		if value != nil {
			result := map[string]any{"result": map[string]any{"value": value}}
			if err := writeMoliResult(ctx, conn, command.ID, result); err != nil {
				server.t.Errorf("write fake Moli result for %s: %v", command.Method, err)
			}
			return
		}
	}
	result, handled := server.resultFor(command)
	if !handled {
		result = map[string]any{}
	}
	if server.shouldEmitNavigationResponse(command) {
		server.mu.Lock()
		status := server.status
		server.mu.Unlock()
		if err := writeMoliEvent(ctx, conn, command.SessionID, "Network.responseReceived", map[string]any{
			"type":     "Document",
			"response": map[string]any{"status": status},
		}); err != nil {
			server.t.Errorf("write fake Moli navigation event: %v", err)
		}
	}
	if err := writeMoliResult(ctx, conn, command.ID, result); err != nil {
		server.t.Errorf("write fake Moli result for %s: %v", command.Method, err)
	}
	if command.Method == "Fetch.enable" && server.onFetchEnable != nil {
		server.onFetchEnable(ctx, conn)
	}
}

func (server *fakeMoliServer) shouldDropCommand(method string) bool {
	server.mu.Lock()
	defer server.mu.Unlock()
	return server.dropMethod != "" && server.dropMethod == method
}

func (server *fakeMoliServer) noteNetworkEnabled(command fakeMoliCommand) {
	if command.Method != "Network.enable" {
		return
	}
	server.mu.Lock()
	if server.networkEnabled == nil {
		server.networkEnabled = make(map[string]bool)
	}
	server.networkEnabled[command.SessionID] = true
	server.mu.Unlock()
}

func (server *fakeMoliServer) shouldEmitNavigationResponse(command fakeMoliCommand) bool {
	return command.Method == "Page.navigate" &&
		server.emitNavigationResponse &&
		server.networkEnabledFor(command.SessionID)
}

func (server *fakeMoliServer) networkEnabledFor(sessionID string) bool {
	server.mu.Lock()
	defer server.mu.Unlock()
	return server.networkEnabled[sessionID]
}

func (server *fakeMoliServer) resultFor(command fakeMoliCommand) (any, bool) {
	if result, handled := server.handleTargetCommand(command); handled {
		return result, true
	}
	if result, handled := server.handlePageCommand(command); handled {
		return result, true
	}
	return simpleMoliResult(command.Method)
}

func (server *fakeMoliServer) handleTargetCommand(command fakeMoliCommand) (any, bool) {
	switch command.Method {
	case "Target.createTarget":
		return server.handleCreateTarget(command), true
	case "Target.attachToTarget":
		return server.handleAttach(command), true
	case "Target.getTargets":
		return server.handleGetTargets(), true
	case "Target.closeTarget":
		return server.handleCloseTarget(command), true
	case "Browser.setDownloadBehavior":
		return server.handleDownloadBehavior(command), true
	case "DOM.resolveNode":
		return map[string]any{"object": map[string]any{"objectId": "object-1"}}, true
	default:
		return nil, false
	}
}

func (server *fakeMoliServer) handlePageCommand(command fakeMoliCommand) (any, bool) {
	switch command.Method {
	case "Page.navigate":
		return server.handleNavigate(command), true
	case "Runtime.evaluate":
		return server.handleEvaluate(command), true
	case "Page.captureScreenshot":
		return map[string]any{"data": base64.StdEncoding.EncodeToString([]byte("PNG-DATA"))}, true
	case "Page.printToPDF":
		return map[string]any{"data": base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 Moli"))}, true
	case "Page.getLayoutMetrics":
		return map[string]any{
			"cssContentSize": map[string]any{"width": 800, "height": 600},
			"layoutViewport": map[string]any{"pageX": 0, "pageY": 0, "clientWidth": 800, "clientHeight": 600},
		}, true
	case "Accessibility.getFullAXTree":
		return map[string]any{"nodes": server.axNodes}, true
	case "DOM.getContentQuads":
		return map[string]any{"quads": []any{[]float64{10, 20, 30, 20, 30, 40, 10, 40}}}, true
	default:
		return nil, false
	}
}

func simpleMoliResult(method string) (any, bool) {
	switch method {
	case "Target.activateTarget", "Target.detachFromTarget",
		"Page.enable", "Runtime.enable", "Network.enable", "Network.setExtraHTTPHeaders",
		"Network.setUserAgentOverride", "Network.setBlockedURLs",
		"Page.addScriptToEvaluateOnNewDocument", "Fetch.continueRequest", "Fetch.failRequest",
		"Browser.close", "Browser.getVersion", "Runtime.callFunctionOn",
		"Page.captureSnapshot", "Page.setDownloadBehavior":
		return map[string]any{}, true
	default:
		return nil, false
	}
}

func (server *fakeMoliServer) handleCreateTarget(command fakeMoliCommand) any {
	server.mu.Lock()
	defer server.mu.Unlock()
	server.next++
	targetID := fmt.Sprintf("target-%d", server.next)
	var params struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal(command.Params, &params)
	server.urls[targetID] = params.URL
	server.titles[targetID] = server.title
	return map[string]any{"targetId": targetID}
}

func (server *fakeMoliServer) handleAttach(command fakeMoliCommand) any {
	server.mu.Lock()
	defer server.mu.Unlock()
	var params struct {
		TargetID string `json:"targetId"`
	}
	_ = json.Unmarshal(command.Params, &params)
	sessionID := "session-" + params.TargetID
	server.sessions[sessionID] = params.TargetID
	server.targetSessions[params.TargetID] = sessionID
	return map[string]any{"sessionId": sessionID}
}

func (server *fakeMoliServer) handleCloseTarget(command fakeMoliCommand) any {
	server.mu.Lock()
	defer server.mu.Unlock()
	var params struct {
		TargetID string `json:"targetId"`
	}
	_ = json.Unmarshal(command.Params, &params)
	delete(server.urls, params.TargetID)
	delete(server.titles, params.TargetID)
	return map[string]any{}
}

func (server *fakeMoliServer) handleGetTargets() any {
	server.mu.Lock()
	defer server.mu.Unlock()
	infos := make([]any, 0, len(server.urls))
	for targetID, rawURL := range server.urls {
		infos = append(infos, map[string]any{
			"targetId": targetID,
			"type":     "page",
			"url":      rawURL,
			"title":    server.titles[targetID],
		})
	}
	return map[string]any{"targetInfos": infos}
}

func (server *fakeMoliServer) handleNavigate(command fakeMoliCommand) any {
	server.mu.Lock()
	defer server.mu.Unlock()
	var params struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal(command.Params, &params)
	if targetID, ok := server.sessions[command.SessionID]; ok {
		server.urls[targetID] = params.URL
	}
	return map[string]any{"frameId": "frame-1", "loaderId": "loader-1"}
}

func (server *fakeMoliServer) handleEvaluate(command fakeMoliCommand) any {
	var params struct {
		Expression string `json:"expression"`
	}
	_ = json.Unmarshal(command.Params, &params)
	expression := params.Expression
	value := any(true)
	switch {
	case strings.Contains(expression, "responseStatus"):
		if server.omitNavigationStatus {
			value = 0
		} else {
			value = server.status
		}
	case strings.Contains(expression, "outerHTML"):
		value = server.html
	case strings.Contains(expression, "document.title"):
		value = server.title
	case strings.Contains(expression, "location.href"):
		server.mu.Lock()
		url := ""
		if targetID, ok := server.sessions[command.SessionID]; ok {
			url = server.urls[targetID]
		}
		server.mu.Unlock()
		value = url
	case strings.Contains(expression, "click()"):
		if strings.Contains(expression, "#missing") {
			value = map[string]any{"found": false}
		} else {
			if strings.Contains(expression, "#dl") {
				server.createDownloadFile()
			}
			value = map[string]any{"found": true, "clicked": true}
		}
	case strings.Contains(expression, "dispatchEvent"):
		if strings.Contains(expression, "#missing") {
			value = map[string]any{"found": false}
		} else {
			value = map[string]any{"found": true, "written": true}
		}
	case strings.Contains(expression, "querySelector"):
		value = !strings.Contains(expression, "#missing")
	}
	return map[string]any{"result": map[string]any{"type": "object", "value": value}}
}

func (server *fakeMoliServer) handleDownloadBehavior(command fakeMoliCommand) any {
	var params struct {
		DownloadPath string `json:"downloadPath"`
	}
	_ = json.Unmarshal(command.Params, &params)
	server.mu.Lock()
	server.downloadPath = params.DownloadPath
	server.mu.Unlock()
	return map[string]any{}
}

func (server *fakeMoliServer) createDownloadFile() {
	server.mu.Lock()
	dir := server.downloadPath
	server.mu.Unlock()
	if dir == "" {
		return
	}
	_ = os.MkdirAll(dir, 0o700)
	_ = os.WriteFile(filepath.Join(dir, "download.bin"), []byte("moli-download"), 0o600)
}

func (server *fakeMoliServer) commands() []fakeMoliCommand {
	server.mu.Lock()
	defer server.mu.Unlock()
	return append([]fakeMoliCommand(nil), server.cmds...)
}

func (server *fakeMoliServer) commandCount(method string) int {
	count := 0
	for _, command := range server.commands() {
		if command.Method == method {
			count++
		}
	}
	return count
}

func (server *fakeMoliServer) commandParams(method string) []json.RawMessage {
	server.mu.Lock()
	defer server.mu.Unlock()
	params := []json.RawMessage{}
	for _, command := range server.cmds {
		if command.Method == method {
			params = append(params, append(json.RawMessage(nil), command.Params...))
		}
	}
	return params
}

func writeMoliResult(ctx context.Context, conn *websocket.Conn, id int64, result any) error {
	data, err := json.Marshal(map[string]any{"id": id, "result": result})
	if err != nil {
		return err
	}
	return conn.Write(ctx, websocket.MessageText, data)
}

func writeMoliEvent(
	ctx context.Context,
	conn *websocket.Conn,
	sessionID string,
	method string,
	params any,
) error {
	data, err := json.Marshal(map[string]any{
		"method": method, "params": params, "sessionId": sessionID,
	})
	if err != nil {
		return err
	}
	return conn.Write(ctx, websocket.MessageText, data)
}

func startRawMoliServer(
	t *testing.T,
	handle func(context.Context, *websocket.Conn),
) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			t.Errorf("accept raw fake Moli WebSocket: %v", err)
			return
		}
		defer func() { _ = conn.CloseNow() }()
		handle(r.Context(), conn)
	}))
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http")
}

func readRawMoliCommand(ctx context.Context, conn *websocket.Conn) (fakeMoliCommand, error) {
	_, data, err := conn.Read(ctx)
	if err != nil {
		return fakeMoliCommand{}, err
	}
	var command fakeMoliCommand
	if err := json.Unmarshal(data, &command); err != nil {
		return fakeMoliCommand{}, err
	}
	return command, nil
}

func writeMoliProtocolError(ctx context.Context, conn *websocket.Conn, id int64, message string) error {
	data, err := json.Marshal(map[string]any{
		"id":    id,
		"error": map[string]any{"code": -32000, "message": message},
	})
	if err != nil {
		return err
	}
	return conn.Write(ctx, websocket.MessageText, data)
}
