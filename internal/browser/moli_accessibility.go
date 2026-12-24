package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const moliAccessibilityScale = 100

type moliAXValue struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
}

type moliAXProperty struct {
	Name  string       `json:"name"`
	Value *moliAXValue `json:"value"`
}

type moliAXNode struct {
	NodeID           string           `json:"nodeId"`
	Ignored          bool             `json:"ignored"`
	Role             *moliAXValue     `json:"role"`
	Name             *moliAXValue     `json:"name"`
	Value            *moliAXValue     `json:"value"`
	BackendDOMNodeID int64            `json:"backendDOMNodeId"`
	Properties       []moliAXProperty `json:"properties"`
}

// AccessibilityTree returns the non-ignored Moli accessibility nodes in tree order.
func (connection *moliConnection) AccessibilityTree(
	ctx context.Context,
	request AccessibilityRequest,
) (AccessibilityTree, error) {
	page, _, err := connection.selectedMoliPage(
		ctx, request.ProfileName, request.SessionName, request.PageID,
	)
	if err != nil {
		return AccessibilityTree{}, err
	}
	params := map[string]any{}
	if request.MaxDepth > 0 {
		params["depth"] = request.MaxDepth
	}
	var response struct {
		Nodes []moliAXNode `json:"nodes"`
	}
	if err := connection.client.Call(
		ctx, page.sessionID, "Accessibility.getFullAXTree", params, &response,
	); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return AccessibilityTree{}, ctxErr
		}
		return AccessibilityTree{}, fmt.Errorf("get Moli accessibility tree: %w", err)
	}
	nodes := make([]AccessibilityNode, 0, len(response.Nodes))
	for _, node := range response.Nodes {
		if node.Ignored {
			continue
		}
		item := convertMoliAXNode(node)
		if item.Bounds == nil && node.BackendDOMNodeID > 0 {
			if bounds, boundsErr := connection.moliAccessibilityBounds(
				ctx, page.sessionID, node.BackendDOMNodeID,
			); boundsErr == nil {
				item.Bounds = bounds
			}
		}
		nodes = append(nodes, item)
	}
	return AccessibilityTree{Nodes: nodes}, nil
}

func convertMoliAXNode(node moliAXNode) AccessibilityNode {
	return AccessibilityNode{
		ID:     moliAXNodeID(node),
		Role:   moliAXString(node.Role),
		Name:   moliAXString(node.Name),
		Value:  moliAXString(node.Value),
		State:  moliAXState(node),
		Bounds: moliAXBounds(node),
	}
}

func moliAXNodeID(node moliAXNode) string {
	if node.BackendDOMNodeID > 0 {
		return strconv.FormatInt(node.BackendDOMNodeID, 10)
	}
	return node.NodeID
}

func moliAXString(value *moliAXValue) string {
	if value == nil || len(value.Value) == 0 || string(value.Value) == "null" {
		return ""
	}
	var text string
	if err := json.Unmarshal(value.Value, &text); err == nil {
		return text
	}
	return strings.Trim(string(value.Value), `"`)
}

func moliAXState(node moliAXNode) AccessibilityState {
	return AccessibilityState{
		Disabled:  moliAXPropertyTrue(node, "disabled"),
		Checked:   moliAXPropertyTrue(node, "checked"),
		Expanded:  moliAXPropertyTrue(node, "expanded"),
		Selected:  moliAXPropertyTrue(node, "selected"),
		Focused:   moliAXPropertyTrue(node, "focused"),
		Required:  moliAXPropertyTrue(node, "required"),
		Readonly:  moliAXPropertyTrue(node, "readonly"),
		Multiline: moliAXPropertyTrue(node, "multiline"),
	}
}

func moliAXPropertyTrue(node moliAXNode, name string) bool {
	for _, property := range node.Properties {
		if !strings.EqualFold(property.Name, name) || property.Value == nil {
			continue
		}
		return moliAXValueTrue(property.Value)
	}
	return false
}

func moliAXValueTrue(value *moliAXValue) bool {
	if value == nil || len(value.Value) == 0 || string(value.Value) == "null" {
		return false
	}
	switch strings.ToLower(value.Type) {
	case "tristate":
		var text string
		return json.Unmarshal(value.Value, &text) == nil && text == "true"
	default:
		var boolean bool
		if err := json.Unmarshal(value.Value, &boolean); err == nil {
			return boolean
		}
		var text string
		return json.Unmarshal(value.Value, &text) == nil && text == "true"
	}
}

func moliAXBounds(node moliAXNode) *AccessibilityBounds {
	for _, property := range node.Properties {
		if !strings.EqualFold(property.Name, "bounds") || property.Value == nil {
			continue
		}
		if !strings.EqualFold(property.Value.Type, "rect") {
			return nil
		}
		var rect struct {
			X      float64 `json:"x"`
			Y      float64 `json:"y"`
			Width  float64 `json:"width"`
			Height float64 `json:"height"`
		}
		if err := json.Unmarshal(property.Value.Value, &rect); err != nil {
			return nil
		}
		return &AccessibilityBounds{X: rect.X, Y: rect.Y, Width: rect.Width, Height: rect.Height}
	}
	return nil
}

func (connection *moliConnection) moliAccessibilityBounds(
	ctx context.Context,
	sessionID string,
	backendNodeID int64,
) (*AccessibilityBounds, error) {
	var response struct {
		Quads [][]float64 `json:"quads"`
	}
	if err := connection.client.Call(ctx, sessionID, "DOM.getContentQuads", map[string]any{
		"backendNodeId": backendNodeID,
	}, &response); err != nil {
		return nil, err
	}
	return moliQuadsBounds(response.Quads), nil
}

func moliQuadsBounds(quads [][]float64) *AccessibilityBounds {
	minX, minY, maxX, maxY := 0.0, 0.0, 0.0, 0.0
	found := false
	for _, quad := range quads {
		if len(quad) < 8 {
			continue
		}
		for index := 0; index+1 < len(quad); index += 2 {
			x, y := quad[index], quad[index+1]
			if !found {
				minX, minY, maxX, maxY = x, y, x, y
				found = true
				continue
			}
			minX = math.Min(minX, x)
			minY = math.Min(minY, y)
			maxX = math.Max(maxX, x)
			maxY = math.Max(maxY, y)
		}
	}
	if !found {
		return nil
	}
	return &AccessibilityBounds{
		X:      roundMoliCSSPixels(minX),
		Y:      roundMoliCSSPixels(minY),
		Width:  roundMoliCSSPixels(maxX - minX),
		Height: roundMoliCSSPixels(maxY - minY),
	}
}

func roundMoliCSSPixels(value float64) float64 {
	return math.Round(value*moliAccessibilityScale) / moliAccessibilityScale
}
