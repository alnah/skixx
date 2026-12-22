//nolint:lll // Test fixtures and table assertions keep explicit one-line cases.
package ytdlp

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

//nolint:gocyclo // Coverage test keeps branch assertions explicit.
func TestSubtitleDiscoveryCoversDirectoryAndFilterBranches(t *testing.T) {
	if got, err := discoverSubtitleFiles(SubtitleRequest{}); err != nil || got != nil {
		t.Fatalf("discoverSubtitleFiles(empty) = (%v, %v), want nil nil", got, err)
	}
	dir := t.TempDir()
	if got, err := discoverSubtitleFiles(SubtitleRequest{OutputDir: dir, URL: "https://example.test/no-video"}); err != nil || got != nil {
		t.Fatalf("discoverSubtitleFiles(no video) = (%v, %v), want nil nil", got, err)
	}
	if got, err := discoverSubtitleFiles(SubtitleRequest{OutputDir: filepath.Join(dir, "missing"), URL: "https://youtu.be/abc"}); err != nil || got != nil {
		t.Fatalf("discoverSubtitleFiles(missing dir) = (%v, %v), want nil nil", got, err)
	}

	for _, name := range []string{"abc.fr.vtt", "abc.fr.fr.vtt", "abc.en.srt", "other.fr.vtt", "abc.fr"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatalf("write subtitle fixture: %v", err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "abc.de.vtt"), 0o700); err != nil {
		t.Fatalf("mkdir subtitle fixture directory: %v", err)
	}
	request := SubtitleRequest{
		OutputDir: dir, URL: "https://youtu.be/abc",
		Languages: []string{"FR", "fr", "en"}, Format: ".vtt/srt,best",
	}
	got, err := discoverSubtitleFiles(request)
	if err != nil {
		t.Fatalf("discoverSubtitleFiles() error = %v", err)
	}
	if !slices.Equal(got, []string{
		filepath.Join(dir, "abc.fr.fr.vtt"),
		filepath.Join(dir, "abc.en.srt"),
	}) {
		t.Fatalf("discoverSubtitleFiles() = %#v, want first fr match then en", got)
	}

	all, err := discoverSubtitleFiles(SubtitleRequest{OutputDir: dir, URL: "https://youtu.be/abc"})
	if err != nil {
		t.Fatalf("discoverSubtitleFiles(all) error = %v", err)
	}
	if len(all) < 3 {
		t.Fatalf("discoverSubtitleFiles(all) = %#v, want matching regular files", all)
	}

	filter := subtitleFileFilter{videoID: "abc", extensions: subtitleFormatExtensions("vtt")}
	if filter.matches("abc.fr.vtt", "fr") != true || filter.matches("abc.fr.srt", "fr") != false ||
		filter.matches("other.fr.vtt", "fr") != false || filter.matches("abc", "fr") != false {
		t.Fatal("subtitleFileFilter.matches() branch mismatch")
	}
	if got := requestedSubtitleLanguages([]string{"", " FR-ca ", "fr"}); !slices.Equal(got, []string{"fr"}) {
		t.Fatalf("requestedSubtitleLanguages() = %#v, want deduplicated fr", got)
	}
	if got := requestedSubtitleLanguages([]string{"fr", "FR-ca", "fr"}); !slices.Equal(got, []string{"fr"}) {
		t.Fatalf("requestedSubtitleLanguages(duplicate) = %#v, want [fr]", got)
	}
	if got := subtitleFormatExtensions("best/worst"); got != nil {
		t.Fatalf("subtitleFormatExtensions(best) = %#v, want nil", got)
	}
	if got := mergeSubtitlePaths([]string{"a/b"}, []string{"a/b", "c"}); !slices.Equal(got, []string{"a/b", "c"}) {
		t.Fatalf("mergeSubtitlePaths() = %#v, want deduplicated paths", got)
	}
	if subtitleLanguageKey(" ") != "" || subtitleLanguageKey(" FR-CA ") != "fr" {
		t.Fatal("subtitleLanguageKey() branch mismatch")
	}
	if !isSubtitleFormatSeparator('/') || isSubtitleFormatSeparator(' ') {
		t.Fatal("isSubtitleFormatSeparator() branch mismatch")
	}
}

//nolint:gocyclo // Coverage test keeps branch assertions explicit.
func TestYtDLPOutputHelpersCoverBranchPaths(t *testing.T) {
	if _, err := parseAudioFile([]byte(""), ""); err == nil {
		t.Fatal("parseAudioFile(empty) error = nil, want error")
	}
	file := filepath.Join(t.TempDir(), "audio.m4a")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatalf("write audio fixture: %v", err)
	}
	if _, err := parseSubtitleFiles([]byte(file+"\n"+filepath.Join(t.TempDir(), "missing")+"\n"), ""); err != nil {
		t.Fatalf("parseSubtitleFiles() error = %v", err)
	}
	if got := existingRegularFiles([]string{file, filepath.Dir(file)}); !slices.Equal(got, []string{file}) {
		t.Fatalf("existingRegularFiles() = %#v, want only regular file", got)
	}
	if got, err := printedPaths([]byte(" "+file+" \n\n"), filepath.Dir(file)); err != nil || len(got) != 1 || got[0] != file {
		t.Fatalf("printedPaths() = (%#v, %v), want file", got, err)
	}
	if got, err := printedPaths([]byte(file), ""); err != nil || len(got) != 1 {
		t.Fatalf("printedPaths(no dir) = (%#v, %v), want file", got, err)
	}
	if got := outputLines([]byte("\n a \n\n b \n")); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("outputLines() = %#v, want [a b]", got)
	}
	if !isInsideOutputDir(file, filepath.Dir(file)) || isInsideOutputDir(filepath.Dir(file), file) {
		t.Fatal("isInsideOutputDir() branch mismatch")
	}
	if !reportsMissingSubtitles([]byte("No Subtitles found")) || reportsMissingSubtitles([]byte("other")) {
		t.Fatal("reportsMissingSubtitles() branch mismatch")
	}
	cases := []struct {
		stderr string
		want   error
	}{
		{stderr: "HTTP Error 429", want: ErrRateLimited},
		{stderr: "Requested format is not available", want: ErrFormatUnavailable},
		{stderr: "Private video", want: ErrVideoUnavailable},
		{stderr: "unrelated", want: nil},
	}
	for _, tc := range cases {
		got := knownStderrCause([]byte(tc.stderr))
		if (tc.want == nil && got != nil) || (tc.want != nil && !errors.Is(got, tc.want)) {
			t.Errorf("knownStderrCause(%q) = %v, want %v", tc.stderr, got, tc.want)
		}
	}
	if got, err := resolveOutputDir("   "); err != nil || got != "" {
		t.Fatalf("resolveOutputDir(blank) = (%q, %v), want empty nil", got, err)
	}
}
