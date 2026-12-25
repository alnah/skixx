package supervisor

import (
	"strings"

	"github.com/alnah/skixx/internal/browser"
)

func normalizedBrowserMode(mode string) string {
	switch browser.Mode(strings.TrimSpace(mode)) {
	case browser.ModeInteractive:
		return string(browser.ModeInteractive)
	case browser.ModeApproval:
		return string(browser.ModeApproval)
	default:
		return string(browser.ModeReadOnly)
	}
}

func requestPolicyForConfig(mode string, approvalHosts []string, criticalActions []string) browser.RequestPolicy {
	var policy browser.RequestPolicy
	switch browser.Mode(normalizedBrowserMode(mode)) {
	case browser.ModeInteractive:
		policy = browser.InteractiveRequestPolicy()
	case browser.ModeApproval:
		policy = browser.ApprovalRequestPolicy()
	default:
		policy = browser.ReadOnlyRequestPolicy()
	}
	policy = policy.WithApprovalHosts(approvalHosts...)
	actions := make([]browser.Action, 0, len(criticalActions))
	for _, action := range criticalActions {
		actions = append(actions, browser.Action(action))
	}
	return policy.WithCriticalActions(actions...)
}
