package supervisor

import (
	"fmt"
	"time"

	"github.com/alnah/skixx/internal/browser"
)

func newBrowserStatusResult(value browser.BrowserStatus) BrowserStatusResult {
	return BrowserStatusResult{
		Status:       value.Status,
		Engine:       string(value.Engine),
		Scope:        value.Scope,
		Profile:      value.Profile,
		Isolation:    string(value.Isolation),
		ContainerID:  value.ContainerID,
		DebugURL:     value.DebugURL,
		BrowserPID:   value.BrowserPID,
		Owned:        value.Owned,
		DataDir:      value.DataDir,
		ActivePageID: value.ActivePageID,
	}
}

func newBrowserPageResult(value browser.PageInfo) BrowserPageResult {
	return BrowserPageResult{
		ID:          value.ID,
		URL:         value.URL,
		Title:       value.Title,
		Status:      value.Status,
		Active:      value.Active,
		ProfileName: value.ProfileName,
		SessionName: value.SessionName,
	}
}

// newBrowserAccessibilityResult maps an accessibility tree to the wire protocol.
func newBrowserAccessibilityResult(value browser.AccessibilityTree) BrowserAccessibilityResult {
	nodes := make([]BrowserAccessibilityNode, 0, len(value.Nodes))
	for _, node := range value.Nodes {
		nodes = append(nodes, BrowserAccessibilityNode{
			ID:     node.ID,
			Role:   node.Role,
			Name:   node.Name,
			Value:  node.Value,
			State:  newBrowserAccessibilityState(node.State),
			Bounds: newBrowserAccessibilityBounds(node.Bounds),
		})
	}
	return BrowserAccessibilityResult{Nodes: nodes}
}

// newBrowserAccessibilityState maps accessibility state to the wire protocol.
func newBrowserAccessibilityState(value browser.AccessibilityState) BrowserAccessibilityState {
	return BrowserAccessibilityState{
		Disabled:  value.Disabled,
		Checked:   value.Checked,
		Expanded:  value.Expanded,
		Selected:  value.Selected,
		Focused:   value.Focused,
		Required:  value.Required,
		Readonly:  value.Readonly,
		Multiline: value.Multiline,
	}
}

// newBrowserAccessibilityBounds maps rect bounds to the wire protocol, nil stays nil.
func newBrowserAccessibilityBounds(value *browser.AccessibilityBounds) *BrowserAccessibilityBounds {
	if value == nil {
		return nil
	}
	return &BrowserAccessibilityBounds{X: value.X, Y: value.Y, Width: value.Width, Height: value.Height}
}

// newAccessibilityNodes maps protocol accessibility nodes to the browser domain.
func newAccessibilityNodes(nodes []BrowserAccessibilityNode) []browser.AccessibilityNode {
	converted := make([]browser.AccessibilityNode, 0, len(nodes))
	for _, node := range nodes {
		converted = append(converted, browser.AccessibilityNode{
			ID:     node.ID,
			Role:   node.Role,
			Name:   node.Name,
			Value:  node.Value,
			State:  newAccessibilityState(node.State),
			Bounds: newAccessibilityBounds(node.Bounds),
		})
	}
	return converted
}

// newAccessibilityState maps protocol accessibility state to the browser domain.
func newAccessibilityState(value BrowserAccessibilityState) browser.AccessibilityState {
	return browser.AccessibilityState{
		Disabled:  value.Disabled,
		Checked:   value.Checked,
		Expanded:  value.Expanded,
		Selected:  value.Selected,
		Focused:   value.Focused,
		Required:  value.Required,
		Readonly:  value.Readonly,
		Multiline: value.Multiline,
	}
}

// newAccessibilityBounds maps protocol rect bounds to the browser domain, nil stays nil.
func newAccessibilityBounds(value *BrowserAccessibilityBounds) *browser.AccessibilityBounds {
	if value == nil {
		return nil
	}
	return &browser.AccessibilityBounds{X: value.X, Y: value.Y, Width: value.Width, Height: value.Height}
}

func newBrowserChallengeResult(value browser.ManualChallengeResult) BrowserChallengeResult {
	warnings := make([]string, 0, len(value.Warnings))
	for _, warning := range value.Warnings {
		warnings = append(warnings, string(warning))
	}
	return BrowserChallengeResult{
		ManualRequired: value.ManualRequired,
		Kind:           value.Kind,
		Solved:         value.Solved,
		Warnings:       warnings,
	}
}

// newBrowserMetadataResult maps browser response metadata to the wire protocol.
// The struct layouts mirror each other, so the conversion fails to compile when
// a field drifts out of sync.
func newBrowserMetadataResult(value browser.ResponseMetadata) BrowserMetadataResult {
	return BrowserMetadataResult(value)
}

// newBrowserResponseMetadata maps wire response metadata to the browser domain.
func newBrowserResponseMetadata(value BrowserMetadataResult) browser.ResponseMetadata {
	return browser.ResponseMetadata(value)
}

func capturedByteCount(value any) (int64, error) {
	switch typed := value.(type) {
	case int64:
		return typed, nil
	case int:
		return int64(typed), nil
	case []byte:
		return int64(len(typed)), nil
	default:
		return 0, fmt.Errorf("unsupported download byte count %T", value)
	}
}

func newBrowserMaintenanceResult(value browser.ReapReport) BrowserMaintenanceResult {
	decisions := make([]BrowserMaintenanceDecision, 0, len(value.Decisions))
	for _, decision := range value.Decisions {
		decisions = append(decisions, BrowserMaintenanceDecision{
			Action:      decision.Action,
			ContainerID: decision.ContainerID,
			Network:     decision.Network,
			Reason:      decision.Reason,
			Scope:       decision.Scope,
			ProfileName: decision.ProfileName,
			SessionName: decision.SessionName,
			PageID:      decision.PageID,
			PID:         decision.PID,
			Owned:       decision.Owned,
			AgeMS:       decision.Age.Milliseconds(),
		})
	}
	return BrowserMaintenanceResult{
		Report: BrowserMaintenanceReport{
			ClosedPages:       value.ClosedPages,
			ClosedSessions:    value.ClosedSessions,
			ClosedBrowsers:    value.ClosedBrowsers,
			RemovedStates:     value.RemovedStates,
			RemovedLifecycles: value.RemovedLifecycles,
			RemovedProxies:    value.RemovedProxies,
			RemovedNetworks:   value.RemovedNetworks,
			KilledProcesses:   value.KilledProcesses,
			Skipped:           value.Skipped,
			Failed:            value.Failed,
		},
		Decisions: decisions,
		Warnings:  []string{},
	}
}

func newBrowserReapReport(result BrowserMaintenanceResult) browser.ReapReport {
	report := browser.ReapReport{
		ClosedPages:       result.Report.ClosedPages,
		ClosedSessions:    result.Report.ClosedSessions,
		ClosedBrowsers:    result.Report.ClosedBrowsers,
		RemovedStates:     result.Report.RemovedStates,
		RemovedLifecycles: result.Report.RemovedLifecycles,
		RemovedProxies:    result.Report.RemovedProxies,
		RemovedNetworks:   result.Report.RemovedNetworks,
		KilledProcesses:   result.Report.KilledProcesses,
		Skipped:           result.Report.Skipped,
		Failed:            result.Report.Failed,
	}
	for _, decision := range result.Decisions {
		report.Decisions = append(report.Decisions, browser.ReapDecision{
			Action:      decision.Action,
			ContainerID: decision.ContainerID,
			Network:     decision.Network,
			Reason:      decision.Reason,
			Scope:       decision.Scope,
			ProfileName: decision.ProfileName,
			SessionName: decision.SessionName,
			PageID:      decision.PageID,
			PID:         decision.PID,
			Owned:       decision.Owned,
			Age:         time.Duration(decision.AgeMS) * time.Millisecond,
		})
	}
	return report
}
