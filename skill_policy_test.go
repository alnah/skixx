package skixx_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const skillsDir = ".agents/skills"

func TestSkillsFollowCatalogContract(t *testing.T) {
	entries, err := os.ReadDir(skillsDir)
	if err != nil {
		t.Fatalf("read skills dir: %v", err)
	}

	catalogSkills := parseCatalogSkills(t, readPolicyFile(t, ".agents/README.md"))
	skills := map[string]bool{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		skills[name] = true
		validateSkill(t, name, readPolicyFile(t, filepath.Join(skillsDir, name, "SKILL.md")))
		if !catalogSkills[name] {
			t.Errorf("%s/%s: skill missing from .agents/README.md catalog", skillsDir, name)
		}
	}
	if len(skills) == 0 {
		t.Fatal("no skills found")
	}
	for name := range catalogSkills {
		if !skills[name] {
			t.Errorf(".agents/README.md lists missing skill %q", name)
		}
	}
}

func parseCatalogSkills(t *testing.T, catalog string) map[string]bool {
	t.Helper()

	pattern := regexp.MustCompile("(?m)^\\|[^|]*\\|\\s*`([a-z0-9-]+)`\\s*\\|")
	skills := map[string]bool{}
	for _, match := range pattern.FindAllStringSubmatch(catalog, -1) {
		skills[match[1]] = true
	}
	return skills
}

func validateSkill(t *testing.T, name, content string) {
	t.Helper()

	path := filepath.Join(skillsDir, name, "SKILL.md")
	declaredName, description := parseSkillFrontmatter(t, path, content)
	namePattern := regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	if declaredName != name {
		t.Errorf("%s: name %q must match directory %q", path, declaredName, name)
	}
	if len(declaredName) > 64 || !namePattern.MatchString(declaredName) {
		t.Errorf("%s: invalid skill name %q", path, declaredName)
	}
	if description == "" || len(description) > 1024 {
		t.Errorf("%s: description must be 1-1024 characters, got %d", path, len(description))
	}
	if !strings.Contains(description, "Use ") {
		t.Errorf("%s: description must state when to use the skill", path)
	}
	for _, heading := range []string{"## When to use", "## Protocol", "## Checks"} {
		if !strings.Contains(content, heading) {
			t.Errorf("%s: missing %q section", path, heading)
		}
	}
	if strings.Contains(content, "AGENTS.md` principles") || strings.Contains(content, "AGENTS.md principles") {
		t.Errorf("%s: references removed AGENTS.md principles", path)
	}
}

func TestSkillReferencesResolve(t *testing.T) {
	paths := []string{"AGENTS.md", ".agents/README.md", "docs/agents/ai-workflow.md"}
	paths = append(paths, skillFiles(t)...)

	refPattern := regexp.MustCompile(`\.agents/skills/([a-z0-9-]+)/SKILL\.md`)
	seen := 0
	for _, path := range paths {
		content := readPolicyFile(t, path)
		for _, match := range refPattern.FindAllStringSubmatch(content, -1) {
			seen++
			target := filepath.Join(skillsDir, match[1], "SKILL.md")
			if _, err := os.Stat(target); err != nil {
				t.Errorf("%s references missing skill path %q", path, target)
			}
		}
	}
	if seen == 0 {
		t.Fatal("no skill path references found")
	}

	pairs := readPolicyFile(t, "scripts/doc-drift-pairs.txt")
	for line := range strings.SplitSeq(pairs, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		for _, field := range fields {
			if strings.HasPrefix(field, "#") {
				continue
			}
			if _, err := os.Stat(field); err != nil {
				t.Errorf("doc drift pair path %q does not exist", field)
			}
		}
	}
}

func TestSkillCommandsExist(t *testing.T) {
	makefile := readPolicyFile(t, "Makefile")
	targets := map[string]bool{}
	for _, match := range regexp.MustCompile(`(?m)^([a-zA-Z0-9_-]+):`).FindAllStringSubmatch(makefile, -1) {
		targets[match[1]] = true
	}

	makePattern := regexp.MustCompile(`\bmake\s+([a-z][a-z0-9-]*)`)
	scriptPattern := regexp.MustCompile(`go run (\./scripts/[a-z0-9-]+)`)
	for _, path := range skillFiles(t) {
		content := readPolicyFile(t, path)
		for _, match := range makePattern.FindAllStringSubmatch(content, -1) {
			if !targets[match[1]] {
				t.Errorf("%s references missing make target %q", path, match[1])
			}
		}
		for _, match := range scriptPattern.FindAllStringSubmatch(content, -1) {
			if _, err := os.Stat(match[1]); err != nil {
				t.Errorf("%s references missing script %q", path, match[1])
			}
		}
	}
}

func parseSkillFrontmatter(t *testing.T, path, content string) (string, string) {
	t.Helper()

	content = strings.ReplaceAll(content, "\r\n", "\n")
	if !strings.HasPrefix(content, "---\n") {
		t.Fatalf("%s: missing YAML frontmatter", path)
	}
	rest := content[len("---\n"):]
	before, _, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		t.Fatalf("%s: unterminated YAML frontmatter", path)
	}

	var name, description string
	lines := strings.Split(before, "\n")
	for index, line := range lines {
		if value, ok := strings.CutPrefix(line, "name:"); ok {
			name = strings.TrimSpace(value)
		}
		value, ok := strings.CutPrefix(line, "description:")
		if !ok {
			continue
		}
		description = strings.TrimSpace(value)
		if description != "" && description != ">" && description != "|" {
			continue
		}
		var parts []string
		for _, next := range lines[index+1:] {
			if !strings.HasPrefix(next, " ") && !strings.HasPrefix(next, "\t") {
				break
			}
			parts = append(parts, strings.TrimSpace(next))
		}
		description = strings.Join(parts, " ")
	}
	return name, description
}

func skillFiles(t *testing.T) []string {
	t.Helper()

	entries, err := os.ReadDir(skillsDir)
	if err != nil {
		t.Fatalf("read skills dir: %v", err)
	}
	var paths []string
	for _, entry := range entries {
		if entry.IsDir() {
			paths = append(paths, filepath.Join(skillsDir, entry.Name(), "SKILL.md"))
		}
	}
	return paths
}
