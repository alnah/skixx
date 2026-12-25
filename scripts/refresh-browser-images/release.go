package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

const (
	moliAPIURL           = "https://api.github.com/repos/lexmount/moli/releases/latest"
	obscuraAPIURL        = "https://api.github.com/repos/h4ckf0r0day/obscura/releases/latest"
	moliRepoURL          = "https://github.com/lexmount/moli"
	obscuraRepoURL       = "https://github.com/h4ckf0r0day/obscura"
	moliArchiveName      = "moli-x86_64-unknown-linux-gnu.tar.gz"
	obscuraArchiveName   = "obscura-x86_64-linux-stealth.tar.gz"
	obscuraChecksumsName = "SHA256SUMS"
	obscuraChecksums     = obscuraChecksumsName

	maxMetadataBytes = 1 << 20
	maxChecksumBytes = 1 << 20
	maxArchiveBytes  = 256 << 20
	maxTagLength     = 64
)

var (
	releaseTagPattern = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	checksumPattern   = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
)

type downloadLimits struct {
	metadataBytes int64
	checksumBytes int64
	archiveBytes  int64
}

func defaultDownloadLimits() downloadLimits {
	return downloadLimits{
		metadataBytes: maxMetadataBytes,
		checksumBytes: maxChecksumBytes,
		archiveBytes:  maxArchiveBytes,
	}
}

type engineSpec struct {
	name          string
	apiURL        string
	repoURL       string
	archiveName   string
	checksumsName string
	versionArg    string
	checksumArg   string
}

var (
	moliSpec = engineSpec{
		name:        "moli",
		apiURL:      moliAPIURL,
		repoURL:     moliRepoURL,
		archiveName: moliArchiveName,
		versionArg:  "MOLI_VERSION",
		checksumArg: "MOLI_SHA256",
	}
	obscuraSpec = engineSpec{
		name:          "obscura",
		apiURL:        obscuraAPIURL,
		repoURL:       obscuraRepoURL,
		archiveName:   obscuraArchiveName,
		checksumsName: obscuraChecksumsName,
		versionArg:    "OBSCURA_VERSION",
		checksumArg:   "OBSCURA_SHA256",
	}
)

type githubRelease struct {
	TagName    string        `json:"tag_name"`
	Draft      bool          `json:"draft"`
	Prerelease bool          `json:"prerelease"`
	Assets     []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type releaseInfo struct {
	Version      string
	ArchiveName  string
	ArchiveURL   string
	ChecksumsURL string
	ReleaseURL   string
}

func fetchLatestRelease(
	ctx context.Context,
	client httpDoer,
	spec engineSpec,
	limits downloadLimits,
) (releaseInfo, error) {
	body, err := fetchBytes(ctx, client, spec.apiURL, limits.metadataBytes)
	if err != nil {
		return releaseInfo{}, fmt.Errorf("fetch %s release metadata: %w", spec.name, err)
	}
	var payload githubRelease
	if err := json.Unmarshal(body, &payload); err != nil {
		return releaseInfo{}, fmt.Errorf("decode release metadata for %s: %w", spec.name, err)
	}
	if payload.Draft || payload.Prerelease {
		return releaseInfo{}, fmt.Errorf(
			"release %s for %s is not a stable release",
			payload.TagName,
			spec.name,
		)
	}
	if len(payload.TagName) > maxTagLength || !releaseTagPattern.MatchString(payload.TagName) {
		return releaseInfo{}, fmt.Errorf("invalid release tag %q for %s", payload.TagName, spec.name)
	}
	expectedArchiveURL := spec.repoURL + "/releases/download/" +
		payload.TagName + "/" + spec.archiveName
	assetFound := false
	for _, asset := range payload.Assets {
		if asset.Name != spec.archiveName {
			continue
		}
		assetFound = true
		if asset.BrowserDownloadURL != "" && asset.BrowserDownloadURL != expectedArchiveURL {
			return releaseInfo{}, fmt.Errorf(
				"asset %s download URL %q does not match fixed endpoint %q",
				asset.Name,
				asset.BrowserDownloadURL,
				expectedArchiveURL,
			)
		}
		if asset.Size > 0 && asset.Size >= limits.archiveBytes {
			return releaseInfo{}, fmt.Errorf(
				"asset %s size %d exceeds limit %d",
				asset.Name,
				asset.Size,
				limits.archiveBytes,
			)
		}
		break
	}
	if !assetFound {
		return releaseInfo{}, fmt.Errorf(
			"release %s has no asset %s for %s",
			payload.TagName,
			spec.archiveName,
			spec.name,
		)
	}
	downloadBase := spec.repoURL + "/releases/download/" + payload.TagName + "/"
	info := releaseInfo{
		Version:     payload.TagName,
		ArchiveName: spec.archiveName,
		ArchiveURL:  expectedArchiveURL,
		ReleaseURL:  spec.repoURL + "/releases/tag/" + payload.TagName,
	}
	if spec.checksumsName != "" {
		info.ChecksumsURL = downloadBase + spec.checksumsName
	}
	return info, nil
}

func resolveChecksum(
	ctx context.Context,
	client httpDoer,
	spec engineSpec,
	release releaseInfo,
	limits downloadLimits,
) (string, error) {
	archive, err := fetchBytes(ctx, client, release.ArchiveURL, limits.archiveBytes)
	if err != nil {
		return "", fmt.Errorf("download %s archive: %w", spec.name, err)
	}
	if validationErr := validateTarGz(archive); validationErr != nil {
		return "", fmt.Errorf("%s archive is malformed: %w", spec.name, validationErr)
	}
	digest := sha256Hex(archive)
	if spec.checksumsName == "" {
		return digest, nil
	}
	checksums, err := fetchBytes(ctx, client, release.ChecksumsURL, limits.checksumBytes)
	if err != nil {
		return "", fmt.Errorf("download %s checksums: %w", spec.name, err)
	}
	published, err := parseChecksums(checksums, release.ArchiveName)
	if err != nil {
		return "", fmt.Errorf("validate %s checksums: %w", spec.name, err)
	}
	if !strings.EqualFold(digest, published) {
		return "", fmt.Errorf(
			"%s archive checksum mismatch: computed %s, published %s",
			spec.name,
			digest,
			published,
		)
	}
	return digest, nil
}

func fetchBytes(
	ctx context.Context,
	client httpDoer,
	url string,
	maxBytes int64,
) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "skixx-refresh-browser-images")
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: unexpected status %s", url, response.Status)
	}
	if response.ContentLength > maxBytes {
		return nil, fmt.Errorf(
			"GET %s: exceeds limit %d: content length %d",
			url,
			maxBytes,
			response.ContentLength,
		)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", url, err)
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("GET %s: exceeds limit %d bytes", url, maxBytes)
	}
	if len(body) == 0 {
		return nil, fmt.Errorf("GET %s: empty response", url)
	}
	if response.ContentLength >= 0 && int64(len(body)) != response.ContentLength {
		return nil, fmt.Errorf(
			"GET %s: truncated response: got %d of %d bytes",
			url,
			len(body),
			response.ContentLength,
		)
	}
	return body, nil
}

func validateTarGz(data []byte) error {
	gzipReader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("invalid gzip archive: %w", err)
	}
	defer func() { _ = gzipReader.Close() }()
	tarReader := tar.NewReader(gzipReader)
	entries := 0
	for {
		_, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("invalid tar archive: %w", err)
		}
		entries++
	}
	if entries == 0 {
		return errors.New("tar archive contains no entries")
	}
	// Archive bytes are bounded before decompression; drain to validate the gzip trailer.
	//nolint:gosec // Bounded archive size prevents decompression bombs.
	if _, err := io.Copy(io.Discard, gzipReader); err != nil {
		return fmt.Errorf("invalid gzip archive: %w", err)
	}
	return nil
}

func parseChecksums(data []byte, assetName string) (string, error) {
	found := ""
	for index, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 || !checksumPattern.MatchString(fields[0]) {
			return "", fmt.Errorf("malformed SHA256SUMS line %d", index+1)
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name != assetName {
			continue
		}
		if found != "" {
			return "", fmt.Errorf("duplicate SHA256SUMS entry for %s", assetName)
		}
		found = strings.ToLower(fields[0])
	}
	if found == "" {
		return "", fmt.Errorf("SHA256SUMS has no entry for %s", assetName)
	}
	return found, nil
}

func sha256Hex(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}
