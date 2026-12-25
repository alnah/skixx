package cdp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

type fakeCDPRequest struct {
	ID        int64           `json:"id"`
	Method    string          `json:"method"`
	Params    json.RawMessage `json:"params,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
}

func startFakeCDPServer(
	t *testing.T,
	handle func(context.Context, *websocket.Conn, http.Header),
) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			t.Errorf("accept WebSocket: %v", err)
			return
		}
		defer func() { _ = conn.CloseNow() }()
		handle(r.Context(), conn, r.Header.Clone())
	}))
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http")
}

func readFakeCDPRequest(ctx context.Context, conn *websocket.Conn) (fakeCDPRequest, error) {
	var request fakeCDPRequest
	_, data, err := conn.Read(ctx)
	if err != nil {
		return fakeCDPRequest{}, err
	}
	if err := json.Unmarshal(data, &request); err != nil {
		return fakeCDPRequest{}, err
	}
	return request, nil
}

func writeFakeCDPMessage(ctx context.Context, conn *websocket.Conn, message any) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	return conn.Write(ctx, websocket.MessageText, data)
}
