package browser

import (
	"context"
	"fmt"
	"io"
	"net/http"
)

// metadataBodyReadLimit bounds the body bytes the metadata probe drains.
const metadataBodyReadLimit = 1 << 20

// metadataRedirectLimit mirrors net/http's default redirect cap.
const metadataRedirectLimit = 10

// metadataRedirects records followed redirect hop URLs, initial URL excluded.
type metadataRedirects []string

// check enforces metadataRedirectLimit and records each followed hop.
func (redirects *metadataRedirects) check(next *http.Request, via []*http.Request) error {
	if len(via) >= metadataRedirectLimit {
		return fmt.Errorf("stopped after %d redirects", metadataRedirectLimit)
	}
	*redirects = append(*redirects, next.URL.String())
	return nil
}

func (worker *rodWorker) ResponseMetadata(
	ctx context.Context,
	request ResponseMetadataRequest,
) (ResponseMetadata, error) {
	return probeResponseMetadata(ctx, request.URL, worker.egressPolicy)
}

// drainMetadataBody consumes at most metadataBodyReadLimit bytes and reports
// the body size. It prefers the declared Content-Length when the server sends
// one; otherwise it reports the bytes read and flags truncation at the read
// bound. Undeclared bodies read one extra byte to detect that case.
func drainMetadataBody(body io.Reader, declared int64) (int64, bool) {
	if declared >= 0 {
		_, _ = io.Copy(io.Discard, io.LimitReader(body, metadataBodyReadLimit))
		return declared, false
	}
	read, _ := io.Copy(io.Discard, io.LimitReader(body, metadataBodyReadLimit+1))
	if read > metadataBodyReadLimit {
		return metadataBodyReadLimit, true
	}
	return read, false
}
