package processguard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/alnah/skixx/internal/oci"
)

const guardCloseTimeout = 15 * time.Second

// Client tracks browser resources in a running guard process.
type Client struct {
	mu        sync.Mutex
	input     io.WriteCloser
	command   *exec.Cmd
	done      chan error
	closed    bool
	closeOnce sync.Once
	closeErr  error
}

// Start launches the guard process with executable and args.
func Start(executable string, args ...string) (*Client, error) {
	executable = strings.TrimSpace(executable)
	if executable == "" {
		return nil, errors.New("start process guard: executable is empty")
	}
	//nolint:gosec // Executable is os.Executable and arguments are internal constants.
	command := exec.CommandContext(context.Background(), executable, args...)
	input, err := command.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("create process guard stdin: %w", err)
	}
	command.Stdout = io.Discard
	command.Stderr = io.Discard
	command.SysProcAttr = guardSysProcAttr()
	if err := command.Start(); err != nil {
		_ = input.Close()
		return nil, fmt.Errorf("start process guard: %w", err)
	}
	client := &Client{
		input:   input,
		command: command,
		done:    make(chan error, 1),
	}
	go func() {
		client.done <- command.Wait()
	}()
	return client, nil
}

// TrackProcess records pid for cleanup when the daemon disappears.
func (client *Client) TrackProcess(pid int) {
	if pid <= 0 || pid == os.Getpid() {
		return
	}
	client.send(guardMessage{Action: "track", Kind: "process", PID: pid})
}

// UntrackProcess forgets pid after its owner stopped it normally.
func (client *Client) UntrackProcess(pid int) {
	if pid <= 0 {
		return
	}
	client.send(guardMessage{Action: "untrack", Kind: "process", PID: pid})
}

// TrackContainer records one container for cleanup when the daemon disappears.
func (client *Client) TrackContainer(containerID string, runtimePath string, backend oci.Backend) {
	if strings.TrimSpace(containerID) == "" || strings.TrimSpace(runtimePath) == "" {
		return
	}
	client.send(guardMessage{
		Action:      "track",
		Kind:        "container",
		ContainerID: containerID,
		RuntimePath: runtimePath,
		Backend:     string(backend),
	})
}

// UntrackContainer forgets one container after its owner removed it normally.
func (client *Client) UntrackContainer(containerID string) {
	if strings.TrimSpace(containerID) == "" {
		return
	}
	client.send(guardMessage{Action: "untrack", Kind: "container", ContainerID: containerID})
}

func (client *Client) send(message guardMessage) {
	if client == nil {
		return
	}
	data, err := json.Marshal(message)
	if err != nil {
		return
	}
	data = append(data, '\n')
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.closed || client.input == nil {
		return
	}
	_, _ = client.input.Write(data)
}

// Close closes the guard stream, waits for cleanup, and releases the process.
func (client *Client) Close() error {
	if client == nil {
		return nil
	}
	client.closeOnce.Do(func() {
		client.mu.Lock()
		client.closed = true
		var closeErr error
		if client.input != nil {
			closeErr = client.input.Close()
		}
		client.mu.Unlock()

		waitErr := client.wait()
		client.closeErr = errors.Join(closeErr, waitErr)
	})
	return client.closeErr
}

func (client *Client) wait() error {
	select {
	case err := <-client.done:
		return err
	case <-time.After(guardCloseTimeout):
		if client.command != nil && client.command.Process != nil {
			_ = client.command.Process.Kill()
		}
		select {
		case err := <-client.done:
			return errors.Join(errors.New("process guard close timeout"), err)
		case <-time.After(time.Second):
			return errors.New("process guard did not exit after kill")
		}
	}
}
