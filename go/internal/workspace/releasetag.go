package workspace

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/mutms/mudev/go/internal/config"
	"github.com/mutms/mudev/go/internal/git"
	"github.com/mutms/mudev/go/internal/moodle"
)

// ReleaseTagOptions configure tagging a release.
type ReleaseTagOptions struct {
	// Config is the resolved configuration.
	Config config.Config

	// Root is the workspace directory.
	Root string

	// Path limits tagging to the release-managed plugin at this path relative
	// to Root; empty means all of them.
	Path string

	// In is where the confirmation is typed.
	In io.Reader

	// Out receives mudev's own lines.
	Out io.Writer
}

// taggedPlugin is one release-managed plugin and what it is to be tagged with.
type taggedPlugin struct {
	repo    Repo
	dir     string
	commit  string
	release string
	version string

	// done reports that the step being run has nothing left to do here.
	done bool
}

// releaseSet is the release-managed plugins of a workspace being tagged.
type releaseSet struct {
	root    string
	repos   []Repo
	dev     string
	pattern *regexp.Regexp
	branch  string
}

// loadReleaseSet lists the release-managed plugins in the live recipe's order,
// or only the one at path.
func loadReleaseSet(dir, path string) (*releaseSet, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}

	live, err := loadReleaseRecipe(root)
	if err != nil {
		return nil, err
	}

	branch := live.Base.Mdlbranch

	code, err := strconv.Atoi(branch)
	if err != nil {
		return nil, err
	}

	ws, err := Enumerate(root)
	if err != nil {
		return nil, err
	}

	set := &releaseSet{
		root:   root,
		branch: branch,
		dev:    "MOODLE_" + branch + "_DEV",
		// 503 releases are v5.3.x.yy; a development "+" release is not one.
		pattern: regexp.MustCompile(fmt.Sprintf(`^v%d\.%d\.\d+\.\d\d$`, code/100, code%100)),
	}

	for _, repo := range ws.Repos {
		if !repo.Core && repo.Release == live.Release() {
			set.repos = append(set.repos, repo)
		}
	}

	if len(set.repos) == 0 {
		return nil, fmt.Errorf("no release-managed plugins in %s", root)
	}

	set.repos, err = onlyPath(set.repos, live.Release(), path)
	if err != nil {
		return nil, err
	}

	return set, nil
}

// declared reads and checks the release and version in a version.php.
func (s *releaseSet) declared(content string) (release, version string, err error) {
	v := moodle.ParseVersion(content)

	if !s.pattern.MatchString(v.Release) {
		return "", "", fmt.Errorf("$plugin->release %q is not a %s release", v.Release, s.branch)
	}

	if err := moodle.CheckPluginVersion(v.Version, s.branch); err != nil {
		return "", "", err
	}

	return v.Release, v.Version, nil
}

// confirm asks for the word to be typed before anything is changed.
func confirm(in io.Reader, out output, word, what string) error {
	out.printf("Type '%s' to %s", word, what)

	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && err != io.EOF {
		return err
	}

	if strings.TrimSpace(line) != word {
		return fmt.Errorf("not confirmed, nothing was changed")
	}

	return nil
}

// ReleaseTag tags every release-managed plugin, or the one at opts.Path, with
// its own $plugin->release.
//
// Each checkout must be on the development branch and clean, declare a final
// release, and have release notes for it on top of its CHANGELOG.md; origin is
// not contacted. Any problem means no tag is made. A plugin already tagged on
// its current commit is left as it is, and an existing tag is never moved.
func ReleaseTag(ctx context.Context, opts ReleaseTagOptions) error {
	set, err := loadReleaseSet(opts.Root, opts.Path)
	if err != nil {
		return err
	}

	client := git.New(opts.Config)
	out := newOutput(opts.Out)

	var (
		plugins  []taggedPlugin
		problems int
	)

	for _, repo := range set.repos {
		out.printf("%s", header(repo.Path))

		plugin, err := set.checkTag(ctx, client, repo)
		if err != nil {
			problems++

			out.stepf("%s %v", out.paint(red, "error:"), err)

			continue
		}

		plugins = append(plugins, *plugin)

		if plugin.done {
			out.stepf("%s (already tagged)", out.paint(blue, plugin.release))
		} else {
			out.stepf("%s, version %s", out.paint(red, plugin.release), plugin.version)
		}
	}

	if problems > 0 {
		return fmt.Errorf("%d problem(s), nothing was tagged", problems)
	}

	todo := 0

	for _, p := range plugins {
		if !p.done {
			todo++
		}
	}

	if todo == 0 {
		out.printf("all %d plugin(s) already tagged", len(plugins))

		return nil
	}

	out.printf("Found %d plugin(s) to tag, %d already tagged", todo, len(plugins)-todo)

	if err := confirm(opts.In, out, "tag", "tag"); err != nil {
		return err
	}

	for _, p := range plugins {
		if p.done {
			continue
		}

		out.printf("%s", header(p.repo.Path))

		if err := client.CreateTag(ctx, p.dir, p.release, p.commit); err != nil {
			return fmt.Errorf("%s: %w", p.repo.Path, err)
		}

		out.stepf("%s", out.paint(green, p.release))
	}

	return nil
}

// checkTag decides whether one plugin can be tagged.
func (s *releaseSet) checkTag(ctx context.Context, client *git.Client, repo Repo) (*taggedPlugin, error) {
	dir, err := checkLocalCheckout(ctx, client, s.root, repo, s.dev)
	if err != nil {
		return nil, err
	}

	content, err := os.ReadFile(filepath.Join(dir, "version.php"))
	if err != nil {
		return nil, err
	}

	release, version, err := s.declared(string(content))
	if err != nil {
		return nil, err
	}

	changelog, err := os.ReadFile(filepath.Join(dir, moodle.ChangelogFile))
	if err != nil {
		return nil, err
	}

	if newest := moodle.NewestEntry(changelog); newest != release {
		return nil, fmt.Errorf("%s starts with [%s], expected release notes for %s", moodle.ChangelogFile, newest, release)
	}

	head, err := client.CommitSHA(ctx, dir)
	if err != nil {
		return nil, err
	}

	local := client.TagCommit(ctx, dir, release)

	if local != "" && local != head {
		return nil, fmt.Errorf("tag %s already exists on another commit", release)
	}

	return &taggedPlugin{
		repo:    repo,
		dir:     dir,
		commit:  head,
		release: release,
		version: version,
		done:    local != "",
	}, nil
}
