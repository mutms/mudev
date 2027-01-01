package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// releasePushFixture is releaseFixture without the plugin left on an older
// branch, which release push rightly refuses.
func releasePushFixture(t *testing.T) string {
	t.Helper()

	// The tests commit in cloned checkouts, which must not depend on the
	// developer's identity or commit signing.
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)

	for _, name := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		t.Setenv(name+"_NAME", "t")
		t.Setenv(name+"_EMAIL", "t@example.org")
	}

	root := releaseFixture(t, "503", "mutms")

	live, err := LoadLive(root)
	if err != nil {
		t.Fatal(err)
	}

	live.RemovePlugin("mutms/tool_mutrain")

	if err := live.Save(root); err != nil {
		t.Fatal(err)
	}

	return root
}

func releasePushIn(root, path string) (string, error) {
	var out strings.Builder

	err := ReleasePush(context.Background(), ReleasePushOptions{Config: testConfig(), Root: root, Path: path, Out: &out})

	return out.String(), err
}

func stableExists(t *testing.T, root string, plugin string) bool {
	t.Helper()

	dir := filepath.Join(root, "public", "admin", "tool", plugin)

	return gitOut(t, dir, "ls-remote", "--heads", "origin", "MOODLE_503_STABLE") != ""
}

// taggedFixture is releaseTagFixture with both plugins tagged.
func taggedFixture(t *testing.T) string {
	t.Helper()

	root := releaseTagFixture(t)

	if out, err := runTagStep(ReleaseTag, root, "", "tag\n"); err != nil {
		t.Fatalf("ReleaseTag: %v\n%s", err, out)
	}

	return root
}

func TestReleasePushPublishesStable(t *testing.T) {
	root := taggedFixture(t)

	if out, err := releasePushIn(root, ""); err != nil {
		t.Fatalf("ReleasePush: %v\n%s", err, out)
	}

	if !stableExists(t, root, "mulib") || !stableExists(t, root, "muprog") {
		t.Error("stable branch not pushed")
	}

	if stableExists(t, root, "certificate") {
		t.Error("a plugin that is not release-managed was pushed")
	}

	out, err := releasePushIn(root, "")
	if err != nil || !strings.Contains(out, "2 already up to date") {
		t.Errorf("second run: %v\n%s", err, out)
	}
}

func TestReleasePushPushesNothingWhenOnePluginIsNotReady(t *testing.T) {
	cases := map[string]struct {
		spoil func(t *testing.T, dir string)
		want  string
	}{
		"dirty": {func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, "new.txt"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}, "uncommitted"},
		"unpushed": {func(t *testing.T, dir string) {
			runGit(t, dir, "commit", "--quiet", "--allow-empty", "--message", "local")
		}, "push or pull first"},
		"wrong branch": {func(t *testing.T, dir string) {
			runGit(t, dir, "switch", "--quiet", "--create", "feature")
		}, "on branch feature"},
		"stable conflict": {func(t *testing.T, dir string) {
			runGit(t, dir, "switch", "--quiet", "--create", "other")
			runGit(t, dir, "commit", "--quiet", "--allow-empty", "--message", "hotfix")
			runGit(t, dir, "push", "--quiet", "origin", "other:MOODLE_503_STABLE")
			runGit(t, dir, "switch", "--quiet", "MOODLE_503_DEV")
		}, "merge them first"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root := taggedFixture(t)

			c.spoil(t, filepath.Join(root, "public", "admin", "tool", "muprog"))

			out, err := releasePushIn(root, "")
			if err == nil || !strings.Contains(out, c.want) {
				t.Fatalf("err = %v, output:\n%s", err, out)
			}

			// mulib is fine and comes first, yet must not have been pushed.
			if stableExists(t, root, "mulib") {
				t.Error("pushed despite another plugin not being ready")
			}
		})
	}

}

func TestReleasePushPublishesAPatchedCore(t *testing.T) {
	root := taggedFixture(t)

	const dev = "patch/mutenancy/MOODLE_503_DEV"

	runGit(t, root, "switch", "--quiet", "--create", dev)
	runGit(t, root, "push", "--quiet", "origin", dev)

	live, err := LoadLive(root)
	if err != nil {
		t.Fatal(err)
	}

	sourceGitOf(t, live.Base)["ref"] = "origin/" + dev
	live.Base["localbranch"] = dev

	if err := live.Save(root); err != nil {
		t.Fatal(err)
	}

	if out, err := releasePushIn(root, ""); err != nil {
		t.Fatalf("ReleasePush: %v\n%s", err, out)
	}

	if gitOut(t, root, "ls-remote", "--heads", "origin", "patch/mutenancy/MOODLE_503_STABLE") == "" {
		t.Error("core stable branch not pushed")
	}
}

func TestReleasePushNeedsTheReleaseTag(t *testing.T) {
	root := releaseTagFixture(t)

	// Only mulib is tagged.
	if out, err := runTagStep(ReleaseTag, root, "public/admin/tool/mulib", "tag\n"); err != nil {
		t.Fatalf("ReleaseTag: %v\n%s", err, out)
	}

	out, err := releasePushIn(root, "")
	if err == nil || !strings.Contains(out, `no tag "v5.3.2.01" on the commit being released`) {
		t.Fatalf("err = %v, output:\n%s", err, out)
	}

	if stableExists(t, root, "mulib") {
		t.Error("branch pushed although muprog is not tagged")
	}

	if _, remote := pluginTags(t, root, "mulib"); remote != "" {
		t.Errorf("tag pushed: %q", remote)
	}
}

func TestReleasePushOnePlugin(t *testing.T) {
	root := releaseTagFixture(t)

	if out, err := runTagStep(ReleaseTag, root, "public/admin/tool/muprog", "tag\n"); err != nil {
		t.Fatalf("ReleaseTag: %v\n%s", err, out)
	}

	// mulib is untagged and core is on a development branch: neither matters.
	if out, err := releasePushIn(root, "public/admin/tool/muprog"); err != nil {
		t.Fatalf("ReleasePush: %v\n%s", err, out)
	}

	if !stableExists(t, root, "muprog") {
		t.Error("muprog stable branch not pushed")
	}

	if _, remote := pluginTags(t, root, "muprog"); !strings.Contains(remote, "refs/tags/v5.3.2.01") {
		t.Errorf("muprog tag not pushed: %q", remote)
	}

	if stableExists(t, root, "mulib") {
		t.Error("mulib pushed although only muprog was asked for")
	}

	if _, err := releasePushIn(root, "public/admin/tool/nothere"); err == nil {
		t.Error("an unknown path must be refused")
	}
}
