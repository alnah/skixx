// Package processguard starts a small watchdog process that cleans up browser
// processes and containers when the daemon exits abruptly.
package processguard

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/alnah/skixx/internal/oci"
)

const (
	maxGuardMessageBytes   = 64 * 1024
	containerStopSeconds   = 10
	containerStopTimeout   = 15 * time.Second
	containerRemoveTimeout = 10 * time.Second
)

// GuardArgs returns the hidden CLI invocation that runs the guard loop.
func GuardArgs() []string {
	return []string{"daemon", "guard"}
}

// IsGuardInvocation reports whether args selects the hidden guard loop.
func IsGuardInvocation(args []string) bool {
	return len(args) == 2 && args[0] == "daemon" && args[1] == "guard"
}

type guardMessage struct {
	Action      string `json:"action"`
	Kind        string `json:"kind"`
	PID         int    `json:"pid,omitempty"`
	ContainerID string `json:"container_id,omitempty"`
	RuntimePath string `json:"runtime_path,omitempty"`
	Backend     string `json:"backend,omitempty"`
}

type trackedContainer struct {
	id          string
	runtimePath string
	backend     string
	references  int
}

type guardState struct {
	pids       map[int]struct{}
	containers map[string]*trackedContainer
}

func newGuardState() *guardState {
	return &guardState{
		pids:       make(map[int]struct{}),
		containers: make(map[string]*trackedContainer),
	}
}

// Run reads track and untrack messages from reader and cleans tracked
// processes and containers when the stream closes.
func Run(reader io.Reader) error {
	state := newGuardState()
	err := state.read(reader)
	return errors.Join(err, state.cleanup())
}

func (state *guardState) read(reader io.Reader) error {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 4096), maxGuardMessageBytes)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var message guardMessage
		if err := json.Unmarshal(line, &message); err != nil {
			continue
		}
		state.apply(message)
	}
	return scanner.Err()
}

func (state *guardState) apply(message guardMessage) {
	switch message.Kind {
	case "process":
		state.applyProcess(message)
	case "container":
		state.applyContainer(message)
	}
}

func (state *guardState) applyProcess(message guardMessage) {
	if message.PID <= 0 || message.PID == os.Getpid() {
		return
	}
	switch message.Action {
	case "track":
		state.pids[message.PID] = struct{}{}
	case "untrack":
		delete(state.pids, message.PID)
	}
}

func (state *guardState) applyContainer(message guardMessage) {
	if !validContainerID(message.ContainerID) {
		return
	}
	switch message.Action {
	case "track":
		if validContainerTrack(message) {
			state.trackContainer(message)
		}
	case "untrack":
		state.untrackContainer(message.ContainerID)
	}
}

func (state *guardState) trackContainer(message guardMessage) {
	tracked := state.containers[message.ContainerID]
	if tracked != nil {
		tracked.references++
		return
	}
	state.containers[message.ContainerID] = &trackedContainer{
		id:          message.ContainerID,
		runtimePath: message.RuntimePath,
		backend:     message.Backend,
		references:  1,
	}
}

func (state *guardState) untrackContainer(id string) {
	tracked := state.containers[id]
	if tracked == nil {
		return
	}
	tracked.references--
	if tracked.references <= 0 {
		delete(state.containers, id)
	}
}

func validContainerID(id string) bool {
	return strings.TrimSpace(id) != "" &&
		len(id) <= 256 &&
		!strings.ContainsAny(id, "\x00\r\n")
}

func validContainerTrack(message guardMessage) bool {
	if strings.TrimSpace(message.RuntimePath) == "" || strings.ContainsAny(message.RuntimePath, "\x00\r\n") {
		return false
	}
	switch oci.Backend(message.Backend) {
	case oci.BackendPodman, oci.BackendDocker:
		return true
	default:
		return false
	}
}

func (state *guardState) cleanup() error {
	var errs []error
	pids := make([]int, 0, len(state.pids))
	for pid := range state.pids {
		pids = append(pids, pid)
	}
	sort.Ints(pids)
	for _, pid := range pids {
		if err := terminateProcess(pid); err != nil {
			errs = append(errs, fmt.Errorf("terminate pid %d: %w", pid, err))
		}
	}

	ids := make([]string, 0, len(state.containers))
	for id := range state.containers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		cleanupContainer(state.containers[id])
	}
	return errors.Join(errs...)
}

func cleanupContainer(container *trackedContainer) {
	if container == nil {
		return
	}
	stopCtx, cancelStop := context.WithTimeout(context.Background(), containerStopTimeout)
	//nolint:gosec // Runtime path and container ID are validated by the guard protocol.
	_ = exec.CommandContext(
		stopCtx,
		container.runtimePath,
		"stop",
		"--time",
		strconv.Itoa(containerStopSeconds),
		container.id,
	).Run()
	cancelStop()

	removeCtx, cancelRemove := context.WithTimeout(context.Background(), containerRemoveTimeout)
	//nolint:gosec // Runtime path and container ID are validated by the guard protocol.
	_ = exec.CommandContext(removeCtx, container.runtimePath, "rm", container.id).Run()
	cancelRemove()
}
