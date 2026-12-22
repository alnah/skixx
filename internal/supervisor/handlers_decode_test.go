package supervisor

import (
	"context"
	"encoding/json"
	"testing"
)

func TestBrowserHandlersRejectMalformedParamsBeforeSideEffects(t *testing.T) {
	server := &Server{}
	raw := json.RawMessage("not json")
	handlers := map[string]func(context.Context, requestMetadata, json.RawMessage) (json.RawMessage, error){
		"start":         server.handleBrowserStart,
		"stop":          server.handleBrowserStop,
		"status":        server.handleBrowserStatus,
		"connect":       server.handleBrowserConnect,
		"open":          server.handleBrowserOpen,
		"pages":         server.handleBrowserPages,
		"switch":        server.handleBrowserSwitch,
		"close page":    server.handleBrowserClosePage,
		"click":         server.handleBrowserClick,
		"input":         server.handleBrowserInput,
		"wait":          server.handleBrowserWait,
		"accessibility": server.handleBrowserAccessibility,
		"challenge":     server.handleBrowserChallenge,
		"download":      server.handleBrowserDownload,
		"prune":         server.handleBrowserPrune,
		"reap":          server.handleBrowserReap,
		"screenshot":    server.handleBrowserScreenshot,
		"pdf":           server.handleBrowserPDF,
		"metadata":      server.handleBrowserMetadata,
	}
	for name, handler := range handlers {
		t.Run(name, func(t *testing.T) {
			if _, err := handler(context.Background(), requestMetadata{}, raw); err == nil {
				t.Fatal("handler(malformed params) error = nil, want decode error")
			}
		})
	}
}
