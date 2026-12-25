// Package cdp implements a bounded WebSocket JSON-RPC transport for browser
// engine adapters. It knows nothing about engines, profiles, or policy.
package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

const (
	defaultMaxMessageBytes int64 = 16 << 20
	defaultEventBuffer           = 1024
)

var (
	// ErrClientClosed reports calls that cannot complete because the client closed.
	ErrClientClosed = errors.New("cdp client closed")
	// ErrEventBufferFull reports an event burst that exceeded the bounded queue.
	ErrEventBufferFull = errors.New("cdp event buffer full")
)

// DialOptions configures a CDP WebSocket connection.
type DialOptions struct {
	URL             string
	Header          http.Header
	MaxMessageBytes int64
	CallTimeout     time.Duration
}

// ProtocolError preserves a CDP JSON-RPC error returned by the browser.
type ProtocolError struct {
	Code    int
	Message string
	Data    json.RawMessage
}

// Error returns the protocol code and message.
func (err ProtocolError) Error() string {
	return fmt.Sprintf("cdp protocol error %d: %s", err.Code, err.Message)
}

// Event carries one CDP event delivered in connection order.
type Event struct {
	SessionID string
	Method    string
	Params    json.RawMessage
}

// Client is a single WebSocket reader and writer with pending JSON-RPC calls.
type Client struct {
	conn        *websocket.Conn
	events      chan Event
	writeCh     chan writeRequest
	done        chan struct{}
	cancel      context.CancelFunc
	wg          sync.WaitGroup
	callTimeout time.Duration
	nextID      atomic.Int64

	pendingMu   sync.Mutex
	pending     map[int64]*pendingCall
	terminalErr error

	failOnce  sync.Once
	closeOnce sync.Once
}

type writeRequest struct {
	ctx  context.Context
	data []byte
}

type pendingCall struct {
	response chan callResult
}

type callResult struct {
	result json.RawMessage
	err    error
}

type requestMessage struct {
	ID        int64           `json:"id"`
	Method    string          `json:"method"`
	Params    json.RawMessage `json:"params,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
}

type wireMessage struct {
	ID        *int64          `json:"id,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *wireError      `json:"error,omitempty"`
}

type wireError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// Dial opens one CDP WebSocket connection and starts its reader and writer.
func Dial(ctx context.Context, options DialOptions) (*Client, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("dial CDP: %w", err)
	}
	if options.URL == "" {
		return nil, errors.New("dial CDP: url is required")
	}
	maxMessageBytes := options.MaxMessageBytes
	if maxMessageBytes <= 0 {
		maxMessageBytes = defaultMaxMessageBytes
	}
	conn, response, err := websocket.Dial(ctx, options.URL, &websocket.DialOptions{
		HTTPHeader:      options.Header.Clone(),
		CompressionMode: websocket.CompressionDisabled,
	})
	if response != nil && response.Body != nil {
		_ = response.Body.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("dial CDP: %w", err)
	}
	conn.SetReadLimit(maxMessageBytes)

	clientCtx, cancel := context.WithCancel(context.Background())
	client := &Client{
		conn:        conn,
		events:      make(chan Event, defaultEventBuffer),
		writeCh:     make(chan writeRequest),
		done:        make(chan struct{}),
		cancel:      cancel,
		callTimeout: options.CallTimeout,
		pending:     make(map[int64]*pendingCall),
	}
	client.wg.Add(2)
	go client.readLoop(clientCtx)
	go client.writeLoop(clientCtx)
	return client, nil
}

// Call sends one JSON-RPC request and waits for its matching response.
func (client *Client) Call(
	ctx context.Context,
	sessionID string,
	method string,
	params any,
	result any,
) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("CDP call %s: %w", method, err)
	}
	callCtx := ctx
	var cancel context.CancelFunc
	if client.callTimeout > 0 {
		callCtx, cancel = context.WithTimeout(ctx, client.callTimeout)
		defer cancel()
	}
	id := client.nextID.Add(1)
	data, err := encodeRequest(id, sessionID, method, params)
	if err != nil {
		return err
	}
	call := &pendingCall{response: make(chan callResult, 1)}
	if err := client.register(id, call); err != nil {
		return fmt.Errorf("CDP call %s: %w", method, err)
	}
	if err := client.send(callCtx, data); err != nil {
		client.removePending(id, call)
		return fmt.Errorf("CDP call %s: %w", method, err)
	}
	return client.wait(callCtx, id, call, method, result)
}

// Events returns the bounded ordered event stream. It closes when the client closes.
func (client *Client) Events() <-chan Event {
	return client.events
}

// Close cancels pending calls, closes the socket, and joins client goroutines.
func (client *Client) Close() error {
	client.closeOnce.Do(func() {
		client.fail(fmt.Errorf("%w: %w", ErrClientClosed, context.Canceled))
		client.wg.Wait()
	})
	return nil
}

func encodeRequest(id int64, sessionID string, method string, params any) ([]byte, error) {
	message := requestMessage{
		ID:        id,
		Method:    method,
		SessionID: sessionID,
	}
	if params != nil {
		raw, err := json.Marshal(params)
		if err != nil {
			return nil, fmt.Errorf("encode CDP %s params: %w", method, err)
		}
		message.Params = raw
	}
	data, err := json.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf("encode CDP %s request: %w", method, err)
	}
	return data, nil
}

func (client *Client) register(id int64, call *pendingCall) error {
	client.pendingMu.Lock()
	defer client.pendingMu.Unlock()
	if client.terminalErr != nil {
		return client.terminalErr
	}
	client.pending[id] = call
	return nil
}

func (client *Client) removePending(id int64, call *pendingCall) {
	client.pendingMu.Lock()
	defer client.pendingMu.Unlock()
	if current, found := client.pending[id]; found && current == call {
		delete(client.pending, id)
	}
}

func (client *Client) send(ctx context.Context, data []byte) error {
	select {
	case client.writeCh <- writeRequest{ctx: ctx, data: data}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-client.done:
		return client.terminalCause()
	}
}

func (client *Client) terminalCause() error {
	client.pendingMu.Lock()
	defer client.pendingMu.Unlock()
	if client.terminalErr != nil {
		return client.terminalErr
	}
	return ErrClientClosed
}

func (client *Client) wait(
	ctx context.Context,
	id int64,
	call *pendingCall,
	method string,
	result any,
) error {
	select {
	case response := <-call.response:
		return decodeResponse(method, response, result)
	case <-ctx.Done():
		client.removePending(id, call)
		return fmt.Errorf("CDP call %s: %w", method, ctx.Err())
	}
}

func decodeResponse(method string, response callResult, result any) error {
	if response.err != nil {
		return fmt.Errorf("CDP call %s: %w", method, response.err)
	}
	if result == nil || len(response.result) == 0 {
		return nil
	}
	if err := json.Unmarshal(response.result, result); err != nil {
		return fmt.Errorf("decode CDP %s result: %w", method, err)
	}
	return nil
}

func (client *Client) writeLoop(ctx context.Context) {
	defer client.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case request := <-client.writeCh:
			if request.ctx != nil && request.ctx.Err() != nil {
				continue
			}
			if err := client.conn.Write(ctx, websocket.MessageText, request.data); err != nil {
				if ctx.Err() != nil {
					return
				}
				client.fail(fmt.Errorf("write CDP request: %w", err))
				return
			}
		}
	}
}

func (client *Client) readLoop(ctx context.Context) {
	defer client.wg.Done()
	defer close(client.events)
	for {
		messageType, data, err := client.conn.Read(ctx)
		if err != nil {
			client.fail(fmt.Errorf("read CDP message: %w", err))
			return
		}
		if messageType != websocket.MessageText && messageType != websocket.MessageBinary {
			continue
		}
		if err := client.handleMessage(ctx, data); err != nil {
			client.fail(err)
			return
		}
	}
}

func (client *Client) handleMessage(ctx context.Context, data []byte) error {
	var message wireMessage
	if err := json.Unmarshal(data, &message); err != nil {
		return fmt.Errorf("decode CDP message: %w", err)
	}
	if message.ID != nil {
		client.complete(*message.ID, message)
		return nil
	}
	if message.Method == "" {
		return nil
	}
	event := Event{
		SessionID: message.SessionID,
		Method:    message.Method,
		Params:    append(json.RawMessage(nil), message.Params...),
	}
	select {
	case client.events <- event:
		return nil
	case <-ctx.Done():
		return nil
	default:
		return fmt.Errorf("dispatch CDP event: %w", ErrEventBufferFull)
	}
}

func (client *Client) complete(id int64, message wireMessage) {
	client.pendingMu.Lock()
	call, found := client.pending[id]
	if found {
		delete(client.pending, id)
	}
	client.pendingMu.Unlock()
	if !found {
		return
	}
	if message.Error != nil {
		protocolErr := &ProtocolError{
			Code:    message.Error.Code,
			Message: message.Error.Message,
			Data:    append(json.RawMessage(nil), message.Error.Data...),
		}
		call.response <- callResult{err: protocolErr}
		return
	}
	call.response <- callResult{result: append(json.RawMessage(nil), message.Result...)}
}

func (client *Client) fail(cause error) {
	if cause == nil {
		cause = ErrClientClosed
	}
	client.failOnce.Do(func() {
		client.pendingMu.Lock()
		client.terminalErr = cause
		pending := client.pending
		client.pending = make(map[int64]*pendingCall)
		client.pendingMu.Unlock()
		for _, call := range pending {
			call.response <- callResult{err: cause}
		}
		close(client.done)
		client.cancel()
		_ = client.conn.CloseNow()
	})
}
