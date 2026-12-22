package podcast_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/alnah/skixx/internal/egress"
	"github.com/alnah/skixx/internal/podcast"
)

func TestAudioDownloaderBlocksLoopbackFeedByDefault(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	downloader := podcast.NewAudioDownloader(podcast.AudioDownloaderConfig{HTTPClient: server.Client()})
	_, err := downloader.DownloadEpisodeAudio(context.Background(), podcast.AudioDownloadOptions{
		FeedURL:     server.URL + "/feed.xml",
		EpisodeGUID: "episode-17",
	})
	if !errors.Is(err, egress.ErrBlockedDestination) {
		t.Fatalf("DownloadEpisodeAudio(loopback feed) error = %v, want ErrBlockedDestination", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("DownloadEpisodeAudio(loopback feed) server hits = %d, want 0", hits.Load())
	}
}
