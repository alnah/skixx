package browser

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func readDownloadFile(path string) (CapturedDownload, error) {
	data, err := os.ReadFile(path) //nolint:gosec // Browser download path is under a private download directory.
	if err != nil {
		return CapturedDownload{}, fmt.Errorf("read download: %w", err)
	}
	return CapturedDownload{Bytes: data, ContentType: http.DetectContentType(data)}, nil
}

func removeDownloadFiles(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("list download directory: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if removeErr := os.Remove(filepath.Join(dir, entry.Name())); removeErr != nil {
			return fmt.Errorf("clear download directory: %w", removeErr)
		}
	}
	return nil
}

func incompleteDownloadName(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".crdownload") || strings.HasSuffix(lower, ".part")
}

func waitForDownloadFile(
	ctx context.Context,
	dir string,
	selector string,
	limit time.Duration,
) (CapturedDownload, error) {
	for {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return CapturedDownload{}, fmt.Errorf("list download directory: %w", err)
		}
		for _, entry := range entries {
			if entry.IsDir() || incompleteDownloadName(entry.Name()) {
				continue
			}
			return readDownloadFile(filepath.Join(dir, entry.Name()))
		}
		select {
		case <-ctx.Done():
			return CapturedDownload{}, newDownloadTimeoutError(ctx, selector, limit, ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
}
