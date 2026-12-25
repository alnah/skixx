package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("write failed")
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) {
	return 0, errors.New("read failed")
}

func (failingReader) Close() error {
	return nil
}

func TestWriteChangesHandlesErrorsAndUnchangedEntries(t *testing.T) {
	changes := []engineChange{
		{
			spec: moliSpec, oldVersion: testOldMoliVersion, oldSHA256: testOldMoliSHA,
			newVersion: testNewMoliVersion, newSHA256: testNewMoliSHA,
			releaseURL: moliRepoURL + "/releases/tag/" + testNewMoliVersion,
		},
		{
			spec: obscuraSpec, oldVersion: testNewObscuraVersion,
			oldSHA256: testNewObscuraSHA, newVersion: testNewObscuraVersion,
			newSHA256: testNewObscuraSHA,
		},
	}
	var output bytes.Buffer
	if err := writeChanges(&output, changes, true, 2); err != nil {
		t.Fatalf("writeChanges() error = %v", err)
	}
	if !strings.Contains(output.String(), "obscura: unchanged") {
		t.Fatalf("writeChanges() = %q, want unchanged entry", output.String())
	}
	if err := writeChanges(failingWriter{}, changes, true, 2); err == nil {
		t.Fatal("writeChanges(failing changed writer) error = nil, want error")
	}
	unchanged := []engineChange{{
		spec: moliSpec, oldVersion: testNewMoliVersion, oldSHA256: testNewMoliSHA,
		newVersion: testNewMoliVersion, newSHA256: testNewMoliSHA,
	}}
	if err := writeChanges(failingWriter{}, unchanged, false, 0); err == nil {
		t.Fatal("writeChanges(failing unchanged writer) error = nil, want error")
	}
	if err := writeChanges(failingWriter{}, nil, false, 0); err == nil {
		t.Fatal("writeChanges(failing summary writer) error = nil, want error")
	}
}

func TestRunReportsMalformedFixtureFiles(t *testing.T) {
	fake := newFakeGitHub()
	for _, testCase := range []struct {
		name  string
		files map[string]string
	}{
		{name: "moli Containerfile", files: map[string]string{}},
		{
			name: "obscura Containerfile",
			files: map[string]string{
				"docker/moli.Containerfile": containerfileFixture(
					"MOLI", testOldMoliVersion, testOldMoliSHA,
				),
			},
		},
		{
			name: "notices",
			files: map[string]string{
				"docker/moli.Containerfile": containerfileFixture(
					"MOLI", testOldMoliVersion, testOldMoliSHA,
				),
				"docker/obscura.Containerfile": containerfileFixture(
					"OBSCURA", testOldObscuraVersion, testOldObscuraSHA,
				),
			},
		},
		{
			name: "moli defaults",
			files: map[string]string{
				"docker/moli.Containerfile":    "FROM scratch\n",
				"docker/obscura.Containerfile": containerfileFixture("OBSCURA", testOldObscuraVersion, testOldObscuraSHA),
				"docker/THIRD_PARTY_NOTICES.md": noticesFixture(
					testOldMoliVersion, testOldMoliSHA, testOldObscuraVersion, testOldObscuraSHA,
				),
			},
		},
		{
			name: "obscura defaults",
			files: map[string]string{
				"docker/moli.Containerfile":    containerfileFixture("MOLI", testOldMoliVersion, testOldMoliSHA),
				"docker/obscura.Containerfile": "FROM scratch\n",
				"docker/THIRD_PARTY_NOTICES.md": noticesFixture(
					testOldMoliVersion, testOldMoliSHA, testOldObscuraVersion, testOldObscuraSHA,
				),
			},
		},
		{
			name: "malformed notices section",
			files: map[string]string{
				"docker/moli.Containerfile":     containerfileFixture("MOLI", testOldMoliVersion, testOldMoliSHA),
				"docker/obscura.Containerfile":  containerfileFixture("OBSCURA", testOldObscuraVersion, testOldObscuraSHA),
				"docker/THIRD_PARTY_NOTICES.md": "## Moli\n- Release pinned: `v1`\n",
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			root := t.TempDir()
			for relative, content := range testCase.files {
				path := filepath.Join(root, relative)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatalf("mkdir fixture: %v", err)
				}
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatalf("write fixture: %v", err)
				}
			}
			code, _, stderr := runRefresh(t, fake, defaultDownloadLimits(), "--root", root)
			if code == 0 || stderr == "" {
				t.Fatalf("run() = (%d, %q), want fixture error", code, stderr)
			}
		})
	}
}

func TestReadPinsAndPlanUpdateErrors(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		moli    string
		obscura string
	}{
		{name: "moli version", moli: "ARG MOLI_SHA256=x\n", obscura: containerfileFixture("OBSCURA", "v1", "b")},
		{name: "moli checksum", moli: "ARG MOLI_VERSION=v1\n", obscura: containerfileFixture("OBSCURA", "v1", "b")},
		{name: "obscura version", moli: containerfileFixture("MOLI", "v1", "a"), obscura: "ARG OBSCURA_SHA256=x\n"},
		{name: "obscura checksum", moli: containerfileFixture("MOLI", "v1", "a"), obscura: "ARG OBSCURA_VERSION=v1\n"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := readCurrentPins([]byte(testCase.moli), []byte(testCase.obscura)); err == nil {
				t.Fatal("readCurrentPins() error = nil, want error")
			}
		})
	}
	if _, err := parseArgDefault("ARG X=\n", "X"); err == nil {
		t.Fatal("parseArgDefault(empty) error = nil, want error")
	}
	if _, err := parseArgDefault("ARG X=\nARG X=\n", "X"); err == nil {
		t.Fatal("parseArgDefault(duplicate) error = nil, want error")
	}

	validFiles, err := readRepoFiles(writeReadableFixture(t))
	if err != nil {
		t.Fatalf("readRepoFiles() error = %v", err)
	}
	current := currentPins{
		moliVersion: testOldMoliVersion, moliSHA256: testOldMoliSHA,
		obscuraVersion: testOldObscuraVersion, obscuraSHA256: testOldObscuraSHA,
	}
	next := enginePins{
		moliVersion: testNewMoliVersion, moliSHA256: testNewMoliSHA,
		obscuraVersion: testNewObscuraVersion, obscuraSHA256: testNewObscuraSHA,
	}
	for _, testCase := range []struct {
		name  string
		files repoFiles
	}{
		{name: "moli", files: repoFiles{moli: []byte("bad"), obscura: validFiles.obscura, notices: validFiles.notices}},
		{name: "obscura", files: repoFiles{moli: validFiles.moli, obscura: []byte("bad"), notices: validFiles.notices}},
		{name: "notices", files: repoFiles{moli: validFiles.moli, obscura: validFiles.obscura, notices: []byte("bad")}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if _, _, err := planFileUpdates(testCase.files, current, next, moliRepoURL, obscuraRepoURL); err == nil {
				t.Fatal("planFileUpdates() error = nil, want error")
			}
		})
	}
}

func writeReadableFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFixtureRepo(t, root, fixturePinsForTest())
	return root
}

func TestUpdateNoticesWithoutTrailingSectionOrNewline(t *testing.T) {
	notices := "## Moli\n- Release pinned: `" + testOldMoliVersion + "`\n" +
		"- Archive SHA-256: `" + testOldMoliSHA + "`\n" +
		"## Obscura\n- Release pinned: `" + testOldObscuraVersion + "`\n" +
		"- Archive SHA-256: `" + testOldObscuraSHA + "`"
	updated, err := updateNotices(
		notices, testNewMoliVersion, testNewMoliSHA, testNewObscuraVersion, testNewObscuraSHA,
	)
	if err != nil {
		t.Fatalf("updateNotices(no trailing section) error = %v", err)
	}
	if strings.Contains(updated, testOldMoliVersion) || !strings.Contains(updated, testNewObscuraVersion) {
		t.Fatalf("updateNotices() = %q", updated)
	}
	badLines := strings.SplitAfter(
		"## Moli\n- Release pinned: `v1`\n## Obscura\n- Release pinned: `v2`\n", "\n",
	)
	if err := updateNoticeSection(badLines, "Moli", testNewMoliVersion, testNewMoliSHA); err == nil {
		t.Fatal("updateNoticeSection(missing checksum field) error = nil, want error")
	}
}

func TestApplyUpdatesRollbackAndStagingErrors(t *testing.T) {
	if err := applyUpdates(nil); err != nil {
		t.Fatalf("applyUpdates(nil) error = %v", err)
	}
	root := t.TempDir()
	first := filepath.Join(root, "first.txt")
	second := filepath.Join(root, "second.txt")
	if err := os.WriteFile(first, []byte("old-first"), 0o600); err != nil {
		t.Fatalf("write first: %v", err)
	}
	if err := os.WriteFile(second, []byte("old-second"), 0o600); err != nil {
		t.Fatalf("write second: %v", err)
	}
	staged := []stagedUpdate{{
		update: fileUpdate{path: first, content: []byte("new"), mode: 0o600},
		old:    []byte("old-first"),
	}}
	if err := rollbackStaged(staged); err != nil {
		t.Fatalf("rollbackStaged() error = %v", err)
	}
	if got := readFixtureFile(t, root, "first.txt"); got != "old-first" {
		t.Fatalf("first after rollback = %q", got)
	}
	missingParent := filepath.Join(root, "missing", "file.txt")
	if err := rollbackStaged([]stagedUpdate{{
		update: fileUpdate{path: missingParent, mode: 0o600},
		old:    []byte("old"),
	}}); err == nil {
		t.Fatal("rollbackStaged(missing parent) error = nil, want error")
	}
	if _, err := stageUpdates([]fileUpdate{{path: missingParent, content: []byte("x"), mode: 0o600}}); err == nil {
		t.Fatal("stageUpdates(missing target) error = nil, want error")
	}
	newFile := filepath.Join(root, "new.txt")
	if _, err := stageUpdates([]fileUpdate{{
		path: newFile, content: []byte("x"), mode: 0o600,
	}}); err == nil {
		t.Fatal("stageUpdates(missing target to read) error = nil, want error")
	}
	if err := os.WriteFile(newFile, []byte("old"), 0o600); err != nil {
		t.Fatalf("write new file: %v", err)
	}
	if err := applyUpdates([]fileUpdate{{
		path: filepath.Join(root, "absent-dir", "file.txt"), content: []byte("x"), mode: 0o600,
	}}); err == nil {
		t.Fatal("applyUpdates(missing parent) error = nil, want error")
	}

	calls := 0
	rename := func(oldPath, newPath string) error {
		calls++
		if calls == 2 {
			return errors.New("rename denied")
		}
		return os.Rename(oldPath, newPath)
	}
	if err := applyUpdatesWithRename([]fileUpdate{
		{path: first, content: []byte("new-first"), mode: 0o600},
		{path: second, content: []byte("new-second"), mode: 0o600},
	}, rename); err == nil {
		t.Fatal("applyUpdatesWithRename() error = nil, want error")
	}
	if got := readFixtureFile(t, root, "first.txt"); got != "old-first" {
		t.Fatalf("first after failed rename = %q, want old-first", got)
	}
	if got := readFixtureFile(t, root, "second.txt"); got != "old-second" {
		t.Fatalf("second after failed rename = %q, want old-second", got)
	}
}

func TestFetchBytesAndChecksumErrorBranches(t *testing.T) {
	if _, err := fetchBytes(context.Background(), nil, "://bad", 10); err == nil {
		t.Fatal("fetchBytes(bad URL) error = nil, want error")
	}
	client := doerFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode:    http.StatusOK,
			Status:        "200 OK",
			Body:          failingReader{},
			Header:        http.Header{},
			ContentLength: -1,
		}, nil
	})
	if _, err := fetchBytes(context.Background(), client, moliAPIURL, 10); err == nil {
		t.Fatal("fetchBytes(read error) error = nil, want error")
	}

	archive := makeArchive(t, "asset.tar.gz", []byte("binary"))
	release := releaseInfo{
		Version: testNewObscuraVersion, ArchiveName: obscuraArchiveName,
		ArchiveURL:   downloadURL(obscuraRepoURL, testNewObscuraVersion, obscuraArchiveName),
		ChecksumsURL: downloadURL(obscuraRepoURL, testNewObscuraVersion, obscuraChecksumsName),
	}
	for _, testCase := range []struct {
		name      string
		checksums fakeResponse
	}{
		{name: "checksums status", checksums: fakeResponse{status: http.StatusNotFound}},
		{name: "checksums malformed", checksums: fakeResponse{body: []byte("bad")}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fake := newFakeGitHub()
			fake.set(release.ArchiveURL, fakeResponse{body: archive})
			fake.set(release.ChecksumsURL, testCase.checksums)
			if _, err := resolveChecksum(
				context.Background(), testHTTPClient(fake), obscuraSpec, release,
				defaultDownloadLimits(),
			); err == nil {
				t.Fatal("resolveChecksum() error = nil, want error")
			}
		})
	}
	fake := newFakeGitHub()
	fake.set(release.ArchiveURL, fakeResponse{status: http.StatusNotFound})
	if _, err := resolveChecksum(
		context.Background(), testHTTPClient(fake), obscuraSpec, release,
		defaultDownloadLimits(),
	); err == nil {
		t.Fatal("resolveChecksum(archive error) error = nil, want error")
	}
}

func TestValidateTarGzCorruptTrailer(t *testing.T) {
	archive := makeArchive(t, "asset.tar.gz", []byte("binary"))
	corrupt := append([]byte(nil), archive...)
	corrupt[len(corrupt)-1] ^= 0xff
	if err := validateTarGz(corrupt); err == nil {
		t.Fatal("validateTarGz(corrupt trailer) error = nil, want error")
	}
}

func TestRunRejectsAssetDownloadURLMismatchWithoutWrites(t *testing.T) {
	moliArchive := makeArchive(t, "moli", []byte("moli"))
	obscuraArchive := makeArchive(t, "obscura", []byte("obscura"))
	root := t.TempDir()
	writeFixtureRepo(t, root, fixturePinsForTest())
	before := snapshotFixture(t, root)
	fake := newFakeGitHub()
	fake.set(moliAPIURL, fakeResponse{body: releaseMetadata(t, testNewMoliVersion, false, false,
		map[string]any{
			"name":                 moliArchiveName,
			"size":                 len(moliArchive),
			"browser_download_url": "https://evil.example/" + moliArchiveName,
		})})
	addValidRelease(
		t, fake, obscuraAPIURL, obscuraRepoURL, testNewObscuraVersion, obscuraArchiveName,
		obscuraArchive, true,
	)
	code, _, stderr := runRefresh(t, fake, defaultDownloadLimits(), "--root", root)
	if code == 0 || !strings.Contains(stderr, "download URL") {
		t.Fatalf("run() = (%d, %q), want download URL error", code, stderr)
	}
	assertFixtureUnchanged(t, root, before)
}
