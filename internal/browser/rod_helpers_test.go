package browser

import (
	"reflect"
	"testing"
)

func TestBlockedURLPatternsIncludeConfiguredResourceClasses(t *testing.T) {
	got := blockedURLPatterns(ResourceSet(ResourceImages) | ResourceSet(ResourceFonts) | ResourceSet(ResourceMedia))
	want := []string{
		"*.avif", "*.gif", "*.jpeg", "*.jpg", "*.png", "*.svg", "*.webp",
		"*.otf", "*.ttf", "*.woff", "*.woff2",
		"*.avi", "*.m4a", "*.mp3", "*.mp4", "*.mpeg", "*.ogg", "*.webm",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("blocked URL patterns = %#v, want %#v", got, want)
	}
	if got := blockedURLPatterns(0); len(got) != 0 {
		t.Fatalf("blocked URL patterns without resources = %#v, want empty", got)
	}
}

func TestMoliQuadsBoundsRoundsAndSkipsMalformedQuads(t *testing.T) {
	bounds := moliQuadsBounds([][]float64{{1.111, 2.222, 10.555, 20.444, 12.333, 22.666, 3.444, 4.555}, {1, 2}})
	if bounds == nil {
		t.Fatal("moliQuadsBounds(valid quad) = nil, want bounds")
	}
	if bounds.X != 1.11 || bounds.Y != 2.22 || bounds.Width != 11.22 || bounds.Height != 20.44 {
		t.Fatalf("moliQuadsBounds() = %#v", bounds)
	}
	if got := moliQuadsBounds([][]float64{{1, 2}}); got != nil {
		t.Fatalf("moliQuadsBounds(malformed) = %#v, want nil", got)
	}
	if got := moliQuadsBounds(nil); got != nil {
		t.Fatalf("moliQuadsBounds(empty) = %#v, want nil", got)
	}
}

func TestMoliAXStringHandlesNilAndStringValues(t *testing.T) {
	if got := moliAXString(nil); got != "" {
		t.Fatalf("nil AX value = %q, want empty", got)
	}
	got := moliAXString(moliStringValue("Pay now"))
	if got != "Pay now" {
		t.Fatalf("AX value = %q, want Pay now", got)
	}
}
