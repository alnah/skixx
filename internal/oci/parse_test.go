//nolint:lll // Test fixtures and table assertions keep explicit one-line cases.
package oci

import (
	"testing"
	"time"
)

func TestParseNetworkTolerantShapes(t *testing.T) {
	cases := []struct {
		name string
		data string
		want networkRecord
	}{
		{
			name: "strings and internal bool",
			data: `{"Id":"net1","Name":"skixx","Labels":{"a":"b"},"Internal":true}`,
			want: networkRecord{id: "net1", name: "skixx", labels: map[string]string{"a": "b"}, internal: new(true)},
		},
		{
			name: "array wrapper and lowercase keys",
			data: `[{"id":"net2","name":"other","labels":"env=test,bad,=ignored","internal":false}]`,
			want: networkRecord{id: "net2", name: "other", labels: map[string]string{"env": "test"}, internal: new(false)},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseNetwork([]byte(tc.data))
			if err != nil {
				t.Fatalf("parseNetwork() error = %v, want nil", err)
			}
			if got.id != tc.want.id || got.name != tc.want.name || got.internal == nil || tc.want.internal == nil {
				t.Fatalf("parseNetwork() = %#v, want %#v", got, tc.want)
			}
			if *got.internal != *tc.want.internal {
				t.Fatalf("parseNetwork().internal = %v, want %v", *got.internal, *tc.want.internal)
			}
			if len(got.labels) != len(tc.want.labels) {
				t.Fatalf("parseNetwork().labels = %#v, want %#v", got.labels, tc.want.labels)
			}
			for key, want := range tc.want.labels {
				if got.labels[key] != want {
					t.Fatalf("parseNetwork().labels[%q] = %q, want %q", key, got.labels[key], want)
				}
			}
		})
	}
	if _, err := parseNetwork([]byte("")); err == nil {
		t.Fatal("parseNetwork(empty) error = nil, want error")
	}
}

func TestParseContainerStateFieldsAndErrors(t *testing.T) {
	data := `{
		"Id":"c1",
		"Name":"/browser",
		"Labels":"role=browser,profile=work",
		"Config":{"Labels":{"nested":"yes"}},
		"State":{"Running":true,"StartedAt":"2026-12-21T10:00:00Z"},
		"HostConfig":{"PortBindings":{"9222/tcp":[{"HostIp":"127.0.0.1","HostPort":"1234"}]}},
		"NetworkSettings":{"Ports":{"9222/tcp":[{"HostIp":"127.0.0.1","HostPort":"1234"}],"443":[{"HostIP":"127.0.0.1","HostPort":"8443"}]}}
	}`
	state, err := parseContainerState([]byte(data))
	if err != nil {
		t.Fatalf("parseContainerState() error = %v, want nil", err)
	}
	if state.ID != "c1" || state.Name != "browser" || !state.Running ||
		!state.StartedAt.Equal(time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("parseContainerState() = %#v, want parsed fields", state)
	}
	if state.Labels["nested"] != "yes" {
		t.Fatalf("parseContainerState().Labels = %#v, want nested label", state.Labels)
	}
	if len(state.Ports) != 2 {
		t.Fatalf("parseContainerState().Ports = %#v, want two deduplicated ports", state.Ports)
	}

	for _, raw := range []string{
		`{"Id":"x","State":"running","Names":["/one","/two"]}`,
		`{"Id":"x","State":"stopped","Names":"/single"}`,
	} {
		if _, parseErr := parseContainerState([]byte(raw)); parseErr != nil {
			t.Fatalf("parseContainerState(%q) error = %v, want tolerant nil", raw, parseErr)
		}
	}
	for _, raw := range []string{"[]", "null", "not json"} {
		if _, err := parseContainerState([]byte(raw)); err == nil {
			t.Fatalf("parseContainerState(%q) error = nil, want error", raw)
		}
	}
}

func TestParseContainerListArrayAndLineFormats(t *testing.T) {
	states, err := parseContainerList([]byte(`[{"Id":"a"},{"Id":"b"}]`))
	if err != nil || len(states) != 2 {
		t.Fatalf("parseContainerList(array) = (%#v, %v), want two states", states, err)
	}
	states, err = parseContainerList([]byte("{\"Id\":\"a\"}\n\n{\"Id\":\"b\"}\n"))
	if err != nil || len(states) != 2 {
		t.Fatalf("parseContainerList(lines) = (%#v, %v), want two states", states, err)
	}
	if states, err = parseContainerList([]byte("  ")); err != nil || len(states) != 0 {
		t.Fatalf("parseContainerList(blank) = (%#v, %v), want empty list", states, err)
	}
	if _, err = parseContainerList([]byte("{} junk")); err == nil {
		t.Fatal("parseContainerList(invalid line) error = nil, want error")
	}
}

func TestParsedPortsSortDeduplicateAndSkipInvalid(t *testing.T) {
	raw := map[string]any{
		"HostConfig": map[string]any{
			"PortBindings": map[string]any{
				"bad": []any{},
				"80":  "not-list",
				"443/tcp": []any{
					map[string]any{"HostIp": "127.0.0.1", "HostPort": "8443"},
					"not-map",
				},
			},
		},
	}
	got := containerPorts(raw)
	if len(got) != 1 || got[0].ContainerPort != 443 || got[0].HostPort != 8443 || got[0].Protocol != "tcp" {
		t.Fatalf("containerPorts() = %#v, want one 443/tcp binding", got)
	}
	if got := parseTime(""); !got.IsZero() {
		t.Fatalf("parseTime(empty) = %v, want zero", got)
	}
	if got := parseTime("invalid"); !got.IsZero() {
		t.Fatalf("parseTime(invalid) = %v, want zero", got)
	}
}

//go:fix inline

func TestContainerPortsSortComparatorBranches(t *testing.T) {
	raw := map[string]any{
		"HostConfig": map[string]any{
			"PortBindings": map[string]any{
				"80/tcp": []any{
					map[string]any{"HostIp": "b", "HostPort": "2"},
					map[string]any{"HostIp": "a", "HostPort": "3"},
					map[string]any{"HostIp": "a", "HostPort": "1"},
				},
				"80/udp": []any{map[string]any{"HostIp": "a", "HostPort": "1"}},
			},
		},
	}
	got := containerPorts(raw)
	if len(got) != 4 {
		t.Fatalf("containerPorts() len = %d, want 4: %#v", len(got), got)
	}
	if got[0].Protocol != "tcp" || got[0].HostIP != "a" || got[0].HostPort != 1 || got[1].HostPort != 3 ||
		got[2].HostIP != "b" || got[3].Protocol != "udp" {
		t.Fatalf("containerPorts() = %#v, want sorted bindings", got)
	}
}
