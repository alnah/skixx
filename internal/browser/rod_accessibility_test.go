package browser

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestConvertMoliAXNodesExposesIDAndBounds(t *testing.T) {
	axNodes := []moliAXNode{
		{
			NodeID:           "ax-1",
			BackendDOMNodeID: 42,
			Role:             moliStringValue("button"),
			Name:             moliStringValue("Pay now"),
			Properties: []moliAXProperty{
				moliBoundsProperty(12.5, 34, 100, 48.5),
				{
					Name:  "focusable",
					Value: &moliAXValue{Type: "boolean", Value: json.RawMessage("true")},
				},
			},
		},
		{
			NodeID: "ax-2",
			Role:   moliStringValue("heading"),
			Name:   moliStringValue("Checkout"),
		},
		{
			NodeID:  "ax-3",
			Ignored: true,
			Role:    moliStringValue("generic"),
			Name:    moliStringValue("Hidden panel"),
		},
	}

	want := []AccessibilityNode{
		{
			ID:     "42",
			Role:   "button",
			Name:   "Pay now",
			Bounds: &AccessibilityBounds{X: 12.5, Y: 34, Width: 100, Height: 48.5},
		},
		{ID: "ax-2", Role: "heading", Name: "Checkout"},
	}

	got := make([]AccessibilityNode, 0, len(axNodes))
	for _, node := range axNodes {
		if node.Ignored {
			continue
		}
		got = append(got, convertMoliAXNode(node))
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("converted accessibility nodes = %#v, want %#v", got, want)
	}
}

func TestConvertMoliAXNodesMapsValueAndState(t *testing.T) {
	axNodes := []moliAXNode{
		{
			NodeID:           "ax-1",
			BackendDOMNodeID: 42,
			Role:             moliStringValue("checkbox"),
			Name:             moliStringValue("Terms"),
			Value:            moliStringValue("accepted"),
			Properties: []moliAXProperty{
				moliBoolProperty("disabled", true),
				moliBoolProperty("checked", true),
				moliBoolProperty("expanded", true),
				moliBoolProperty("selected", true),
				moliBoolProperty("focused", true),
				moliBoolProperty("required", true),
				moliBoolProperty("readonly", true),
				moliBoolProperty("multiline", true),
			},
		},
		{
			NodeID: "ax-2",
			Role:   moliStringValue("textbox"),
			Name:   moliStringValue("Email"),
			Value:  moliStringValue("user@example.test"),
			Properties: []moliAXProperty{
				moliBoolProperty("disabled", false),
				moliBoolProperty("checked", false),
			},
		},
	}

	want := []AccessibilityNode{
		{
			ID:    "42",
			Role:  "checkbox",
			Name:  "Terms",
			Value: "accepted",
			State: AccessibilityState{
				Disabled:  true,
				Checked:   true,
				Expanded:  true,
				Selected:  true,
				Focused:   true,
				Required:  true,
				Readonly:  true,
				Multiline: true,
			},
		},
		{ID: "ax-2", Role: "textbox", Name: "Email", Value: "user@example.test"},
	}

	got := make([]AccessibilityNode, 0, len(axNodes))
	for _, node := range axNodes {
		got = append(got, convertMoliAXNode(node))
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("converted accessibility nodes = %#v, want %#v", got, want)
	}
}

func TestMoliAXBoundsSkipsNodeWithoutBackendID(t *testing.T) {
	bounds := moliAXBounds(moliAXNode{NodeID: "ax-1"})
	if bounds != nil {
		t.Fatalf("moliAXBounds() = %#v, want nil without a bounds property", bounds)
	}
}

func TestConvertMoliAXNodesOmitsNonRectBounds(t *testing.T) {
	axNodes := []moliAXNode{
		{
			NodeID: "ax-1",
			Role:   moliStringValue("button"),
			Name:   moliStringValue("Pay now"),
			Properties: []moliAXProperty{
				{
					Name:  "bounds",
					Value: &moliAXValue{Type: "string", Value: json.RawMessage(`"not a rect"`)},
				},
			},
		},
	}

	got := convertMoliAXNode(axNodes[0])
	if got.ID != "ax-1" {
		t.Fatalf("node id = %q, want ax-1", got.ID)
	}
	if got.Bounds != nil {
		t.Fatalf("node bounds = %#v, want nil for non-rect property", got.Bounds)
	}
}

// moliStringValue builds an AX string value for conversion tests.
func moliStringValue(value string) *moliAXValue {
	raw, _ := json.Marshal(value)
	return &moliAXValue{Type: "computedString", Value: raw}
}

// moliBoolProperty builds a boolean AX property.
func moliBoolProperty(name string, value bool) moliAXProperty {
	raw, _ := json.Marshal(value)
	return moliAXProperty{
		Name:  name,
		Value: &moliAXValue{Type: "boolean", Value: raw},
	}
}

// moliBoundsProperty builds an AX bounds property holding a rect.
func moliBoundsProperty(x, y, width, height float64) moliAXProperty {
	raw, _ := json.Marshal(map[string]any{"x": x, "y": y, "width": width, "height": height})
	return moliAXProperty{
		Name:  "bounds",
		Value: &moliAXValue{Type: "rect", Value: raw},
	}
}
