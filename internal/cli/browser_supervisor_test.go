package cli

import (
	"reflect"
	"slices"
	"testing"

	"github.com/alnah/skixx/internal/supervisor"
)

var _ BrowserService = (*supervisor.Client)(nil)

func TestDefaultDependenciesUseSupervisorForBrowser(t *testing.T) {
	set := defaultDependencies(defaultDependencyOptions{})
	t.Cleanup(func() { _ = set.supervisorClient.Close() })

	client, ok := set.Browser.(*supervisor.Client)
	if !ok {
		t.Fatalf("Dependencies.Browser = %T, want *supervisor.Client", set.Browser)
	}
	if client != set.supervisorClient {
		t.Fatal("Dependencies.Browser and supervisorClient are different instances")
	}
}

// TestBrowserCommandGroupsUseNarrowCapabilityInterfaces locks the consumer-side
// split: each browser command group resolves only the capability it calls, after
// dependencies are filled.
func TestBrowserCommandGroupsUseNarrowCapabilityInterfaces(t *testing.T) {
	cases := []struct {
		name        string
		constructor any
		wantMethods []string
	}{
		{
			name:        "session",
			constructor: newBrowserSessionGroup,
			wantMethods: []string{"Connect", "Start", "Status", "Stop"},
		},
		{
			name:        "page",
			constructor: newBrowserPageGroup,
			wantMethods: []string{"ClosePage", "ListPages", "OpenPage", "SwitchPage"},
		},
		{
			name:        "interact",
			constructor: newBrowserInteractGroup,
			wantMethods: []string{"Click", "Input", "Wait"},
		},
		{
			name:        "capture",
			constructor: newBrowserCaptureGroup,
			wantMethods: []string{"Download", "PDF", "Screenshot"},
		},
		{
			name:        "inspect",
			constructor: newBrowserInspectGroup,
			wantMethods: []string{"AccessibilityTree", "DetectManualChallenge", "ResponseMetadata"},
		},
		{
			name:        "maintenance",
			constructor: newBrowserMaintenanceGroup,
			wantMethods: []string{"Prune", "ReapAll"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resolver := reflect.TypeOf(tc.constructor).In(1)
			if resolver.Kind() != reflect.Func || resolver.NumIn() != 0 || resolver.NumOut() != 1 {
				t.Fatalf("browser dependency = %s, want resolver func() capability interface", resolver)
			}
			capability := resolver.Out(0)
			if capability.Kind() != reflect.Interface {
				t.Fatalf("browser dependency = %s, want resolver func() capability interface", resolver)
			}
			gotMethods := make([]string, 0, capability.NumMethod())
			for method := range capability.Methods() {
				gotMethods = append(gotMethods, method.Name)
			}
			slices.Sort(gotMethods)
			if !slices.Equal(gotMethods, tc.wantMethods) {
				t.Fatalf("capability methods = %v, want %v", gotMethods, tc.wantMethods)
			}
		})
	}
}
