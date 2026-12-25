package browser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSetDownloadDirAndContainerConfiguration(t *testing.T) {
	worker := &moliConnection{}
	worker.SetDownloadDir("/host/downloads", "/container/downloads")
	if worker.downloadHostDir != "/host/downloads" || worker.downloadContainerDir != "/container/downloads" {
		t.Fatalf("download dirs = %q %q", worker.downloadHostDir, worker.downloadContainerDir)
	}
	worker.SetDownloadDir("", "")
	if worker.downloadHostDir != "" || worker.downloadContainerDir != "" {
		t.Fatal("empty download dirs not cleared")
	}

	service := &PersistentService{isolation: IsolationContainer}
	service.configureConnectionDownloads(worker, "/profile/chrome-data")
	if worker.downloadHostDir != filepath.Join("/profile", "downloads") ||
		worker.downloadContainerDir != "/home/skixx/downloads" {
		t.Fatalf("service download dirs = %q %q", worker.downloadHostDir, worker.downloadContainerDir)
	}
	hostWorker := &moliConnection{}
	host := &PersistentService{isolation: IsolationHost}
	host.configureConnectionDownloads(hostWorker, "/profile/chrome-data")
	if hostWorker.downloadHostDir != "" {
		t.Fatal("host isolation configured a container download dir")
	}
}

func TestPrepareLaunchDirectories(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "profile", "chrome-data")
	downloads, err := prepareLaunchDirectories(dataDir)
	if err != nil {
		t.Fatalf("prepareLaunchDirectories() error = %v", err)
	}
	if downloads != filepath.Join(root, "profile", "downloads") {
		t.Fatalf("download directory = %q", downloads)
	}
	if _, err := prepareLaunchDirectories(filepath.Join(root, "blocked", "chrome-data")); err != nil {
		t.Fatalf("prepareLaunchDirectories(empty root) error = %v", err)
	}
}

func TestSetDownloadDirIgnoresNilConnection(t *testing.T) {
	var connection *moliConnection
	connection.SetDownloadDir("a", "b")
	(&PersistentService{isolation: IsolationContainer}).configureConnectionDownloads(nil, "")
}

func TestDownloadDirectoryHelpers(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "first.txt"), []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeDownloadFiles(dir); err != nil {
		t.Fatalf("removeDownloadFiles() error = %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("download directory after clear = %#v, %v", entries, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "second.txt"), []byte("second"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	download, err := waitForDownloadFile(ctx, dir, "a.save", time.Second)
	if err != nil {
		t.Fatalf("waitForDownloadFile() error = %v", err)
	}
	data, ok := download.Bytes.([]byte)
	if !ok || string(data) != "second" {
		t.Fatalf("download bytes = %#v", download.Bytes)
	}
}

func TestWaitForDownloadFileHonorsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := waitForDownloadFile(ctx, t.TempDir(), "a.save", time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("waitForDownloadFile(canceled) error = %v", err)
	}
	if errors.Is(err, ErrDownloadTimeout) {
		t.Fatalf("waitForDownloadFile(canceled) error = %v, want no ErrDownloadTimeout", err)
	}
}

func TestDownloadErrorPaths(t *testing.T) {
	worker := &moliConnection{
		pages:    make(map[string]*moliPage),
		sessions: map[string]*moliSession{"\x00": {active: -1}},
	}
	if _, err := worker.Download(context.Background(), DownloadRequest{}); err == nil {
		t.Fatal("Download(no page) error = nil")
	}
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := readDownloadFile(missing); err == nil {
		t.Fatal("readDownloadFile(missing) error = nil")
	}
	if err := removeDownloadFiles(missing); err == nil {
		t.Fatal("removeDownloadFiles(missing) error = nil")
	}
	if _, err := waitForDownloadFile(context.Background(), missing, "a.save", time.Second); err == nil {
		t.Fatal("waitForDownloadFile(missing) error = nil")
	}
}

func TestRemoveDownloadFilesSkipsNestedDirectories(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := removeDownloadFiles(dir); err != nil {
		t.Fatalf("removeDownloadFiles(nested) error = %v", err)
	}
}

func TestPrepareLaunchDirectoriesReportsFileBlockers(t *testing.T) {
	root := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(root, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareLaunchDirectories(filepath.Join(root, "chrome-data")); err == nil {
		t.Fatal("prepareLaunchDirectories(file blocker) error = nil")
	}
}

func TestPrepareLaunchDirectoriesReportsDownloadBlockers(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "profile", "chrome-data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "profile", "downloads"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareLaunchDirectories(dataDir); err == nil {
		t.Fatal("prepareLaunchDirectories(download blocker) error = nil")
	}
}

func TestWaitForDownloadFileIgnoresIncompleteDownloads(t *testing.T) {
	for _, suffix := range []string{".crdownload", ".part"} {
		t.Run(suffix, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "report.pdf"+suffix), []byte("partial"), 0o600); err != nil {
				t.Fatal(err)
			}
			go func() {
				time.Sleep(30 * time.Millisecond)
				_ = os.WriteFile(filepath.Join(dir, "report.pdf"), []byte("complete"), 0o600)
			}()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			download, err := waitForDownloadFile(ctx, dir, "a.save", time.Second)
			if err != nil {
				t.Fatalf("waitForDownloadFile(%s) error = %v", suffix, err)
			}
			data, ok := download.Bytes.([]byte)
			if !ok || string(data) != "complete" {
				t.Fatalf("download bytes = %#v, want final file", download.Bytes)
			}
		})
	}
}
