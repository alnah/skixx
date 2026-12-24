//go:build !windows

package browser_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/egress"
)

//nolint:gocyclo // Raw CDP fixture keeps every failure mode explicit.
func serveObscuraRawMode(
	ctx context.Context,
	conn *websocket.Conn,
	mode string,
) {
	for {
		command, err := readRawMoliCommand(ctx, conn)
		if err != nil {
			return
		}
		result := map[string]any{}
		fail := func() bool {
			switch command.Method {
			case "Target.createTarget":
				if mode == "create_error" {
					_ = writeMoliProtocolError(ctx, conn, command.ID, "create failed")
					return true
				}
				if mode == "missing_target" {
					result = map[string]any{}
					return false
				}
				result = map[string]any{"targetId": "target-raw"}
				return false
			case "Target.attachToTarget":
				if mode == "attach_error" {
					_ = writeMoliProtocolError(ctx, conn, command.ID, "attach failed")
					return true
				}
				if mode == "missing_session" {
					result = map[string]any{}
					return false
				}
				result = map[string]any{"sessionId": "session-raw"}
				return false
			case "Network.setExtraHTTPHeaders":
				if mode == "headers_error" {
					_ = writeMoliProtocolError(ctx, conn, command.ID, "headers failed")
					return true
				}
			case "Network.setUserAgentOverride":
				if mode == "ua_error" {
					_ = writeMoliProtocolError(ctx, conn, command.ID, "ua failed")
					return true
				}
			case "Network.setBlockedURLs":
				if mode == "blocked_error" {
					_ = writeMoliProtocolError(ctx, conn, command.ID, "blocked failed")
					return true
				}
			case "Browser.setDownloadBehavior":
				if mode == "download_error" {
					_ = writeMoliProtocolError(ctx, conn, command.ID, "download failed")
					return true
				}
			case "Page.addScriptToEvaluateOnNewDocument":
				if mode == "script_error" {
					_ = writeMoliProtocolError(ctx, conn, command.ID, "script failed")
					return true
				}
			case "Fetch.enable":
				if mode == "fetch_error" {
					_ = writeMoliProtocolError(ctx, conn, command.ID, "fetch failed")
					return true
				}
			case "Page.navigate":
				if mode == "navigate_error" {
					_ = writeMoliProtocolError(ctx, conn, command.ID, "navigate failed")
					return true
				}
				if mode == "navigate_error_text" {
					result = map[string]any{"errorText": "net::ERR_FAILED"}
					return false
				}
			case "Runtime.evaluate":
				if mode == "evaluate_exception" {
					result = map[string]any{"exceptionDetails": map[string]any{"text": "script failed"}}
					return false
				}
				if mode == "evaluate_empty_exception" {
					result = map[string]any{"exceptionDetails": map[string]any{}}
					return false
				}
				if mode == "evaluate_exception_desc" {
					result = map[string]any{"exceptionDetails": map[string]any{
						"text":      "script failed",
						"exception": map[string]any{"description": "detailed failure"},
					}}
					return false
				}
				if mode == "eval_null" {
					result = map[string]any{"result": map[string]any{"value": nil}}
					return false
				}
				var params struct {
					Expression string `json:"expression"`
				}
				_ = json.Unmarshal(command.Params, &params)
				if mode == "load_error" && strings.Contains(params.Expression, "readyState") {
					_ = writeMoliProtocolError(ctx, conn, command.ID, "load failed")
					return true
				}
				if mode == "status_error" && strings.Contains(params.Expression, "responseStatus") {
					_ = writeMoliProtocolError(ctx, conn, command.ID, "status failed")
					return true
				}
				value := any(true)
				switch {
				case strings.Contains(params.Expression, "responseStatus"):
					value = 200
				case strings.Contains(params.Expression, "outerHTML"):
					value = "<html></html>"
				}
				result = map[string]any{"result": map[string]any{"value": value}}
				return false
			case "Page.captureScreenshot":
				if mode == "capture_error" {
					_ = writeMoliProtocolError(ctx, conn, command.ID, "screenshot failed")
					return true
				}
				data := base64.StdEncoding.EncodeToString([]byte("PNG"))
				if mode == "capture_bad_base64" {
					data = "!!!"
				}
				result = map[string]any{"data": data}
				return false
			case "Page.printToPDF":
				if mode == "pdf_error" {
					_ = writeMoliProtocolError(ctx, conn, command.ID, "pdf failed")
					return true
				}
				data := base64.StdEncoding.EncodeToString([]byte("%PDF"))
				if mode == "pdf_bad_base64" {
					data = "!!!"
				}
				result = map[string]any{"data": data}
				return false
			case "Page.getLayoutMetrics":
				if mode == "metrics_error" {
					_ = writeMoliProtocolError(ctx, conn, command.ID, "metrics failed")
					return true
				}
				if mode == "metrics_empty" {
					result = map[string]any{}
					return false
				}
				result = map[string]any{"cssContentSize": map[string]any{"width": 800, "height": 600}}
				return false
			}
			return false
		}
		if fail() {
			continue
		}
		if writeErr := writeMoliResult(ctx, conn, command.ID, result); writeErr != nil {
			return
		}
	}
}

func startObscuraRawServer(t *testing.T, mode string) string {
	t.Helper()
	return startRawMoliServer(t, func(ctx context.Context, conn *websocket.Conn) {
		serveObscuraRawMode(ctx, conn, mode)
	})
}

func TestObscuraConnectionErrorPaths(t *testing.T) {
	baseCtx := context.Background()
	tests := []struct {
		name      string
		mode      string
		wantError string
		blocked   bool
		readOnly  bool
		run       func(context.Context, browser.Worker) error
	}{
		{
			name: "create target error", mode: "create_error", wantError: "create Obscura target",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.OpenPage(ctx, browser.PageRequest{URL: "https://example.test"})
				return err
			},
		},
		{
			name: "missing target id", mode: "missing_target", wantError: "missing targetId",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.OpenPage(ctx, browser.PageRequest{URL: "https://example.test"})
				return err
			},
		},
		{
			name: "attach error", mode: "attach_error", wantError: "attach Obscura target",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.OpenPage(ctx, browser.PageRequest{URL: "https://example.test"})
				return err
			},
		},
		{
			name: "missing session id", mode: "missing_session", wantError: "missing sessionId",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.OpenPage(ctx, browser.PageRequest{URL: "https://example.test"})
				return err
			},
		},
		{
			name: "navigate error", mode: "navigate_error", wantError: "navigate Obscura page",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.OpenPage(ctx, browser.PageRequest{URL: "https://example.test"})
				return err
			},
		},
		{
			name: "navigate error text", mode: "navigate_error_text", wantError: "net::ERR_FAILED",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.OpenPage(ctx, browser.PageRequest{URL: "https://example.test"})
				return err
			},
		},
		{
			name: "evaluate exception", mode: "evaluate_exception", wantError: "read Obscura rendered html",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.OpenPage(ctx, browser.PageRequest{URL: "https://example.test"})
				return err
			},
		},
		{
			name: "evaluate empty exception", mode: "evaluate_empty_exception",
			wantError: "page script failed",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.OpenPage(ctx, browser.PageRequest{URL: "https://example.test"})
				return err
			},
		},
		{
			name: "screenshot invalid url", mode: "normal", wantError: "navigation URL",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.CaptureScreenshot(ctx, browser.ScreenshotRequest{URL: "ftp://example.test/page"})
				return err
			},
		},
		{
			name: "pdf invalid url", mode: "normal", wantError: "navigation URL",
			run: func(ctx context.Context, worker browser.Worker) error {
				pdfWorker, ok := worker.(interface {
					CapturePDF(context.Context, browser.PDFRequest) ([]byte, error)
				})
				if !ok {
					return nil
				}
				_, err := pdfWorker.CapturePDF(ctx, browser.PDFRequest{URL: "ftp://example.test/page"})
				return err
			},
		},
		{
			name: "eval null", mode: "eval_null",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.OpenPage(ctx, browser.PageRequest{URL: "https://example.test"})
				return err
			},
		},
		{
			name: "capture screenshot error", mode: "capture_error", wantError: "capture Obscura screenshot",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.CaptureScreenshot(ctx, browser.ScreenshotRequest{URL: "https://example.test"})
				return err
			},
		},
		{
			name: "layout metrics error", mode: "metrics_error", wantError: "read Obscura layout metrics",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.CaptureScreenshot(
					ctx, browser.ScreenshotRequest{URL: "https://example.test", Scale: 0.5},
				)
				return err
			},
		},
		{
			name: "layout metrics missing", mode: "metrics_empty", wantError: "missing content size",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.CaptureScreenshot(
					ctx, browser.ScreenshotRequest{URL: "https://example.test", Scale: 0.5},
				)
				return err
			},
		},
		{
			name: "capture pdf error", mode: "pdf_error", wantError: "capture Obscura pdf",
			run: func(ctx context.Context, worker browser.Worker) error {
				pdfWorker, ok := worker.(interface {
					CapturePDF(context.Context, browser.PDFRequest) ([]byte, error)
				})
				if !ok {
					return nil
				}
				_, err := pdfWorker.CapturePDF(ctx, browser.PDFRequest{URL: "https://example.test"})
				return err
			},
		},
		{
			name: "headers error", mode: "headers_error", wantError: "set Obscura headers",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.OpenPage(ctx, browser.PageRequest{
					URL: "https://example.test", Headers: map[string]string{"X-Test": "1"},
				})
				return err
			},
		},
		{
			name: "user agent error", mode: "ua_error", wantError: "set Obscura user agent",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.OpenPage(ctx, browser.PageRequest{
					URL: "https://example.test", UserAgent: "Obscura-Test",
				})
				return err
			},
		},
		{
			name: "blocked urls error", mode: "blocked_error", wantError: "set Obscura blocked URLs",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.OpenPage(ctx, browser.PageRequest{URL: "https://example.test"})
				return err
			},
			blocked: true,
		},
		{
			name: "download deny error", mode: "download_error", wantError: "deny Obscura downloads",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.OpenPage(ctx, browser.PageRequest{URL: "https://example.test"})
				return err
			},
			readOnly: true,
		},
		{
			name: "script error", mode: "script_error", wantError: "block Obscura websockets",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.OpenPage(ctx, browser.PageRequest{URL: "https://example.test"})
				return err
			},
			readOnly: true,
		},
		{
			name: "fetch enable error", mode: "fetch_error", wantError: "enable Obscura fetch policy",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.OpenPage(ctx, browser.PageRequest{URL: "https://example.test"})
				return err
			},
			readOnly: true,
		},
		{
			name: "evaluate exception description", mode: "evaluate_exception_desc",
			wantError: "read Obscura rendered html",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.OpenPage(ctx, browser.PageRequest{URL: "https://example.test"})
				return err
			},
		},
		{
			name: "load evaluate error ignored", mode: "load_error",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.OpenPage(ctx, browser.PageRequest{URL: "https://example.test"})
				return err
			},
		},
		{
			name: "status evaluate error ignored", mode: "status_error",
			run: func(ctx context.Context, worker browser.Worker) error {
				page, err := worker.OpenPage(ctx, browser.PageRequest{URL: "https://example.test"})
				if err == nil && page.Status != 0 {
					return errors.New("status should be zero")
				}
				return err
			},
		},
		{
			name: "capture bad base64", mode: "capture_bad_base64", wantError: "decode Obscura screenshot",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.CaptureScreenshot(ctx, browser.ScreenshotRequest{URL: "https://example.test"})
				return err
			},
		},
		{
			name: "capture oversized", mode: "normal", wantError: "over 1 bytes",
			run: func(ctx context.Context, worker browser.Worker) error {
				_, err := worker.CaptureScreenshot(ctx, browser.ScreenshotRequest{
					URL: "https://example.test", MaxBytes: 1,
				})
				return err
			},
		},
		{
			name: "pdf bad base64", mode: "pdf_bad_base64", wantError: "decode Obscura pdf",
			run: func(ctx context.Context, worker browser.Worker) error {
				pdfWorker, ok := worker.(interface {
					CapturePDF(context.Context, browser.PDFRequest) ([]byte, error)
				})
				if !ok {
					return nil
				}
				_, err := pdfWorker.CapturePDF(ctx, browser.PDFRequest{URL: "https://example.test"})
				return err
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			script, _ := writeObscuraWorkerScript(t)
			t.Setenv("OBSCURA_SERVER_MODE", tt.mode)
			ctx, cancel := context.WithTimeout(baseCtx, 5*time.Second)
			defer cancel()
			options := []browser.Option{
				browser.WithEngine(browser.EngineObscura),
				browser.WithBrowserBin(script),
				browser.WithEgressPolicy(egress.TestPolicy()),
				browser.WithRequestPolicy(browser.InteractiveRequestPolicy()),
			}
			if tt.blocked {
				options = append(options, browser.WithBlockedResources(browser.ResourceImages))
			}
			if tt.readOnly {
				options = append(options, browser.WithRequestPolicy(browser.ReadOnlyRequestPolicy()))
			}
			pool := browser.NewPool(1, options...)
			t.Cleanup(func() { _ = pool.Close() })
			worker, err := pool.Acquire(ctx)
			if err != nil {
				t.Fatalf("Acquire() error = %v", err)
			}
			runErr := tt.run(ctx, worker)
			if tt.wantError == "" {
				if runErr != nil {
					t.Fatalf("operation error = %v, want nil", runErr)
				}
				return
			}
			if runErr == nil || !strings.Contains(runErr.Error(), tt.wantError) {
				t.Fatalf("operation error = %v, want %q", runErr, tt.wantError)
			}
		})
	}
}
