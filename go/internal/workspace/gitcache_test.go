package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mutms/mudev/go/internal/config"
)

func TestCacheKey(t *testing.T) {
	for remote, want := range map[string]string{
		"https://github.com/mutms/moodle-tool_mulib.git":   "github.com/mutms/moodle-tool_mulib.git",
		"https://github.com/mutms/moodle-tool_mulib":       "github.com/mutms/moodle-tool_mulib.git",
		"https://GitHub.com/mutms/moodle-tool_mulib.git/":  "github.com/mutms/moodle-tool_mulib.git",
		"git@github.com:mutms/moodle-tool_mulib.git":       "github.com/mutms/moodle-tool_mulib.git",
		"ssh://git@github.com/mutms/moodle-tool_mulib.git": "github.com/mutms/moodle-tool_mulib.git",
		"https://git.mpd.test/moodle/moodle.git":           "git.mpd.test/moodle/moodle.git",
	} {
		if got, ok := CacheKey(remote); !ok || got != want {
			t.Errorf("CacheKey(%q) = %q, %v; want %q", remote, got, ok, want)
		}
	}

	for _, remote := range []string{"", "/srv/repos/moodle", "file:///srv/repos/moodle.git", "https://github.com/moodle", "https://github.com/a/b/c.git", "https://github.com/../b.git"} {
		if got, ok := CacheKey(remote); ok {
			t.Errorf("CacheKey(%q) = %q, want no key", remote, got)
		}
	}
}

// cacheFixture builds fake GitHub repositories under src, a plugin catalogue
// naming them, an empty cache directory and a recipe. Git is redirected from
// GitHub to src, so the default cache source and git@ remotes work offline.
func cacheFixture(t *testing.T) (recipePath string, cfg config.Config, src string) {
	t.Helper()

	base := t.TempDir()
	src = filepath.Join(base, "src")

	fakeCore(t, filepath.Join(src, "moodle", "moodle.git"), "502")
	fakePlugin(t, filepath.Join(src, "mutms", "moodle-tool_mulib.git"), "MOODLE_500_STABLE")

	t.Setenv("GIT_CONFIG_COUNT", "2")
	t.Setenv("GIT_CONFIG_KEY_0", "url.file://"+src+"/.insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/")
	t.Setenv("GIT_CONFIG_KEY_1", "url.file://"+src+"/.insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_1", "git@github.com:")

	plugins := filepath.Join(base, "plugins")
	writePluginEntry(t, plugins, "tool_mulib", "https://github.com/mutms/moodle-tool_mulib.git")
	writePluginEntry(t, plugins, "tool_elsewhere", "https://example.org/mutms/moodle-tool_elsewhere.git")

	cache := filepath.Join(base, "gitcache")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}

	// Core comes from a plain path: it still uses the Moodle cache. The plugin
	// uses the scp-like spelling of the catalogue's https origin.
	recipePath = filepath.Join(base, "recipe.yaml")
	writeRecipe(t, recipePath, filepath.Join(src, "moodle", "moodle.git"), "git@github.com:mutms/moodle-tool_mulib.git", "502")

	cfg = testConfig()
	cfg.PluginsDir = plugins
	cfg.GitCacheDir = cache

	return recipePath, cfg, src
}

// writePluginEntry writes a mutms catalogue entry with the given origin.
func writePluginEntry(t *testing.T, dir string, name string, origin string) {
	t.Helper()

	entry := `name: mutms/` + name + `
title: ` + name + `
relpath: public/admin/tool/` + strings.TrimPrefix(name, "tool_") + `
source:
  git:
    remotes:
      origin: ` + origin + `
requirements:
  MOODLE_500_STABLE:
    mdlbranches: ["502"]
`

	if err := os.MkdirAll(filepath.Join(dir, "mutms"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "mutms", name+".yaml"), []byte(entry), 0o644); err != nil {
		t.Fatal(err)
	}
}

// runCache runs `mudev git cache` and returns its output.
func runCache(t *testing.T, cfg config.Config, source string) (string, error) {
	t.Helper()

	var out strings.Builder

	err := Cache(context.Background(), CacheOptions{Config: cfg, Source: source, Out: &out})

	return out.String(), err
}

// cloneWith assembles the recipe into a new workspace and returns its root and output.
func cloneWith(t *testing.T, recipePath string, cfg config.Config) (root string, output string) {
	t.Helper()

	root = filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder

	if err := Clone(context.Background(), Options{Config: cfg, Recipe: recipePath, Root: root, Out: &out}); err != nil {
		t.Fatalf("Clone: %v\n%s", err, out.String())
	}

	runGit(t, root, "fsck", "--no-progress")
	runGit(t, filepath.Join(root, "public", "admin", "tool", "mulib"), "fsck", "--no-progress")

	return root, out.String()
}

// alternates returns the object stores a checkout borrows from, empty when none.
func alternates(t *testing.T, root string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(root, ".git", "objects", "info", "alternates"))
	if os.IsNotExist(err) {
		return ""
	}

	if err != nil {
		t.Fatal(err)
	}

	return strings.TrimSpace(string(data))
}

func TestCacheCreatesRepos(t *testing.T) {
	_, cfg, _ := cacheFixture(t)

	out, err := runCache(t, cfg, "")
	if err != nil {
		t.Fatalf("Cache: %v\n%s", err, out)
	}

	for _, key := range []string{"github.com/moodle/moodle.git", "github.com/mutms/moodle-tool_mulib.git"} {
		repo := filepath.Join(cfg.GitCacheDir, key)

		if !isBareRepo(repo) {
			t.Fatalf("%s was not created:\n%s", repo, out)
		}

		if info, err := os.Stat(repo); err != nil || info.Mode().Perm()&0o055 != 0o055 {
			t.Errorf("%s is not readable by other users: %v", repo, info.Mode())
		}

		if got := strings.TrimSpace(gitOut(t, repo, "config", "gc.pruneExpire")); got != "never" {
			t.Errorf("%s: gc.pruneExpire = %q, want never", key, got)
		}

		if got := strings.TrimSpace(gitOut(t, repo, "config", "remote.origin.fetch")); got != cacheFetchRefspec {
			t.Errorf("%s: remote.origin.fetch = %q", key, got)
		}

		if got := strings.TrimSpace(gitOut(t, repo, "config", "remote.origin.url")); got != "https://github.com/"+strings.TrimPrefix(key, "github.com/") {
			t.Errorf("%s: origin = %q", key, got)
		}
	}

	// Only github.com origins are cached, and no temporary clones are left.
	entries, err := os.ReadDir(cfg.GitCacheDir)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 1 || entries[0].Name() != "github.com" {
		t.Errorf("unexpected cache contents: %v", entries)
	}

	entries, err = os.ReadDir(filepath.Join(cfg.GitCacheDir, "github.com", "mutms"))
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 1 {
		t.Errorf("unexpected files next to the plugin cache: %v", entries)
	}
}

func TestCacheRefreshNeverPrunes(t *testing.T) {
	_, cfg, src := cacheFixture(t)
	upstream := filepath.Join(src, "moodle", "moodle.git")
	cached := filepath.Join(cfg.GitCacheDir, moodleCacheKey)

	runGit(t, upstream, "branch", "short-lived")

	if out, err := runCache(t, cfg, ""); err != nil {
		t.Fatalf("Cache: %v\n%s", err, out)
	}

	runGit(t, upstream, "branch", "-D", "short-lived")
	runGit(t, upstream, "branch", "new-branch")

	out, err := runCache(t, cfg, "")
	if err != nil {
		t.Fatalf("Cache: %v\n%s", err, out)
	}

	if !strings.Contains(out, cached+": refreshing") {
		t.Errorf("existing repo was not refreshed:\n%s", out)
	}

	refs := gitOut(t, cached, "for-each-ref", "--format=%(refname)", "refs/heads")
	for _, want := range []string{"refs/heads/short-lived", "refs/heads/new-branch"} {
		if !strings.Contains(refs, want) {
			t.Errorf("cache is missing %s:\n%s", want, refs)
		}
	}
}

func TestCacheFromMirror(t *testing.T) {
	_, cfg, src := cacheFixture(t)
	cached := filepath.Join(cfg.GitCacheDir, moodleCacheKey)

	if out, err := runCache(t, cfg, "file://"+src); err != nil {
		t.Fatalf("Cache: %v\n%s", err, out)
	}

	if got := strings.TrimSpace(gitOut(t, cached, "config", "remote.origin.url")); got != "file://"+src+"/moodle/moodle.git" {
		t.Errorf("origin = %q, want the mirror", got)
	}

	// An scp-like base gets no slash after the colon. git@mirror: is
	// redirected to src, as git@github.com: is.
	t.Setenv("GIT_CONFIG_COUNT", "3")
	t.Setenv("GIT_CONFIG_KEY_2", "url.file://"+src+"/.insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_2", "git@mirror:")

	if out, err := runCache(t, cfg, "git@mirror:"); err != nil {
		t.Fatalf("Cache: %v\n%s", err, out)
	}

	if got := strings.TrimSpace(gitOut(t, cached, "config", "remote.origin.url")); got != "git@mirror:moodle/moodle.git" {
		t.Errorf("origin = %q, want the scp-like mirror", got)
	}

	// A later run without the mirror points the repo back at GitHub.
	if out, err := runCache(t, cfg, ""); err != nil {
		t.Fatalf("Cache: %v\n%s", err, out)
	}

	if got := strings.TrimSpace(gitOut(t, cached, "config", "remote.origin.url")); got != "https://github.com/moodle/moodle.git" {
		t.Errorf("origin = %q, want GitHub", got)
	}
}

func TestCacheContinuesAfterAFailure(t *testing.T) {
	_, cfg, _ := cacheFixture(t)
	writePluginEntry(t, cfg.PluginsDir, "tool_missing", "https://github.com/mutms/moodle-tool_missing.git")

	out, err := runCache(t, cfg, "")
	if err == nil || !strings.Contains(err.Error(), "1 of 3") {
		t.Fatalf("err = %v, want 1 of 3 failed\n%s", err, out)
	}

	if !isBareRepo(filepath.Join(cfg.GitCacheDir, "github.com/mutms/moodle-tool_mulib.git")) {
		t.Error("a later repository was not cached after the failure")
	}

	if _, err := os.Stat(filepath.Join(cfg.GitCacheDir, "github.com/mutms/moodle-tool_missing.git")); !os.IsNotExist(err) {
		t.Error("the failed repository was left behind")
	}

	entries, err := os.ReadDir(filepath.Join(cfg.GitCacheDir, "github.com", "mutms"))
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 1 {
		t.Errorf("half a repository left behind: %v", entries)
	}
}

func TestCacheNeedsItsDirectory(t *testing.T) {
	_, cfg, _ := cacheFixture(t)

	missing := cfg
	missing.GitCacheDir = filepath.Join(t.TempDir(), "missing")

	if _, err := runCache(t, missing, ""); err == nil || !strings.Contains(err.Error(), "mpd --vm-setup") {
		t.Errorf("missing directory: err = %v", err)
	}

	if _, err := os.Stat(missing.GitCacheDir); !os.IsNotExist(err) {
		t.Error("the cache directory was created")
	}

	disabled := cfg
	disabled.GitCacheDir = ""

	if _, err := runCache(t, disabled, ""); err == nil || !strings.Contains(err.Error(), config.EnvGitCacheDir) {
		t.Errorf("disabled cache: err = %v", err)
	}
}

func TestCloneUsesTheCache(t *testing.T) {
	recipePath, cfg, _ := cacheFixture(t)

	if out, err := runCache(t, cfg, ""); err != nil {
		t.Fatalf("Cache: %v\n%s", err, out)
	}

	root, out := cloneWith(t, recipePath, cfg)

	moodle := filepath.Join(cfg.GitCacheDir, moodleCacheKey)
	if got := alternates(t, root); got != filepath.Join(moodle, "objects") {
		t.Errorf("core alternates = %q", got)
	}

	mulib := filepath.Join(cfg.GitCacheDir, "github.com/mutms/moodle-tool_mulib.git")
	if got := alternates(t, filepath.Join(root, "public", "admin", "tool", "mulib")); got != filepath.Join(mulib, "objects") {
		t.Errorf("plugin alternates = %q", got)
	}

	if !strings.Contains(out, "using git cache "+moodle) || !strings.Contains(out, "using git cache "+mulib) {
		t.Errorf("cache use not reported:\n%s", out)
	}
}

func TestCloneWithoutTheCache(t *testing.T) {
	recipePath, cfg, _ := cacheFixture(t)

	// An empty cache directory, then a disabled cache: both clone the plain way.
	for _, dir := range []string{cfg.GitCacheDir, ""} {
		cfg.GitCacheDir = dir

		root, out := cloneWith(t, recipePath, cfg)

		if alternates(t, root) != "" || strings.Contains(out, "using git cache") {
			t.Errorf("cache %q: plain clone expected:\n%s", dir, out)
		}
	}
}

func TestCacheSourceBase(t *testing.T) {
	for source, want := range map[string]string{
		"":                         DefaultCacheSource,
		"https://git.example.org":  "https://git.example.org/",
		"https://git.example.org/": "https://git.example.org/",
		"git@git.example.org":      "git@git.example.org:",
		"git@git.example.org:":     "git@git.example.org:",
		"git@git.example.org:sub":  "git@git.example.org:sub/",
		"/srv/mirrors":             "/srv/mirrors/",
	} {
		if got := cacheSourceBase(source); got != want {
			t.Errorf("cacheSourceBase(%q) = %q, want %q", source, got, want)
		}
	}
}
