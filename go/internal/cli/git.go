package cli

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/mutms/mudev/go/internal/config"
	"github.com/mutms/mudev/go/internal/workspace"
)

// newGitCmd builds the `mudev git` group: git settings applied to every
// repository under the current directory.
func newGitCmd(s *settings) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "git",
		Short: "Git helpers: the git cache, and settings for every repository below the current directory",
	}

	cmd.AddCommand(newGitCacheCmd(s))
	cmd.AddCommand(newGitSetCmd(s))

	return cmd
}

// newGitSetCmd builds `mudev git set <key> <value>`.
func newGitSetCmd(s *settings) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set a git config value in every repository below the current directory",
		Long: "Set one git config value in every repository in the current directory and below.\n\n" +
			"One key and one value per call, as with `git config set`:\n\n" +
			"  mudev git set user.name \"Your Name\"\n" +
			"  mudev git set user.email you@example.org\n\n" +
			"The value is written to each repository's own .git/config, so it overrides\n" +
			"~/.gitconfig for these repositories only. Repositories are found by searching the\n" +
			"directory tree; .mudev.json is not used. node_modules and vendor are not searched.\n\n" +
			"Nothing is remembered: run the command again after you add a plugin.",
		Args: cobra.ExactArgs(2),

		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := os.Getwd()
			if err != nil {
				return err
			}

			return workspace.GitSet(cmd.Context(), workspace.GitSetOptions{
				Config: s.cfg,
				Root:   root,
				Key:    args[0],
				Value:  args[1],
				Out:    cmd.OutOrStdout(),
			})
		},
	}

	return cmd
}

// newGitCacheCmd builds `mudev git cache [<mirror-url>]`.
func newGitCacheCmd(s *settings) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cache [<mirror-url>]",
		Short: "Create or refresh the git cache that new checkouts borrow objects from",
		Long: "Create or refresh bare repositories of Moodle and of every MuTMS plugin in the\n" +
			"plugin catalogue, in the git cache directory (default " + config.DefaultGitCacheDir + ").\n\n" +
			"Every new checkout made by clone or recipe add borrows objects from the cache, so\n" +
			"it downloads only what the cache does not have. Moodle core always uses the\n" +
			"Moodle cache, also when it comes from a MuTMS repository.\n\n" +
			"Repositories are cloned from " + workspace.DefaultCacheSource + ", or from a mirror with the\n" +
			"same owner/repository names:\n\n" +
			"  mudev git cache\n" +
			"  mudev git cache https://git.example.org/\n" +
			"  mudev git cache git@git.example.org\n\n" +
			"Run it again to fetch new commits. Nothing is ever deleted from the cache:\n" +
			"workspaces depend on it.",
		Args: cobra.MaximumNArgs(1),

		RunE: func(cmd *cobra.Command, args []string) error {
			source := ""
			if len(args) == 1 {
				source = args[0]
			}

			return workspace.Cache(cmd.Context(), workspace.CacheOptions{
				Config: s.cfg,
				Source: source,
				Out:    cmd.OutOrStdout(),
			})
		},
	}

	return cmd
}
