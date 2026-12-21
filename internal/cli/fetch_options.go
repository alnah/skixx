package cli

import (
	"errors"
	"fmt"

	"github.com/alnah/skixx/internal/httpdownload"
	"github.com/alnah/skixx/internal/webfetch"
)

// responseCacheFetcher is the optional capability that lets --cache-dir attach a
// response cache to the configured fetch service.
type responseCacheFetcher interface {
	SetCache(httpdownload.Cache)
}

// configureFetchCache applies the explicit cache flags to the fetch service.
// Without --cache-dir or --no-cache nothing changes, so caching stays opt-in.
// --no-cache detaches any cache the service already carries.
func configureFetchCache(fetcher WebFetchService, options fetchFlags) error {
	if options.CacheDir == "" && !options.NoCache {
		return nil
	}
	cacheFetcher, ok := fetcher.(responseCacheFetcher)
	if !ok {
		return errors.New("web fetch: the configured fetch service does not support response caching")
	}
	if options.NoCache {
		cacheFetcher.SetCache(nil)
		return nil
	}
	cache, err := httpdownload.NewFileCache(options.CacheDir)
	if err != nil {
		return fmt.Errorf("web fetch --cache-dir: %w", err)
	}
	cacheFetcher.SetCache(cache)

	return nil
}

// textBudgetFetcher is the optional capability that lets --max-text-bytes or
// limits.max_text_bytes replace the configured fetch service text ceiling.
type textBudgetFetcher interface {
	SetTextBudget(int)
}

// resolveFetchTextBudget returns the effective extracted-text ceiling and
// whether a caller chose it: an explicit --max-text-bytes wins, then
// limits.max_text_bytes from the config file, then the built-in default. The
// returned ceiling is meaningful only when chosen is true; an unchosen ceiling
// leaves an injected fetch service on its own budget.
func resolveFetchTextBudget(options fetchFlags, configured int, flagChanged bool) (int, bool) {
	if flagChanged {
		return options.MaxTextBytes, true
	}
	if configured > 0 {
		return configured, true
	}
	return webfetch.TextBudgetBytes, false
}

// configureFetchTextBudget applies a chosen text ceiling to the fetch service.
// Without a flag or a config value nothing changes, so an injected service
// keeps its own ceiling.
func configureFetchTextBudget(fetcher WebFetchService, budget int, chosen bool) error {
	if !chosen {
		return nil
	}
	budgetFetcher, ok := fetcher.(textBudgetFetcher)
	if !ok {
		return errors.New("web fetch: the configured fetch service does not support a text budget")
	}
	budgetFetcher.SetTextBudget(budget)

	return nil
}
