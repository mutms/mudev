package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/mutms/mudev/go/internal/workspace"
)

// newCloneCmd builds `mudev clone <recipe> <directory>`.
func newCloneCmd(s *settings) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "clone <recipe> <directory>",
		Short: "Assemble a Moodle code tree from a recipe into a directory",
		Long: "Assemble a Moodle code tree from a recipe into <directory>. Use . for the\n" +
			"current directory.\n\n" +
			"<recipe> is either a recipe file (a path ending in .yaml/.yml, handy for an\n" +
			"ad-hoc private recipe) or a catalogue identifier vendor/stream/version, e.g.\n" +
			"mutms/release/5.2.2.01, resolved in the recipes directory.\n\n" +
			"Moodle core is checked out into that directory and each plugin becomes its own\n" +
			"git checkout at its path inside the tree. A <directory> that does not exist is\n" +
			"created, like `git clone` does; an existing one keeps its owner and permissions.\n\n" +
			"The run is idempotent: every step records itself in .mudev.json as it goes and\n" +
			"skips what is already in place, so an interrupted clone is resumed, and a\n" +
			"recipe that has gained a plugin is caught up, by running the command again.",
		// The directory is required: a forgotten one used to fill the current
		// directory, often /srv/projects itself.
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				return fmt.Errorf("missing <directory>; use . for the current directory: mudev clone %s .", args[0])
			}

			return cobra.ExactArgs(2)(cmd, args)
		},

		RunE: func(cmd *cobra.Command, args []string) error {
			return workspace.Clone(cmd.Context(), workspace.Options{
				Config:     s.cfg,
				Recipe:     args[0],
				Root:       args[1],
				CreateRoot: true,
				Out:        cmd.OutOrStdout(),
			})
		},
	}

	return cmd
}
