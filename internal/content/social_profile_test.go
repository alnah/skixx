package content_test

import (
	"encoding/json"
	"testing"

	"github.com/alnah/skixx/internal/content"
)

func TestKindSocialProfileJSONValueIsStable(t *testing.T) {
	encoded, err := json.Marshal(content.Item{Kind: content.KindSocialProfile})
	if err != nil {
		t.Fatalf("marshal social profile item: %v", err)
	}

	var document struct {
		Kind content.Kind `json:"kind"`
	}
	if err := json.Unmarshal(encoded, &document); err != nil {
		t.Fatalf("decode social profile item JSON: %v", err)
	}
	if document.Kind != content.Kind("social_profile") {
		t.Fatalf("social profile kind JSON = %q, want social_profile", document.Kind)
	}
}
