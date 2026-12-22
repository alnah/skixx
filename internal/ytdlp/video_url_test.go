package ytdlp

import "testing"

func TestVideoIDFromURLShapes(t *testing.T) {
	tests := map[string]string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ":               "dQw4w9WgXcQ",
		"https://m.youtube.com/watch?v=dQw4w9WgXcQ":                 "dQw4w9WgXcQ",
		"https://music.youtube.com/watch?v=dQw4w9WgXcQ":             "dQw4w9WgXcQ",
		"https://youtube-nocookie.com/embed/dQw4w9WgXcQ":            "dQw4w9WgXcQ",
		"https://www.youtube.com/shorts/dQw4w9WgXcQ":                "dQw4w9WgXcQ",
		"https://www.youtube.com/live/dQw4w9WgXcQ":                  "dQw4w9WgXcQ",
		"https://www.youtube.com/v/dQw4w9WgXcQ":                     "dQw4w9WgXcQ",
		"https://www.youtube.com/channel/UC123":                     "",
		"https://www.youtube.com/watch?v=":                          "",
		"https://example.test/watch?v=dQw4w9WgXcQ":                  "",
		"https://youtu.be/":                                         "",
		"https://www.youtube.com/shorts/":                           "",
		"https://www.youtube.com/shorts/../etc":                     "",
		"https://www.youtube.com/shorts/a..b":                       "",
		"https://www.youtu.be/dQw4w9WgXcQ?t=10":                     "dQw4w9WgXcQ",
		"https://YOUTU.BE/dQw4w9WgXcQ":                              "dQw4w9WgXcQ",
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ&list=playlist": "dQw4w9WgXcQ",
	}
	for rawURL, want := range tests {
		if got := videoIDFromURL(rawURL); got != want {
			t.Errorf("videoIDFromURL(%q) = %q, want %q", rawURL, got, want)
		}
	}
	if got := videoIDFromURL("http://[::1"); got != "" {
		t.Fatalf("videoIDFromURL(invalid URL) = %q, want empty", got)
	}
}

func TestVideoIDRejectsUnsafeAndTraversalValues(t *testing.T) {
	if got := videoIDFromURL("https://www.youtube.com/watch?v=."); got != "" {
		t.Fatalf("videoIDFromURL('.') = %q, want empty", got)
	}
	if got := videoIDFromURL("https://www.youtube.com/watch?v=.."); got != "" {
		t.Fatalf("videoIDFromURL('..') = %q, want empty", got)
	}
	if got := videoIDFromURL("https://www.youtube.com/watch?v=a..b"); got != "" {
		t.Fatalf("videoIDFromURL('a..b') = %q, want empty", got)
	}
	for _, id := range []string{"", ".", "..", "a/b", `a\b`, "a..b"} {
		if isSafeVideoID(id) {
			t.Errorf("isSafeVideoID(%q) = true, want false", id)
		}
	}
	if !isSafeVideoID("dQw4w9WgXcQ") {
		t.Fatal("isSafeVideoID(valid) = false, want true")
	}
}

func TestVideoURLPathHelpers(t *testing.T) {
	for _, segment := range []string{"shorts", "embed", "live", "v"} {
		if !isVideoPathPrefix(segment) {
			t.Errorf("isVideoPathPrefix(%q) = false, want true", segment)
		}
	}
	if isVideoPathPrefix("watch") {
		t.Fatal("isVideoPathPrefix(watch) = true, want false")
	}
	if got := firstPathSegment("//a/b"); got != "a" {
		t.Fatalf("firstPathSegment() = %q, want a", got)
	}
	if got := firstPathSegment("/"); got != "" {
		t.Fatalf("firstPathSegment(root) = %q, want empty", got)
	}
	if got := pathSegments("//a//b/"); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("pathSegments() = %#v, want [a b]", got)
	}
}
