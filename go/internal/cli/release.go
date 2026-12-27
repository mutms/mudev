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
		Short: "Set a release value in every release-managed plugin",
	}

	set.AddCommand(newReleaseSetVersionCmd(s))
	cmd.AddCommand(set)
	cmd.AddCommand(newReleasePushCmd(s))
	cmd.AddCommand(newReleaseTagCmd(s))
	cmd.AddCommand(newReleaseTagPushCmd(s))

	return cmd
}

// newReleasePushCmd builds `mudev release push`.
func newReleasePushCmd(s *settings) *cobra.Command {
	return &cobra.Command{
		Use:   "push",
		Short: "Push the development branches to the stable ones on origin",
		Long: "Push MOODLE_XXX_DEV to MOODLE_XXX_STABLE on origin in every release-managed\n" +
			"plugin of the current workspace, in the live recipe's order. Moodle core goes\n" +
			"first when it is on a development branch, such as patch/x/MOODLE_XXX_DEV.\n\n" +
			"All plugins are checked first: each must be on MOODLE_XXX_DEV, have no\n" +
			"uncommitted changes, be level with origin, and origin's stable branch must be\n" +
			"able to fast-forward. Nothing is fetched: origin is as last seen by the\n" +
			"checkout. If any plugin fails, the problems are listed and nothing is pushed.\n" +
			"A missing stable branch is created. Nothing is forced.",
		Args: cobra.NoArgs,

		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := os.Getwd()
			if err != nil {
				return err
			}

			return workspace.ReleasePush(cmd.Context(), workspace.ReleasePushOptions{
				Config: s.cfg,
				Root:   root,
				Out:    cmd.OutOrStdout(),
			})
		},
	}
}

// newReleaseTagCmd builds `mudev release tag`.
func newReleaseTagCmd(s *settings) *cobra.Command {
	return &cobra.Command{
		Use:   "tag",
		Short: "Tag the release in every release-managed plugin",
		Long: "Tag every release-managed plugin of the current workspace with its\n" +
			"$plugin->release, e.g. v5.3.2.01.\n\n" +
			"All checkouts must first be on MOODLE_XXX_DEV and clean, and declare the same\n" +
			"$plugin->release and $plugin->version, with dependencies on each other at that\n" +
			"version. Type 'tag' to confirm. Origin is not contacted: tags stay local until\n" +
			"tag_push.",
		Args: cobra.NoArgs,

		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := os.Getwd()
			if err != nil {
				return err
			}

			return workspace.ReleaseTag(cmd.Context(), workspace.ReleaseTagOptions{
				Config: s.cfg,
				Root:   root,
				In:     cmd.InOrStdin(),
				Out:    cmd.OutOrStdout(),
			})
		},
	}
}

// newReleaseTagPushCmd builds `mudev release tag_push`.
func newReleaseTagPushCmd(s *settings) *cobra.Command {
	return &cobra.Command{
		Use:   "tag_push",
		Short: "Push the release tag of every release-managed plugin to origin",
		Long: "Push the release tag made by `mudev release tag` to origin, in the live recipe's\n" +
			"order. The tag is the plugins' $plugin->release. Every plugin must have it locally,\n" +
			"on a commit that declares that release and one common version. Type 'push' to\n" +
			"confirm.",
		Args: cobra.NoArgs,

		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := os.Getwd()
			if err != nil {
				return err
			}

			return workspace.ReleaseTagPush(cmd.Context(), workspace.ReleaseTagOptions{
				Config: s.cfg,
				Root:   root,
				In:     cmd.InOrStdin(),
				Out:    cmd.OutOrStdout(),
			})
		},
	}
}

// newReleaseSetVersionCmd builds `mudev release set version <value>`.
func newReleaseSetVersionCmd(s *settings) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "version <YYYYMMDDxx|today>",
		Short: "Set $plugin->version in every release-managed plugin",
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
			"Every change is worked out first. If the new version is lower than any plugin's\n" +
			"current one, nothing is written: Moodle refuses downgrades. Nothing is committed.",
		Args: cobra.ExactArgs(1),

		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := os.Getwd()
			if err != nil {
				return err
			}

			return workspace.SetVersion(cmd.Context(), workspace.SetVersionOptions{
				Config: s.cfg,
				Root:   root,
				Value:  args[0],
				Out:    cmd.OutOrStdout(),
			})
		},
	}

	return cmd
}
