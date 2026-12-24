package browser

import "fmt"

type engineRegistry struct {
	descriptors map[Engine]EngineDescriptor
	factories   map[Engine]EngineFactory
	order       []Engine
}

// NewEngineRegistry returns the registry of supported browser engines.
func NewEngineRegistry() EngineRegistry {
	moliCapabilities := EngineCapabilities{
		StatelessPage:      true,
		Screenshot:         true,
		PDF:                true,
		ResponseMetadata:   true,
		PersistentSessions: true,
		PersistentPages:    true,
		Interaction:        true,
		Accessibility:      true,
		Download:           true,
		CurrentCapture:     true,
		ManualChallenge:    true,
		RequestPolicy:      true,
	}
	obscuraCapabilities := EngineCapabilities{
		StatelessPage: true,
		Screenshot:    true,
		PDF:           true,
		RequestPolicy: true,
	}
	chromeCapabilities := EngineCapabilities{
		StatelessPage:      true,
		Screenshot:         true,
		PDF:                true,
		ResponseMetadata:   true,
		PersistentSessions: true,
		PersistentPages:    true,
		Interaction:        true,
		Accessibility:      true,
		Download:           true,
		CurrentCapture:     true,
		ManualChallenge:    true,
		RequestPolicy:      true,
		Headful:            true,
	}

	moli := EngineDescriptor{
		Engine:       EngineMoli,
		Default:      true,
		Capabilities: moliCapabilities,
		Limitations:  []string{"headless only", "no pixel parity with Chrome"},
		Image:        "localhost/skixx/browser-moli:latest",
	}
	obscura := EngineDescriptor{
		Engine:       EngineObscura,
		Capabilities: obscuraCapabilities,
		Limitations: []string{
			"stateless only",
			"no browser download",
			"no response metadata",
			"raster PDF only",
			"no headful mode",
		},
		Image: "localhost/skixx/browser-obscura:latest",
	}
	chrome := EngineDescriptor{
		Engine:       EngineChrome,
		Capabilities: chromeCapabilities,
		Limitations:  []string{"heaviest image", "requires Chrome or Chromium"},
		Image:        "localhost/skixx/browser-chrome:latest",
	}

	return &engineRegistry{
		descriptors: map[Engine]EngineDescriptor{
			EngineMoli:    moli,
			EngineObscura: obscura,
			EngineChrome:  chrome,
		},
		factories: map[Engine]EngineFactory{
			EngineMoli:    newMoliEngineFactory(moli),
			EngineObscura: newObscuraEngineFactory(obscura),
			EngineChrome:  newChromeEngineFactory(chrome),
		},
		order: []Engine{EngineMoli, EngineObscura, EngineChrome},
	}
}

// Default returns the default browser engine.
func (registry *engineRegistry) Default() Engine {
	return DefaultEngine
}

// Descriptor returns the descriptor for engine or ErrEngineUnknown.
func (registry *engineRegistry) Descriptor(engine Engine) (EngineDescriptor, error) {
	descriptor, found := registry.descriptors[engine]
	if !found {
		return EngineDescriptor{}, fmt.Errorf("browser engine %q: %w", engine, ErrEngineUnknown)
	}
	descriptor.Limitations = append([]string(nil), descriptor.Limitations...)
	return descriptor, nil
}

// Factory returns the registered engine adapter or an engine error.
func (registry *engineRegistry) Factory(engine Engine) (EngineFactory, error) {
	if _, found := registry.descriptors[engine]; !found {
		return nil, fmt.Errorf("browser engine %q: %w", engine, ErrEngineUnknown)
	}
	factory, found := registry.factories[engine]
	if !found {
		return nil, fmt.Errorf("browser engine %q adapter: %w", engine, ErrEngineUnavailable)
	}
	return factory, nil
}

// List returns descriptors in stable engine order.
func (registry *engineRegistry) List() []EngineDescriptor {
	descriptors := make([]EngineDescriptor, 0, len(registry.order))
	for _, engine := range registry.order {
		descriptor, _ := registry.Descriptor(engine)
		descriptors = append(descriptors, descriptor)
	}
	return descriptors
}

// Require checks that engine exists and supports capability.
func (registry *engineRegistry) Require(engine Engine, capability Capability) error {
	descriptor, err := registry.Descriptor(engine)
	if err != nil {
		return err
	}
	if !descriptor.Capabilities.Has(capability) {
		return &CapabilityUnsupportedError{Engine: engine, Capability: capability}
	}
	return nil
}
