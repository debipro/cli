package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/debipro/cli/pkg/repo"
)

// Overridden in tests.
var skillsArchiveURL = "https://codeload.github.com/debipro/skills/tar.gz/refs/heads/main"

const skillsRepoURL = "https://github.com/debipro/skills"

// skillsDirs maps each --agent value to the folder that agent reads skills
// from, relative to the project (or the home directory with --global).
var skillsDirs = map[string]string{
	"agents": filepath.Join(".agents", "skills"),
	"claude": filepath.Join(".claude", "skills"),
	"cursor": filepath.Join(".cursor", "skills"),
}

func (a *App) skillsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skills",
		Short: "Install Debi's skills for AI coding agents",
		Long: "Skills teach AI coding agents (Cursor, Claude Code, Codex...) how to build\n" +
			"with Debi: which example to start from, the rules every integration\n" +
			"follows and how to test it. Source: " + skillsRepoURL + ".",
	}
	cmd.AddCommand(a.skillsInstallCmd())
	return cmd
}

func (a *App) skillsInstallCmd() *cobra.Command {
	var (
		agents []string
		global bool
	)

	cmd := &cobra.Command{
		Use:   "install",
		Short: "Install or update Debi's skills in this project",
		Long: "Downloads the latest skills from " + skillsRepoURL + " and copies each one\n" +
			"into the skills folder of the selected agents, replacing older copies:\n\n" +
			"  agents  .agents/skills  (Codex, Cursor, and other agents that read it)\n" +
			"  claude  .claude/skills  (Claude Code)\n" +
			"  cursor  .cursor/skills  (Cursor)\n\n" +
			"With --global, the folders are created in your home directory instead.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			base := "."
			if global {
				home, err := os.UserHomeDir()
				if err != nil {
					return err
				}
				base = home
			}
			var targets []string
			for _, agent := range agents {
				dir, ok := skillsDirs[agent]
				if !ok {
					return fmt.Errorf("unknown agent %q (use agents, claude or cursor)", agent)
				}
				targets = append(targets, filepath.Join(base, dir))
			}

			staging, err := os.MkdirTemp("", "debi-skills-")
			if err != nil {
				return err
			}
			defer func() { _ = os.RemoveAll(staging) }()

			if _, err := repo.DownloadTarGz(withContext(), skillsArchiveURL, "skills", staging); err != nil {
				return err
			}
			names, err := skillNames(staging)
			if err != nil {
				return err
			}
			if len(names) == 0 {
				return fmt.Errorf("no skills found in %s", skillsRepoURL)
			}

			for _, target := range targets {
				for _, name := range names {
					dest := filepath.Join(target, name)
					if err := os.RemoveAll(dest); err != nil {
						return err
					}
					if err := os.MkdirAll(target, 0o755); err != nil {
						return err
					}
					if err := os.CopyFS(dest, os.DirFS(filepath.Join(staging, name))); err != nil {
						return err
					}
				}
				fmt.Fprintf(cmd.OutOrStdout(), "Installed %s in %s\n", strings.Join(names, ", "), target)
			}
			fmt.Fprintln(cmd.OutOrStdout(), "\nAsk your agent for what you want to build with Debi; run this again to update.")
			return nil
		},
	}

	cmd.Flags().StringSliceVar(&agents, "agent", []string{"agents", "claude"}, "agents to install for: agents, claude, cursor")
	cmd.Flags().BoolVar(&global, "global", false, "install in your home directory instead of the current project")
	return cmd
}

// skillNames returns the folders under dir that contain a SKILL.md.
func skillNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "SKILL.md")); err == nil {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}
