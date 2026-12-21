package cli

var schemaGuidanceOperationEdges = []schemaGuidanceEdge{
	{
		source:  "daemon.status",
		command: "tools.check",
		when:    "always",
		why:     "daemon depends on external tools",
	},
	{
		source:  "daemon.status",
		command: "browser.session.status",
		when:    "browser.ready is true",
		why:     "readiness known, session state is not",
	},
	{
		source:  "daemon.status",
		command: "help config",
		when:    "browser.ready is false and browser.reason is browser_isolation_unavailable",
		why:     "set browser.isolation=host",
	},
	{
		source:  "daemon.stop",
		command: "daemon.status",
		when:    "always",
		why:     "confirm the stop",
	},
	{
		source:  "daemon.stop",
		command: "daemon.stop",
		when:    "error daemon_unavailable",
		why:     "stop is idempotent",
	},
	{
		source:  "tools.check",
		command: "browser.session.start",
		when:    "warning missing_required_tools and chromium is missing",
		why:     "no point starting without browser",
	},
	{
		source:  "tools.check",
		command: "help config",
		when:    "warning missing_required_tools",
		why:     "install tools or switch to host isolation",
	},
	{
		source:  "schema",
		command: "help",
		when:    "always",
		why:     "examples and see also",
	},
	{
		source:  "schema",
		command: "version",
		when:    "always",
		why:     "traceability",
	},
	{
		source:  "help",
		command: "schema",
		when:    "always",
		why:     "help is text, schema is JSON",
	},
	{
		source:  "web.fetch",
		command: "web.fetch --raw --output-dir",
		when:    "item.links is not empty",
		why:     "one URL per call, directory destination",
	},
	{
		source:  "audio.transcribe",
		command: "audio.transcribe",
		when:    "always",
		why:     "list providers and limits first",
	},
	{
		source:  "browser.inspect.metadata",
		command: "browser.capture.screenshot",
		when:    "always",
		why:     "metadata gives status and URL, not pixels",
	},
	{
		source:  "tools.check",
		command: "daemon.status",
		when:    "always",
		why:     "confirm the daemon and browser readiness",
	},
	{
		source:  "web.fetch",
		command: "browser.inspect.challenge",
		when:    "warning captcha_possible or warning login_wall",
		why:     "detect a challenge on the rendered page",
	},
	{
		source:  "browser.page.close",
		command: "browser.maintenance.prune",
		when:    "always",
		why:     "prune the session",
	},
	{
		source:  "browser.maintenance.prune",
		command: "browser.session.stop",
		when:    "always",
		why:     "stop the session",
	},
	{
		source:  "browser.session.stop",
		command: "browser.session.start",
		when:    "always",
		why:     "relaunch after cleanup",
	},
	{
		source:  "browser.session.status",
		command: "version",
		when:    "always",
		why:     "traceability",
	},

	{
		source: "web.fetch", command: "images.search",
		when: "item.metadata.page_url is not empty", why: "return to the image results",
	},
	{
		source: "browser.page.open", command: "browser.capture.download",
		when: "always", why: "download a linked asset",
	},
	{
		source: "browser.page.open", command: "browser.capture.pdf",
		when: "always", why: "capture the page as PDF",
	},
	{
		source: "browser.inspect.accessibility", command: "browser.interact.wait",
		when: "always", why: "wait for the reached state",
	},
	{
		source: "daemon.status", command: "browser.session.connect",
		when: "always", why: "inventory an external browser",
	},
	{
		source: "browser.session.connect", command: "browser.maintenance.reap",
		when: "always", why: "clean stale sessions",
	},
	{
		source: "browser.maintenance.reap", command: "daemon.stop",
		when: "always", why: "stop the daemon after cleanup",
	},
	{
		source: "daemon.stop", command: "schema",
		when: "always", why: "review the schema after maintenance",
	},
}
