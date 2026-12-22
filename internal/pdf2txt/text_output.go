package pdf2txt

import (
	"fmt"
	"os"
	"strings"
	"unicode/utf8"
)

// pdfText is one pdftotext output plus the accounting needed to describe a
// truncation or a page selection without rereading the source file.
type pdfText struct {
	Text        string // Text is the kept, trimmed text.
	SourceBytes int    // SourceBytes is the trimmed full text length before the cut.
	PagesTotal  int    // PagesTotal counts form feeds, or holds the pdfinfo total for a page range.
	PageStart   int    // PageStart is the first selected page, zero when all pages are kept.
	PageEnd     int    // PageEnd is the last selected page, zero when all pages are kept.
	Truncated   bool   // Truncated reports that Text was cut to the ceiling.
}

// countPages returns the number of pdftotext pages in text, one per form feed
// separator. Callers pass trimmed text with visible content, so a trailing
// separator never inflates the count.
func countPages(text string) int {
	return strings.Count(text, "\f") + 1
}

// readTextFile reads one pdftotext output file, trims it, and applies maxBytes
// to the trimmed text. SourceBytes always measures the trimmed full text and
// PagesTotal counts its form feeds. A non-positive maxBytes keeps the full
// text. Oversized text is cut on a word boundary, not rejected, so one large
// PDF stays readable.
func readTextFile(path string, maxBytes int64) (pdfText, error) {
	data, err := os.ReadFile(path) //nolint:gosec // The path is a temp output file created for this extraction.
	if err != nil {
		return pdfText{}, fmt.Errorf("read text output: %w", err)
	}

	full := strings.TrimSpace(string(data))
	result := pdfText{
		Text:        full,
		SourceBytes: len(full),
		PagesTotal:  countPages(full),
	}
	if maxBytes > 0 && int64(len(full)) > maxBytes {
		result.Text = truncateAtWord(full, int(maxBytes))
		result.Truncated = true
	}

	return result, nil
}

// truncateAtWord cuts text to at most maxBytes without splitting a rune and
// backs up to the last whitespace, so a word is not cut in half.
func truncateAtWord(text string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	cut := min(maxBytes, len(text))
	for cut > 0 && cut < len(text) && !utf8.RuneStart(text[cut]) {
		cut--
	}
	prefix := text[:cut]
	if index := strings.LastIndexAny(prefix, " \t\r\n\f"); index > 0 {
		prefix = prefix[:index]
	}

	return strings.TrimSpace(prefix)
}
