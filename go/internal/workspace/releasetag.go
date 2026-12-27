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

// ReleaseTagOptions configure tagging a release and pushing its tags.
type ReleaseTagOptions struct {
	// Config is the resolved configuration.
	Config config.Config

	// Root is the workspace directory.
	Root string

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

// loadReleaseSet lists the release-managed plugins in the live recipe's order.
func loadReleaseSet(dir string) (*releaseSet, error) {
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

// consistent reports every plugin whose release or version differs from the
// first one's.
func consistent(plugins []taggedPlugin, out output) int {
	problems := 0

	for _, p := range plugins {
		first := plugins[0]

		if p.release != first.release || p.version != first.version {
			problems++

			out.printf("%s", header(p.repo.Path))
			out.stepf("error: release %s, version %s, but %s has release %s, version %s",
				p.release, p.version, first.repo.Path, first.release, first.version)
		}
	}

	return problems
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

// ReleaseTag tags every release-managed plugin with its $plugin->release.
//
// All plugins must be ready to release and declare one release and one
// version; any problem means no tag is made. A plugin already tagged on its
// current commit is left as it is.
func ReleaseTag(ctx context.Context, opts ReleaseTagOptions) error {
	set, err := loadReleaseSet(opts.Root)
	if err != nil {
		return err
	}

	client := git.New(opts.Config)
	out := newOutput(opts.Out)

	var (
		plugins    []taggedPlugin
		contents   [][]byte
		components []string
		problems   int
	)

	for _, repo := range set.repos {
		out.printf("%s", header(repo.Path))

		plugin, content, component, err := set.checkTag(ctx, client, repo)
		if err != nil {
			problems++

			out.stepf("error: %v", err)

			continue
		}

		plugins = append(plugins, *plugin)
		contents = append(contents, content)
		components = append(components, component)
	}

	problems += consistent(plugins, out)

	// Plugins released together depend on each other's released version.
	for i, p := range plugins {
		_, stale, err := moodle.SetDependencyVersions(contents[i], components, p.version)
		if err != nil {
			return fmt.Errorf("%s: version.php: %w", p.repo.Path, err)
		}

		for _, dependency := range stale {
			problems++

			out.printf("%s", header(p.repo.Path))
			out.stepf("error: depends on %s %s, expected %s", dependency.Component, dependency.From, p.version)
		}
	}

	if problems > 0 {
		return fmt.Errorf("%d problem(s), nothing was tagged", problems)
	}

	tag := plugins[0].release

	out.printf("Found tag: %s (version %s) for %d plugin(s)", tag, plugins[0].version, len(plugins))

	if err := confirm(opts.In, out, "tag", "tag"); err != nil {
		return err
	}

	for _, p := range plugins {
		out.printf("%s", header(p.repo.Path))

		if p.done {
			out.stepf("%s (already tagged)", tag)

			continue
		}

		if err := client.CreateTag(ctx, p.dir, tag, p.commit); err != nil {
			return fmt.Errorf("%s: %w", p.repo.Path, err)
		}

		out.stepf("%s", tag)
	}

	return nil
}

// checkTag decides whether one plugin can be tagged, returning its version.php
// and component too.
func (s *releaseSet) checkTag(ctx context.Context, client *git.Client, repo Repo) (*taggedPlugin, []byte, string, error) {
	checkout, err := checkDevCheckout(ctx, client, s.root, repo, s.dev)
	if err != nil {
		return nil, nil, "", err
	}

	content, err := os.ReadFile(filepath.Join(checkout.dir, "version.php"))
	if err != nil {
		return nil, nil, "", err
	}

	release, version, err := s.declared(string(content))
	if err != nil {
		return nil, nil, "", err
	}

	component, err := moodle.Component(checkout.dir)
	if err != nil {
		return nil, nil, "", err
	}

	remote, err := client.RemoteTagCommit(ctx, checkout.dir, pushRemote, release)
	if err != nil {
		return nil, nil, "", err
	}

	local := client.TagCommit(ctx, checkout.dir, release)

	for _, tagged := range []string{local, remote} {
		if tagged != "" && tagged != checkout.head {
			return nil, nil, "", fmt.Errorf("tag %s already exists on another commit", release)
		}
	}

	return &taggedPlugin{
		repo:    repo,
		dir:     checkout.dir,
		commit:  checkout.head,
		release: release,
		version: version,
		done:    local != "",
	}, content, component, nil
}

// ReleaseTagPush pushes the release tag of every release-managed plugin to
// origin, in the live recipe's order.
//
// The tag is the $plugin->release the plugins declare. Every plugin must have
// it before the first one is pushed.
func ReleaseTagPush(ctx context.Context, opts ReleaseTagOptions) error {
	set, err := loadReleaseSet(opts.Root)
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

		plugin, err := set.checkTagPush(ctx, client, repo)
		if err != nil {
			problems++

			out.stepf("error: %v", err)

			continue
		}

		plugins = append(plugins, *plugin)
	}

	problems += consistent(plugins, out)

	if problems > 0 {
		return fmt.Errorf("%d problem(s), nothing was pushed", problems)
	}

	tag := plugins[0].release

	out.printf("Found tag: %s (version %s) in %d plugin(s)", tag, plugins[0].version, len(plugins))

	if err := confirm(opts.In, out, "push", "push tags to origin"); err != nil {
		return err
	}

	for i, p := range plugins {
		out.printf("%s", header(p.repo.Path))

		if p.done {
			out.stepf("%s (already on %s)", tag, pushRemote)

			continue
		}

		if err := client.PushTag(ctx, p.dir, pushRemote, tag); err != nil {
			return fmt.Errorf("%s: %w (stopped after %d of %d plugin(s))", p.repo.Path, err, i, len(plugins))
		}
	}

	return nil
}

// checkTagPush verifies one plugin's tag, reading what was tagged rather than
// what the working tree holds now.
func (s *releaseSet) checkTagPush(ctx context.Context, client *git.Client, repo Repo) (*taggedPlugin, error) {
	if repo.Missing {
		return nil, fmt.Errorf("not checked out")
	}

	dir := filepath.Join(s.root, repo.Path)

	current, err := moodle.ReadVersion(dir)
	if err != nil {
		return nil, err
	}

	tag := current.Release

	commit := client.TagCommit(ctx, dir, tag)
	if commit == "" {
		return nil, fmt.Errorf("no tag %s, run mudev release tag", tag)
	}

	content, err := client.Show(ctx, dir, commit, "version.php")
	if err != nil {
		return nil, err
	}

	release, version, err := s.declared(content)
	if err != nil {
		return nil, fmt.Errorf("tag %s: %w", tag, err)
	}

	if release != tag {
		return nil, fmt.Errorf("tag %s is on a commit of release %s", tag, release)
	}

	if err := client.Fetch(ctx, dir, pushRemote); err != nil {
		return nil, err
	}

	heads, err := client.RemoteHeads(ctx, dir, pushRemote)
	if err != nil {
		return nil, err
	}

	if heads[s.dev] == "" || !client.IsAncestor(ctx, dir, commit, heads[s.dev]) {
		return nil, fmt.Errorf("tag %s is on a commit that is not on %s/%s", tag, pushRemote, s.dev)
	}

	remote, err := client.RemoteTagCommit(ctx, dir, pushRemote, tag)
	if err != nil {
		return nil, err
	}

	if remote != "" && remote != commit {
		return nil, fmt.Errorf("%s already has tag %s on another commit", pushRemote, tag)
	}

	return &taggedPlugin{
		repo:    repo,
		dir:     dir,
		commit:  commit,
		release: release,
		version: version,
		done:    remote != "",
	}, nil
}
