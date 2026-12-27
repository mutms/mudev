// Package git is mudev's domain wrapper around the real git binary.
//
// mudev shells out to git rather than using a Go implementation so that the
// SSH agent, submodules, subtrees and ordinary git semantics all behave
// exactly as they do on the command line — and so that no hosting platform is
// assumed: bare SSH (user@host:path), ssh://, file:// and https URLs are all
// passed through untouched. Every process here goes through internal/exec,
// mudev's single process gateway.
package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mutms/mudev/go/internal/config"
	"github.com/mutms/mudev/go/internal/exec"
)

// Client runs git commands for mudev.
//
// It holds no authentication policy of its own: a URL from a recipe goes to git
// exactly as written. Whether that URL is reachable, and with which key or
// credential, is git's business and the developer's — an SSH agent, a
// credential helper, or a url.<base>.insteadOf rule in ~/.gitconfig, all of
// which work for every git tool on the machine rather than only for this one.
type Client struct{}

// New builds a client from the resolved configuration.
//
// The configuration is not consulted yet — the parameter is kept because every
// caller already holds a Config, and the day mudev needs a git-affecting
// setting it should arrive here rather than through a new plumbing path.
func New(cfg config.Config) *Client {
	return &Client{}
}

// Available reports whether git can be found on PATH.
func Available() bool {
	return exec.Available("git")
}

// run executes a git command in dir, streaming its output to the terminal —
// git's own progress reporting is what a developer expects to see.
func (c *Client) run(ctx context.Context, dir string, args ...string) error {
	code, err := exec.Run(ctx, exec.Cmd{Name: "git", Args: args, Dir: dir})
	if err != nil {
		return err
	}

	if code != 0 {
		return fmt.Errorf("git %s: exit status %d", args[0], code)
	}

	return nil
}

// capture executes a git command and returns its trimmed stdout.
func (c *Client) capture(ctx context.Context, dir string, args ...string) (string, error) {
	res, err := exec.Capture(ctx, exec.Cmd{Name: "git", Args: args, Dir: dir})
	if err != nil {
		return "", err
	}

	if err := res.Err(); err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}

	return res.Stdout, nil
}

// IsRepo reports whether dir is the root of a git working tree.
func IsRepo(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, ".git"))

	return err == nil && (info.IsDir() || info.Mode().IsRegular())
}

// Init creates an empty repository in dir (which must exist).
func (c *Client) Init(ctx context.Context, dir string) error {
	return c.run(ctx, dir, "init", "--quiet")
}

// Clone clones raw into dir, creating parent directories as needed.
//
// mudev's own assembly never uses this — it builds every checkout with
// init + fetch + checkout so that exactly the recipe's ref lands and no stray
// default branch is left behind (see workspace.acquire). It is kept because
// tests need an ordinary clone to build fixtures from.
func (c *Client) Clone(ctx context.Context, raw string, dir string) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}

	return c.run(ctx, "", "clone", raw, dir)
}

// Archive writes ref's tree as a tar file at outPath.
//
// `git archive` (not `checkout-index`) because it exports the committed tree
// and honours `.gitattributes export-ignore` — the way a repository declares
// which paths are development-only and must stay out of a production build.
func (c *Client) Archive(ctx context.Context, dir string, ref string, outPath string) error {
	return c.run(ctx, dir, "archive", "--format=tar", "-o", outPath, ref)
}

// Passthrough runs an arbitrary git subcommand in dir, streaming its output.
//
// It is what the top-level verbs that mirror git are built on: mudev decides
// which checkouts to visit, git decides what the command means, so anything a
// developer already knows about `git status` or `git log` still applies.
func (c *Client) Passthrough(ctx context.Context, dir string, args ...string) error {
	return c.run(ctx, dir, args...)
}

// HasHead reports whether the repository has a commit at HEAD. A repository
// that does not is one where `git init` ran but the fetch never finished — an
// interrupted acquisition, not a usable checkout.
func (c *Client) HasHead(ctx context.Context, dir string) bool {
	_, err := c.optional(ctx, dir, "rev-parse", "--verify", "-q", "HEAD")

	return err == nil
}

// Remotes lists the repository's remotes as name → URL.
func (c *Client) Remotes(ctx context.Context, dir string) (map[string]string, error) {
	out, err := c.capture(ctx, dir, "remote", "-v")
	if err != nil {
		return nil, err
	}

	remotes := map[string]string{}

	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}

		remotes[fields[0]] = fields[1]
	}

	return remotes, nil
}

// SetRemote adds the named remote, or corrects its URL when it points
// somewhere else (a recipe or catalogue may have moved a repository).
func (c *Client) SetRemote(ctx context.Context, dir string, name string, want string) error {
	remotes, err := c.Remotes(ctx, dir)
	if err != nil {
		return err
	}

	switch have, exists := remotes[name]; {
	case !exists:
		return c.run(ctx, dir, "remote", "add", name, want)
	case have != want:
		return c.run(ctx, dir, "remote", "set-url", name, want)
	}

	return nil
}

// CloneBare clones a bare repository, used for the git cache.
func (c *Client) CloneBare(ctx context.Context, raw string, dir string) error {
	return c.run(ctx, "", "clone", "--bare", raw, dir)
}

// GetConfig returns a git config value of the repository, empty when not set.
func (c *Client) GetConfig(ctx context.Context, dir string, key string) string {
	out, err := c.capture(ctx, dir, "config", "--get", key)
	if err != nil {
		return ""
	}

	return strings.TrimSpace(out)
}

// SetConfig sets a git config value of the repository.
func (c *Client) SetConfig(ctx context.Context, dir string, key string, value string) error {
	return c.run(ctx, dir, "config", key, value)
}

// SetAlternates makes the repository at repo borrow objects from another
// object store, the same link `git clone --reference` creates.
func SetAlternates(repo string, objectsDir string) error {
	info := filepath.Join(repo, ".git", "objects", "info")

	if err := os.MkdirAll(info, 0o755); err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(info, "alternates"), []byte(objectsDir+"\n"), 0o644)
}

// Fetch updates one remote, including its tags.
func (c *Client) Fetch(ctx context.Context, dir string, remote string) error {
	return c.run(ctx, dir, "fetch", "--tags", remote)
}

// IsShallow reports whether dir has a truncated history.
//
// Asked of git rather than recorded by mudev: git owns this fact (.git/shallow),
// and a copy in the live recipe would start lying the moment someone runs
// `git fetch --unshallow` by hand.
func (c *Client) IsShallow(ctx context.Context, dir string) bool {
	out, err := c.capture(ctx, dir, "rev-parse", "--is-shallow-repository")
	return err == nil && strings.TrimSpace(out) == "true"
}

// Unshallow restores the full history of a shallow checkout.
//
// Run before a fetch: a shallow checkout is an assembly-time optimisation,
// and a plain fetch into it would leave it shallow — the moment someone asks
// for updates they should get the full history and tags instead.
func (c *Client) Unshallow(ctx context.Context, dir string, remote string) error {
	return c.run(ctx, dir, "fetch", "--unshallow", "--tags", remote)
}

// Pull updates the current branch from its upstream, fast-forward only.
//
// Refusing anything but a fast-forward is the point: a divergence needs a
// human decision (rebase or merge, and in which order), and a fan-out across
// twenty checkouts is the worst possible place to make that decision silently.
func (c *Client) Pull(ctx context.Context, dir string) error {
	return c.run(ctx, dir, "pull", "--ff-only")
}

// Push sends a local branch to a branch of the same or another name on remote.
//
// Both sides are spelled as full refs, so a branch name that happens to match a
// tag cannot be mistaken for it, and a checkout whose local branch is named
// differently from the remote one (a recipe's localbranch) still lands where
// the recipe says it belongs. Nothing is forced: a remote that has moved on
// rejects the push, and that is for a human to resolve.
func (c *Client) Push(ctx context.Context, dir string, remote string, local string, branch string) error {
	return c.run(ctx, dir, "push", remote, "refs/heads/"+local+":refs/heads/"+branch)
}

// Unpushed counts the commits on a local branch that the remote-tracking
// branch <remote>/<branch> does not have. The answer is only as fresh as the
// last fetch — push itself is the authority on what the remote accepts.
//
// known is false when there is no such remote-tracking branch: a branch the
// remote has never seen, where everything is unpushed.
func (c *Client) Unpushed(ctx context.Context, dir string, local string, remote string, branch string) (count int, known bool, err error) {
	tracking := "refs/remotes/" + remote + "/" + branch

	if _, err := c.optional(ctx, dir, "rev-parse", "--verify", "-q", tracking); err != nil {
		return 0, false, nil
	}

	out, err := c.capture(ctx, dir, "rev-list", "--count", tracking+"..refs/heads/"+local)
	if err != nil {
		return 0, true, err
	}

	count, err = strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, true, fmt.Errorf("unexpected rev-list output %q", out)
	}

	return count, true, nil
}

// OnBranch reports the branch HEAD is on. A detached HEAD — how a pinned
// edition is checked out — has none, and neither does a repository without
// commits.
func (c *Client) OnBranch(ctx context.Context, dir string) (string, bool) {
	branch, err := c.optional(ctx, dir, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil || branch == "" {
		return "", false
	}

	// A branch with no commit yet cannot be pulled into.
	if _, err := c.optional(ctx, dir, "rev-parse", "--verify", "-q", "HEAD"); err != nil {
		return branch, false
	}

	return branch, true
}

// HasUpstream reports whether the current branch tracks a remote branch.
func (c *Client) HasUpstream(ctx context.Context, dir string) bool {
	tracking, err := c.optional(ctx, dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")

	return err == nil && tracking != ""
}

// HasLocalBranch reports whether a local branch of that name exists.
func (c *Client) HasLocalBranch(ctx context.Context, dir string, name string) bool {
	res, err := exec.Capture(ctx, exec.Cmd{
		Name: "git",
		Args: []string{"show-ref", "--verify", "--quiet", "refs/heads/" + name},
		Dir:  dir,
	})

	return err == nil && !res.Failed()
}

// SwitchBranch puts the working tree on a local branch, creating it from start
// (a remote-tracking ref) when it does not exist yet. Creating it this way
// also sets the upstream, so pull/push and ahead-behind reporting just work.
func (c *Client) SwitchBranch(ctx context.Context, dir string, local string, start string) error {
	if c.HasLocalBranch(ctx, dir, local) {
		return c.run(ctx, dir, "switch", local)
	}

	return c.run(ctx, dir, "switch", "--create", local, "--track", start)
}

// CheckoutDetached checks out a tag or commit, leaving HEAD detached — the
// right state for a pinned edition, where there is no branch to follow.
func (c *Client) CheckoutDetached(ctx context.Context, dir string, ref string) error {
	return c.run(ctx, dir, "checkout", "--detach", ref)
}

// CommitSHA returns the full commit hash HEAD points at.
//
// `mudev recipe init` records it as the ref of a detached checkout that sits on
// no tag — a commit pin is the only honest thing to write down for a tree that
// is not on a branch and carries no tag to name it by.
func (c *Client) CommitSHA(ctx context.Context, dir string) (string, error) {
	out, err := c.capture(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(out), nil
}

// SubmoduleUpdate initialises and updates any submodules a plugin carries.
// Site-level composition is mudev's job, but submodules *inside* a plugin are
// that plugin's own business and must still be materialised.
func (c *Client) SubmoduleUpdate(ctx context.Context, dir string) error {
	if _, err := os.Stat(filepath.Join(dir, ".gitmodules")); err != nil {
		return nil
	}

	return c.run(ctx, dir, "submodule", "update", "--init", "--recursive")
}

// SplitBranchRef decides whether a ref names a branch or a tag/commit.
//
// A branch is written the way git itself takes a start point —
// "<remote>/<branch>", where <remote> is one of that entry's own remotes. That
// is why the remote list is needed: branch names contain slashes too
// (origin/patch/mutms/MOODLE_502_STABLE), and only the remote list tells the
// two apart. Anything else is a tag or commit, checked out detached.
func SplitBranchRef(ref string, remotes map[string]string) (remote string, branch string, ok bool) {
	name, rest, found := strings.Cut(ref, "/")
	if !found || rest == "" {
		return "", "", false
	}

	if _, known := remotes[name]; !known {
		return "", "", false
	}

	return name, rest, true
}

// AddExclude adds a pattern to a repository's .git/info/exclude, unless it is
// already listed.
//
// This is how a plugin checked out inside the core working tree stays invisible
// to the surrounding repository: the containing repo excludes the plugin's
// path, so its `git status` stays clean instead of reporting the whole plugin
// as untracked.
func AddExclude(repo string, pattern string) error {
	path := filepath.Join(repo, ".git", "info", "exclude")

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	existing, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	for _, line := range strings.Split(string(existing), "\n") {
		if strings.TrimSpace(line) == pattern {
			return nil
		}
	}

	content := string(existing)
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}

	content += pattern + "\n"

	return os.WriteFile(path, []byte(content), 0o644)
}

// RemoveExclude drops a pattern from a repository's .git/info/exclude, and
// reports whether it was there.
//
// It is AddExclude's inverse, for when a nested checkout is gone: an exclude
// left behind would go on hiding that path from the surrounding repository, so
// files put there later — by a core upgrade, or by the developer — would be
// invisible to git status. Only mudev's own exact pattern is touched; anything
// else in the file is somebody's deliberate local exclude.
func RemoveExclude(repo string, pattern string) (bool, error) {
	path := filepath.Join(repo, ".git", "info", "exclude")

	existing, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}

		return false, err
	}

	lines := strings.Split(string(existing), "\n")
	kept := make([]string, 0, len(lines))

	removed := false

	for _, line := range lines {
		if strings.TrimSpace(line) == pattern {
			removed = true

			continue
		}

		kept = append(kept, line)
	}

	if !removed {
		return false, nil
	}

	return true, os.WriteFile(path, []byte(strings.Join(kept, "\n")), 0o644)
}

// RemoteHeads asks the remote for its branches, as name → commit hash.
func (c *Client) RemoteHeads(ctx context.Context, dir string, remote string) (map[string]string, error) {
	out, err := c.capture(ctx, dir, "ls-remote", "--heads", remote)
	if err != nil {
		return nil, err
	}

	heads := map[string]string{}

	for _, line := range strings.Split(out, "\n") {
		sha, ref, found := strings.Cut(strings.TrimSpace(line), "\t")
		if !found {
			continue
		}

		heads[strings.TrimPrefix(ref, "refs/heads/")] = sha
	}

	return heads, nil
}

// IsAncestor reports whether commit is contained in the history of descendant.
func (c *Client) IsAncestor(ctx context.Context, dir string, commit string, descendant string) bool {
	_, err := c.optional(ctx, dir, "merge-base", "--is-ancestor", commit, descendant)

	return err == nil
}

// PushCommit sends one commit to a branch on remote. Like Push, nothing is
// forced.
func (c *Client) PushCommit(ctx context.Context, dir string, remote string, commit string, branch string) error {
	return c.run(ctx, dir, "push", remote, commit+":refs/heads/"+branch)
}

// TagCommit returns the commit a local tag points at, empty when there is no
// such tag.
func (c *Client) TagCommit(ctx context.Context, dir string, tag string) string {
	sha, err := c.optional(ctx, dir, "rev-parse", "--verify", "-q", "refs/tags/"+tag+"^{commit}")
	if err != nil {
		return ""
	}

	return strings.TrimSpace(sha)
}

// RemoteTagCommit asks the remote which commit a tag points at, empty when it
// does not have the tag.
func (c *Client) RemoteTagCommit(ctx context.Context, dir string, remote string, tag string) (string, error) {
	ref := "refs/tags/" + tag

	// The ^{} line is the commit behind an annotated tag.
	out, err := c.capture(ctx, dir, "ls-remote", remote, ref, ref+"^{}")
	if err != nil {
		return "", err
	}

	commit := ""

	for _, line := range strings.Split(out, "\n") {
		sha, name, found := strings.Cut(strings.TrimSpace(line), "\t")
		if !found {
			continue
		}

		if name == ref+"^{}" {
			return sha, nil
		}

		commit = sha
	}

	return commit, nil
}

// CreateTag adds a lightweight tag on a commit.
func (c *Client) CreateTag(ctx context.Context, dir string, tag string, commit string) error {
	return c.run(ctx, dir, "tag", tag, commit)
}

// PushTag sends one tag to remote. Nothing is forced.
func (c *Client) PushTag(ctx context.Context, dir string, remote string, tag string) error {
	return c.run(ctx, dir, "push", remote, "refs/tags/"+tag)
}

// Show returns a file as it is in a commit.
func (c *Client) Show(ctx context.Context, dir string, ref string, path string) (string, error) {
	return c.capture(ctx, dir, "show", ref+":"+path)
}
