package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// releaseTagFixture is a pushed, consistent release of two plugins.
func releaseTagFixture(t *testing.T) string {
	t.Helper()

	root := releasePushFixture(t)

	commitVersion(t, root, "mulib", "tool_mulib", "v5.3.2.01", "")
	commitVersion(t, root, "muprog", "tool_muprog", "v5.3.2.01",
		"$plugin->dependencies = ['tool_mulib' => 2026122753];\n")

	return root
}

func commitVersion(t *testing.T, root, plugin, component, release, extra string) {
	t.Helper()

	dir := filepath.Join(root, "public", "admin", "tool", plugin)
	content := "<?php\n$plugin->component = '" + component + "';\n" +
		"$plugin->version = 2026122753;\n$plugin->release = '" + release + "';\n" + extra

	if err := os.WriteFile(filepath.Join(dir, "version.php"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	runGit(t, dir, "commit", "--quiet", "--all", "--message", "release")
	runGit(t, dir, "push", "--quiet", "origin", "MOODLE_503_DEV")
}

func runTagStep(step func(context.Context, ReleaseTagOptions) error, root, typed string) (string, error) {
	var out strings.Builder

	err := step(context.Background(), ReleaseTagOptions{
		Config: testConfig(),
		Root:   root,
		In:     strings.NewReader(typed),
		Out:    &out,
	})

	return out.String(), err
}

func pluginTags(t *testing.T, root, plugin string) (local, remote string) {
	t.Helper()

	dir := filepath.Join(root, "public", "admin", "tool", plugin)

	return gitOut(t, dir, "tag", "--list"), gitOut(t, dir, "ls-remote", "--tags", "origin")
}

func TestReleaseTagAndPush(t *testing.T) {
	root := releaseTagFixture(t)

	if _, err := runTagStep(ReleaseTag, root, "yes\n"); err == nil {
		t.Fatal("tagged without confirmation")
	}

	if local, _ := pluginTags(t, root, "mulib"); local != "" {
		t.Fatalf("tags after refusal: %q", local)
	}

	if out, err := runTagStep(ReleaseTag, root, "tag\n"); err != nil {
		t.Fatalf("ReleaseTag: %v\n%s", err, out)
	}

	if local, remote := pluginTags(t, root, "muprog"); local != "v5.3.2.01" || remote != "" {
		t.Fatalf("after tag: local %q, remote %q", local, remote)
	}

	// The second run finds branches and tags already there.
	for range 2 {
		if out, err := releasePushIn(root); err != nil {
			t.Fatalf("ReleasePush: %v\n%s", err, out)
		}
	}

	if _, remote := pluginTags(t, root, "mulib"); !strings.Contains(remote, "refs/tags/v5.3.2.01") {
		t.Errorf("tag not pushed: %q", remote)
	}
}

func TestReleaseTagRefusesInconsistentPlugins(t *testing.T) {
	cases := map[string]struct {
		release, extra, want string
	}{
		"release":     {"v5.3.2.02", "", "but public/admin/tool/mulib has"},
		"development": {"v5.3.2.01+", "", "is not a 503 release"},
		"dependency": {"v5.3.2.01", "$plugin->dependencies = ['tool_mulib' => 2026010153];\n",
			"depends on tool_mulib"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root := releaseTagFixture(t)

			commitVersion(t, root, "muprog", "tool_muprog", c.release, c.extra)

			out, err := runTagStep(ReleaseTag, root, "tag\n")
			if err == nil || !strings.Contains(out, c.want) {
				t.Fatalf("err = %v, output:\n%s", err, out)
			}

			if local, _ := pluginTags(t, root, "mulib"); local != "" {
				t.Errorf("tagged despite the problem: %q", local)
			}
		})
	}
}

func TestReleasePushRefusesAHalfTaggedRelease(t *testing.T) {
	root := releaseTagFixture(t)

	runGit(t, filepath.Join(root, "public", "admin", "tool", "mulib"), "tag", "v5.3.2.01")

	out, err := releasePushIn(root)
	if err == nil || !strings.Contains(out, "no release tag") {
		t.Fatalf("err = %v, output:\n%s", err, out)
	}

	if stableExists(t, root, "mulib") {
		t.Error("branch pushed despite a half-tagged release")
	}

	if _, remote := pluginTags(t, root, "mulib"); remote != "" {
		t.Errorf("tag pushed: %q", remote)
	}
}
