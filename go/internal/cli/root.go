// Package cli defines the mudev command-line interface (cobra).
package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mutms/mudev/go/internal/config"
	"github.com/mutms/mudev/go/internal/workspace"
)

// settings holds the configuration shared by every subcommand. It starts from
// the built-in defaults, takes the environment next, and finally the
// persistent flags — mudev's precedence chain, applied in that order.
type settings struct {
	cfg config.Config
}

// newRootCmd builds the root command. Subcommands are registered here as they land.
func newRootCmd(version string) *cobra.Command {
	s := &settings{cfg: config.Defaults()}

	cmd := &cobra.Command{
		Use:   "mudev",
		Short: "Manage git checkouts for MuTMS / Moodle plugin development",
		Long: "mudev manages git checkouts for developing MuTMS plugins for Moodle and\n" +
			"assembles Moodle test-site code trees (core + patches + plugins) for CI.\n" +
			"Linux only.",
		SilenceUsage:  true,
		SilenceErrors: true,

		// --version identifies the binary: the stamped version plus the
		// release flavours compiled in, so "unknown flavour" warnings can be
		// checked against the build that printed them.
		Version: version + " (release flavours: " + strings.Join(workspace.KnownFlavours(), ", ") + ")",

		// Resolution happens here so it runs once, after cobra has parsed the
		// flags but before any subcommand does work.
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			return s.resolve(cmd)
		},
	}

	flags := cmd.PersistentFlags()
	flags.String("plugins-dir", config.DefaultPluginsDir, "plugin catalogue directory ("+config.EnvPluginsDir+")")
	flags.String("recipes-dir", config.DefaultRecipesDir, "recipe catalogue directory ("+config.EnvRecipesDir+")")
	flags.String("git-cache-dir", config.DefaultGitCacheDir, "git cache directory, empty disables it ("+config.EnvGitCacheDir+")")

	cmd.AddCommand(newCloneCmd(s))
	cmd.AddCommand(newListCmd(s))
	cmd.AddCommand(newFetchCmd(s))
	cmd.AddCommand(newGitCmd(s))
	cmd.AddCommand(newPullCmd(s))
	cmd.AddCommand(newPushCmd(s))
	cmd.AddCommand(newRecipeCmd(s))
	cmd.AddCommand(newStatusCmd(s))
	cmd.AddCommand(newProductionCmd(s))
	cmd.AddCommand(newReleaseCmd(s))

	return cmd
}

// resolve applies the environment and then any flag the user actually set, so
// an untouched flag never overrides an environment variable.
func (s *settings) resolve(cmd *cobra.Command) error {
	if err := config.ApplyEnv(&s.cfg); err != nil {
		return err
	}

	flags := cmd.Flags()

	if flags.Changed("plugins-dir") {
		value, err := flags.GetString("plugins-dir")
		if err != nil {
			return err
		}

		s.cfg.PluginsDir = value
	}

	if flags.Changed("recipes-dir") {
		value, err := flags.GetString("recipes-dir")
		if err != nil {
			return err
		}

		s.cfg.RecipesDir = value
	}

	if flags.Changed("git-cache-dir") {
		value, err := flags.GetString("git-cache-dir")
		if err != nil {
			return err
		}

		s.cfg.GitCacheDir = value
	}

	return s.cfg.Resolve()
}

// Execute runs the root command and exits non-zero on error. The version is
// stamped into cmd/mudev at build time and passed through for --version.
func Execute(version string) {
	if err := newRootCmd(version).Execute(); err != nil {
		// Writing the error to stderr cannot meaningfully fail here, and we
		// are about to exit non-zero regardless — explicitly discard.
		_, _ = fmt.Fprintln(os.Stderr, "mudev:", err)
		os.Exit(1)
	}
}
