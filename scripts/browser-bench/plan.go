package main

import "github.com/alnah/skixx/internal/browser"

type casePlan struct {
	Name     string
	Expected string
}

func benchmarkPlans(engine browser.Engine) []casePlan {
	registry := browser.NewEngineRegistry()
	descriptor, err := registry.Descriptor(engine)
	expected := func(capability browser.Capability) string {
		if err != nil || !descriptor.Capabilities.Has(capability) {
			return "browser_capability_unsupported"
		}
		return "success"
	}
	metadataExpected := expected(browser.CapabilityResponseMetadata)
	if metadataExpected == "success" {
		metadataExpected = "egress_blocked"
	}
	return []casePlan{
		{Name: "web_fetch", Expected: "egress_blocked"},
		{Name: "web_fetch_render", Expected: expected(browser.CapabilityStatelessPage)},
		{Name: "browser_page_open", Expected: expected(browser.CapabilityPersistentPages)},
		{Name: "browser_screenshot", Expected: expected(browser.CapabilityScreenshot)},
		{Name: "browser_pdf", Expected: expected(browser.CapabilityPDF)},
		{Name: "browser_metadata", Expected: metadataExpected},
		{Name: "browser_accessibility", Expected: expected(browser.CapabilityAccessibility)},
		{Name: "browser_interaction", Expected: expected(browser.CapabilityInteraction)},
		{Name: "browser_download", Expected: expected(browser.CapabilityDownload)},
	}
}
