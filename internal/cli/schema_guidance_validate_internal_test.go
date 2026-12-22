// Internal validator contract: the malformed-guidance branches have no public
// CLI input because the published guidance is static; tests mutate the fixture
// directly to keep every validation rule covered.
package cli

import (
	"encoding/json"
	"testing"
)

func TestValidateSchemaGuidanceRejectsMalformedNextAndRecipes(t *testing.T) {
	_, next, recipes := guidanceValidationFixture(t)
	if err := validateSchemaGuidance(nil, next, recipes); err == nil {
		t.Fatal("validateSchemaGuidance(nil catalog) error = nil, want error")
	}

	tests := []struct {
		name   string
		mutate func(map[string][]schemaNext, []schemaRecipe)
	}{
		{name: "nil next entry", mutate: func(n map[string][]schemaNext, _ []schemaRecipe) {
			n["web.search"] = nil
		}},
		{name: "empty command", mutate: func(n map[string][]schemaNext, _ []schemaRecipe) {
			n["web.search"] = []schemaNext{{Command: " ", When: "always", Why: "x"}}
		}},
		{name: "empty when", mutate: func(n map[string][]schemaNext, _ []schemaRecipe) {
			n["web.search"] = []schemaNext{{Command: "web.fetch", When: " ", Why: "x"}}
		}},
		{name: "empty why", mutate: func(n map[string][]schemaNext, _ []schemaRecipe) {
			n["web.search"] = []schemaNext{{Command: "web.fetch", When: "always", Why: " "}}
		}},
		{name: "invented source", mutate: func(n map[string][]schemaNext, _ []schemaRecipe) {
			delete(n, "version")
			n["invented.source"] = []schemaNext{}
		}},
		{name: "empty recipe id", mutate: func(_ map[string][]schemaNext, r []schemaRecipe) {
			r[0].ID = " "
		}},
		{name: "empty recipe goal", mutate: func(_ map[string][]schemaNext, r []schemaRecipe) {
			r[0].Goal = ""
		}},
		{name: "empty recipe steps", mutate: func(_ map[string][]schemaNext, r []schemaRecipe) {
			r[0].Steps = nil
		}},
		{name: "empty recipe signals", mutate: func(_ map[string][]schemaNext, r []schemaRecipe) {
			r[0].Signals = nil
		}},
		{name: "empty recipe cost", mutate: func(_ map[string][]schemaNext, r []schemaRecipe) {
			r[0].Cost = " "
		}},
		{name: "empty recipe failure", mutate: func(_ map[string][]schemaNext, r []schemaRecipe) {
			r[0].Failure = " "
		}},
		{name: "empty step command", mutate: func(_ map[string][]schemaNext, r []schemaRecipe) {
			r[0].Steps[0].Command = " "
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			catalog, next, recipes := guidanceValidationFixture(t)
			tt.mutate(next, recipes)
			if err := validateSchemaGuidance(catalog, next, recipes); err == nil {
				t.Fatal("validateSchemaGuidance() error = nil, want error")
			}
		})
	}
}

func TestSchemaGuidanceHelpersParseReferences(t *testing.T) {
	if got := schemaGuidanceCommandName("  "); got != "" {
		t.Fatalf("schemaGuidanceCommandName(blank) = %q, want empty", got)
	}
	if got := schemaGuidanceCommandName("web.fetch --raw"); got != "web.fetch" {
		t.Fatalf("schemaGuidanceCommandName() = %q, want web.fetch", got)
	}
	flags := schemaGuidanceCitedFlags("web.fetch --raw --limit=2 plain")
	if len(flags) != 2 || flags[0] != "raw" || flags[1] != "limit" {
		t.Fatalf("schemaGuidanceCitedFlags() = %#v, want [raw limit]", flags)
	}
	if got := schemaGuidanceCitedFlags("--"); len(got) != 0 {
		t.Fatalf("schemaGuidanceCitedFlags(--) = %#v, want empty", got)
	}
	warnings := schemaGuidanceCitedWarnings("warning low_relevance, warning or")
	if len(warnings) != 1 || warnings[0] != "low_relevance" {
		t.Fatalf("schemaGuidanceCitedWarnings() = %#v, want [low_relevance]", warnings)
	}
	errors := schemaGuidanceCitedErrors("error invalid_arguments; error")
	if len(errors) != 1 || errors[0] != "invalid_arguments" {
		t.Fatalf("schemaGuidanceCitedErrors() = %#v, want [invalid_arguments]", errors)
	}
	if !schemaNextContains([]schemaNext{{Command: "web.fetch --raw"}}, "web.fetch") {
		t.Fatal("schemaNextContains() = false, want true")
	}
}

func TestValidateSchemaWhen(t *testing.T) {
	publishedWarnings := schemaPublishedWarnings()
	publishedErrors := schemaPublishedErrorCodes()
	whenCases := []struct {
		when string
		ok   bool
	}{
		{when: "", ok: false},
		{when: "always", ok: true},
		{when: "warning low_relevance", ok: true},
		{when: "warning missing_code", ok: false},
		{when: "error invalid_arguments", ok: true},
		{when: "error missing_code", ok: false},
		{when: "item.count > 0", ok: true},
		{when: "unknown prose", ok: false},
	}
	for _, tc := range whenCases {
		err := validateSchemaWhen(tc.when, publishedWarnings, publishedErrors)
		if (err == nil) != tc.ok {
			t.Errorf("validateSchemaWhen(%q) error = %v, want ok=%v", tc.when, err, tc.ok)
		}
	}
}

func TestValidateSchemaNextSourcesJSONAndRecipeFields(t *testing.T) {
	if err := validateSchemaNextSources(map[string][]schemaNext{"orphan": {{Command: "web.fetch"}}}, nil); err == nil {
		t.Fatal("validateSchemaNextSources(orphan) error = nil, want error")
	}
	if err := validateSchemaNextSources(map[string][]schemaNext{"web.search": {}}, nil); err != nil {
		t.Fatalf("validateSchemaNextSources(empty) error = %v, want nil", err)
	}
	if raw, err := json.Marshal(schemaNext{Command: "web.fetch", When: "always", Why: "x"}); err != nil || len(raw) == 0 {
		t.Fatalf("schemaNext JSON = %s, %v", raw, err)
	}
	recipe := schemaRecipe{
		ID:      "dup",
		Goal:    "g",
		Steps:   []schemaRecipeStep{{Command: "web.fetch"}},
		Signals: []string{"low_relevance"},
		Cost:    "c",
		Failure: "f",
	}
	if err := validateSchemaRecipeFields(recipe, 0, map[string]bool{"dup": true}); err == nil {
		t.Fatal("validateSchemaRecipeFields(duplicate) error = nil, want error")
	}
}
