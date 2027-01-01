package cli

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/mutms/mudev/go/internal/workspace"
)

// newReleaseCmd builds the `mudev release` group: preparing a release of the
// workspace's release-managed plugins.
func newReleaseCmd(s *settings) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "release",
		Short: "Prepare a release of the workspace's release-managed plugins",
		Long: "Prepare a release of the workspace's release-managed plugins.\n\n" +
			"A plugin is release-managed when its live recipe entry carries the recipe's own\n" +
			"extra.mudev.release flavour. Release commands work on Moodle 5.3 and later only;\n" +
			"older MuTMS releases are made with the old release tool.",
	}

	set := &cobra.Command{
		Use:   "set",
		Short: "Set a release value in release-managed plugins",
	}

	set.AddCommand(newReleaseSetVersionCmd(s))
	set.AddCommand(newReleaseSetReleaseCmd(s))
	cmd.AddCommand(set)
	cmd.AddCommand(newReleasePushCmd(s))
	cmd.AddCommand(newReleaseTagCmd(s))

	return cmd
}

// newReleasePushCmd builds `mudev release push`.
func newReleasePushCmd(s *settings) *cobra.Command {
	return &cobra.Command{
		Use:   "push [path]",
		Short: "Push the development branches to the stable ones on origin",
		Long: "Push MOODLE_XXX_DEV to MOODLE_XXX_STABLE on origin in every release-managed\n" +
			"plugin of the current workspace, in the live recipe's order. Moodle core goes\n" +
			"first when it is on a development branch, such as patch/x/MOODLE_XXX_DEV.\n\n" +
			"All plugins are checked first: each must be on MOODLE_XXX_DEV, have no\n" +
			"uncommitted changes, be level with origin, and origin's stable branch must be\n" +
			"able to fast-forward. Nothing is fetched: origin is as last seen by the\n" +
			"checkout. If any plugin fails, the problems are listed and nothing is pushed.\n" +
			"A missing stable branch is created. Every plugin must have the tag of its\n" +
			"$plugin->release, made by `release tag`, on the commit being released; the\n" +
			"tags are pushed after the branches. Nothing is forced.\n\n" +
			"With a path, such as public/auth/musaml, only that plugin is checked and\n" +
			"pushed, and Moodle core is left alone.",
		Args: cobra.MaximumNArgs(1),

		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := os.Getwd()
			if err != nil {
				return err
			}

			return workspace.ReleasePush(cmd.Context(), workspace.ReleasePushOptions{
				Config: s.cfg,
				Root:   root,
				Path:   optionalArg(args, 0),
				Out:    cmd.OutOrStdout(),
			})
		},
	}
}

// newReleaseTagCmd builds `mudev release tag`.
func newReleaseTagCmd(s *settings) *cobra.Command {
	return &cobra.Command{
		Use:   "tag [path]",
		Short: "Tag the release in release-managed plugins",
		Long: "Tag every release-managed plugin of the current workspace, or only the one at\n" +
			"path (such as public/auth/musaml), with its own $plugin->release, e.g. v5.3.2.01.\n\n" +
			"Each checkout must first be on MOODLE_XXX_DEV and clean, declare a final release\n" +
			"(no \"+\"), and its CHANGELOG.md must start with the notes of that release.\n" +
			"Type 'tag' to confirm. Origin is not contacted: tags stay local until\n" +
			"release push.",
		Args: cobra.MaximumNArgs(1),

		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := os.Getwd()
			if err != nil {
				return err
			}

			return workspace.ReleaseTag(cmd.Context(), workspace.ReleaseTagOptions{
				Config: s.cfg,
				Root:   root,
				Path:   optionalArg(args, 0),
				In:     cmd.InOrStdin(),
				Out:    cmd.OutOrStdout(),
			})
		},
	}
}

// newReleaseSetVersionCmd builds `mudev release set version <value>`.
func newReleaseSetVersionCmd(s *settings) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "version <YYYYMMDDxx|today> [path]",
		Short: "Set $plugin->version in release-managed plugins",
		Long: "Set $plugin->version in every release-managed plugin of the current workspace,\n" +
			"and point their dependencies on each other at the same version.\n\n" +
			"  mudev release set version 2026110553\n" +
			"  mudev release set version today\n\n" +
			"The version is a real date followed by the branch suffix, the first and last digit\n" +
			"of mdlbranch: 2026110553 is 5 November 2026 on 503. A value with another branch's\n" +
			"suffix is rejected. `today` is today's date with this workspace's suffix.\n\n" +
			"A plugin is skipped, with the reason shown, when it is not checked out, when the\n" +
			"recipe pins it to a tag or commit, when its recorded branch is not one of this\n" +
			"Moodle branch (MOODLE_503_* on 503), or when it is checked out on another branch.\n\n" +
			"With a path, such as public/auth/musaml, only that plugin's version changes and\n" +
			"its dependencies stay; a reason to skip it is an error.\n\n" +
			"Every change is worked out first. If the new version is lower than any plugin's\n" +
			"current one, nothing is written: Moodle refuses downgrades. Nothing is committed.",
		Args: cobra.RangeArgs(1, 2),

		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := os.Getwd()
			if err != nil {
				return err
			}

			return workspace.SetVersion(cmd.Context(), workspace.SetVersionOptions{
				Config: s.cfg,
				Root:   root,
				Value:  args[0],
				Path:   optionalArg(args, 1),
				Out:    cmd.OutOrStdout(),
			})
		},
	}

	return cmd
}

// newReleaseSetReleaseCmd builds `mudev release set release <value> [path]`.
func newReleaseSetReleaseCmd(s *settings) *cobra.Command {
	return &cobra.Command{
		Use:   "release <vX.Y.Z.NN|vX.Y.Z.NN+|+> [path]",
		Short: "Set $plugin->release and the changelog in release-managed plugins",
		Long: "Set $plugin->release in every release-managed plugin of the current workspace,\n" +
			"or only the one at path (such as public/auth/musaml), and update CHANGELOG.md.\n\n" +
			"  mudev release set release +                            # each plugin's release + \"+\"\n" +
			"  mudev release set release v5.3.2.01+                   # every plugin must be at v5.3.2.01\n" +
			"  mudev release set release v5.3.2.02 public/auth/musaml # final release\n\n" +
			"A development release (\"+\") adds an [Unreleased] entry on top of CHANGELOG.md.\n" +
			"A final release needs a development release below it, and turns [Unreleased]\n" +
			"into the release's entry dated today; write the notes before tagging.\n\n" +
			"Every change is worked out first: if any plugin cannot take the value, nothing\n" +
			"is written. Nothing is committed.",
		Args: cobra.RangeArgs(1, 2),

		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := os.Getwd()
			if err != nil {
				return err
			}

			return workspace.SetRelease(cmd.Context(), workspace.SetReleaseOptions{
				Config: s.cfg,
				Root:   root,
				Value:  args[0],
				Path:   optionalArg(args, 1),
				Out:    cmd.OutOrStdout(),
			})
		},
	}
}

// optionalArg is the positional argument at index, empty when it was not
// given.
func optionalArg(args []string, index int) string {
	if index < len(args) {
		return args[index]
	}

	return ""
}
