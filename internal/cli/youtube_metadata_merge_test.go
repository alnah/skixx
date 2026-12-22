package cli

import (
	"context"
	"errors"
	"testing"

	"github.com/alnah/skixx/internal/content"
	"github.com/alnah/skixx/internal/ytdlp"
)

type coverageYTDLP struct {
	item content.Item
	err  error
	url  string
}

func (fake *coverageYTDLP) Metadata(_ context.Context, request ytdlp.MetadataRequest) (content.Item, error) {
	fake.url = request.URL
	return fake.item, fake.err
}

func (fake *coverageYTDLP) DownloadSubtitles(context.Context, ytdlp.SubtitleRequest) (ytdlp.SubtitleFiles, error) {
	return ytdlp.SubtitleFiles{}, nil
}

func (fake *coverageYTDLP) ExtractAudio(context.Context, ytdlp.AudioRequest) (ytdlp.AudioFile, error) {
	return ytdlp.AudioFile{}, nil
}

func TestYouTubeMetadataPresenceAndWatchURL(t *testing.T) {
	if !hasMissingMetadataField(map[string]any{"duration_seconds": 1}, []string{"duration_seconds", "channel"}) {
		t.Fatal("hasMissingMetadataField() = false, want true")
	}
	if hasMissingMetadataField(map[string]any{"a": 1}, []string{"a"}) {
		t.Fatal("hasMissingMetadataField(complete) = true, want false")
	}
	if got := youtubeMetadataWatchURL(content.Item{}); got != "" {
		t.Fatalf("youtubeMetadataWatchURL(empty) = %q, want empty", got)
	}
	item := content.Item{Metadata: map[string]any{"video_id": "abc"}}
	if got := youtubeMetadataWatchURL(item); got != youtubeWatchBaseURL+"abc" {
		t.Fatalf("youtubeMetadataWatchURL(video_id) = %q, want watch URL", got)
	}
	item = content.Item{URL: "https://example.test/watch"}
	if got := youtubeMetadataWatchURL(item); got != "https://example.test/watch" {
		t.Fatalf("youtubeMetadataWatchURL(url) = %q, want item URL", got)
	}
}

func TestYouTubeFallbackValueCases(t *testing.T) {
	if value, ok := youtubeFallbackValue(map[string]any{"duration_seconds": 12}, "duration_seconds"); !ok || value != 12 {
		t.Fatalf("youtubeFallbackValue(duration) = (%v, %v), want (12, true)", value, ok)
	}
	if _, ok := youtubeFallbackValue(map[string]any{"duration_seconds": "12"}, "duration_seconds"); ok {
		t.Fatal("youtubeFallbackValue(duration string) ok = true, want false")
	}
	if value, ok := youtubeFallbackValue(map[string]any{"channel": "Channel"}, "channel"); !ok || value != "Channel" {
		t.Fatalf("youtubeFallbackValue(channel) = (%v, %v), want (Channel, true)", value, ok)
	}
	both := map[string]any{"uploader": "Uploader", "channel": "Channel"}
	if value, ok := youtubeFallbackValue(both, "channel"); !ok || value != "Uploader" {
		t.Fatalf("youtubeFallbackValue(uploader) = (%v, %v), want (Uploader, true)", value, ok)
	}
	if _, ok := youtubeFallbackValue(map[string]any{"uploader": ""}, "channel"); ok {
		t.Fatal("youtubeFallbackValue(empty channel) ok = true, want false")
	}
	if _, ok := youtubeFallbackValue(map[string]any{"upload_date": 1}, "upload_date"); ok {
		t.Fatal("youtubeFallbackValue(bad date type) ok = true, want false")
	}
	if _, ok := youtubeFallbackValue(map[string]any{}, "unknown"); ok {
		t.Fatal("youtubeFallbackValue(unknown key) ok = true, want false")
	}
}

func TestNormalizeYTDLPDate(t *testing.T) {
	dateCases := []struct {
		raw  string
		want string
		ok   bool
	}{
		{raw: "", want: "", ok: false},
		{raw: " 20091025 ", want: "2009-10-25", ok: true},
		{raw: "2009-10-25", want: "2009-10-25", ok: true},
		{raw: "2009x025", want: "2009x025", ok: true},
	}
	for _, tc := range dateCases {
		got, ok := normalizeYTDLPDate(tc.raw)
		if got != tc.want || ok != tc.ok {
			t.Errorf("normalizeYTDLPDate(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestCompleteYouTubeMetadataErrorsAndMerge(t *testing.T) {
	client := &coverageYTDLP{item: content.Item{Metadata: map[string]any{
		"duration_seconds": 7,
		"uploader":         "Ch",
		"upload_date":      "20200102",
	}}}
	pack := content.Pack{Items: []content.Item{{
		URL:      "https://www.youtube.com/watch?v=abc",
		Metadata: map[string]any{"duration_seconds": 9},
	}}}
	merged, err := completeYouTubeMetadata(context.Background(), client, pack)
	if err != nil {
		t.Fatalf("completeYouTubeMetadata() error = %v, want nil", err)
	}
	if len(merged.Items) != 1 || merged.Items[0].Metadata["duration_seconds"] != 9 ||
		merged.Items[0].Metadata["channel"] != "Ch" || merged.Items[0].Metadata["upload_date"] != "2020-01-02" {
		t.Fatalf("completeYouTubeMetadata() = %#v, want merged metadata", merged)
	}
	if got, err := completeYouTubeMetadataItem(context.Background(), client, content.Item{}); err == nil {
		t.Fatalf("completeYouTubeMetadataItem(no URL) = %#v, %v, want error", got, err)
	}
	client.err = errors.New("fallback failed")
	if _, err := completeYouTubeMetadataItem(context.Background(), client, content.Item{
		URL:      "https://www.youtube.com/watch?v=abc",
		Metadata: map[string]any{},
	}); err == nil {
		t.Fatal("completeYouTubeMetadataItem(fallback error) error = nil, want error")
	}
}
