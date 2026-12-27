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
	// have the branch yet, as far as this checkout knows.
	from string
}

// ReleasePush pushes MOODLE_XXX_DEV to MOODLE_XXX_STABLE on origin in every
// release-managed plugin of the workspace, in the live recipe's order.
//
// Every plugin is checked before anything is pushed: it must be on the
// development branch, clean, level with that branch on origin, and origin's
// stable branch must be able to fast-forward to it. Origin is as last seen by
// this checkout: nothing is fetched, keeping it current is the developer's job. All problems are reported,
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

// checkLocalCheckout verifies a plugin's checkout is on the development branch
// and clean, without contacting any remote. It returns the directory.
func checkLocalCheckout(ctx context.Context, client *git.Client, root string, repo Repo, dev string) (string, error) {
	if repo.Missing {
		return "", fmt.Errorf("not checked out")
	}

	if repo.RecordedBranch != dev || repo.RecordedRemoteBranch != dev {
		return "", fmt.Errorf("the recipe records %s, not branch %s", repo.RecordedRef, dev)
	}

	dir := filepath.Join(root, repo.Path)

	status, err := client.Status(ctx, dir)
	if err != nil {
		return "", err
	}

	if status.Detached {
		return "", fmt.Errorf("HEAD is detached, expected branch %s", dev)
	}

	if status.Branch != dev {
		return "", fmt.Errorf("on branch %s, expected %s", status.Branch, dev)
	}

	if status.Dirty {
		return "", fmt.Errorf("there are uncommitted changes")
	}

	return dir, nil
}

// checkStablePush decides whether one plugin can be released. It returns a nil
// push, and no error, when origin's stable branch is already where it belongs.
func checkStablePush(ctx context.Context, client *git.Client, root string, repo Repo, dev, stable string) (*stablePush, error) {
	dir, err := checkLocalCheckout(ctx, client, root, repo, dev)
	if err != nil {
		return nil, err
	}

	head, err := client.CommitSHA(ctx, dir)
	if err != nil {
		return nil, err
	}

	switch remote := client.TrackingCommit(ctx, dir, pushRemote, dev); {
	case remote == "":
		return nil, fmt.Errorf("%s has no branch %s, push it first", pushRemote, dev)

	case remote != head:
		return nil, fmt.Errorf("%s differs from %s/%s, push or pull first", dev, pushRemote, dev)
	}

	from := client.TrackingCommit(ctx, dir, pushRemote, stable)

	if from == head {
		return nil, nil
	}

	if from != "" && !client.IsAncestor(ctx, dir, from, head) {
		return nil, fmt.Errorf("%s/%s has commits that are not in %s, merge them first", pushRemote, stable, dev)
	}

	return &stablePush{repo: repo, dir: dir, commit: head, from: from}, nil
}
