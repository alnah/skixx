package youtube

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

// TestParseISODurationKnownValues pins the seconds computed for every duration
// form in the documented YouTube subset, including a genuine zero (PT0S) and
// surrounding whitespace.
func TestParseISODurationKnownValues(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		seconds int
	}{
		{name: "zeroSeconds", raw: "PT0S", seconds: 0},
		{name: "secondsOnly", raw: "PT15S", seconds: 15},
		{name: "minutesOnly", raw: "PT2M", seconds: 120},
		{name: "hourOnly", raw: "PT1H", seconds: 3600},
		{name: "fullClock", raw: "PT1H2M3S", seconds: 3723},
		{name: "dayOnly", raw: "P1D", seconds: 86400},
		{name: "dayClock", raw: "P1DT2H3M4S", seconds: 93784},
		{name: "multipleDays", raw: "P3D", seconds: 259200},
		{name: "hoursOverDay", raw: "PT24H", seconds: 86400},
		{name: "leadingZero", raw: "PT05S", seconds: 5},
		{name: "trimmed", raw: "  PT1M30S  ", seconds: 90},
		{name: "maxIntSeconds", raw: "PT" + strconv.Itoa(math.MaxInt) + "S", seconds: math.MaxInt},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seconds, known, err := parseISODuration(tt.raw)
			if err != nil {
				t.Fatalf("parseISODuration(%q) error = %v, want nil", tt.raw, err)
			}
			if !known {
				t.Fatalf("parseISODuration(%q) known = false, want true", tt.raw)
			}
			if seconds != tt.seconds {
				t.Fatalf("parseISODuration(%q) seconds = %d, want %d", tt.raw, seconds, tt.seconds)
			}
		})
	}
}

// TestParseISODurationUnknownZero pins the unknown-duration contract: an empty
// value and P0D report known=false with no error and zero seconds, because a
// live broadcast has no known playback length.
func TestParseISODurationUnknownZero(t *testing.T) {
	for _, raw := range []string{"", "   ", "P0D", "  P0D  "} {
		t.Run(strconv.Quote(raw), func(t *testing.T) {
			seconds, known, err := parseISODuration(raw)
			if err != nil {
				t.Fatalf("parseISODuration(%q) error = %v, want nil", raw, err)
			}
			if known {
				t.Fatalf("parseISODuration(%q) known = true, want false", raw)
			}
			if seconds != 0 {
				t.Fatalf("parseISODuration(%q) seconds = %d, want 0", raw, seconds)
			}
		})
	}
}

// TestParseISODurationErrors pins the rejected duration forms: missing P,
// ambiguous or misplaced designators, years and weeks, trailing values, and
// numeric overflow.
func TestParseISODurationErrors(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		wantErr string
	}{
		{name: "missingP", raw: "1D", wantErr: "missing P designator"},
		{name: "lowercasePrefix", raw: "pt1s", wantErr: "missing P designator"},
		{name: "leadingT", raw: "T1S", wantErr: "missing P designator"},
		{name: "onlyP", raw: "P", wantErr: "trailing value without designator"},
		{name: "onlyPT", raw: "PT", wantErr: "trailing value without designator"},
		{name: "numberWithoutDesignator", raw: "PT1", wantErr: "trailing value without designator"},
		{name: "trailingNumber", raw: "PT1H2", wantErr: "trailing value without designator"},
		{name: "missingComponentValue", raw: "PTH", wantErr: "missing component value"},
		{name: "dayWithoutValue", raw: "P1DH", wantErr: "missing component value"},
		{name: "misplacedD", raw: "PT1D", wantErr: "misplaced D designator"},
		{name: "misplacedH", raw: "P1H", wantErr: "misplaced H designator"},
		{name: "monthsRejected", raw: "P1M", wantErr: "months are not a fixed second count"},
		{name: "misplacedS", raw: "P1S", wantErr: "misplaced S designator"},
		{name: "yearsRejected", raw: "P1Y", wantErr: "years and weeks are not a fixed second count"},
		{name: "weeksRejected", raw: "P1W", wantErr: "years and weeks are not a fixed second count"},
		{name: "timeYearsRejected", raw: "PT1Y", wantErr: "years and weeks are not a fixed second count"},
		{name: "timeWeeksRejected", raw: "PT1W", wantErr: "years and weeks are not a fixed second count"},
		{name: "unknownDesignator", raw: "PT1X", wantErr: `unknown designator "X"`},
		{name: "duplicateT", raw: "PT1HT2M", wantErr: "misplaced T designator"},
		{name: "leadingDuplicateT", raw: "PTT1M", wantErr: "misplaced T designator"},
		{name: "numberOverflow", raw: "P99999999999999999999999D", wantErr: "value overflow"},
		{name: "componentOverflow", raw: "P" + strconv.Itoa(math.MaxInt/86400+1) + "D", wantErr: "value overflow"},
		{name: "hourOverflow", raw: "PT" + strconv.Itoa(math.MaxInt/3600+1) + "H", wantErr: "value overflow"},
		{name: "minuteOverflow", raw: "PT" + strconv.Itoa(math.MaxInt/60+1) + "M", wantErr: "value overflow"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seconds, known, err := parseISODuration(tt.raw)
			if err == nil {
				t.Fatalf("parseISODuration(%q) error = nil, want error containing %q", tt.raw, tt.wantErr)
			}
			if known {
				t.Fatalf("parseISODuration(%q) known = true, want false", tt.raw)
			}
			if seconds != 0 {
				t.Fatalf("parseISODuration(%q) seconds = %d, want 0", tt.raw, seconds)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("parseISODuration(%q) error = %q, want substring %q", tt.raw, err.Error(), tt.wantErr)
			}
		})
	}
}

// TestDurationComponentSeconds pins each designator's factor and the placement
// rules that keep M ambiguous between months and minutes: M is minutes only
// inside the time part, and D, H, S are valid only on their side of T.
func TestDurationComponentSeconds(t *testing.T) {
	tests := []struct {
		name       string
		designator byte
		value      int
		inTime     bool
		want       int
		wantErr    string
	}{
		{name: "days", designator: 'D', value: 2, inTime: false, want: 172800},
		{name: "zeroDays", designator: 'D', value: 0, inTime: false, want: 0},
		{name: "hours", designator: 'H', value: 2, inTime: true, want: 7200},
		{name: "zeroHours", designator: 'H', value: 0, inTime: true, want: 0},
		{name: "minutesInTime", designator: 'M', value: 2, inTime: true, want: 120},
		{name: "seconds", designator: 'S', value: 2, inTime: true, want: 2},
		{name: "secondsMaxInt", designator: 'S', value: math.MaxInt, inTime: true, want: math.MaxInt},
		{name: "daysInTimeRejected", designator: 'D', value: 1, inTime: true, wantErr: "misplaced D designator"},
		{name: "hoursOutsideTimeRejected", designator: 'H', value: 1, inTime: false, wantErr: "misplaced H designator"},
		{name: "monthsRejected", designator: 'M', value: 1, inTime: false, wantErr: "months are not a fixed second count"},
		{name: "secondsOutsideTimeRejected", designator: 'S', value: 1, inTime: false, wantErr: "misplaced S designator"},
		{
			name: "yearsRejected", designator: 'Y', value: 1, inTime: false,
			wantErr: "years and weeks are not a fixed second count",
		},
		{
			name: "weeksRejected", designator: 'W', value: 1, inTime: true,
			wantErr: "years and weeks are not a fixed second count",
		},
		{name: "unknownDesignator", designator: 'X', value: 1, inTime: true, wantErr: `unknown designator "X"`},
		{name: "daysOverflow", designator: 'D', value: math.MaxInt, inTime: false, wantErr: "value overflow"},
		{name: "hoursOverflow", designator: 'H', value: math.MaxInt/3600 + 1, inTime: true, wantErr: "value overflow"},
		{name: "minutesOverflow", designator: 'M', value: math.MaxInt/60 + 1, inTime: true, wantErr: "value overflow"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := durationComponentSeconds(tt.designator, tt.value, tt.inTime)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("durationComponentSeconds(%q, %d, %t) error = nil, want %q",
						tt.designator, tt.value, tt.inTime, tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("durationComponentSeconds(%q, %d, %t) error = %q, want substring %q",
						tt.designator, tt.value, tt.inTime, err.Error(), tt.wantErr)
				}
				if got != 0 {
					t.Fatalf("durationComponentSeconds(%q, %d, %t) = %d, want 0 on error", tt.designator, tt.value, tt.inTime, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("durationComponentSeconds(%q, %d, %t) error = %v, want nil", tt.designator, tt.value, tt.inTime, err)
			}
			if got != tt.want {
				t.Fatalf("durationComponentSeconds(%q, %d, %t) = %d, want %d", tt.designator, tt.value, tt.inTime, got, tt.want)
			}
		})
	}
}

// TestScaleSeconds pins the multiplication contract: a product that fits in
// int is returned, and a product above math.MaxInt is rejected instead of
// wrapping around.
func TestScaleSeconds(t *testing.T) {
	tests := []struct {
		name    string
		value   int
		factor  int
		want    int
		wantErr bool
	}{
		{name: "zero", value: 0, factor: 60, want: 0},
		{name: "minutes", value: 2, factor: 60, want: 120},
		{name: "identity", value: math.MaxInt, factor: 1, want: math.MaxInt},
		{name: "maxFactor", value: 1, factor: math.MaxInt, want: math.MaxInt},
		{name: "maxFittingProduct", value: math.MaxInt / 2, factor: 2, want: math.MaxInt - 1},
		{name: "overflowByOne", value: math.MaxInt/2 + 1, factor: 2, wantErr: true},
		{name: "factorOverflow", value: 2, factor: math.MaxInt, wantErr: true},
		{name: "dayOverflow", value: math.MaxInt/86400 + 1, factor: 86400, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := scaleSeconds(tt.value, tt.factor)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("scaleSeconds(%d, %d) error = nil, want error", tt.value, tt.factor)
				}
				if got != 0 {
					t.Fatalf("scaleSeconds(%d, %d) = %d, want 0 on error", tt.value, tt.factor, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("scaleSeconds(%d, %d) error = %v, want nil", tt.value, tt.factor, err)
			}
			if got != tt.want {
				t.Fatalf("scaleSeconds(%d, %d) = %d, want %d", tt.value, tt.factor, got, tt.want)
			}
		})
	}
}

// TestVideoItemMetadataDurationContract pins the metadata outcome per raw
// duration: a known duration publishes duration_seconds as int seconds, PT0S
// keeps a genuine zero, and an unknown (P0D, empty) or unconvertible duration
// omits duration_seconds while the raw duration string stays when present.
func TestVideoItemMetadataDurationContract(t *testing.T) {
	tests := []struct {
		name        string
		rawDuration string
		wantSeconds int
		wantPresent bool
	}{
		{name: "validClock", rawDuration: "PT1H2M3S", wantSeconds: 3723, wantPresent: true},
		{name: "validDayClock", rawDuration: "P1DT2H3M4S", wantSeconds: 93784, wantPresent: true},
		{name: "knownZero", rawDuration: "PT0S", wantSeconds: 0, wantPresent: true},
		{name: "liveZeroUnknown", rawDuration: "P0D", wantPresent: false},
		{name: "empty", rawDuration: "", wantPresent: false},
		{name: "malformed", rawDuration: "not-a-duration", wantPresent: false},
		{name: "missingP", rawDuration: "1D", wantPresent: false},
		{name: "monthsRejected", rawDuration: "P1M", wantPresent: false},
		{name: "yearsRejected", rawDuration: "P1Y", wantPresent: false},
		{name: "weeksRejected", rawDuration: "P1W", wantPresent: false},
		{name: "misplacedD", rawDuration: "PT1D", wantPresent: false},
		{name: "overflow", rawDuration: "PT99999999999999999999999S", wantPresent: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			video := youtubeVideo{
				ID:             "videoID",
				ContentDetails: youtubeContentDetails{Duration: tt.rawDuration},
			}
			metadata := videoItemMetadata(video)

			seconds, present := metadata["duration_seconds"]
			if present != tt.wantPresent {
				t.Fatalf("videoItemMetadata duration_seconds present = %t, want %t (metadata = %v)",
					present, tt.wantPresent, metadata)
			}
			if tt.wantPresent && seconds != tt.wantSeconds {
				t.Fatalf("videoItemMetadata duration_seconds = %v (%T), want %d", seconds, seconds, tt.wantSeconds)
			}

			raw, rawPresent := metadata["duration"]
			if tt.rawDuration == "" {
				if rawPresent {
					t.Fatalf("videoItemMetadata duration = %v, want absent for empty input", raw)
				}
				return
			}
			if !rawPresent || raw != tt.rawDuration {
				t.Fatalf("videoItemMetadata duration = %v (present %t), want %q", raw, rawPresent, tt.rawDuration)
			}
		})
	}
}

// TestVideoItemMetadataFullContract pins the documented metadata keys alongside
// duration_seconds: video_id, raw duration, channel, UTC upload_date, and
// uint64 view_count, while absent fields stay omitted.
func TestVideoItemMetadataFullContract(t *testing.T) {
	video := youtubeVideo{
		ID: "dQw4w9WgXcQ",
		Snippet: youtubeSnippet{
			Title:        "Never Gonna Give You Up",
			ChannelTitle: "Rick Astley",
			PublishedAt:  "2009-10-25T06:57:33Z",
		},
		ContentDetails: youtubeContentDetails{Duration: "PT3M33S"},
		Statistics:     youtubeVideoStatistics{ViewCount: "1000000"},
	}
	metadata := videoItemMetadata(video)

	assertMetadataEqual(t, metadata, "video_id", "dQw4w9WgXcQ")
	assertMetadataEqual(t, metadata, "duration", "PT3M33S")
	assertMetadataEqual(t, metadata, "duration_seconds", 213)
	assertMetadataEqual(t, metadata, "channel", "Rick Astley")
	assertMetadataEqual(t, metadata, "upload_date", "2009-10-25")
	assertMetadataEqual(t, metadata, "view_count", uint64(1000000))

	empty := videoItemMetadata(youtubeVideo{})
	for _, key := range []string{"video_id", "duration", "duration_seconds", "channel", "upload_date", "view_count"} {
		assertMetadataAbsent(t, empty, key)
	}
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
