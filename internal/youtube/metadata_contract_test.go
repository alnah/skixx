package youtube_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alnah/skixx/internal/content"
	"github.com/alnah/skixx/internal/youtube"
)

// TestVideoDetailsMapsDocumentedMetadata pins the contract derived from the
// YouTube Data API videos resource: contentDetails.duration is an ISO 8601
// duration, snippet.channelTitle is the channel name, snippet.publishedAt is an
// RFC3339 timestamp, and statistics.viewCount is a string-encoded integer.
func TestVideoDetailsMapsDocumentedMetadata(t *testing.T) {
	metadata := fetchOneYouTubeMetadata(t, "dQw4w9WgXcQ", `{
		"kind": "youtube#videoListResponse",
		"items": [{
			"kind": "youtube#video",
			"id": "dQw4w9WgXcQ",
			"snippet": {
				"publishedAt": "2009-10-25T06:57:33Z",
				"channelId": "UCuAXFkgsw1L7xaCfnd5JJOw",
				"title": "Never Gonna Give You Up",
				"channelTitle": "Rick Astley"
			},
			"contentDetails": {"duration": "PT3M33S"},
			"statistics": {"viewCount": "1000000"}
		}]
	}`)

	assertMetadataEqual(t, metadata, "duration_seconds", 213)
	assertMetadataEqual(t, metadata, "channel", "Rick Astley")
	assertMetadataEqual(t, metadata, "upload_date", "2009-10-25")
	assertMetadataEqual(t, metadata, "view_count", uint64(1000000))
}

// TestVideoDetailsConvertsDocumentedISODurationForms covers every duration
// form documented for contentDetails.duration. A known zero-second video keeps
// duration_seconds at 0. P0D marks a live broadcast with zero duration, so the
// playback duration is unknown and the key is omitted. Upcoming or active live
// premieres omit contentDetails.duration entirely, which is also omitted.
func TestVideoDetailsConvertsDocumentedISODurationForms(t *testing.T) {
	ids := []string{
		"secondsOnly",
		"minutesOnly",
		"hourOnly",
		"fullClock",
		"dayOnly",
		"dayClock",
		"zeroSeconds",
		"liveZeroDuration",
		"upcomingLive",
	}
	items := fetchYouTubeVideoItems(t, ids, `{
		"kind": "youtube#videoListResponse",
		"items": [
			{"kind": "youtube#video", "id": "secondsOnly", "contentDetails": {"duration": "PT15S"}},
			{"kind": "youtube#video", "id": "minutesOnly", "contentDetails": {"duration": "PT2M"}},
			{"kind": "youtube#video", "id": "hourOnly", "contentDetails": {"duration": "PT1H"}},
			{"kind": "youtube#video", "id": "fullClock", "contentDetails": {"duration": "PT1H2M3S"}},
			{"kind": "youtube#video", "id": "dayOnly", "contentDetails": {"duration": "P1D"}},
			{"kind": "youtube#video", "id": "dayClock", "contentDetails": {"duration": "P1DT2H3M4S"}},
			{"kind": "youtube#video", "id": "zeroSeconds", "contentDetails": {"duration": "PT0S"}},
			{"kind": "youtube#video", "id": "liveZeroDuration", "contentDetails": {"duration": "P0D"}},
			{"kind": "youtube#video", "id": "upcomingLive", "contentDetails": {}}
		]
	}`)
	metadata := metadataByVideoID(t, items)

	tests := []struct {
		id      string
		seconds int
		known   bool
	}{
		{id: "secondsOnly", seconds: 15, known: true},
		{id: "minutesOnly", seconds: 120, known: true},
		{id: "hourOnly", seconds: 3600, known: true},
		{id: "fullClock", seconds: 3723, known: true},
		{id: "dayOnly", seconds: 86400, known: true},
		{id: "dayClock", seconds: 93784, known: true},
		{id: "zeroSeconds", seconds: 0, known: true},
		{id: "liveZeroDuration", seconds: 0, known: false},
		{id: "upcomingLive", seconds: 0, known: false},
	}

	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			if tt.known {
				assertMetadataEqual(t, metadata[tt.id], "duration_seconds", tt.seconds)
				return
			}
			assertMetadataAbsent(t, metadata[tt.id], "duration_seconds")
		})
	}
}

// TestVideoDetailsConvertsPublishedAtToUTCDate pins upload_date as the UTC
// calendar date of snippet.publishedAt. An offset timestamp may fall on another
// UTC date than its local date. A missing snippet or publishedAt omits the key.
func TestVideoDetailsConvertsPublishedAtToUTCDate(t *testing.T) {
	ids := []string{
		"utcDate",
		"offsetNextUTC",
		"offsetPreviousUTC",
		"fractional",
		"missingPublishedAt",
		"missingChannel",
		"missingSnippet",
	}
	items := fetchYouTubeVideoItems(t, ids, `{
		"kind": "youtube#videoListResponse",
		"items": [
			{
				"kind": "youtube#video",
				"id": "utcDate",
				"snippet": {"publishedAt": "2024-04-30T12:30:00Z", "channelTitle": "UTC Channel"}
			},
			{
				"kind": "youtube#video",
				"id": "offsetNextUTC",
				"snippet": {"publishedAt": "2024-04-30T23:30:00-05:00", "channelTitle": "Offset Channel"}
			},
			{
				"kind": "youtube#video",
				"id": "offsetPreviousUTC",
				"snippet": {"publishedAt": "2024-05-01T01:00:00+09:00", "channelTitle": "Offset Channel"}
			},
			{
				"kind": "youtube#video",
				"id": "fractional",
				"snippet": {"publishedAt": "2024-04-30T23:59:59.999Z", "channelTitle": "Fractional Channel"}
			},
			{
				"kind": "youtube#video",
				"id": "missingPublishedAt",
				"snippet": {"channelTitle": "No Date Channel"}
			},
			{
				"kind": "youtube#video",
				"id": "missingChannel",
				"snippet": {"publishedAt": "2024-04-30T12:30:00Z"}
			},
			{"kind": "youtube#video", "id": "missingSnippet"}
		]
	}`)
	metadata := metadataByVideoID(t, items)

	dates := map[string]string{
		"utcDate":           "2024-04-30",
		"offsetNextUTC":     "2024-05-01",
		"offsetPreviousUTC": "2024-04-30",
		"fractional":        "2024-04-30",
	}
	for id, want := range dates {
		assertMetadataEqual(t, metadata[id], "upload_date", want)
	}

	channels := map[string]string{
		"utcDate":            "UTC Channel",
		"offsetNextUTC":      "Offset Channel",
		"offsetPreviousUTC":  "Offset Channel",
		"fractional":         "Fractional Channel",
		"missingPublishedAt": "No Date Channel",
	}
	for id, want := range channels {
		assertMetadataEqual(t, metadata[id], "channel", want)
	}

	assertMetadataAbsent(t, metadata["missingPublishedAt"], "upload_date")
	assertMetadataAbsent(t, metadata["missingChannel"], "channel")
	assertMetadataAbsent(t, metadata["missingSnippet"], "channel")
	assertMetadataAbsent(t, metadata["missingSnippet"], "upload_date")
}

// TestVideoDetailsParsesStringViewCount pins statistics.viewCount as a
// string-encoded integer. A known zero stays present; a missing statistic is
// omitted instead of becoming a fake zero.
func TestVideoDetailsParsesStringViewCount(t *testing.T) {
	ids := []string{"millionViews", "zeroViews", "missingViews"}
	items := fetchYouTubeVideoItems(t, ids, `{
		"kind": "youtube#videoListResponse",
		"items": [
			{"kind": "youtube#video", "id": "millionViews", "statistics": {"viewCount": "1000000"}},
			{"kind": "youtube#video", "id": "zeroViews", "statistics": {"viewCount": "0"}},
			{"kind": "youtube#video", "id": "missingViews", "statistics": {}}
		]
	}`)
	metadata := metadataByVideoID(t, items)

	assertMetadataEqual(t, metadata["millionViews"], "view_count", uint64(1000000))
	assertMetadataEqual(t, metadata["zeroViews"], "view_count", uint64(0))
	assertMetadataAbsent(t, metadata["missingViews"], "view_count")
}

// TestVideoDetailsOmitsAbsentDocumentedFields pins the no-null contract: a
// video resource without snippet, contentDetails, or statistics omits every
// derived key rather than publishing a null or a fake zero.
func TestVideoDetailsOmitsAbsentDocumentedFields(t *testing.T) {
	metadata := fetchOneYouTubeMetadata(t, "onlyID", `{
		"kind": "youtube#videoListResponse",
		"items": [{"kind": "youtube#video", "id": "onlyID"}]
	}`)

	for _, key := range []string{"duration_seconds", "channel", "upload_date", "view_count"} {
		assertMetadataAbsent(t, metadata, key)
	}
}

// TestVideoDetailsReportsDocumentedAPIErrors pins explicit API failures for
// the documented 400, 403, and 404 reasons. A failed call returns no item and
// an error that names the operation, the status, and the provider reason.
func TestVideoDetailsReportsDocumentedAPIErrors(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		reason  string
		message string
	}{
		{
			name:    "invalid API key",
			status:  http.StatusBadRequest,
			reason:  "keyInvalid",
			message: "API key not valid",
		},
		{
			name:    "quota exceeded",
			status:  http.StatusForbidden,
			reason:  "quotaExceeded",
			message: "quota exceeded",
		},
		{
			name:    "video not found",
			status:  http.StatusNotFound,
			reason:  "videoNotFound",
			message: "video not found",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assertYouTubeVideoDetailsRequest(t, r, []string{"dQw4w9WgXcQ"})
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				if _, err := io.WriteString(w, fmt.Sprintf(
					`{"error":{"code":%d,"message":%q,"errors":[{"reason":%q}]}}`,
					tt.status,
					tt.message,
					tt.reason,
				)); err != nil {
					t.Fatalf("write response: %v", err)
				}
			}))
			defer server.Close()

			client := newYouTubeTestClient(server.URL)

			pack, err := client.VideoDetails(context.Background(), youtube.VideoDetailsOptions{
				IDs: []string{"dQw4w9WgXcQ"},
			})
			if err == nil {
				t.Fatal("VideoDetails API error = nil, want explicit error")
			}
			if len(pack.Items) != 0 {
				t.Fatalf("VideoDetails items = %d, want none on API error", len(pack.Items))
			}
			assertYouTubeErrorContains(t, err, "youtube videos")
			assertYouTubeErrorContains(t, err, fmt.Sprint(tt.status))
			assertYouTubeErrorContains(t, err, tt.reason)
		})
	}
}

func fetchOneYouTubeMetadata(t *testing.T, id string, body string) map[string]any {
	t.Helper()

	items := fetchYouTubeVideoItems(t, []string{id}, body)
	return metadataByVideoID(t, items)[id]
}

func fetchYouTubeVideoItems(t *testing.T, ids []string, body string) []content.Item {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assertYouTubeVideoDetailsRequest(t, r, ids)
		writeYouTubeJSON(t, w, body)
	}))
	defer server.Close()

	client := newYouTubeTestClient(server.URL)

	pack, err := client.VideoDetails(context.Background(), youtube.VideoDetailsOptions{IDs: ids})
	if err != nil {
		t.Fatalf("VideoDetails error = %v, want nil", err)
	}

	return pack.Items
}

func metadataByVideoID(t *testing.T, items []content.Item) map[string]map[string]any {
	t.Helper()

	metadata := make(map[string]map[string]any, len(items))
	for _, item := range items {
		videoID, ok := item.Metadata["video_id"].(string)
		if !ok || videoID == "" {
			t.Fatalf("item metadata.video_id = %#v, want non-empty string", item.Metadata["video_id"])
		}
		metadata[videoID] = item.Metadata
	}

	return metadata
}

func assertMetadataEqual[T comparable](t *testing.T, metadata map[string]any, key string, want T) {
	t.Helper()

	got, ok := metadata[key].(T)
	if !ok {
		t.Fatalf("metadata[%q] = %#v (%T), want %T %#v", key, metadata[key], metadata[key], want, want)
	}
	if got != want {
		t.Fatalf("metadata[%q] = %#v, want %#v", key, got, want)
	}
}

func assertMetadataAbsent(t *testing.T, metadata map[string]any, key string) {
	t.Helper()

	if value, ok := metadata[key]; ok {
		t.Fatalf("metadata[%q] = %#v, want key absent", key, value)
	}
}
