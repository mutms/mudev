package workspace

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	"github.com/mutms/mudev/go/internal/config"
	"github.com/mutms/mudev/go/internal/git"
)

// ReleasePushOptions configure publishing the development branches as stable.
type ReleasePushOptions struct {
	// Config is the resolved configuration.
	Config config.Config

	// Root is the workspace directory.
	Root string

	// Out receives mudev's own lines.
	Out io.Writer
}

// stablePush is one plugin whose stable branch is behind its development one.
type stablePush struct {
	repo   Repo
	dir    string
	commit string

	// from is the stable branch's commit on origin; empty when origin does not
	// have the branch yet.
	from string
}

// ReleasePush pushes MOODLE_XXX_DEV to MOODLE_XXX_STABLE on origin in every
// release-managed plugin of the workspace, in the live recipe's order.
//
// Every plugin is checked before anything is pushed: it must be on the
// development branch, clean, level with that branch on origin, and origin's
// stable branch must be able to fast-forward to it. All problems are reported,
// and any one of them stops the whole release.
func ReleasePush(ctx context.Context, opts ReleasePushOptions) error {
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return err
	}

	live, err := loadReleaseRecipe(root)
	if err != nil {
		return err
	}

	flavour := live.Release()
	dev := "MOODLE_" + live.Base.Mdlbranch + "_DEV"
	stable := "MOODLE_" + live.Base.Mdlbranch + "_STABLE"

	ws, err := Enumerate(root)
	if err != nil {
		return err
	}

	client := git.New(opts.Config)
	out := newOutput(opts.Out)

	var (
		pushes                  []stablePush
		checked, problems, done int
	)

	for _, repo := range ws.Repos {
		if repo.Core || repo.Release != flavour {
			continue
		}

		checked++

		out.printf("%s", header(repo.Path))

		push, err := checkStablePush(ctx, client, root, repo, dev, stable)

		switch {
		case err != nil:
			problems++

			out.stepf("error: %v", err)

		case push == nil:
			done++

			out.stepf("%s is already up to date", stable)

		default:
			pushes = append(pushes, *push)

			out.stepf("ready")
		}
	}

	if checked == 0 {
		return fmt.Errorf("no release-managed plugins in %s", root)
	}

	if problems > 0 {
		return fmt.Errorf("%d of %d plugin(s) not ready for release, nothing was pushed", problems, checked)
	}

	for i, push := range pushes {
		out.printf("%s", header(push.repo.Path))

		if push.from == "" {
			out.stepf("new branch %s", stable)
		}

		if err := client.PushCommit(ctx, push.dir, pushRemote, push.commit, stable); err != nil {
			return fmt.Errorf("%s: %w (%d of %d plugin(s) were pushed before this one)",
				push.repo.Path, err, i, len(pushes))
		}
	}

	out.printf("%s pushed in %d plugin(s), %d already up to date", stable, len(pushes), done)

	return nil
}

// devCheckout is a plugin found ready to be released: on the development
// branch, clean and level with origin.
type devCheckout struct {
	dir  string
	head string

	// heads are origin's branches as they are now.
	heads map[string]string
}

// checkDevCheckout verifies one plugin is ready to be released, fetching from
// origin to find out.
func checkDevCheckout(ctx context.Context, client *git.Client, root string, repo Repo, dev string) (*devCheckout, error) {
	if repo.Missing {
		return nil, fmt.Errorf("not checked out")
	}

	if repo.RecordedBranch != dev || repo.RecordedRemoteBranch != dev {
		return nil, fmt.Errorf("the recipe records %s, not branch %s", repo.RecordedRef, dev)
	}

	dir := filepath.Join(root, repo.Path)

	status, err := client.Status(ctx, dir)
	if err != nil {
		return nil, err
	}

	if status.Detached {
		return nil, fmt.Errorf("HEAD is detached, expected branch %s", dev)
	}

	if status.Branch != dev {
		return nil, fmt.Errorf("on branch %s, expected %s", status.Branch, dev)
	}

	if status.Dirty {
		return nil, fmt.Errorf("there are uncommitted changes")
	}

	// The fetch brings in the commits; ls-remote says where the branches are
	// now, which remote-tracking refs of deleted branches would not.
	if err := client.Fetch(ctx, dir, pushRemote); err != nil {
		return nil, err
	}

	heads, err := client.RemoteHeads(ctx, dir, pushRemote)
	if err != nil {
		return nil, err
	}

	head, err := client.CommitSHA(ctx, dir)
	if err != nil {
		return nil, err
	}

	switch remote := heads[dev]; {
	case remote == "":
		return nil, fmt.Errorf("%s has no branch %s, push it first", pushRemote, dev)

	case remote != head:
		switch {
		case client.IsAncestor(ctx, dir, remote, head):
			return nil, fmt.Errorf("there are commits not pushed to %s/%s", pushRemote, dev)

		case client.IsAncestor(ctx, dir, head, remote):
			return nil, fmt.Errorf("behind %s/%s, pull first", pushRemote, dev)
		}

		return nil, fmt.Errorf("diverged from %s/%s", pushRemote, dev)
	}

	return &devCheckout{dir: dir, head: head, heads: heads}, nil
}

// checkStablePush decides whether one plugin can be released. It returns a nil
// push, and no error, when origin's stable branch is already where it belongs.
func checkStablePush(ctx context.Context, client *git.Client, root string, repo Repo, dev, stable string) (*stablePush, error) {
	checkout, err := checkDevCheckout(ctx, client, root, repo, dev)
	if err != nil {
		return nil, err
	}

	dir, head := checkout.dir, checkout.head
	from := checkout.heads[stable]

	if from == head {
		return nil, nil
	}

	if from != "" && !client.IsAncestor(ctx, dir, from, head) {
		return nil, fmt.Errorf("%s/%s has commits that are not in %s, merge them first", pushRemote, stable, dev)
	}

	return &stablePush{repo: repo, dir: dir, commit: head, from: from}, nil
}
