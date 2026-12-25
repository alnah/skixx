package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRunUpdatesPinsAndNoticesUsingFixedEndpoints(t *testing.T) {
	root := t.TempDir()
	writeFixtureRepo(t, root, fixturePinsForTest())
	fake, moliArchive, obscuraArchive := newValidFake(t)
	code, stdout, stderr := runRefresh(t, fake, defaultDownloadLimits(), "--root", root)
	if code != 0 {
		t.Fatalf("run() code = %d, stderr = %q", code, stderr)
	}
	for _, want := range []string{
		testOldMoliVersion + " -> " + testNewMoliVersion,
		sha256String(moliArchive),
		moliRepoURL + "/releases/tag/" + testNewMoliVersion,
		testOldObscuraVersion + " -> " + testNewObscuraVersion,
		sha256String(obscuraArchive),
		obscuraRepoURL + "/releases/tag/" + testNewObscuraVersion,
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout = %q, want %q", stdout, want)
		}
	}
	for _, path := range []string{
		moliAPIURL, obscuraAPIURL,
		downloadURL(moliRepoURL, testNewMoliVersion, moliArchiveName),
		downloadURL(obscuraRepoURL, testNewObscuraVersion, obscuraArchiveName),
		downloadURL(obscuraRepoURL, testNewObscuraVersion, obscuraChecksumsName),
	} {
		if !containsString(fake.requests, path) {
			t.Fatalf("requests = %#v, missing %s", fake.requests, path)
		}
	}
	if containsString(fake.requests, downloadURL(moliRepoURL, testNewMoliVersion, obscuraChecksumsName)) {
		t.Fatalf("Moli unexpectedly fetched upstream checksums: %#v", fake.requests)
	}
	moli := readFixtureFile(t, root, "docker/moli.Containerfile")
	for _, want := range []string{
		"ARG MOLI_VERSION=" + testNewMoliVersion,
		"ARG MOLI_SHA256=" + sha256String(moliArchive),
		"# decoy ARG MOLI_VERSION=v9.9.9",
		"ARG MOLI_EXTRA=keep",
		"RUN echo \"ARG MOLI_VERSION=" + testOldMoliVersion + "\"",
	} {
		if !strings.Contains(moli, want) {
			t.Fatalf("moli.Containerfile = %q, missing %q", moli, want)
		}
	}
	obscura := readFixtureFile(t, root, "docker/obscura.Containerfile")
	if !strings.Contains(obscura, "ARG OBSCURA_SHA256="+sha256String(obscuraArchive)) {
		t.Fatalf("obscura.Containerfile = %q", obscura)
	}
	notices := readFixtureFile(t, root, "docker/THIRD_PARTY_NOTICES.md")
	for _, want := range []string{
		"- Release pinned: `" + testNewMoliVersion + "`",
		"- Archive SHA-256: `" + sha256String(moliArchive) + "`",
		"- Release pinned: `" + testNewObscuraVersion + "`",
		"- Archive SHA-256: `" + sha256String(obscuraArchive) + "`",
		"## Chromium\n\n- Release pinned: `v9.9.9`",
	} {
		if !strings.Contains(notices, want) {
			t.Fatalf("notices = %q, missing %q", notices, want)
		}
	}
}

func containsString(values []string, target string) bool {
	return slices.Contains(values, target)
}

func TestRunNoOpAndDryRunDoNotWrite(t *testing.T) {
	fake, moliArchive, obscuraArchive := newValidFake(t)
	upToDate := fixturePins{
		moliVersion:    testNewMoliVersion,
		moliSHA:        sha256String(moliArchive),
		obscuraVersion: testNewObscuraVersion,
		obscuraSHA:     sha256String(obscuraArchive),
	}
	noopRoot := t.TempDir()
	writeFixtureRepo(t, noopRoot, upToDate)
	oldTime := time.Unix(1234567890, 0)
	markFixtureTimes(t, noopRoot, oldTime)
	before := snapshotFixture(t, noopRoot)
	code, stdout, stderr := runRefresh(t, fake, defaultDownloadLimits(), "--root", noopRoot)
	if code != 0 || !strings.Contains(stdout, "up to date") {
		t.Fatalf("run(noop) = (%d, %q, %q), want up to date", code, stdout, stderr)
	}
	assertFixtureUnchanged(t, noopRoot, before)
	assertFixtureTimes(t, noopRoot, oldTime)

	dryRoot := t.TempDir()
	writeFixtureRepo(t, dryRoot, fixturePinsForTest())
	markFixtureTimes(t, dryRoot, oldTime)
	before = snapshotFixture(t, dryRoot)
	code, stdout, stderr = runRefresh(t, fake, defaultDownloadLimits(), "--root", dryRoot, "--dry-run")
	if code != 0 {
		t.Fatalf("run(dry-run) code = %d, stderr = %q", code, stderr)
	}
	for _, want := range []string{
		"dry-run", testNewMoliVersion, sha256String(moliArchive),
		testNewObscuraVersion, sha256String(obscuraArchive),
		moliRepoURL + "/releases/tag/" + testNewMoliVersion,
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("dry-run stdout = %q, want %q", stdout, want)
		}
	}
	assertFixtureUnchanged(t, dryRoot, before)
	assertFixtureTimes(t, dryRoot, oldTime)
}

func markFixtureTimes(t *testing.T, root string, timestamp time.Time) {
	t.Helper()
	for _, path := range []string{
		filepath.Join(root, "docker/moli.Containerfile"),
		filepath.Join(root, "docker/obscura.Containerfile"),
		filepath.Join(root, "docker/THIRD_PARTY_NOTICES.md"),
	} {
		if err := os.Chtimes(path, timestamp, timestamp); err != nil {
			t.Fatalf("chtimes %s: %v", path, err)
		}
	}
}

func assertFixtureTimes(t *testing.T, root string, timestamp time.Time) {
	t.Helper()
	for _, path := range []string{
		filepath.Join(root, "docker/moli.Containerfile"),
		filepath.Join(root, "docker/obscura.Containerfile"),
		filepath.Join(root, "docker/THIRD_PARTY_NOTICES.md"),
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		if !info.ModTime().Equal(timestamp) {
			t.Fatalf("%s modtime = %v, want %v", path, info.ModTime(), timestamp)
		}
	}
}

func TestRunRejectsInvalidReleasesWithoutWrites(t *testing.T) {
	validObscura := makeArchive(t, "obscura", []byte("obscura"))
	cases := []struct {
		name      string
		metadata  []byte
		limits    func() downloadLimits
		wantError string
	}{
		{
			name:      "invalid tag",
			metadata:  releaseMetadata(t, "v1.2", false, false, releaseAsset(moliArchiveName, 1)),
			wantError: "invalid release tag",
		},
		{
			name:      "prerelease",
			metadata:  releaseMetadata(t, testNewMoliVersion, false, true, releaseAsset(moliArchiveName, 1)),
			wantError: "not a stable release",
		},
		{
			name:      "draft",
			metadata:  releaseMetadata(t, testNewMoliVersion, true, false, releaseAsset(moliArchiveName, 1)),
			wantError: "not a stable release",
		},
		{
			name:      "unsupported asset",
			metadata:  releaseMetadata(t, testNewMoliVersion, false, false, releaseAsset("other.tar.gz", 1)),
			wantError: "no asset",
		},
		{
			name:      "oversized asset metadata",
			metadata:  releaseMetadata(t, testNewMoliVersion, false, false, releaseAsset(moliArchiveName, 10)),
			limits:    func() downloadLimits { limits := defaultDownloadLimits(); limits.archiveBytes = 4; return limits },
			wantError: "exceeds limit",
		},
		{
			name:      "malformed metadata",
			metadata:  []byte("{"),
			wantError: "decode release metadata",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := t.TempDir()
			writeFixtureRepo(t, root, fixturePinsForTest())
			before := snapshotFixture(t, root)
			fake := newFakeGitHub()
			fake.set(moliAPIURL, fakeResponse{body: testCase.metadata})
			addValidRelease(
				t, fake, obscuraAPIURL, obscuraRepoURL, testNewObscuraVersion, obscuraArchiveName,
				validObscura, true,
			)
			limits := defaultDownloadLimits()
			if testCase.limits != nil {
				limits = testCase.limits()
			}
			code, _, stderr := runRefresh(t, fake, limits, "--root", root)
			if code == 0 || !strings.Contains(stderr, testCase.wantError) {
				t.Fatalf("run() = (%d, %q), want error %q", code, stderr, testCase.wantError)
			}
			assertFixtureUnchanged(t, root, before)
		})
	}
}

func TestRunRejectsBadDownloadsWithoutWrites(t *testing.T) {
	validArchive := makeArchive(t, "obscura", []byte("obscura"))
	truncatedLength := int64(len(validArchive) + 5)
	cases := []struct {
		name      string
		response  fakeResponse
		limits    downloadLimits
		wantError string
	}{
		{
			name:      "empty",
			response:  fakeResponse{body: nil, contentLength: -1},
			wantError: "empty response",
		},
		{
			name:      "malformed archive",
			response:  fakeResponse{body: []byte("not-a-gzip")},
			wantError: "gzip",
		},
		{
			name:      "truncated",
			response:  fakeResponse{body: validArchive, contentLength: truncatedLength},
			wantError: "truncated response",
		},
		{
			name:      "oversized body",
			response:  fakeResponse{body: []byte("0123456789")},
			limits:    downloadLimits{metadataBytes: 1 << 20, checksumBytes: 1 << 20, archiveBytes: 4},
			wantError: "exceeds limit",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := t.TempDir()
			writeFixtureRepo(t, root, fixturePinsForTest())
			before := snapshotFixture(t, root)
			fake := newFakeGitHub()
			fake.set(moliAPIURL, fakeResponse{body: releaseMetadata(t, testNewMoliVersion, false, false,
				releaseAsset(moliArchiveName, 0))})
			fake.set(downloadURL(moliRepoURL, testNewMoliVersion, moliArchiveName), testCase.response)
			addValidRelease(
				t, fake, obscuraAPIURL, obscuraRepoURL, testNewObscuraVersion, obscuraArchiveName,
				validArchive, true,
			)
			limits := defaultDownloadLimits()
			if testCase.limits.archiveBytes > 0 {
				limits = testCase.limits
			}
			code, _, stderr := runRefresh(t, fake, limits, "--root", root)
			if code == 0 || !strings.Contains(stderr, testCase.wantError) {
				t.Fatalf("run() = (%d, %q), want error %q", code, stderr, testCase.wantError)
			}
			assertFixtureUnchanged(t, root, before)
		})
	}
}

func TestRunRejectsObscuraChecksumMismatchWithoutWrites(t *testing.T) {
	moliArchive := makeArchive(t, "moli", []byte("moli"))
	obscuraArchive := makeArchive(t, "obscura", []byte("obscura"))
	root := t.TempDir()
	writeFixtureRepo(t, root, fixturePinsForTest())
	before := snapshotFixture(t, root)
	fake := newFakeGitHub()
	addValidRelease(
		t, fake, moliAPIURL, moliRepoURL, testNewMoliVersion, moliArchiveName, moliArchive, false,
	)
	addValidRelease(
		t, fake, obscuraAPIURL, obscuraRepoURL, testNewObscuraVersion, obscuraArchiveName,
		obscuraArchive, true,
	)
	fake.set(downloadURL(obscuraRepoURL, testNewObscuraVersion, obscuraChecksumsName), fakeResponse{
		body: []byte(testNewObscuraSHA + "  " + obscuraArchiveName + "\n"),
	})
	code, _, stderr := runRefresh(t, fake, defaultDownloadLimits(), "--root", root)
	if code == 0 || !strings.Contains(stderr, "checksum mismatch") {
		t.Fatalf("run(mismatch) = (%d, %q), want checksum mismatch", code, stderr)
	}
	assertFixtureUnchanged(t, root, before)
}

func TestParseChecksumsAndValidateTarGz(t *testing.T) {
	archive := makeArchive(t, "asset.tar.gz", []byte("binary"))
	digest := sha256String(archive)
	valid, err := parseChecksums([]byte(strings.ToUpper(digest)+" *asset.tar.gz\n"), "asset.tar.gz")
	if err != nil || valid != digest {
		t.Fatalf("parseChecksums(valid) = (%q, %v), want %q", valid, err, digest)
	}
	for _, testCase := range []struct {
		name string
		data string
	}{
		{name: "missing entry", data: digest + "  other.tar.gz\n"},
		{name: "malformed line", data: "not-a-digest asset.tar.gz\n"},
		{name: "duplicate", data: digest + "  asset.tar.gz\n" + digest + "  asset.tar.gz\n"},
		{name: "empty", data: ""},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := parseChecksums([]byte(testCase.data), "asset.tar.gz"); err == nil {
				t.Fatal("parseChecksums() error = nil, want error")
			}
		})
	}
	if err := validateTarGz(archive); err != nil {
		t.Fatalf("validateTarGz(valid) error = %v", err)
	}
	for _, testCase := range []struct {
		name string
		data []byte
	}{
		{name: "not gzip", data: []byte("not-gzip")},
		{name: "truncated", data: archive[:len(archive)-4]},
		{name: "empty tar", data: makeEmptyGzip(t)},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if err := validateTarGz(testCase.data); err == nil {
				t.Fatal("validateTarGz() error = nil, want error")
			}
		})
	}
}

func TestCLIOptionsAndErrors(t *testing.T) {
	fake := newFakeGitHub()
	code, _, stderr := runRefresh(t, fake, defaultDownloadLimits(), "--help")
	if code != 0 || !strings.Contains(stderr, "usage: refresh-browser-images") {
		t.Fatalf("run(help) = (%d, %q)", code, stderr)
	}
	for _, args := range [][]string{
		{"--unknown"},
		{"--root"},
		{"extra"},
	} {
		code, _, stderr = runRefresh(t, fake, defaultDownloadLimits(), args...)
		if code == 0 || stderr == "" {
			t.Fatalf("run(%v) = (%d, %q), want failure", args, code, stderr)
		}
	}
	root := t.TempDir()
	code, _, stderr = runRefresh(t, fake, defaultDownloadLimits(), "--root", root)
	if code == 0 || !strings.Contains(stderr, "read") {
		t.Fatalf("run(missing fixtures) = (%d, %q), want read error", code, stderr)
	}
}

func TestFetchBytesAndReleaseErrors(t *testing.T) {
	okBody := []byte(`{"tag_name":"v1.2.0","assets":[{"name":"` + moliArchiveName + `","size":1}]}`)
	tests := []struct {
		name      string
		response  fakeResponse
		wantError string
	}{
		{name: "status", response: fakeResponse{status: http.StatusInternalServerError}, wantError: "status"},
		{name: "too large", response: fakeResponse{body: []byte("12345")}, wantError: "exceeds limit"},
		{name: "truncated", response: fakeResponse{body: []byte("a"), contentLength: 2}, wantError: "truncated"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			fake := newFakeGitHub()
			fake.set(moliAPIURL, testCase.response)
			_, err := fetchBytes(context.Background(), testHTTPClient(fake), moliAPIURL, 4)
			if err == nil || !strings.Contains(err.Error(), testCase.wantError) {
				t.Fatalf("fetchBytes() error = %v, want %q", err, testCase.wantError)
			}
		})
	}
	fake := newFakeGitHub()
	fake.set(moliAPIURL, fakeResponse{body: okBody})
	limits := defaultDownloadLimits()
	limits.archiveBytes = 1
	_, err := fetchLatestRelease(context.Background(), testHTTPClient(fake), moliSpec, limits)
	if err == nil || !strings.Contains(err.Error(), "exceeds limit") {
		t.Fatalf("fetchLatestRelease(oversized asset) error = %v", err)
	}
	doerErr := doerFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("network down")
	})
	if _, err := fetchBytes(context.Background(), doerErr, moliAPIURL, 4); err == nil {
		t.Fatal("fetchBytes(network error) error = nil, want error")
	}
}

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(request *http.Request) (*http.Response, error) {
	return f(request)
}
