package cli

// ErrorInfo is one public command error code with a stable description.
type ErrorInfo struct {
	Code        string
	Description string
}

// ErrorCatalog returns every public error code in ascending order.
func ErrorCatalog() []ErrorInfo {
	return []ErrorInfo{
		{Code: "approval_denied", Description: "An interactive approval was denied."},
		{Code: "approval_required", Description: "The command needs explicit approval."},
		{Code: "audit_unavailable", Description: "The audit recorder is unavailable."},
		{
			Code:        "browser_capability_unsupported",
			Description: "The browser engine does not support the requested capability.",
		},
		{Code: "browser_engine_not_installed", Description: "The browser engine binary is not installed."},
		{Code: "browser_engine_profile_mismatch", Description: "The browser profile state belongs to another engine."},
		{Code: "browser_engine_unavailable", Description: "The browser engine failed to start."},
		{Code: "browser_engine_unknown", Description: "The browser engine name is unknown."},
		{Code: "browser_isolation_unavailable", Description: "The browser container runtime is unavailable."},
		{Code: "browser_lifecycle_corrupt", Description: "The persistent browser lifecycle is corrupt."},
		{Code: "browser_lifecycle_unsupported", Description: "The persistent browser lifecycle version is unsupported."},
		{Code: "browser_state_corrupt", Description: "The persistent browser state is corrupt."},
		{Code: "browser_state_unavailable", Description: "The persistent browser state is unavailable."},
		{Code: "command_failed", Description: "The command failed without a more specific code."},
		{Code: "daemon_already_running", Description: "A daemon is already running for this runtime directory."},
		{Code: "daemon_config_mismatch", Description: "The daemon configuration does not match the client."},
		{Code: "daemon_method_failed", Description: "The daemon rejected or failed a method call."},
		{Code: "daemon_protocol_error", Description: "The daemon protocol response is invalid."},
		{Code: "daemon_unauthorized", Description: "The daemon rejected the bearer token."},
		{Code: "daemon_unavailable", Description: "The local daemon is unavailable."},
		{Code: "daemon_version_mismatch", Description: "The daemon version does not match the client."},
		{Code: "download_timeout", Description: "A browser download timed out."},
		{Code: "egress_blocked", Description: "The destination is blocked by the egress policy."},
		{Code: "element_not_interactive", Description: "The selected element cannot receive the interaction."},
		{Code: "file_too_large", Description: "The file or response exceeds the byte limit."},
		{Code: "format_unavailable", Description: "The requested media format is unavailable."},
		{Code: "invalid_arguments", Description: "The command arguments are invalid."},
		{Code: "navigation_failed", Description: "The browser navigation failed."},
		{Code: "page_limit_reached", Description: "The persistent browser page limit was reached."},
		{Code: "page_not_found", Description: "The requested browser page does not exist."},
		{Code: "policy_denied", Description: "The browser policy denied the action."},
		{Code: "rate_limited", Description: "The upstream provider is rate limiting requests."},
		{Code: "selector_not_found", Description: "The selector or accessibility id was not found."},
		{Code: "subtitles_missing", Description: "No subtitle file was produced for the request."},
		{Code: "unknown_command", Description: "The command name is unknown."},
		{Code: "video_unavailable", Description: "The requested video is unavailable."},
	}
}
