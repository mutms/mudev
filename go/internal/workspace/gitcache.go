package workspace

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/mutms/mudev/go/internal/config"
	"github.com/mutms/mudev/go/internal/git"
	"github.com/mutms/mudev/go/internal/plugin"
)

// The git cache (/srv/extra/gitcache) holds bare repositories that new checkouts
// borrow objects from through .git/objects/info/alternates, the link
// `git clone --reference` creates. A new checkout then downloads only what the
// cache does not have.
//
// Workspaces keep depending on the cache, so it must never lose objects: it is
// refreshed without --prune and gc.pruneExpire is "never".
//
// `mudev git cache` is the only command that writes it. Clone only reads it, so a
// read-only cache, for example one baked into an image, works as it is.

// cacheFetchRefspec keeps upstream branches as branches of a bare cache repo;
// --mirror would also bring GitHub's refs/pull/*.
const cacheFetchRefspec = "+refs/heads/*:refs/heads/*"

// DefaultCacheSource is where `mudev git cache` clones from without a mirror.
const DefaultCacheSource = "https://github.com/"

// moodleCacheKey is the cache repo every Moodle core checkout borrows from,
// whatever its origin: a MuTMS core is Moodle plus plugins.
const moodleCacheKey = "github.com/moodle/moodle.git"

// cachedVendor is the plugin catalogue vendor whose plugins are cached.
const cachedVendor = "mutms"

// CacheKey returns the cache path of a remote URL, host/owner/repo.git, so the
// https, ssh and scp-like spellings of one repository share a cache repo.
func CacheKey(remote string) (string, bool) {
	var host, path string

	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil {
			return "", false
		}

		host, path = u.Hostname(), u.Path
	} else {
		// scp-like syntax: [user@]host:owner/repo.git
		at := strings.LastIndex(remote, "@")
		colon := strings.Index(remote, ":")

		if colon < 0 || colon < at {
			return "", false
		}

		host, path = remote[at+1:colon], remote[colon+1:]
	}

	segments := strings.Split(strings.TrimSuffix(strings.Trim(path, "/"), ".git"), "/")
	if host == "" || len(segments) != 2 {
		return "", false
	}

	for _, s := range segments {
		if s == "" || s == "." || s == ".." {
			return "", false
		}
	}

	return strings.ToLower(host) + "/" + segments[0] + "/" + segments[1] + ".git", true
}

// CacheOptions configures one `mudev git cache` run.
type CacheOptions struct {
	Config config.Config

	// Source is the base URL repositories are cloned from, for example a
	// GitHub mirror; empty means DefaultCacheSource.
	Source string

	Out io.Writer
}

// Cache creates or refreshes the cache repos of Moodle and of every MuTMS plugin
// in the catalogue. One failing repository does not stop the others.
func Cache(ctx context.Context, opts CacheOptions) error {
	if !git.Available() {
		return fmt.Errorf("git was not found on PATH")
	}

	dir := opts.Config.GitCacheDir
	if dir == "" {
		return fmt.Errorf("the git cache is disabled (%s is empty)", config.EnvGitCacheDir)
	}

	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return fmt.Errorf("%s does not exist; mpd --vm-setup creates it", dir)
	}

	if !writable(dir) {
		return fmt.Errorf("%s is not writable", dir)
	}

	source := cacheSourceBase(opts.Source)

	keys, err := cacheKeys(opts.Config.PluginsDir)
	if err != nil {
		return err
	}

	// Ctrl-C stops git; mudev must survive it to remove a half-made clone.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	c := &cloner{cfg: opts.Config, client: git.New(opts.Config), out: newOutput(opts.Out)}

	failed := 0

	for _, key := range keys {
		_, repo, _ := strings.Cut(key, "/")
		if err := c.cacheRepo(ctx, filepath.Join(dir, key), source+repo); err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("interrupted")
			}

			c.warnf("%s: %v", key, err)

			failed++
		}
	}

	if failed > 0 {
		return fmt.Errorf("%d of %d repositories could not be cached", failed, len(keys))
	}

	c.printf("git cache ready: %d repositories in %s", len(keys), dir)

	return nil
}

// cacheSourceBase makes a mirror base ready for appending owner/repo.git. An
// scp-like base gets its ':' when missing: git@host becomes git@host:.
func cacheSourceBase(source string) string {
	switch {
	case source == "":
		return DefaultCacheSource
	case strings.HasSuffix(source, "/"), strings.HasSuffix(source, ":"):
		return source
	case filepath.IsAbs(source):
		return source + "/"
	case !strings.Contains(source, ":"):
		return source + ":"
	default:
		return source + "/"
	}
}

// cacheKeys lists Moodle first, then the github.com origins of the cached
// vendor's plugins.
func cacheKeys(pluginsDir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(pluginsDir, cachedVendor, "*.yaml"))
	if err != nil {
		return nil, err
	}

	seen := map[string]bool{moodleCacheKey: true}

	var plugins []string

	for _, file := range files {
		p, err := plugin.Load(file)
		if err != nil {
			return nil, err
		}

		if p.Source == nil || p.Source.Git == nil {
			continue
		}

		key, ok := CacheKey(p.Source.Git.Remotes[OriginRemote])
		if !ok || !strings.HasPrefix(key, "github.com/") || seen[key] {
			continue
		}

		seen[key] = true
		plugins = append(plugins, key)
	}

	sort.Strings(plugins)

	return append([]string{moodleCacheKey}, plugins...), nil
}

// cacheRepo creates the cache repo at path from src, or points an existing one
// at src and refreshes it, never pruning anything.
func (c *cloner) cacheRepo(ctx context.Context, path string, src string) error {
	if isBareRepo(path) {
		c.printf("%s: refreshing from %s", path, src)

		if err := c.client.SetRemote(ctx, path, OriginRemote, src); err != nil {
			return err
		}

		if err := c.configureCacheRepo(ctx, path); err != nil {
			return err
		}

		return c.client.Fetch(ctx, path, OriginRemote)
	}

	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s exists but is not a bare git repository", path)
	}

	c.printf("%s: creating from %s", path, src)

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	// Cloned next to its final place and renamed, so an interrupted run never
	// leaves half a repository behind.
	tmp, err := os.MkdirTemp(filepath.Dir(path), filepath.Base(path)+".tmp-")
	if err != nil {
		return err
	}

	// MkdirTemp makes it 0700; other users, such as a web server, must read the cache.
	if err := os.Chmod(tmp, 0o755); err != nil {
		_ = os.RemoveAll(tmp)

		return err
	}

	if err := c.client.CloneBare(ctx, src, tmp); err != nil {
		_ = os.RemoveAll(tmp)

		return err
	}

	if err := c.configureCacheRepo(ctx, tmp); err != nil {
		_ = os.RemoveAll(tmp)

		return err
	}

	if err := os.Rename(tmp, path); err != nil {
		_ = os.RemoveAll(tmp)

		return err
	}

	return nil
}

// configureCacheRepo makes the repo fetch upstream branches into its own
// branches and makes sure garbage collection never deletes objects.
func (c *cloner) configureCacheRepo(ctx context.Context, path string) error {
	if c.client.GetConfig(ctx, path, "remote.origin.fetch") != cacheFetchRefspec {
		if err := c.client.SetConfig(ctx, path, "remote.origin.fetch", cacheFetchRefspec); err != nil {
			return err
		}
	}

	if c.client.GetConfig(ctx, path, "gc.pruneExpire") != "never" {
		if err := c.client.SetConfig(ctx, path, "gc.pruneExpire", "never"); err != nil {
			return err
		}
	}

	return nil
}

// useCache links a new checkout to the cache repo of key before anything is
// fetched. Without a matching cache repo the checkout is made the plain way.
func (c *cloner) useCache(dir string, key string) {
	if c.cfg.GitCacheDir == "" || key == "" {
		return
	}

	repo := filepath.Join(c.cfg.GitCacheDir, key)
	if !isBareRepo(repo) {
		return
	}

	if err := git.SetAlternates(dir, filepath.Join(repo, "objects")); err != nil {
		c.warnf("could not link git cache %s (%v), continuing without it", repo, err)

		return
	}

	c.stepf("using git cache %s", repo)
}

// originCacheKey is the cache key of a checkout's origin, empty when it has none.
func originCacheKey(remotes map[string]string) string {
	key, _ := CacheKey(remotes[OriginRemote])

	return key
}

// isBareRepo reports whether path looks like a bare git repository.
func isBareRepo(path string) bool {
	if info, err := os.Stat(filepath.Join(path, "objects")); err != nil || !info.IsDir() {
		return false
	}

	_, err := os.Stat(filepath.Join(path, "HEAD"))

	return err == nil
}

// writable reports whether files can be created in dir, which is more reliable
// than reading permission bits (read-only mounts, ACLs, other owners).
func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".mudev-write-test-*")
	if err != nil {
		return false
	}

	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)

	return true
}
