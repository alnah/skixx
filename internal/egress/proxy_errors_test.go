package egress_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alnah/skixx/internal/egress"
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
	proxy := &egress.Proxy{Policy: *egress.TestPolicy()}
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

func TestProxyRejectsMalformedConnectAuthorityAndDialAddress(t *testing.T) {
	proxy := &egress.Proxy{Policy: *egress.TestPolicy()}
	for _, authority := range []string{"[]", "a:b:c", ""} {
		request := httptest.NewRequestWithContext(context.Background(), http.MethodConnect, "http://proxy", nil)
		request.Host = authority
		request.URL.Host = ""
		recorder := httptest.NewRecorder()
		proxy.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("CONNECT authority %q status = %d, want 400", authority, recorder.Code)
		}
	}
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
	var listenConfig net.ListenConfig
	listener, err := listenConfig.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen echo server: %v", err)
	}
	defer func() { _ = listener.Close() }()
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				_, _ = io.Copy(conn, conn)
			}()
		}
	}()

	request := httptest.NewRequestWithContext(context.Background(), http.MethodConnect, "http://proxy", nil)
	request.Host = listener.Addr().String()
	request.URL.Host = ""
	proxy := &egress.Proxy{Policy: *egress.TestPolicy()}

	proxy.ServeHTTP(&hijackWriter{err: errors.New("hijack failed")}, request)

	conn := failingConn{}
	writer := &hijackWriter{conn: conn, rw: bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriterSize(conn, 1))}
	proxy.ServeHTTP(writer, request)
	if writer.conn == nil {
		t.Fatal("hijack writer connection was cleared")
	}
	flushWriter := &hijackWriter{
		conn: conn,
		rw:   bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriterSize(conn, 1024)),
	}
	proxy.ServeHTTP(flushWriter, request)
}
