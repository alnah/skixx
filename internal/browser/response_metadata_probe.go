package browser

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/alnah/skixx/internal/egress"
)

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
