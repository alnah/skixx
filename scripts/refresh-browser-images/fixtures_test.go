package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

const (
	testOldMoliVersion    = "v1.0.0"
	testOldObscuraVersion = "v0.1.0"
	testNewMoliVersion    = "v1.2.0"
	testNewObscuraVersion = "v0.3.0"
	testOldMoliSHA        = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testOldObscuraSHA     = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	testNewMoliSHA        = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	testNewObscuraSHA     = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
)

type fakeResponse struct {
	status        int
	body          []byte
	contentLength int64
}

type fakeGitHub struct {
	responses map[string]fakeResponse
	requests  []string
}

func newFakeGitHub() *fakeGitHub {
	return &fakeGitHub{responses: map[string]fakeResponse{}}
}

func (f *fakeGitHub) set(url string, response fakeResponse) {
	f.responses[url] = response
}

func (f *fakeGitHub) RoundTrip(request *http.Request) (*http.Response, error) {
	f.requests = append(f.requests, request.URL.String())
	response, ok := f.responses[request.URL.String()]
	if !ok {
		return nil, fmt.Errorf("unexpected request: %s", request.URL.String())
	}
	status := response.status
	if status == 0 {
		status = http.StatusOK
	}
	length := response.contentLength
	if length == 0 {
		length = int64(len(response.body))
	}
	return &http.Response{
		StatusCode:    status,
		Status:        fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Body:          io.NopCloser(bytes.NewReader(response.body)),
		Header:        http.Header{},
		ContentLength: length,
		Request:       request,
	}, nil
}

func testHTTPClient(transport *fakeGitHub) *http.Client {
	return &http.Client{Transport: transport}
}

func downloadURL(repoURL, tag, asset string) string {
	return repoURL + "/releases/download/" + tag + "/" + asset
}

func releaseMetadata(t *testing.T, tag string, draft, prerelease bool, assets ...map[string]any) []byte {
	t.Helper()
	payload := map[string]any{
		"tag_name":   tag,
		"draft":      draft,
		"prerelease": prerelease,
		"assets":     assets,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal release metadata: %v", err)
	}
	return data
}

func releaseAsset(name string, size int64) map[string]any {
	return map[string]any{"name": name, "size": size}
}

func makeArchive(t *testing.T, fileName string, content []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gzipWriter := newGzipWriter(&buffer)
	tarWriter := newTarWriter(gzipWriter)
	writeTarFile(t, tarWriter, fileName, content)
	closeTarWriter(t, tarWriter)
	closeGzipWriter(t, gzipWriter)
	return buffer.Bytes()
}

func sha256String(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func addValidRelease(
	t *testing.T,
	fake *fakeGitHub,
	apiURL, repoURL, tag, assetName string,
	archive []byte,
	checksums bool,
) {
	t.Helper()
	fake.set(apiURL, fakeResponse{body: releaseMetadata(t, tag, false, false,
		releaseAsset(assetName, int64(len(archive))))})
	fake.set(downloadURL(repoURL, tag, assetName), fakeResponse{body: archive})
	if checksums {
		fake.set(downloadURL(repoURL, tag, obscuraChecksums), fakeResponse{
			body: []byte(sha256String(archive) + "  " + assetName + "\n"),
		})
	}
}

type fixturePins struct {
	moliVersion    string
	moliSHA        string
	obscuraVersion string
	obscuraSHA     string
}

func writeFixtureRepo(t *testing.T, root string, pins fixturePins) {
	t.Helper()
	dockerDir := filepath.Join(root, "docker")
	if err := os.MkdirAll(dockerDir, 0o700); err != nil {
		t.Fatalf("mkdir docker fixture: %v", err)
	}
	files := map[string]string{
		"moli.Containerfile": containerfileFixture("MOLI", pins.moliVersion, pins.moliSHA),
		"obscura.Containerfile": containerfileFixture(
			"OBSCURA", pins.obscuraVersion, pins.obscuraSHA,
		),
		"THIRD_PARTY_NOTICES.md": noticesFixture(
			pins.moliVersion, pins.moliSHA, pins.obscuraVersion, pins.obscuraSHA,
		),
	}
	for name, content := range files {
		path := filepath.Join(dockerDir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write fixture %s: %v", path, err)
		}
	}
}

func containerfileFixture(prefix, version, checksum string) string {
	return "# decoy ARG " + prefix + "_VERSION=v9.9.9\n" +
		"FROM scratch\n" +
		"ARG " + prefix + "_VERSION=" + version + "\n" +
		"ARG " + prefix + "_SHA256=" + checksum + "\n" +
		"ARG " + prefix + "_EXTRA=keep\n" +
		"RUN echo \"ARG " + prefix + "_VERSION=" + version + "\"\n"
}

func noticesFixture(moliVersion, moliSHA, obscuraVersion, obscuraSHA string) string {
	return "# Notices\n\n" +
		"## Moli\n\n" +
		"- Project: Moli\n" +
		"- Release pinned: `" + moliVersion + "`\n" +
		"- Archive SHA-256: `" + moliSHA + "`\n\n" +
		"## Obscura\n\n" +
		"- Project: Obscura\n" +
		"- Release pinned: `" + obscuraVersion + "`\n" +
		"- Archive SHA-256: `" + obscuraSHA + "`\n\n" +
		"## Chromium\n\n" +
		"- Release pinned: `v9.9.9`\n" +
		"- Archive SHA-256: `" + testNewMoliSHA + "`\n"
}

func fixturePinsForTest() fixturePins {
	return fixturePins{
		moliVersion:    testOldMoliVersion,
		moliSHA:        testOldMoliSHA,
		obscuraVersion: testOldObscuraVersion,
		obscuraSHA:     testOldObscuraSHA,
	}
}

func readFixtureFile(t *testing.T, root, relative string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, relative)) //nolint:gosec // Test reads fixture files from t.TempDir.
	if err != nil {
		t.Fatalf("read %s: %v", relative, err)
	}
	return string(data)
}

func snapshotFixture(t *testing.T, root string) map[string]string {
	t.Helper()
	return map[string]string{
		"docker/moli.Containerfile":     readFixtureFile(t, root, "docker/moli.Containerfile"),
		"docker/obscura.Containerfile":  readFixtureFile(t, root, "docker/obscura.Containerfile"),
		"docker/THIRD_PARTY_NOTICES.md": readFixtureFile(t, root, "docker/THIRD_PARTY_NOTICES.md"),
	}
}

func assertFixtureUnchanged(t *testing.T, root string, before map[string]string) {
	t.Helper()
	after := snapshotFixture(t, root)
	for path, content := range before {
		if after[path] != content {
			t.Fatalf("%s changed on failure:\nbefore=%q\nafter=%q", path, content, after[path])
		}
	}
}

func runRefresh(
	t *testing.T,
	fake *fakeGitHub,
	limits downloadLimits,
	args ...string,
) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), args, testHTTPClient(fake), limits, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func newValidFake(t *testing.T) (*fakeGitHub, []byte, []byte) {
	t.Helper()
	moliArchive := makeArchive(t, "moli", []byte("moli-binary"))
	obscuraArchive := makeArchive(t, "obscura", []byte("obscura-binary"))
	fake := newFakeGitHub()
	addValidRelease(
		t, fake, moliAPIURL, moliRepoURL, testNewMoliVersion, moliArchiveName, moliArchive, false,
	)
	addValidRelease(
		t, fake, obscuraAPIURL, obscuraRepoURL, testNewObscuraVersion, obscuraArchiveName,
		obscuraArchive, true,
	)
	return fake, moliArchive, obscuraArchive
}
