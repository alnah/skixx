// Package oci provides a small container runtime abstraction over podman and docker CLIs.
package oci

import (
	"context"
	"time"

	"github.com/alnah/skixx/internal/tools"
)

// Backend identifies a supported OCI CLI.
type Backend string

// Supported OCI backend names.
const (
	BackendAuto   Backend = "auto"
	BackendPodman Backend = "podman"
	BackendDocker Backend = "docker"
)

// Config configures runtime selection and command execution.
type Config struct {
	Backend    Backend
	Platform   string
	PodmanPath string
	DockerPath string
	Runner     tools.Runner
	LookPath   func(string) (string, error)
}

// Info describes a selected runtime.
type Info struct {
	Backend        Backend `json:"backend"`
	Version        string  `json:"version,omitempty"`
	Rootless       bool    `json:"rootless"`
	CgroupVersion  string  `json:"cgroup_version,omitempty"`
	NetworkBackend string  `json:"network_backend,omitempty"`
}

// LabelSelector selects containers by label equality.
type LabelSelector map[string]string

// NetworkSpec describes one runtime network.
type NetworkSpec struct {
	Name     string
	Internal bool
	Labels   map[string]string
}

// Network identifies one runtime network.
type Network struct {
	ID   string
	Name string
}

// PortBinding maps one container port to a loopback host port.
// HostPort 0 asks the runtime for a random high port.
type PortBinding struct {
	HostIP        string
	HostPort      int
	ContainerPort int
	Protocol      string
}

// Mount describes one container mount.
type Mount struct {
	Type        string
	Source      string
	Destination string
	ReadOnly    bool
}

// Tmpfs describes one bounded tmpfs mount.
type Tmpfs struct {
	Destination string
	Size        int64
}

// ContainerSpec describes one container creation request.
//
// Security invariants are explicit fields, not backend defaults.
type ContainerSpec struct {
	Name    string
	Image   string
	Command []string
	Env     map[string]string
	EnvFile string
	Labels  map[string]string

	User          string
	UserNS        string
	ReadOnly      bool
	ReadOnlyTmpfs bool
	PidsLimit     int64
	CapDrop       []string
	CapAdd        []string
	SecurityOpts  []string
	Init          bool
	ShmSize       int64

	Networks       []string
	NetworkAliases []string
	Publish        []PortBinding
	Mounts         []Mount
	Tmpfs          []Tmpfs
}

// Container identifies one created container.
type Container struct {
	ID   string
	Name string
}

// ContainerState is the tolerant inspected container state.
// Ports keeps individual bindings so loopback publication can be verified.
type ContainerState struct {
	ID        string
	Name      string
	Running   bool
	StartedAt time.Time
	Labels    map[string]string
	Ports     []PortBinding
}

// CleanupProvider reports the runtime CLI used by an external watchdog to
// stop and remove tracked containers after the daemon exits abruptly.
type CleanupProvider interface {
	ContainerCleanupInfo() (path string, backend Backend, ok bool)
}

// Runtime is the container runtime surface used by the browser manager.
type Runtime interface {
	Info(context.Context) (Info, error)
	EnsureNetwork(context.Context, NetworkSpec) (Network, error)
	RemoveNetwork(context.Context, string) error
	ListContainers(context.Context, LabelSelector) ([]ContainerState, error)
	CreateContainer(context.Context, ContainerSpec) (Container, error)
	StartContainer(context.Context, string) error
	InspectContainer(context.Context, string) (ContainerState, error)
	StopContainer(context.Context, string, time.Duration) error
	RemoveContainer(context.Context, string) error
}
