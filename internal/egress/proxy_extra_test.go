//nolint:lll // Test fixtures and table assertions keep explicit one-line cases.
package egress

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

type failingResponseWriter struct {
	header http.Header
}

func (writer *failingResponseWriter) Header() http.Header {
	if writer.header == nil {
		writer.header = make(http.Header)
	}
	return writer.header
}

func (writer *failingResponseWriter) WriteHeader(int) {}

func (writer *failingResponseWriter) Write([]byte) (int, error) {
	return 0, errors.New("writer failed")
}

func TestProxyForwardRejectsUnsupportedSchemeAndCopyErrors(t *testing.T) {
	proxy := &Proxy{Policy: *TestPolicy()}
	request := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "ftp://example.test/file", nil)
	recorder := httptest.NewRecorder()
	proxy.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("unsupported scheme status = %d, want 400", recorder.Code)
	}

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "body")
	}))
	defer target.Close()

	request = httptest.NewRequestWithContext(context.Background(), http.MethodGet, target.URL, nil)
	writer := &failingResponseWriter{}
	proxy.ServeHTTP(writer, request)
	if writer.Header().Get("Content-Type") != "text/plain" {
		t.Fatalf("forwarded header = %q, want text/plain", writer.Header().Get("Content-Type"))
	}
}

func TestProxySplitAuthorityAndDialErrors(t *testing.T) {
	for _, authority := range []string{"[]", "a:b:c", ""} {
		if _, _, err := splitAuthority(authority); err == nil {
			t.Fatalf("splitAuthority(%q) error = nil, want error", authority)
		}
	}
	proxy := &Proxy{Policy: *TestPolicy()}
	if _, err := proxy.DialContext(context.Background(), "tcp", "bad-address"); err == nil {
		t.Fatal("DialContext(bad address) error = nil, want error")
	}
}

type hijackWriter struct {
	header http.Header
	conn   net.Conn
	rw     *bufio.ReadWriter
	err    error
}

func (writer *hijackWriter) Header() http.Header {
	if writer.header == nil {
		writer.header = make(http.Header)
	}
	return writer.header
}

func (writer *hijackWriter) WriteHeader(int) {}

func (writer *hijackWriter) Write(p []byte) (int, error) { return len(p), nil }

func (writer *hijackWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if writer.err != nil {
		return nil, nil, writer.err
	}
	return writer.conn, writer.rw, nil
}

type failingConn struct{ net.Conn }

func (conn failingConn) Write([]byte) (int, error) { return 0, errors.New("write failed") }
func (conn failingConn) Close() error              { return nil }

func TestProxyConnectHijackAndWriteFailures(t *testing.T) {
	target, _ := startEchoServer(t)
	request := httptest.NewRequestWithContext(context.Background(), http.MethodConnect, "http://proxy", nil)
	request.Host = target
	request.URL.Host = ""
	proxy := &Proxy{Policy: *TestPolicy()}

	proxy.ServeHTTP(&hijackWriter{err: errors.New("hijack failed")}, request)

	conn := failingConn{}
	writer := &hijackWriter{conn: conn, rw: bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriterSize(conn, 1))}
	proxy.ServeHTTP(writer, request)
	if writer.conn == nil {
		t.Fatal("hijack writer connection was cleared")
	}
	flushWriter := &hijackWriter{conn: conn, rw: bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriterSize(conn, 1024))}
	proxy.ServeHTTP(flushWriter, request)
}
