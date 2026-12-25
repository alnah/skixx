package cdp_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/alnah/skixx/internal/browser/cdp"
)

func TestCallAnswersByIDAndSessionID(t *testing.T) {
	serverURL := startFakeCDPServer(t, func(ctx context.Context, conn *websocket.Conn, _ http.Header) {
		request, err := readFakeCDPRequest(ctx, conn)
		if err != nil {
			t.Errorf("read request: %v", err)
			return
		}
		if request.Method != "Runtime.evaluate" {
			t.Errorf("method = %q, want Runtime.evaluate", request.Method)
		}
		if request.SessionID != "session-1" {
			t.Errorf("sessionId = %q, want session-1", request.SessionID)
		}
		response := map[string]any{
			"id":        request.ID,
			"sessionId": request.SessionID,
			"result":    map[string]any{"value": "ok"},
		}
		if err := writeFakeCDPMessage(ctx, conn, response); err != nil {
			t.Errorf("write response: %v", err)
		}
	})

	client, err := cdp.Dial(context.Background(), cdp.DialOptions{
		URL:         serverURL,
		CallTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer func() { _ = client.Close() }()

	var result struct {
		Value string `json:"value"`
	}
	err = client.Call(
		context.Background(),
		"session-1",
		"Runtime.evaluate",
		map[string]any{"expression": "1+1"},
		&result,
	)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if result.Value != "ok" {
		t.Fatalf("result.Value = %q, want ok", result.Value)
	}
}

func TestConcurrentCallsUseDistinctPendingIDs(t *testing.T) {
	const callCount = 8
	serverURL := startFakeCDPServer(t, func(ctx context.Context, conn *websocket.Conn, _ http.Header) {
		requests := make([]fakeCDPRequest, 0, callCount)
		seen := make(map[int64]bool, callCount)
		for range callCount {
			request, err := readFakeCDPRequest(ctx, conn)
			if err != nil {
				t.Errorf("read request: %v", err)
				return
			}
			if seen[request.ID] {
				t.Errorf("duplicate request id %d", request.ID)
			}
			seen[request.ID] = true
			requests = append(requests, request)
		}
		for _, request := range slices.Backward(requests) {
			response := map[string]any{
				"id":     request.ID,
				"result": map[string]any{"method": request.Method},
			}
			if err := writeFakeCDPMessage(ctx, conn, response); err != nil {
				t.Errorf("write response: %v", err)
				return
			}
		}
	})

	client, err := cdp.Dial(context.Background(), cdp.DialOptions{URL: serverURL})
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer func() { _ = client.Close() }()

	var waitGroup sync.WaitGroup
	errorsChannel := make(chan error, callCount)
	for index := range callCount {
		method := fmt.Sprintf("Test.method%d", index)
		waitGroup.Go(func() {
			callCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			var result struct {
				Method string `json:"method"`
			}
			if callErr := client.Call(callCtx, "session", method, nil, &result); callErr != nil {
				errorsChannel <- fmt.Errorf("%s: %w", method, callErr)
				return
			}
			if result.Method != method {
				errorsChannel <- fmt.Errorf("%s: result method = %q", method, result.Method)
			}
		})
	}
	waitGroup.Wait()
	close(errorsChannel)
	for err := range errorsChannel {
		t.Error(err)
	}
}

func TestCallContextCancellationRemovesPending(t *testing.T) {
	firstRequest := make(chan fakeCDPRequest, 1)
	releaseLateResponse := make(chan struct{})
	serverURL := startFakeCDPServer(t, func(ctx context.Context, conn *websocket.Conn, _ http.Header) {
		first, err := readFakeCDPRequest(ctx, conn)
		if err != nil {
			t.Errorf("read first request: %v", err)
			return
		}
		firstRequest <- first
		select {
		case <-releaseLateResponse:
		case <-ctx.Done():
			return
		}
		late := map[string]any{"id": first.ID, "result": map[string]any{}}
		if writeErr := writeFakeCDPMessage(ctx, conn, late); writeErr != nil {
			t.Errorf("write late response: %v", writeErr)
			return
		}
		second, err := readFakeCDPRequest(ctx, conn)
		if err != nil {
			t.Errorf("read second request: %v", err)
			return
		}
		response := map[string]any{
			"id":     second.ID,
			"result": map[string]any{"method": second.Method},
		}
		if writeErr := writeFakeCDPMessage(ctx, conn, response); writeErr != nil {
			t.Errorf("write second response: %v", writeErr)
		}
	})

	client, err := cdp.Dial(context.Background(), cdp.DialOptions{URL: serverURL})
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer func() { _ = client.Close() }()

	callCtx, cancel := context.WithCancel(context.Background())
	callError := make(chan error, 1)
	go func() {
		callError <- client.Call(callCtx, "", "Slow.call", nil, nil)
	}()
	select {
	case <-firstRequest:
	case <-time.After(2 * time.Second):
		t.Fatal("server did not receive first request")
	}
	cancel()
	select {
	case callErr := <-callError:
		if !errors.Is(callErr, context.Canceled) {
			t.Fatalf("Call() error = %v, want context.Canceled", callErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled Call did not return")
	}
	close(releaseLateResponse)

	var result struct {
		Method string `json:"method"`
	}
	err = client.Call(context.Background(), "", "Fast.call", nil, &result)
	if err != nil {
		t.Fatalf("second Call() error = %v", err)
	}
	if result.Method != "Fast.call" {
		t.Fatalf("second result method = %q, want Fast.call", result.Method)
	}
}

func TestProtocolErrorPreservesCodeMessageAndData(t *testing.T) {
	serverURL := startFakeCDPServer(t, func(ctx context.Context, conn *websocket.Conn, _ http.Header) {
		request, err := readFakeCDPRequest(ctx, conn)
		if err != nil {
			t.Errorf("read request: %v", err)
			return
		}
		response := map[string]any{
			"id": request.ID,
			"error": map[string]any{
				"code":    -32000,
				"message": "target closed",
				"data":    map[string]any{"detail": "gone"},
			},
		}
		if writeErr := writeFakeCDPMessage(ctx, conn, response); writeErr != nil {
			t.Errorf("write response: %v", writeErr)
		}
	})

	client, err := cdp.Dial(context.Background(), cdp.DialOptions{URL: serverURL})
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer func() { _ = client.Close() }()

	err = client.Call(context.Background(), "", "Page.navigate", nil, nil)
	if err == nil {
		t.Fatal("Call() error = nil, want protocol error")
	}
	var protocolErr *cdp.ProtocolError
	if !errors.As(err, &protocolErr) {
		t.Fatalf("Call() error = %T, want *cdp.ProtocolError", err)
	}
	if protocolErr.Code != -32000 {
		t.Fatalf("ProtocolError.Code = %d, want -32000", protocolErr.Code)
	}
	if protocolErr.Message != "target closed" {
		t.Fatalf("ProtocolError.Message = %q, want target closed", protocolErr.Message)
	}
	if !strings.Contains(string(protocolErr.Data), "gone") {
		t.Fatalf("ProtocolError.Data = %s, want detail gone", protocolErr.Data)
	}
	if !strings.Contains(err.Error(), "target closed") {
		t.Fatalf("error text = %q, want protocol message", err.Error())
	}
}

func TestOversizedMessageClosesConnection(t *testing.T) {
	serverReadError := make(chan error, 1)
	serverURL := startFakeCDPServer(t, func(ctx context.Context, conn *websocket.Conn, _ http.Header) {
		request, err := readFakeCDPRequest(ctx, conn)
		if err != nil {
			serverReadError <- err
			return
		}
		response := map[string]any{
			"id":     request.ID,
			"result": map[string]any{"data": strings.Repeat("x", 512)},
		}
		if writeErr := writeFakeCDPMessage(ctx, conn, response); writeErr != nil {
			serverReadError <- writeErr
			return
		}
		_, _, err = conn.Read(ctx)
		serverReadError <- err
	})

	client, err := cdp.Dial(context.Background(), cdp.DialOptions{
		URL:             serverURL,
		MaxMessageBytes: 128,
		CallTimeout:     2 * time.Second,
	})
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer func() { _ = client.Close() }()

	err = client.Call(context.Background(), "", "Huge.call", nil, nil)
	if err == nil {
		t.Fatal("Call() error = nil, want oversized message error")
	}
	select {
	case serverErr := <-serverReadError:
		if serverErr == nil {
			t.Fatal("server connection stayed open after oversized message")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not observe connection close")
	}
	if err := client.Call(context.Background(), "", "After.close", nil, nil); err == nil {
		t.Fatal("Call() after close error = nil, want error")
	}
}

func TestDialSendsCustomBearerHeader(t *testing.T) {
	headerChannel := make(chan http.Header, 1)
	serverURL := startFakeCDPServer(t, func(ctx context.Context, conn *websocket.Conn, header http.Header) {
		headerChannel <- header
		_, _, _ = conn.Read(ctx)
	})

	requestHeader := http.Header{}
	requestHeader.Set("Authorization", "Bearer test-token")
	client, err := cdp.Dial(context.Background(), cdp.DialOptions{
		URL:    serverURL,
		Header: requestHeader,
	})
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer func() { _ = client.Close() }()

	select {
	case header := <-headerChannel:
		if got := header.Get("Authorization"); got != "Bearer test-token" {
			t.Fatalf("Authorization = %q, want Bearer test-token", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not receive handshake header")
	}
}

func TestCloseCancelsPendingCallsAndJoinsGoroutines(t *testing.T) {
	requestReceived := make(chan struct{}, 1)
	serverURL := startFakeCDPServer(t, func(ctx context.Context, conn *websocket.Conn, _ http.Header) {
		if _, err := readFakeCDPRequest(ctx, conn); err != nil {
			return
		}
		requestReceived <- struct{}{}
		_, _, _ = conn.Read(ctx)
	})

	client, err := cdp.Dial(context.Background(), cdp.DialOptions{URL: serverURL})
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	callError := make(chan error, 1)
	go func() {
		callError <- client.Call(context.Background(), "", "Slow.call", nil, nil)
	}()
	select {
	case <-requestReceived:
	case <-time.After(2 * time.Second):
		t.Fatal("server did not receive pending request")
	}

	if err := client.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	select {
	case callErr := <-callError:
		if callErr == nil {
			t.Fatal("pending Call() error = nil, want close error")
		}
		if !errors.Is(callErr, cdp.ErrClientClosed) {
			t.Fatalf("pending Call() error = %v, want ErrClientClosed", callErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pending Call did not return after Close")
	}
	select {
	case _, open := <-client.Events():
		if open {
			t.Fatal("Events() channel delivered data after Close")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Events() channel stayed open after Close")
	}
}

func TestEventsDeliverInOrderAndBounded(t *testing.T) {
	const eventCount = 5
	serverURL := startFakeCDPServer(t, func(ctx context.Context, conn *websocket.Conn, _ http.Header) {
		for index := 1; index <= eventCount; index++ {
			event := map[string]any{
				"method":    fmt.Sprintf("Event.%d", index),
				"sessionId": "session-events",
				"params":    map[string]any{"index": index},
			}
			if err := writeFakeCDPMessage(ctx, conn, event); err != nil {
				t.Errorf("write event: %v", err)
				return
			}
		}
	})

	client, err := cdp.Dial(context.Background(), cdp.DialOptions{URL: serverURL})
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer func() { _ = client.Close() }()
	if capacity := cap(client.Events()); capacity <= 0 || capacity > 1024 {
		t.Fatalf("Events() capacity = %d, want bounded > 0 and <= 1024", capacity)
	}

	for index := 1; index <= eventCount; index++ {
		select {
		case event := <-client.Events():
			if event.Method != fmt.Sprintf("Event.%d", index) {
				t.Fatalf("event.Method = %q, want Event.%d", event.Method, index)
			}
			if event.SessionID != "session-events" {
				t.Fatalf("event.SessionID = %q, want session-events", event.SessionID)
			}
			var params struct {
				Index int `json:"index"`
			}
			if err := json.Unmarshal(event.Params, &params); err != nil {
				t.Fatalf("decode event params: %v", err)
			}
			if params.Index != index {
				t.Fatalf("event index = %d, want %d", params.Index, index)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for event %d", index)
		}
	}
}

func TestEventOverflowFailsConnection(t *testing.T) {
	eventCount := make(chan int, 1)
	serverURL := startFakeCDPServer(t, func(ctx context.Context, conn *websocket.Conn, _ http.Header) {
		count := <-eventCount
		for index := 1; index <= count; index++ {
			event := map[string]any{
				"method": fmt.Sprintf("Overflow.%d", index),
				"params": map[string]any{"index": index},
			}
			if err := writeFakeCDPMessage(ctx, conn, event); err != nil {
				return
			}
		}
		_, _, _ = conn.Read(ctx)
	})

	client, err := cdp.Dial(context.Background(), cdp.DialOptions{URL: serverURL})
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer func() { _ = client.Close() }()
	capacity := cap(client.Events())
	eventCount <- capacity + 1

	callCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err = client.Call(callCtx, "", "After.overflow", nil, nil)
	if err == nil {
		t.Fatal("Call() after overflow error = nil, want connection failure")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Call() timed out instead of failing on overflow: %v", err)
	}

	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	received := 0
	for {
		select {
		case event, open := <-client.Events():
			if !open {
				if received != capacity {
					t.Fatalf("received %d events before close, want %d", received, capacity)
				}
				return
			}
			received++
			if event.Method != fmt.Sprintf("Overflow.%d", received) {
				t.Fatalf("event %d method = %q", received, event.Method)
			}
		case <-timer.C:
			t.Fatalf("Events() channel did not close after overflow, received %d", received)
		}
	}
}

func TestDialValidationAndCallErrors(t *testing.T) {
	if _, dialErr := cdp.Dial(context.Background(), cdp.DialOptions{}); dialErr == nil {
		t.Fatal("Dial() with empty URL error = nil, want error")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, dialErr := cdp.Dial(canceled, cdp.DialOptions{URL: "ws://127.0.0.1:1"}); !errors.Is(dialErr, context.Canceled) {
		t.Fatalf("Dial() with canceled context error = %v, want context.Canceled", dialErr)
	}
	serverURL := startFakeCDPServer(t, func(ctx context.Context, conn *websocket.Conn, _ http.Header) {
		_, _, _ = conn.Read(ctx)
	})
	client, err := cdp.Dial(context.Background(), cdp.DialOptions{URL: serverURL})
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	if callErr := client.Call(context.Background(), "", "Bad.params", make(chan int), nil); callErr == nil {
		t.Fatal("Call() with unsupported params error = nil, want encode error")
	}
	if err := client.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	callErr := client.Call(context.Background(), "", "After.close", nil, nil)
	if !errors.Is(callErr, cdp.ErrClientClosed) {
		t.Fatalf("Call() after Close error = %v, want ErrClientClosed", callErr)
	}
}
