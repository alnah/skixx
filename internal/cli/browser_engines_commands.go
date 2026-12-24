package cli

import (
	"context"
	"errors"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/tools"
)

// browserEnginesCommandID identifies the engine catalog command.
const browserEnginesCommandID CommandID = "browser.engines"

type browserEngineCatalogService struct {
	engine       browser.Engine
	explicitPath string
}

// Engines reports descriptors in registry order and resolves each host binary.
func (service browserEngineCatalogService) Engines(ctx context.Context) (BrowserEngineCatalog, error) {
	registry := browser.NewEngineRegistry()
	descriptors := registry.List()
	entries := make([]BrowserEngineInfo, 0, len(descriptors))
	for _, descriptor := range descriptors {
		explicitPath := ""
		if descriptor.Engine == service.engine {
			explicitPath = service.explicitPath
		}
		report, err := tools.Doctor(ctx, tools.DoctorOptions{
			OnlyTools: []tools.ToolName{tools.ToolBrowser},
			Platform:  tools.Platform{OS: runtime.GOOS},
			Browser: tools.BrowserDoctorOptions{
				Engine:                   string(descriptor.Engine),
				ExplicitPath:             explicitPath,
				SearchCommonInstallPaths: true,
			},
		})
		if err != nil {
			return BrowserEngineCatalog{}, err
		}
		info := BrowserEngineInfo{
			Engine:       descriptor.Engine,
			Default:      descriptor.Default,
			Capabilities: descriptor.Capabilities,
			Limitations:  descriptor.Limitations,
			Image:        descriptor.Image,
		}
		if len(report.Tools) > 0 {
			status := report.Tools[0]
			info.Path = status.Path
			info.Source = string(status.Source)
			info.Version = status.Version
		}
		entries = append(entries, info)
	}
	return BrowserEngineCatalog{Default: registry.Default(), Engines: entries}, nil
}

type browserEnginesResult struct {
	Type    string              `json:"type"`
	Default browser.Engine      `json:"default"`
	Engines []browserEngineItem `json:"engines"`
}

type browserEngineItem struct {
	Engine       browser.Engine             `json:"engine"`
	Default      bool                       `json:"default"`
	Capabilities browser.EngineCapabilities `json:"capabilities"`
	Limitations  []string                   `json:"limitations"`
	Image        string                     `json:"image,omitempty"`
	Path         string                     `json:"path,omitempty"`
	Source       string                     `json:"source,omitempty"`
	Version      string                     `json:"version,omitempty"`
}

func newBrowserEnginesCommand(
	rootOptions *rootFlags,
	resolve func() BrowserEngineService,
	catalog *Catalog,
) *cobra.Command {
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:    browserEnginesCommandID,
		use:   "engines",
		short: "List supported browser engines",
		run: func(ctx context.Context, _ []string) (any, error) {
			service := resolve()
			if service == nil {
				return nil, errors.New("browser engine catalog unavailable")
			}
			engineCatalog, err := service.Engines(ctx)
			if err != nil {
				return nil, err
			}
			items := make([]browserEngineItem, 0, len(engineCatalog.Engines))
			for _, info := range engineCatalog.Engines {
				items = append(items, browserEngineItem(info))
			}
			return browserEnginesResult{
				Type:    "browser_engines",
				Default: engineCatalog.Default,
				Engines: items,
			}, nil
		},
	})
}
