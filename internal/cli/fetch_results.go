package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/alnah/skixx/internal/content"
	"github.com/alnah/skixx/internal/webfetch"
)

// fetchPacks fetches the requests sequentially in argument order and merges the
// resulting packs into one: items stay concatenated, and warnings keep
// first-seen order without duplicates. A failing URL keeps its successful
// siblings, reports one fetch_failed warning, and records the URL under
// metadata.failed_urls. Only a call where every URL fails returns an error, so
// callers never lose a partial success.
func fetchPacks(
	ctx context.Context,
	fetcher WebFetchService,
	requests []webfetch.Request,
) (content.Pack, error) {
	merged := content.Pack{
		Type:     content.TypeContentPack,
		Items:    []content.Item{},
		Warnings: []content.Warning{},
	}
	failures := make([]error, 0, len(requests))
	failedURLs := make([]string, 0, len(requests))
	for _, request := range requests {
		pack, err := fetcher.Fetch(ctx, request)
		if err != nil {
			failures = append(failures, fetchError(request.URL, err))
			failedURLs = append(failedURLs, request.URL)
			continue
		}
		merged = mergePacks(merged, pack)
	}
	if len(failedURLs) == len(requests) {
		return content.Pack{}, errors.Join(failures...)
	}
	if len(failedURLs) > 0 {
		merged.Warnings = mergeWarnings(
			merged.Warnings,
			[]content.Warning{content.WarningFetchFailed},
		)
		merged.Metadata = map[string]any{"failed_urls": failedURLs}
	}
	return merged, nil
}

// mergePacks folds extra into merged: items stay concatenated in argument order,
// and warnings keep first-seen order without duplicates.
func mergePacks(merged content.Pack, extra content.Pack) content.Pack {
	merged.Items = append(merged.Items, extra.Items...)
	merged.Warnings = mergeWarnings(merged.Warnings, extra.Warnings)
	return merged
}

// mergeWarnings appends the warnings merged does not carry yet, keeping
// first-seen order.
func mergeWarnings(merged []content.Warning, extra []content.Warning) []content.Warning {
	for _, warning := range extra {
		if !slices.Contains(merged, warning) {
			merged = append(merged, warning)
		}
	}
	return merged
}

// fetchError names the URL that failed unless err already names it. The fetch
// service adds the URL too, so this keeps one failure from repeating it at every
// layer while still naming a URL that a caller-supplied error omits.
func fetchError(url string, err error) error {
	if url != "" && strings.Contains(err.Error(), url) {
		return err
	}
	return fmt.Errorf("web fetch URL %q: %w", url, err)
}
