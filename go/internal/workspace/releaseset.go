package workspace

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/mutms/mudev/go/internal/config"
	"github.com/mutms/mudev/go/internal/moodle"
)

// DevelopmentRelease is the value `release set release` reads as "each
// plugin's own release, plus".
const DevelopmentRelease = "+"

// SetReleaseOptions configure setting the release of release-managed plugins.
type SetReleaseOptions struct {
	// Config is the resolved configuration.
	Config config.Config

	// Root is the workspace directory.
	Root string

	// Value is the release to set: v5.3.2.02, v5.3.2.01+ or DevelopmentRelease.
	Value string

	// Path limits the change to the release-managed plugin at this path
	// relative to Root; empty means all of them.
	Path string

	// Now is the clock the release date is read from; nil means time.Now.
	Now func() time.Time

	// Out receives mudev's own lines.
	Out io.Writer
}

// releaseFile is one file rewrite, computed before anything is written.
type releaseFile struct {
	path    string
	mode    os.FileMode
	content []byte
}

// releasePlan is the change to one plugin's release.
type releasePlan struct {
	repo     Repo
	from, to string
	files    []releaseFile
}

// SetRelease sets $plugin->release in release-managed plugins and keeps
// their CHANGELOG.md in step.
//
// Going to a development release ("v5.3.2.01+", or "+" for each plugin's own
// release) opens an [Unreleased] entry on top of the changelog. A final
// release ("v5.3.2.02") is only set on a development release below it, and
// turns the [Unreleased] entry into the release's dated entry, so no release
// is made without its notes. Every change is worked out first: one plugin that
// cannot take the value means nothing is written. Nothing is committed.
func SetRelease(ctx context.Context, opts SetReleaseOptions) error {
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return err
	}

	live, err := loadReleaseRecipe(root)
	if err != nil {
		return err
	}

	mdlbranch := live.Base.Mdlbranch
	flavour := live.Release()

	var target moodle.Release

	if opts.Value != DevelopmentRelease {
		target, err = moodle.ParseRelease(opts.Value, mdlbranch)
		if err != nil {
			return err
		}
	}

	repos, err := List(ctx, ListOptions{Config: opts.Config, Root: root})
	if err != nil {
		return err
	}

	repos, err = onlyPath(repos, flavour, opts.Path)
	if err != nil {
		return err
	}

	out := newOutput(opts.Out)

	selected, _, err := selectReleasePlugins(root, repos, flavour, mdlbranch, opts.Path != "", out)
	if err != nil {
		return err
	}

	if len(selected) == 0 {
		out.printf("no release-managed plugins to change in %s", root)

		return nil
	}

	now := opts.Now
	if now == nil {
		now = time.Now
	}

	date := now().Format("2006-01-02")
	dev := "MOODLE_" + mdlbranch + "_DEV"

	var (
		plans    []releasePlan
		problems int
	)

	for _, repo := range selected {
		plan, err := planRelease(root, repo, mdlbranch, opts.Value, target, dev, date)
		if err != nil {
			problems++

			out.printf("%s", header(repo.Path))
			out.stepf("%s %v", out.paint(red, "error:"), err)

			continue
		}

		plans = append(plans, *plan)
	}

	if problems > 0 {
		return fmt.Errorf("%d problem(s), nothing was changed", problems)
	}

	unchanged := 0

	for _, plan := range plans {
		if len(plan.files) == 0 {
			unchanged++

			continue
		}

		for _, file := range plan.files {
			if err := os.WriteFile(file.path, file.content, file.mode); err != nil {
				return fmt.Errorf("%s: %w", plan.repo.Path, err)
			}
		}

		out.printf("%s", header(plan.repo.Path))
		out.stepf("release %s → %s", plan.from, out.paint(green, plan.to))
	}

	if unchanged > 0 {
		out.printf("%d plugin(s) already at the release", unchanged)
	}

	out.printf("release set in %d plugin(s); review and commit the changes", len(plans)-unchanged)

	return nil
}

// planRelease works out the version.php and CHANGELOG.md of one plugin at the
// requested release.
func planRelease(root string, repo Repo, mdlbranch, value string, target moodle.Release, dev, date string) (*releasePlan, error) {
	dir := filepath.Join(root, repo.Path)

	current, err := moodle.ParseRelease(repo.Version.Release, mdlbranch)
	if err != nil {
		return nil, fmt.Errorf("version.php: %w", err)
	}

	if value == DevelopmentRelease {
		target = current.Final()
		target.Dev = true
	}

	plan := &releasePlan{repo: repo, from: current.String(), to: target.String()}

	if current == target {
		return plan, nil
	}

	component, err := moodle.Component(dir)
	if err != nil {
		return nil, err
	}

	if component == "" {
		return nil, fmt.Errorf("version.php declares no $plugin->component")
	}

	versionFile, err := readReleaseFile(filepath.Join(dir, "version.php"))
	if err != nil {
		return nil, err
	}

	changelogFile, err := readReleaseFile(filepath.Join(dir, moodle.ChangelogFile))
	if err != nil {
		return nil, err
	}

	switch {
	case target.Dev && current.Dev:
		return nil, fmt.Errorf("already at development release %s", current)

	case target.Dev && current != target.Final():
		return nil, fmt.Errorf("release %s, expected %s before %s", current, target.Final(), target)

	case target.Dev:
		changelogFile.content, err = moodle.OpenUnreleased(changelogFile.content, component, current.String(), dev)

	case !current.Dev:
		return nil, fmt.Errorf("release %s is not a development release, set it to %s first", current, current.String()+"+")

	case !current.Final().Before(target):
		return nil, fmt.Errorf("release %s is not lower than %s", current.Final(), target)

	default:
		changelogFile.content, err = moodle.CloseUnreleased(changelogFile.content, component, current.Final().String(), target.String(), date)
	}

	if err != nil {
		return nil, err
	}

	versionFile.content, err = moodle.SetPluginRelease(versionFile.content, target.String())
	if err != nil {
		return nil, fmt.Errorf("version.php: %w", err)
	}

	plan.files = []releaseFile{*versionFile, *changelogFile}

	return plan, nil
}

// readReleaseFile reads a file to be rewritten, keeping its mode.
func readReleaseFile(path string) (*releaseFile, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}

	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	return &releaseFile{path: path, mode: info.Mode().Perm(), content: content}, nil
}
