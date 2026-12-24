package browser

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/alnah/skixx/internal/egress"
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

func probeResponseMetadata(
	ctx context.Context,
	rawURL string,
	egressPolicy *egress.Policy,
) (ResponseMetadata, error) {
	policy := egress.PolicyOrDefault(egressPolicy)
	if _, err := policy.ValidateURL(ctx, rawURL); err != nil {
		return ResponseMetadata{}, err
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return ResponseMetadata{}, fmt.Errorf("create metadata request: %w", err)
	}
	redirects := make(metadataRedirects, 0, metadataRedirectLimit)
	client := egress.GuardedClient(http.DefaultClient, policy)
	client.CheckRedirect = redirects.check
	started := time.Now()
	response, err := client.Do(httpRequest)
	if err != nil {
		return ResponseMetadata{}, fmt.Errorf("fetch response metadata: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	bodyBytes, bodyTruncated := drainMetadataBody(response.Body, response.ContentLength)
	elapsed := time.Since(started)
	return ResponseMetadata{
		URL:           response.Request.URL.String(),
		Status:        response.StatusCode,
		ContentType:   response.Header.Get("Content-Type"),
		Headers:       response.Header.Clone(),
		BodyBytes:     bodyBytes,
		BodyTruncated: bodyTruncated,
		Redirects:     redirects,
		ElapsedMS:     elapsed.Milliseconds(),
	}, nil
}
