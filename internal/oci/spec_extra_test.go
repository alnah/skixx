package oci

import (
	"slices"
	"testing"
)

func TestSpecSecurityAndMountPlatformBranches(t *testing.T) {
	runtime := &cliRuntime{backend: BackendDocker}
	args := runtime.appendCreateSecurityArgs(nil, ContainerSpec{CapAdd: []string{"NET_BIND_SERVICE"}})
	if !slices.Contains(args, "--cap-add") || !slices.Contains(args, "NET_BIND_SERVICE") {
		t.Fatalf("appendCreateSecurityArgs() = %#v, want cap-add", args)
	}
	if !runtime.usesDockerVolumeMount(Mount{Type: "bind"}) {
		t.Fatal("usesDockerVolumeMount(default platform) = false, want true on darwin/linux")
	}
}
