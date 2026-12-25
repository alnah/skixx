package oci

import (
	"fmt"
	goruntime "runtime"
	"sort"
	"strconv"
	"strings"
)

func buildNetworkCreateArgs(spec NetworkSpec) []string {
	args := []string{"network", "create"}
	if spec.Internal {
		args = append(args, "--internal")
	}
	for _, key := range sortedKeys(spec.Labels) {
		args = append(args, "--label", key+"="+spec.Labels[key])
	}
	args = append(args, spec.Name)
	return args
}

func matchLabels(want map[string]string, got map[string]string) error {
	for key, value := range want {
		if got[key] != value {
			return fmt.Errorf("%w: label %q", ErrNetworkConflict, key)
		}
	}
	return nil
}

func (runtime *cliRuntime) buildCreateArgs(spec ContainerSpec) ([]string, error) {
	if err := validateContainerSpec(spec); err != nil {
		return nil, err
	}
	args := []string{"create", "--name", spec.Name}
	args = runtime.appendCreateSecurityArgs(args, spec)
	args = appendCreateLabelsAndEnv(args, spec)
	args = runtime.appendCreateAttachments(args, spec)
	args = append(args, spec.Image)
	args = append(args, spec.Command...)
	return args, nil
}

func (runtime *cliRuntime) appendCreateSecurityArgs(args []string, spec ContainerSpec) []string {
	if spec.ReadOnly {
		args = append(args, "--read-only")
	}
	if spec.ReadOnly && !spec.ReadOnlyTmpfs && runtime.backend == BackendPodman {
		args = append(args, "--read-only-tmpfs=false")
	}
	if spec.PidsLimit > 0 {
		args = append(args, "--pids-limit", strconv.FormatInt(spec.PidsLimit, 10))
	}
	for _, capability := range spec.CapDrop {
		args = append(args, "--cap-drop", capability)
	}
	for _, capability := range spec.CapAdd {
		args = append(args, "--cap-add", capability)
	}
	for _, option := range spec.SecurityOpts {
		args = append(args, "--security-opt", option)
	}
	if spec.UserNS != "" && runtime.backend == BackendPodman {
		args = append(args, "--userns", spec.UserNS)
	}
	if spec.Init {
		args = append(args, "--init")
	}
	if spec.ShmSize > 0 {
		args = append(args, "--shm-size", strconv.FormatInt(spec.ShmSize, 10))
	}
	if runtime.shouldSetUser(spec) {
		args = append(args, "--user", spec.User)
	}
	return args
}

func (runtime *cliRuntime) shouldSetUser(spec ContainerSpec) bool {
	if spec.User == "" {
		return false
	}
	keepID := runtime.backend == BackendPodman && strings.HasPrefix(spec.UserNS, "keep-id")
	return !keepID
}

func appendCreateLabelsAndEnv(args []string, spec ContainerSpec) []string {
	for _, key := range sortedKeys(spec.Labels) {
		args = append(args, "--label", key+"="+spec.Labels[key])
	}
	if spec.EnvFile != "" {
		args = append(args, "--env-file", spec.EnvFile)
	}
	for _, key := range sortedKeys(spec.Env) {
		args = append(args, "--env", key+"="+spec.Env[key])
	}
	return args
}

func (runtime *cliRuntime) appendCreateAttachments(args []string, spec ContainerSpec) []string {
	for index, network := range spec.Networks {
		args = append(args, "--network", network)
		if index == 0 {
			for _, alias := range spec.NetworkAliases {
				args = append(args, "--network-alias", alias)
			}
		}
	}
	for _, binding := range spec.Publish {
		args = append(args, "--publish", formatPortBinding(binding))
	}
	for _, mount := range spec.Mounts {
		if runtime.usesDockerVolumeMount(mount) {
			args = append(args, "-v", formatDockerVolumeMount(mount))
			continue
		}
		args = append(args, "--mount", runtime.formatMount(mount))
	}
	for _, tmpfs := range spec.Tmpfs {
		args = append(args, "--tmpfs", formatTmpfs(tmpfs))
	}
	return args
}

func (runtime *cliRuntime) formatMount(mount Mount) string {
	formatted := formatMount(mount)
	if runtime.backend == BackendPodman && mount.Type == "bind" {
		formatted += ",relabel=private"
	}
	return formatted
}

func (runtime *cliRuntime) usesDockerVolumeMount(mount Mount) bool {
	platform := runtime.platform
	if platform == "" {
		platform = goruntime.GOOS
	}
	return runtime.backend == BackendDocker && mount.Type == "bind" && platform != "windows"
}

func formatDockerVolumeMount(mount Mount) string {
	mode := ""
	if mount.ReadOnly {
		mode = ":ro"
	}
	return mount.Source + ":" + mount.Destination + mode
}

func formatPortBinding(binding PortBinding) string {
	hostIP := binding.HostIP
	if hostIP == "" {
		hostIP = "127.0.0.1"
	}
	if strings.Contains(hostIP, ":") {
		hostIP = "[" + strings.Trim(hostIP, "[]") + "]"
	}
	protocol := strings.ToLower(binding.Protocol)
	if protocol == "" {
		protocol = "tcp"
	}
	hostPort := ""
	if binding.HostPort > 0 {
		hostPort = strconv.Itoa(binding.HostPort)
	}
	return fmt.Sprintf("%s:%s:%d/%s", hostIP, hostPort, binding.ContainerPort, protocol)
}

func formatMount(mount Mount) string {
	parts := []string{
		"type=" + mount.Type,
		"source=" + mount.Source,
		"destination=" + mount.Destination,
	}
	if mount.ReadOnly {
		parts = append(parts, "readonly")
	}
	return strings.Join(parts, ",")
}

func formatTmpfs(tmpfs Tmpfs) string {
	return fmt.Sprintf("%s:rw,size=%d", tmpfs.Destination, tmpfs.Size)
}

func sortedKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
