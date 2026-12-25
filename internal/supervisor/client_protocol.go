package supervisor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/alnah/skixx/internal/audit"
	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/egress"
)

func (client *Client) callLocked(
	ctx context.Context,
	method string,
	result any,
) error {
	return client.callWithParamsLocked(ctx, method, nil, result)
}

func (client *Client) callWithParamsLocked(
	ctx context.Context,
	method string,
	params any,
	result any,
) error {
	return client.callWithParamsAndHeadersLocked(ctx, method, params, result, nil)
}

func (client *Client) callWithParamsAndHeadersLocked(
	ctx context.Context,
	method string,
	params any,
	result any,
	headers map[string]string,
) error {
	if client.endpoint == nil {
		return fmt.Errorf("%w: missing endpoint", ErrDaemonUnavailable)
	}
	if client.httpClient == nil {
		client.httpClient = client.newHTTPClientLocked()
	}

	call := Call{Method: method}
	if params != nil {
		encodedParams, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf("encode daemon params: %w", err)
		}
		call.Params = encodedParams
	}
	err := client.sendCallLocked(ctx, call, headers, result)
	if !errors.Is(err, browser.ErrApprovalRequired) || client.options.Approver == nil {
		return err
	}
	approval := approvalRequestFor(method, call.Params, err)
	if approveErr := client.options.Approver.Approve(ctx, approval); approveErr != nil {
		return approveErr
	}
	call.ApprovalToken = approvalTokenFor(
		client.endpoint.Token,
		call.Method,
		call.Params,
		time.Now().Add(approvalTokenTTL),
	)
	return client.sendCallLocked(ctx, call, headers, result)
}

func (client *Client) sendCallLocked(
	ctx context.Context,
	call Call,
	headers map[string]string,
	result any,
) error {
	payload, err := json.Marshal(call)
	if err != nil {
		return fmt.Errorf("encode daemon call: %w", err)
	}
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"http://skixx"+CallPath,
		bytes.NewReader(payload),
	)
	if err != nil {
		return fmt.Errorf("create daemon request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+client.endpoint.Token)
	for name, value := range headers {
		request.Header.Set(name, value)
	}

	response, err := client.httpClient.Do(request)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return fmt.Errorf("%w: %w", ErrDaemonUnavailable, err)
	}
	defer func() { _ = response.Body.Close() }()

	if err := statusError(response.StatusCode); err != nil {
		return err
	}
	return decodeCallReply(response.Body, result)
}

func approvalRequestFor(method string, params []byte, cause error) audit.ApprovalRequest {
	request := audit.ApprovalRequest{
		Action: strings.TrimPrefix(method, "browser."),
		Method: method,
		Reason: cause.Error(),
	}
	var fields struct {
		Scope       string `json:"scope"`
		Profile     string `json:"profile"`
		ProfileName string `json:"profile_name"`
		Host        string `json:"host"`
		URL         string `json:"url"`
	}
	_ = json.Unmarshal(params, &fields)
	request.Scope = fields.Scope
	request.Profile = fields.Profile
	if request.Profile == "" {
		request.Profile = fields.ProfileName
	}
	request.Host = fields.Host
	if request.Host == "" {
		if parsed, err := url.Parse(strings.TrimSpace(fields.URL)); err == nil {
			request.Host = parsed.Hostname()
		}
	}
	return request
}

func statusError(status int) error {
	switch status {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized:
		return ErrDaemonAuth
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge:
		return ErrDaemonProtocol
	default:
		return fmt.Errorf("%w: status %d", ErrDaemonUnavailable, status)
	}
}

func decodeCallReply(body io.Reader, result any) error {
	return decodeCallReplyLimit(body, maxResponseBody, result)
}

func decodeCallReplyLimit(body io.Reader, limit int64, result any) error {
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return fmt.Errorf("%w: read reply: %w", ErrDaemonProtocol, err)
	}
	if int64(len(data)) > limit {
		return fmt.Errorf("%w: response exceeds %d bytes", ErrDaemonProtocol, limit)
	}

	var reply Reply
	if err := json.Unmarshal(data, &reply); err != nil {
		return fmt.Errorf("%w: decode reply: %w", ErrDaemonProtocol, err)
	}
	if reply.Error != nil {
		return callReplyError(reply.Error)
	}
	if result == nil {
		return nil
	}
	if len(reply.Result) == 0 {
		return fmt.Errorf("%w: empty result", ErrDaemonProtocol)
	}
	if err := json.Unmarshal(reply.Result, result); err != nil {
		return fmt.Errorf("%w: decode result: %w", ErrDaemonProtocol, err)
	}
	return nil
}

// callReplySentinels maps a daemon wire code to the client sentinel its error
// wraps. Codes that need their own message shape stay in callReplyError.
var callReplySentinels = map[string]error{
	CodeNavigationFailed:             ErrNavigationFailed,
	CodeEgressBlocked:                egress.ErrBlockedDestination,
	CodePolicyDenied:                 browser.ErrPolicyDenied,
	CodeApprovalRequired:             browser.ErrApprovalRequired,
	CodeBrowserEngineUnknown:         browser.ErrEngineUnknown,
	CodeBrowserEngineNotInstalled:    browser.ErrEngineNotInstalled,
	CodeBrowserEngineUnavailable:     browser.ErrEngineUnavailable,
	CodeBrowserCapabilityUnsupported: browser.ErrCapabilityUnsupported,
	CodeBrowserEngineProfileMismatch: browser.ErrEngineProfileMismatch,
	CodeAuditUnavailable:             audit.ErrUnavailable,
	CodeBrowserIsolationUnavailable:  ErrBrowserIsolationUnavailable,
	CodeBrowserStateUnavailable:      browser.ErrBrowserStateUnavailable,
	CodeBrowserStateCorrupt:          browser.ErrBrowserStateCorrupt,
	CodeSelectorNotFound:             browser.ErrSelectorNotFound,
	CodeElementNotInteractive:        browser.ErrElementNotInteractive,
	CodeDownloadTimeout:              browser.ErrDownloadTimeout,
	CodePageNotFound:                 browser.ErrPageNotFound,
	CodePageLimit:                    browser.ErrPageLimit,
}

// callReplyError maps a daemon wire code to its client sentinel. Unknown codes
// report ErrDaemonUnavailable so callers treat them as transport failures.
func callReplyError(callErr *CallError) error {
	switch callErr.Code {
	case CodeUnauthorized:
		return ErrDaemonAuth
	case CodeProtocolError, CodeMethodNotFound:
		return fmt.Errorf("%w: %s", ErrDaemonProtocol, callErr.Message)
	case CodeMethodFailed:
		return withCallErrorHint(
			fmt.Errorf("%w: %s", ErrDaemonMethod, callErr.Message),
			callErr.Hint,
		)
	}
	if callErr.Code == CodeBrowserCapabilityUnsupported && callErr.Capability != "" {
		return withCallErrorHint(&capabilityCallError{
			message: callErr.Message,
			cause: &browser.CapabilityUnsupportedError{
				Engine:     browser.Engine(callErr.Engine),
				Capability: browser.Capability(callErr.Capability),
			},
		}, callErr.Hint)
	}
	if sentinel, ok := callReplySentinels[callErr.Code]; ok {
		return withCallErrorHint(
			fmt.Errorf("%w: %s", sentinel, callErr.Message),
			callErr.Hint,
		)
	}
	return withCallErrorHint(
		fmt.Errorf("%w: %s", ErrDaemonUnavailable, callErr.Message),
		callErr.Hint,
	)
}

func withCallErrorHint(err error, hint string) error {
	if err == nil || hint == "" {
		return err
	}
	return &callHintError{cause: err, hint: hint}
}

// callHintError keeps the daemon hint reachable while preserving the wrapped
// client sentinel for errors.Is and errors.As.
type callHintError struct {
	cause error
	hint  string
}

func (err *callHintError) Error() string {
	return err.cause.Error()
}

func (err *callHintError) Unwrap() error {
	return err.cause
}

func (err *callHintError) Hint() string {
	return err.hint
}

// capabilityCallError preserves the daemon message while keeping the typed
// capability detail reachable for CLI guidance.
type capabilityCallError struct {
	message string
	cause   *browser.CapabilityUnsupportedError
}

func (err *capabilityCallError) Error() string {
	return err.message
}

func (err *capabilityCallError) Unwrap() error {
	return err.cause
}

func isDaemonIdentityError(err error) bool {
	return errors.Is(err, ErrDaemonVersion) ||
		errors.Is(err, ErrDaemonConfig) ||
		errors.Is(err, ErrDaemonAuth)
}
