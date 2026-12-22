package websearch

import (
	"testing"

	"github.com/alnah/skixx/internal/content"
)

func TestStrictFilterKeepsOrderedMatches(t *testing.T) {
	items := []content.Item{
		{Title: "Alpha", Text: "beta"},
		{Title: "Gamma", Text: "delta"},
		{Title: "BETA", Text: "alpha"},
	}
	terms := queryTerms("alpha, BETA!")
	if len(terms) != 2 || terms[0] != "alpha" || terms[1] != "beta" {
		t.Fatalf("queryTerms() = %#v, want [alpha beta]", terms)
	}

	filtered := strictFilter(items, terms)
	if len(filtered) != 2 {
		t.Fatalf("strictFilter() len = %d, want 2", len(filtered))
	}
	if filtered[0].Title != "Alpha" || filtered[1].Title != "BETA" {
		t.Fatalf("strictFilter() = %#v, want provider order", filtered)
	}
	if got := strictFilter(items, nil); len(got) != len(items) {
		t.Fatalf("strictFilter(empty terms) len = %d, want %d", len(got), len(items))
	}
	if got := strictFilter(items, []string{"missing"}); len(got) != 0 {
		t.Fatalf("strictFilter(no match) len = %d, want 0", len(got))
	}
}

func TestLowRelevanceWarningCases(t *testing.T) {
	if got := LowRelevanceWarning(nil, ""); got != "" {
		t.Fatalf("LowRelevanceWarning(empty) = %q, want empty", got)
	}
	if got := LowRelevanceWarning(nil, "alpha"); got != "" {
		t.Fatalf("LowRelevanceWarning(no items) = %q, want empty", got)
	}
	if got := LowRelevanceWarning([]content.Item{{Title: " "}}, "alpha"); got != "" {
		t.Fatalf("LowRelevanceWarning(no text) = %q, want empty", got)
	}
	if got := LowRelevanceWarning([]content.Item{{Title: "alpha", Text: "beta"}}, "alpha beta"); got != "" {
		t.Fatalf("LowRelevanceWarning(match) = %q, want empty", got)
	}
	if got := LowRelevanceWarning([]content.Item{{Title: "alpha"}}, "alpha beta"); got != content.WarningLowRelevance {
		t.Fatalf("LowRelevanceWarning(miss) = %q, want low_relevance", got)
	}
}

func TestRelevanceHelperBoundaries(t *testing.T) {
	if terms := queryTerms("  ---  "); len(terms) != 0 {
		t.Fatalf("queryTerms(punctuation) = %#v, want empty", terms)
	}
	if terms := queryTerms("Été 42"); len(terms) != 2 || terms[0] != "été" || terms[1] != "42" {
		t.Fatalf("queryTerms(unicode) = %#v, want [été 42]", terms)
	}
	item := content.Item{Title: " Alpha ", Text: "BETA "}
	if got := itemHaystack(item); got != "alpha  beta" {
		t.Fatalf("itemHaystack() = %q, want alpha  beta", got)
	}
	if !containsAllTerms("alpha beta", []string{"alpha", "beta"}) {
		t.Fatal("containsAllTerms(match) = false, want true")
	}
	if containsAllTerms("alpha beta", []string{"alpha", "gamma"}) {
		t.Fatal("containsAllTerms(miss) = true, want false")
	}
}
