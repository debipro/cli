package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func serveSkills(t *testing.T, files map[string]string) {
	t.Helper()
	archive := testTarball(t, "skills-main", files)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive)
	}))
	t.Cleanup(srv.Close)

	original := skillsArchiveURL
	skillsArchiveURL = srv.URL
	t.Cleanup(func() { skillsArchiveURL = original })
}

func TestSkillsInstallCopiesSkillsForDefaultAgents(t *testing.T) {
	serveSkills(t, map[string]string{
		"README.md":                                   "repo readme",
		"skills/debi-integration/SKILL.md":            "---\nname: debi-integration\n---\n",
		"skills/debi-integration/references/notes.md": "notes",
		"skills/not-a-skill/README.md":                "no SKILL.md here",
	})
	project := t.TempDir()
	t.Chdir(project)

	out, err := runCLI(t, "skills", "install")
	if err != nil {
		t.Fatal(err)
	}

	for _, dir := range []string{".agents/skills", ".claude/skills"} {
		if _, err := os.Stat(filepath.Join(project, dir, "debi-integration", "references", "notes.md")); err != nil {
			t.Errorf("%s: %v", dir, err)
		}
		if _, err := os.Stat(filepath.Join(project, dir, "not-a-skill")); !os.IsNotExist(err) {
			t.Errorf("%s: installed a folder without SKILL.md", dir)
		}
	}
	if _, err := os.Stat(filepath.Join(project, ".cursor")); !os.IsNotExist(err) {
		t.Error("installed for cursor without --agent cursor")
	}
	if _, err := os.Stat(filepath.Join(project, "README.md")); !os.IsNotExist(err) {
		t.Error("copied files from outside skills/")
	}
	if !strings.Contains(out, "Installed debi-integration") {
		t.Errorf("output: %q", out)
	}
}

func TestSkillsInstallReplacesOldCopiesAndKeepsOtherSkills(t *testing.T) {
	serveSkills(t, map[string]string{"skills/debi-integration/SKILL.md": "new"})
	project := t.TempDir()
	t.Chdir(project)

	skills := filepath.Join(project, ".cursor", "skills")
	stale := filepath.Join(skills, "debi-integration", "stale.md")
	mine := filepath.Join(skills, "my-own-skill", "SKILL.md")
	for _, f := range []string{stale, mine} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := runCLI(t, "skills", "install", "--agent", "cursor"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("stale file from the previous version was kept")
	}
	body, err := os.ReadFile(filepath.Join(skills, "debi-integration", "SKILL.md"))
	if err != nil || string(body) != "new" {
		t.Errorf("SKILL.md = %q, %v", body, err)
	}
	if _, err := os.Stat(mine); err != nil {
		t.Errorf("removed an unrelated skill: %v", err)
	}
}

func TestSkillsInstallRejectsUnknownAgent(t *testing.T) {
	serveSkills(t, map[string]string{"skills/debi-integration/SKILL.md": "x"})
	t.Chdir(t.TempDir())

	if _, err := runCLI(t, "skills", "install", "--agent", "vim"); err == nil || !strings.Contains(err.Error(), "unknown agent") {
		t.Fatalf("expected unknown agent error, got %v", err)
	}
}
