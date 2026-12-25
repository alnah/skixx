package browser_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/oci"
)

func launchContainerSpecForEngine(
	t *testing.T,
	engine browser.Engine,
) (dataDir string, browserSpec oci.ContainerSpec, proxySpec oci.ContainerSpec) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"webSocketDebuggerUrl":"ws://127.0.0.1:1/devtools/browser"}`))
	}))
	t.Cleanup(server.Close)
	runtime := newObscuraFakeRuntime(t, server)
	launcher := browser.NewContainerLauncher(browser.ContainerLauncherOptions{
		Runtime: runtime, SeccompProfile: "/tmp/seccomp.json",
		HTTPClient: server.Client(),
		ProxyProbe: func(context.Context, string, int) error { return nil },
	})
	dataDir = filepath.Join(t.TempDir(), "engine-data")
	if _, err := launcher.LaunchBrowser(context.Background(), browser.LaunchRequest{
		Engine: engine, Scope: "local", Profile: "research",
		InstanceID: "instance-id", DataDir: dataDir,
	}); err != nil {
		t.Fatalf("LaunchBrowser(%s) error = %v", engine, err)
	}
	if len(runtime.specs) != 2 {
		t.Fatalf("container specs = %#v, want proxy and browser", runtime.specs)
	}
	return dataDir, runtime.specs[1], runtime.specs[0]
}

//nolint:gocyclo // Test keeps container security and proxy invariants explicit.
func TestContainerSpecsUseEngineDefaultsAndHardenedInvariants(t *testing.T) {
	cases := []struct {
		engine       browser.Engine
		image        string
		profileDest  string
		downloadDest string
		proxyFlag    string
	}{
		{
			engine: browser.EngineMoli, image: "localhost/skixx/browser-moli:latest",
			profileDest: "/home/skixx/moli-profile", downloadDest: "/home/skixx/downloads",
			proxyFlag: "--http-proxy",
		},
		{
			engine: browser.EngineObscura, image: "localhost/skixx/browser-obscura:latest",
			profileDest: "/home/skixx/obscura-storage",
			proxyFlag:   "--proxy",
		},
		{
			engine: browser.EngineChrome, image: "localhost/skixx/browser-chrome:latest",
			profileDest: "/home/skixx/chrome-data", downloadDest: "/home/skixx/downloads",
			proxyFlag: "--proxy-server",
		},
	}
	for _, testCase := range cases {
		t.Run(string(testCase.engine), func(t *testing.T) {
			dataDir, spec, proxy := launchContainerSpecForEngine(t, testCase.engine)
			if spec.Image != testCase.image || spec.Labels["skixx.engine"] != string(testCase.engine) {
				t.Fatalf("browser image/label = %q/%q, want %q/%q",
					spec.Image, spec.Labels["skixx.engine"], testCase.image, testCase.engine)
			}
			if proxy.Labels["skixx.engine"] != string(testCase.engine) ||
				proxy.Env["SKIXX_CDP_RELAY_TARGET"] != spec.Name+":9222" {
				t.Fatalf("proxy labels/env = %#v/%#v, want engine and target %q",
					proxy.Labels, proxy.Env, spec.Name+":9222")
			}
			if !spec.ReadOnly || spec.User != "1000:1000" || spec.UserNS != "keep-id" || !spec.Init ||
				spec.PidsLimit != 512 || !slices.Equal(spec.CapDrop, []string{"ALL"}) ||
				!slices.Equal(spec.CapAdd, []string{"SYS_CHROOT"}) || spec.ShmSize != 1<<30 {
				t.Fatalf("browser security = %#v", spec)
			}
			if !slices.Contains(spec.SecurityOpts, "no-new-privileges") ||
				!slices.Contains(spec.SecurityOpts, "seccomp=/tmp/seccomp.json") {
				t.Fatalf("browser security opts = %#v", spec.SecurityOpts)
			}
			if !slices.Equal(spec.Networks, []string{"skixx-internal"}) || len(spec.Publish) != 0 ||
				len(spec.NetworkAliases) != 0 || !slices.Equal(spec.Tmpfs, []oci.Tmpfs{
				{Destination: "/tmp", Size: 64 << 20},
				{Destination: "/dev/shm", Size: 1 << 30},
				{Destination: "/home/skixx/.config", Size: 16 << 20},
				{Destination: "/home/skixx/.cache", Size: 64 << 20},
			}) {
				t.Fatalf("browser isolation = %#v", spec)
			}
			mounts := map[string]oci.Mount{}
			for _, mount := range spec.Mounts {
				if mount.ReadOnly {
					t.Fatalf("browser profile mount is read-only: %#v", mount)
				}
				mounts[mount.Destination] = mount
			}
			if mounts[testCase.profileDest].Source != dataDir {
				t.Fatalf("profile mount = %#v, want %q", mounts[testCase.profileDest], dataDir)
			}
			if testCase.downloadDest != "" &&
				mounts[testCase.downloadDest].Source != filepath.Join(filepath.Dir(dataDir), "downloads") {
				t.Fatalf("downloads mount = %#v", mounts[testCase.downloadDest])
			}
			command := strings.Join(spec.Command, " ")
			if !strings.Contains(command, testCase.proxyFlag) || !strings.Contains(command, "http://") ||
				!strings.Contains(command, ":8080") {
				t.Fatalf("browser command = %q, want %s egress proxy", command, testCase.proxyFlag)
			}
			if testCase.engine == browser.EngineChrome &&
				!strings.Contains(command, "--proxy-bypass-list=<-loopback>") {
				t.Fatalf("chrome command = %q, want loopback bypass", command)
			}
			if !proxy.ReadOnly || proxy.User != "1000:1000" || proxy.UserNS != "keep-id" || !proxy.Init ||
				proxy.PidsLimit != 128 || !slices.Equal(proxy.CapDrop, []string{"ALL"}) ||
				!slices.Equal(proxy.Networks, []string{"skixx-internal", "skixx-external"}) ||
				len(proxy.Mounts) != 0 {
				t.Fatalf("proxy security = %#v", proxy)
			}
			if !slices.Contains(proxy.SecurityOpts, "no-new-privileges") ||
				!slices.Contains(proxy.SecurityOpts, "seccomp=/tmp/seccomp.json") {
				t.Fatalf("proxy security opts = %#v", proxy.SecurityOpts)
			}
			if !slices.Equal(proxy.Tmpfs, []oci.Tmpfs{{Destination: "/tmp", Size: 16 << 20}}) {
				t.Fatalf("proxy tmpfs = %#v", proxy.Tmpfs)
			}
			if len(proxy.Publish) != 2 {
				t.Fatalf("proxy publish = %#v, want two loopback ports", proxy.Publish)
			}
			for _, publish := range proxy.Publish {
				if publish.HostIP != "127.0.0.1" || publish.Protocol != "tcp" ||
					(publish.ContainerPort != 8080 && publish.ContainerPort != 9223) {
					t.Fatalf("proxy publish = %#v, want loopback 8080/9223", publish)
				}
			}
			if goruntime.GOOS != "windows" {
				info, err := os.Stat(dataDir)
				if err != nil || info.Mode().Perm() != 0o700 {
					t.Fatalf("data dir mode = %#v, %v, want 0700", info, err)
				}
				if testCase.downloadDest != "" {
					downloads := filepath.Join(filepath.Dir(dataDir), "downloads")
					info, err := os.Stat(downloads)
					if err != nil || info.Mode().Perm() != 0o700 {
						t.Fatalf("downloads dir mode = %#v, %v, want 0700", info, err)
					}
				}
			}
		})
	}
}

func TestObscuraContainerSpecKeepsTokenOutOfArgsAndLabels(t *testing.T) {
	_, spec, _ := launchContainerSpecForEngine(t, browser.EngineObscura)
	if spec.Env["OBSCURA_CDP_TOKEN"] != "" {
		t.Fatalf("Obscura env = %#v, must not contain CDP token", spec.Env)
	}
	if strings.TrimSpace(spec.EnvFile) == "" {
		t.Fatalf("Obscura env file = %q, want owner-only env file path", spec.EnvFile)
	}
	if !strings.Contains(strings.Join(spec.Command, " "), "--stealth") {
		t.Fatalf("Obscura command = %#v, want --stealth", spec.Command)
	}
	for _, value := range spec.Labels {
		if strings.Contains(value, "OBSCURA_CDP_TOKEN") {
			t.Fatalf("Obscura label %q exposes env key", value)
		}
	}
}

func readRepoContractFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // Test reads fixed repository contract files.
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

var (
	engineReleaseTagPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)
	engineChecksumPattern   = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func parseEngineContainerPins(t *testing.T, content, prefix string) (string, string) {
	t.Helper()
	versionPrefix := "ARG " + prefix + "_VERSION="
	checksumPrefix := "ARG " + prefix + "_SHA256="
	var versions, checksums []string
	for line := range strings.SplitSeq(content, "\n") {
		if after, ok := strings.CutPrefix(line, versionPrefix); ok {
			versions = append(versions, after)
		}
		if after, ok := strings.CutPrefix(line, checksumPrefix); ok {
			checksums = append(checksums, after)
		}
	}
	if len(versions) != 1 || len(checksums) != 1 {
		t.Fatalf("%s container pins = versions %#v, checksums %#v, want one each",
			prefix, versions, checksums)
	}
	if !engineReleaseTagPattern.MatchString(versions[0]) {
		t.Fatalf("%s version = %q, want stable vX.Y.Z", prefix, versions[0])
	}
	if !engineChecksumPattern.MatchString(checksums[0]) {
		t.Fatalf("%s checksum = %q, want 64 lowercase hex characters", prefix, checksums[0])
	}
	return versions[0], checksums[0]
}

func noticeSection(t *testing.T, notices, heading string) string {
	t.Helper()
	marker := "## " + heading + "\n"
	start := strings.Index(notices, marker)
	if start < 0 {
		t.Fatalf("notices missing section %q", heading)
	}
	rest := notices[start+len(marker):]
	if end := strings.Index(rest, "\n## "); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

func TestEngineContainerfileContracts(t *testing.T) {
	moli := readRepoContractFile(t, "../../docker/moli.Containerfile")
	moliVersion, moliChecksum := parseEngineContainerPins(t, moli, "MOLI")
	for _, want := range []string{
		"ARG MOLI_VERSION=" + moliVersion,
		"ARG MOLI_SHA256=" + moliChecksum,
		"sha256sum -c -",
		"fonts-liberation",
		"fontconfig",
		"install -m 0755",
		"chmod 0700",
		"/home/skixx/moli-profile",
		"THIRD_PARTY_NOTICES",
		"USER 1000:1000",
	} {
		if !strings.Contains(moli, want) {
			t.Fatalf("moli.Containerfile missing %q", want)
		}
	}
	obscura := readRepoContractFile(t, "../../docker/obscura.Containerfile")
	obscuraVersion, obscuraChecksum := parseEngineContainerPins(t, obscura, "OBSCURA")
	for _, want := range []string{
		"ARG OBSCURA_VERSION=" + obscuraVersion,
		"ARG OBSCURA_SHA256=" + obscuraChecksum,
		"sha256sum -c -",
		"obscura-x86_64-linux-stealth.tar.gz",
		"chmod 0700",
		"/home/skixx/obscura-storage",
		"THIRD_PARTY_NOTICES",
		"USER 1000:1000",
	} {
		if !strings.Contains(obscura, want) {
			t.Fatalf("obscura.Containerfile missing %q", want)
		}
	}
	chrome := readRepoContractFile(t, "../../docker/browser.Containerfile")
	for _, want := range []string{"Chrome compatibility", "chromium", "THIRD_PARTY_NOTICES", "USER 1000:1000"} {
		if !strings.Contains(chrome, want) {
			t.Fatalf("browser.Containerfile missing %q", want)
		}
	}
}

func TestObscuraEntrypointRequiresLongToken(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("shell entrypoint contract does not run on Windows")
	}
	script := "../../docker/obscura-entrypoint.sh"
	for _, testCase := range []struct {
		name  string
		token string
		ok    bool
	}{
		{name: "missing", token: "", ok: false},
		{name: "short", token: "short-token", ok: false},
		{name: "valid", token: strings.Repeat("a", 32), ok: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			binDir := t.TempDir()
			fakeObscura := filepath.Join(binDir, "obscura")
			//nolint:gosec // Fake binary must be executable.
			if err := os.WriteFile(fakeObscura, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
				t.Fatalf("write fake obscura: %v", err)
			}
			command := exec.CommandContext(context.Background(), "/bin/sh", script, "serve")
			command.Env = append(os.Environ(), "PATH="+binDir+":"+os.Getenv("PATH"))
			if testCase.token != "" {
				command.Env = append(command.Env, "OBSCURA_CDP_TOKEN="+testCase.token)
			} else {
				command.Env = append(command.Env, "OBSCURA_CDP_TOKEN=")
			}
			err := command.Run()
			if testCase.ok && err != nil {
				t.Fatalf("entrypoint(valid token) error = %v", err)
			}
			if !testCase.ok && err == nil {
				t.Fatal("entrypoint(bad token) error = nil, want rejection")
			}
		})
	}
}

func TestSeccompProfileCoversEngineProcessesAndV8Threads(t *testing.T) {
	embedded := readRepoContractFile(t, "seccomp.json")
	dockerCopy := readRepoContractFile(t, "../../docker/seccomp.json")
	if embedded != dockerCopy {
		t.Fatal("docker/seccomp.json differs from embedded internal/browser/seccomp.json")
	}
	var profile struct {
		DefaultAction string `json:"defaultAction"`
		Syscalls      []struct {
			Names []string `json:"names"`
		} `json:"syscalls"`
	}
	if err := json.Unmarshal([]byte(embedded), &profile); err != nil {
		t.Fatalf("decode seccomp profile: %v", err)
	}
	if profile.DefaultAction != "SCMP_ACT_ERRNO" {
		t.Fatalf("defaultAction = %q, want SCMP_ACT_ERRNO", profile.DefaultAction)
	}
	names := map[string]bool{}
	for _, entry := range profile.Syscalls {
		for _, name := range entry.Names {
			names[name] = true
		}
	}
	for _, required := range []string{
		"clone", "clone3", "futex", "set_robust_list", "rseq", "mmap", "mprotect", "munmap",
		"madvise", "mremap", "prctl", "sched_getaffinity", "rt_sigaction", "epoll_create1",
		"eventfd2", "socket", "socketpair", "chroot", "seccomp", "getrandom", "memfd_create",
		"newfstatat", "statx", "openat", "chdir",
	} {
		if !names[required] {
			t.Fatalf("seccomp profile missing syscall %q", required)
		}
	}
}

func TestEngineNoticesDocumentImagesAndLicenses(t *testing.T) {
	notices := readRepoContractFile(t, "../../docker/THIRD_PARTY_NOTICES.md")
	moli := readRepoContractFile(t, "../../docker/moli.Containerfile")
	moliVersion, moliChecksum := parseEngineContainerPins(t, moli, "MOLI")
	obscura := readRepoContractFile(t, "../../docker/obscura.Containerfile")
	obscuraVersion, obscuraChecksum := parseEngineContainerPins(t, obscura, "OBSCURA")
	for _, want := range []string{
		"lexmount/moli", "MIT", "Apache",
		"h4ckf0r0day/obscura",
	} {
		if !strings.Contains(notices, want) {
			t.Fatalf("THIRD_PARTY_NOTICES missing %q", want)
		}
	}
	moliSection := noticeSection(t, notices, "Moli")
	for _, want := range []string{
		"Release pinned: `" + moliVersion + "`",
		"Archive SHA-256: `" + moliChecksum + "`",
	} {
		if !strings.Contains(moliSection, want) {
			t.Fatalf("Moli notices missing %q", want)
		}
	}
	obscuraSection := noticeSection(t, notices, "Obscura")
	for _, want := range []string{
		"Release pinned: `" + obscuraVersion + "`",
		"Archive SHA-256: `" + obscuraChecksum + "`",
	} {
		if !strings.Contains(obscuraSection, want) {
			t.Fatalf("Obscura notices missing %q", want)
		}
	}
	notice := readRepoContractFile(t, "../../NOTICE")
	for _, want := range []string{"Moli", "Obscura", "MIT", "Apache"} {
		if !strings.Contains(notice, want) {
			t.Fatalf("NOTICE missing %q", want)
		}
	}
}
