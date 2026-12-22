package content_test

import (
	"testing"

	"github.com/alnah/skixx/internal/content"
)

func TestPublishTextAccountingPublishesMetadataKeys(t *testing.T) {
	metadata := map[string]any{}
	content.PublishTextAccounting(metadata, content.TextAccounting{
		TextBytes:   10,
		SourceBytes: 20,
		BudgetBytes: 15,
	})
	if metadata["text_bytes"] != 10 || metadata["source_bytes"] != 20 || metadata["text_budget_bytes"] != 15 {
		t.Fatalf("metadata = %#v, want accounting values", metadata)
	}
	if _, ok := metadata["text_truncated_at"]; ok {
		t.Fatalf("metadata = %#v, want no truncation marker", metadata)
	}

	content.PublishTextAccounting(metadata, content.TextAccounting{
		TextBytes:   15,
		SourceBytes: 20,
		BudgetBytes: 15,
		TruncatedAt: 15,
	})
	if metadata["text_truncated_at"] != 15 {
		t.Fatalf("metadata = %#v, want truncation marker 15", metadata)
	}
}
