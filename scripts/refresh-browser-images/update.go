package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type repoFiles struct {
	moliPath    string
	moli        []byte
	moliMode    os.FileMode
	obscuraPath string
	obscura     []byte
	obscuraMode os.FileMode
	noticesPath string
	notices     []byte
	noticesMode os.FileMode
}

type enginePins struct {
	moliVersion    string
	moliSHA256     string
	obscuraVersion string
	obscuraSHA256  string
}

type currentPins struct {
	moliVersion    string
	moliSHA256     string
	obscuraVersion string
	obscuraSHA256  string
}

type fileUpdate struct {
	path    string
	content []byte
	mode    os.FileMode
}

type stagedUpdate struct {
	update   fileUpdate
	tempPath string
	old      []byte
}

func readRepoFiles(root string) (repoFiles, error) {
	moliPath := filepath.Join(root, "docker", "moli.Containerfile")
	obscuraPath := filepath.Join(root, "docker", "obscura.Containerfile")
	noticesPath := filepath.Join(root, "docker", "THIRD_PARTY_NOTICES.md")
	moli, moliMode, err := readRepoFile(moliPath)
	if err != nil {
		return repoFiles{}, err
	}
	obscura, obscuraMode, err := readRepoFile(obscuraPath)
	if err != nil {
		return repoFiles{}, err
	}
	notices, noticesMode, err := readRepoFile(noticesPath)
	if err != nil {
		return repoFiles{}, err
	}
	return repoFiles{
		moliPath: moliPath, moli: moli, moliMode: moliMode,
		obscuraPath: obscuraPath, obscura: obscura, obscuraMode: obscuraMode,
		noticesPath: noticesPath, notices: notices, noticesMode: noticesMode,
	}, nil
}

func readRepoFile(path string) ([]byte, os.FileMode, error) {
	content, err := os.ReadFile(path) //nolint:gosec // Fixed repository files under the selected root.
	if err != nil {
		return nil, 0, fmt.Errorf("read %s: %w", path, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, 0, fmt.Errorf("stat %s: %w", path, err)
	}
	return content, info.Mode().Perm(), nil
}

func readCurrentPins(moli, obscura []byte) (currentPins, error) {
	moliVersion, err := parseArgDefault(string(moli), "MOLI_VERSION")
	if err != nil {
		return currentPins{}, err
	}
	moliSHA256, err := parseArgDefault(string(moli), "MOLI_SHA256")
	if err != nil {
		return currentPins{}, err
	}
	obscuraVersion, err := parseArgDefault(string(obscura), "OBSCURA_VERSION")
	if err != nil {
		return currentPins{}, err
	}
	obscuraSHA256, err := parseArgDefault(string(obscura), "OBSCURA_SHA256")
	if err != nil {
		return currentPins{}, err
	}
	return currentPins{
		moliVersion: moliVersion, moliSHA256: moliSHA256,
		obscuraVersion: obscuraVersion, obscuraSHA256: obscuraSHA256,
	}, nil
}

func parseArgDefault(content, argName string) (string, error) {
	prefix := "ARG " + argName + "="
	count := 0
	value := ""
	for line := range strings.SplitSeq(content, "\n") {
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		count++
		value = strings.TrimPrefix(line, prefix)
	}
	if count != 1 {
		return "", fmt.Errorf("expected one ARG %s default, found %d", argName, count)
	}
	if value == "" {
		return "", fmt.Errorf("ARG %s default is empty", argName)
	}
	return value, nil
}

func updateContainerfile(
	content string,
	spec engineSpec,
	version, checksum string,
) (string, error) {
	updated, err := replaceArgDefault(content, spec.versionArg, version)
	if err != nil {
		return "", err
	}
	return replaceArgDefault(updated, spec.checksumArg, checksum)
}

func replaceArgDefault(content, argName, value string) (string, error) {
	prefix := "ARG " + argName + "="
	lines := strings.SplitAfter(content, "\n")
	count := 0
	for index, line := range lines {
		raw, ending := splitLineEnding(line)
		if !strings.HasPrefix(raw, prefix) {
			continue
		}
		count++
		lines[index] = prefix + value + ending
	}
	if count != 1 {
		return "", fmt.Errorf("expected one ARG %s default, found %d", argName, count)
	}
	return strings.Join(lines, ""), nil
}

func updateNotices(
	content, moliVersion, moliSHA256, obscuraVersion, obscuraSHA256 string,
) (string, error) {
	lines := strings.SplitAfter(content, "\n")
	if err := updateNoticeSection(
		lines, "Moli", moliVersion, moliSHA256,
	); err != nil {
		return "", err
	}
	if err := updateNoticeSection(
		lines, "Obscura", obscuraVersion, obscuraSHA256,
	); err != nil {
		return "", err
	}
	return strings.Join(lines, ""), nil
}

func updateNoticeSection(lines []string, heading, version, checksum string) error {
	start, err := findHeading(lines, heading)
	if err != nil {
		return err
	}
	end := sectionEnd(lines, start)
	section := lines[start:end]
	if err := replaceNoticeField(section, "Release pinned", version); err != nil {
		return fmt.Errorf("%s notices: %w", heading, err)
	}
	if err := replaceNoticeField(section, "Archive SHA-256", checksum); err != nil {
		return fmt.Errorf("%s notices: %w", heading, err)
	}
	return nil
}

func findHeading(lines []string, heading string) (int, error) {
	target := "## " + heading
	index := -1
	count := 0
	for lineIndex, line := range lines {
		if strings.TrimSpace(line) != target {
			continue
		}
		count++
		index = lineIndex
	}
	if count != 1 {
		return 0, fmt.Errorf("expected one notices section %q, found %d", target, count)
	}
	return index, nil
}

func sectionEnd(lines []string, start int) int {
	for index := start + 1; index < len(lines); index++ {
		if strings.HasPrefix(strings.TrimSpace(lines[index]), "## ") {
			return index
		}
	}
	return len(lines)
}

func replaceNoticeField(section []string, label, value string) error {
	prefix := "- " + label + ": `"
	count := 0
	for index, line := range section {
		raw, ending := splitLineEnding(line)
		if !strings.HasPrefix(raw, prefix) || !strings.HasSuffix(raw, "`") {
			continue
		}
		count++
		section[index] = prefix + value + "`" + ending
	}
	if count != 1 {
		return fmt.Errorf("expected one %s field, found %d", label, count)
	}
	return nil
}

func splitLineEnding(line string) (string, string) {
	if before, ok := strings.CutSuffix(line, "\n"); ok {
		return before, "\n"
	}
	return line, ""
}

func planFileUpdates(
	files repoFiles,
	current currentPins,
	next enginePins,
	moliReleaseURL, obscuraReleaseURL string,
) ([]fileUpdate, []engineChange, error) {
	nextMoli, err := updateContainerfile(
		string(files.moli), moliSpec, next.moliVersion, next.moliSHA256,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("update moli.Containerfile: %w", err)
	}
	nextObscura, err := updateContainerfile(
		string(files.obscura), obscuraSpec, next.obscuraVersion, next.obscuraSHA256,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("update obscura.Containerfile: %w", err)
	}
	nextNotices, err := updateNotices(
		string(files.notices),
		next.moliVersion,
		next.moliSHA256,
		next.obscuraVersion,
		next.obscuraSHA256,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("update THIRD_PARTY_NOTICES.md: %w", err)
	}
	updates := make([]fileUpdate, 0, 3)
	if nextMoli != string(files.moli) {
		updates = append(updates, fileUpdate{
			path: files.moliPath, content: []byte(nextMoli), mode: files.moliMode,
		})
	}
	if nextObscura != string(files.obscura) {
		updates = append(updates, fileUpdate{
			path: files.obscuraPath, content: []byte(nextObscura), mode: files.obscuraMode,
		})
	}
	if nextNotices != string(files.notices) {
		updates = append(updates, fileUpdate{
			path: files.noticesPath, content: []byte(nextNotices), mode: files.noticesMode,
		})
	}
	changes := []engineChange{
		{
			spec: moliSpec, oldVersion: current.moliVersion, oldSHA256: current.moliSHA256,
			newVersion: next.moliVersion, newSHA256: next.moliSHA256,
			releaseURL: moliReleaseURL,
		},
		{
			spec: obscuraSpec, oldVersion: current.obscuraVersion,
			oldSHA256: current.obscuraSHA256, newVersion: next.obscuraVersion,
			newSHA256: next.obscuraSHA256, releaseURL: obscuraReleaseURL,
		},
	}
	return updates, changes, nil
}

func applyUpdates(updates []fileUpdate) error {
	return applyUpdatesWithRename(updates, os.Rename)
}

func applyUpdatesWithRename(updates []fileUpdate, rename func(string, string) error) error {
	if len(updates) == 0 {
		return nil
	}
	staged, err := stageUpdates(updates)
	if err != nil {
		return err
	}
	for index, item := range staged {
		if err := rename(item.tempPath, item.update.path); err != nil {
			cleanupStaged(staged)
			rollbackErr := rollbackStaged(staged[:index])
			return errors.Join(
				fmt.Errorf("replace %s: %w", item.update.path, err),
				rollbackErr,
			)
		}
	}
	return nil
}

func stageUpdates(updates []fileUpdate) ([]stagedUpdate, error) {
	staged := make([]stagedUpdate, 0, len(updates))
	for _, update := range updates {
		old, err := os.ReadFile(update.path)
		if err != nil {
			cleanupStaged(staged)
			return nil, fmt.Errorf("read %s before update: %w", update.path, err)
		}
		tempPath, err := writeTempFile(update.path, update.content, update.mode)
		if err != nil {
			cleanupStaged(staged)
			return nil, err
		}
		staged = append(staged, stagedUpdate{update: update, tempPath: tempPath, old: old})
	}
	return staged, nil
}

func cleanupStaged(staged []stagedUpdate) {
	for _, item := range staged {
		_ = os.Remove(item.tempPath)
	}
}

func rollbackStaged(staged []stagedUpdate) error {
	var rollbackErrors []error
	for _, item := range staged {
		if err := writeFileAtomic(item.update.path, item.old, item.update.mode); err != nil {
			rollbackErrors = append(rollbackErrors, err)
		}
	}
	return errors.Join(rollbackErrors...)
}

func writeFileAtomic(path string, content []byte, mode os.FileMode) error {
	tempPath, err := writeTempFile(path, content, mode)
	if err != nil {
		return err
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

func writeTempFile(path string, content []byte, mode os.FileMode) (string, error) {
	file, err := os.CreateTemp(filepath.Dir(path), ".refresh-browser-images-*")
	if err != nil {
		return "", fmt.Errorf("create temp file for %s: %w", path, err)
	}
	tempPath := file.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = file.Close()
			_ = os.Remove(tempPath)
		}
	}()
	if _, err := file.Write(content); err != nil {
		return "", fmt.Errorf("write temp file for %s: %w", path, err)
	}
	if err := file.Chmod(mode); err != nil {
		return "", fmt.Errorf("chmod temp file for %s: %w", path, err)
	}
	if err := file.Sync(); err != nil {
		return "", fmt.Errorf("sync temp file for %s: %w", path, err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("close temp file for %s: %w", path, err)
	}
	cleanup = false
	return tempPath, nil
}
