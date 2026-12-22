package htmltext_test

import (
	"testing"

	"github.com/alnah/skixx/internal/htmltext"
)

func TestPlainFlattensFragments(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		fragment string
		want     string
	}{
		{name: "empty", fragment: "", want: ""},
		{name: "plain text", fragment: "Plain text", want: "Plain text"},
		{name: "entities", fragment: "Go &amp; Rust &#39;fast&#39;", want: "Go & Rust 'fast'"},
		{name: "inline tags", fragment: "<b>bold</b>", want: "bold"},
		{name: "line break", fragment: "Go<br />lang", want: "Go lang"},
		{name: "block tags", fragment: "alpha</div>beta<p>gamma</p>", want: "alpha beta gamma"},
		{name: "punctuation after block", fragment: "notes</p>.", want: "notes."},
		{name: "collapsed spaces", fragment: "one&nbsp;&nbsp;two   three", want: "one two three"},
		{name: "trimmed", fragment: "  padded \n text  ", want: "padded text"},
		{name: "script content kept", fragment: "<script>var a = 1;</script>", want: "var a = 1;"},
		{name: "literal angle bracket", fragment: "A < B", want: "A < B"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if got := htmltext.Plain(test.fragment); got != test.want {
				t.Fatalf("Plain(%q) = %q, want %q", test.fragment, got, test.want)
			}
		})
	}
}
