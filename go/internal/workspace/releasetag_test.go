package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// releaseTagFixture is a pushed release of two plugins, with release notes.
func releaseTagFixture(t *testing.T) string {
	t.Helper()

	root := releasePushFixture(t)

	commitVersion(t, root, "mulib", "tool_mulib", "v5.3.2.01", "v5.3.2.01", "")
	commitVersion(t, root, "muprog", "tool_muprog", "v5.3.2.01", "v5.3.2.01",
		"$plugin->dependencies = ['tool_mulib' => 2026122753];\n")

	return root
}

// commitVersion commits and pushes a version.php declaring release, and a
// CHANGELOG.md whose newest entry is notes.
func commitVersion(t *testing.T, root, plugin, component, release, notes, extra string) {
	t.Helper()

	dir := filepath.Join(root, "public", "admin", "tool", plugin)
	content := "<?php\n$plugin->component = '" + component + "';\n" +
		"$plugin->version = 2026122753;\n$plugin->release = '" + release + "';\n" + extra

	if err := os.WriteFile(filepath.Join(dir, "version.php"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	changelog := "# Change log\n\n## [" + notes + "](https://github.com/mutms/moodle-" + component + "/) - 2026-12-27\n\n- Initial release\n"

	if err := os.WriteFile(filepath.Join(dir, "CHANGELOG.md"), []byte(changelog), 0o644); err != nil {
		t.Fatal(err)
	}

	runGit(t, dir, "add", "--all")
	runGit(t, dir, "commit", "--quiet", "--message", "release")
	runGit(t, dir, "push", "--quiet", "origin", "MOODLE_503_DEV")
}

func runTagStep(step func(context.Context, ReleaseTagOptions) error, root, path, typed string) (string, error) {
	var out strings.Builder

	err := step(context.Background(), ReleaseTagOptions{
		Config: testConfig(),
		Root:   root,
		Path:   path,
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

	if _, err := runTagStep(ReleaseTag, root, "", "yes\n"); err == nil {
		t.Fatal("tagged without confirmation")
	}

	if local, _ := pluginTags(t, root, "mulib"); local != "" {
		t.Fatalf("tags after refusal: %q", local)
	}

	if out, err := runTagStep(ReleaseTag, root, "", "tag\n"); err != nil {
		t.Fatalf("ReleaseTag: %v\n%s", err, out)
	}

	if local, remote := pluginTags(t, root, "muprog"); local != "v5.3.2.01" || remote != "" {
		t.Fatalf("after tag: local %q, remote %q", local, remote)
	}

	// The second run finds branches and tags already there.
	for range 2 {
		if out, err := releasePushIn(root, ""); err != nil {
			t.Fatalf("ReleasePush: %v\n%s", err, out)
		}
	}

	if _, remote := pluginTags(t, root, "mulib"); !strings.Contains(remote, "refs/tags/v5.3.2.01") {
		t.Errorf("tag not pushed: %q", remote)
	}
}

func TestReleaseTagUsesEachPluginsOwnRelease(t *testing.T) {
	root := releaseTagFixture(t)

	commitVersion(t, root, "muprog", "tool_muprog", "v5.3.2.02", "v5.3.2.02", "")

	if out, err := runTagStep(ReleaseTag, root, "", "tag\n"); err != nil {
		t.Fatalf("ReleaseTag: %v\n%s", err, out)
	}

	if local, _ := pluginTags(t, root, "mulib"); local != "v5.3.2.01" {
		t.Errorf("mulib tags: %q", local)
	}

	if local, _ := pluginTags(t, root, "muprog"); local != "v5.3.2.02" {
		t.Errorf("muprog tags: %q", local)
	}
}

func TestReleaseTagOnePlugin(t *testing.T) {
	root := releaseTagFixture(t)

	// mulib is not ready, which does not matter when only muprog is tagged.
	commitVersion(t, root, "mulib", "tool_mulib", "v5.3.2.01+", "Unreleased", "")

	if out, err := runTagStep(ReleaseTag, root, "public/admin/tool/muprog/", "tag\n"); err != nil {
		t.Fatalf("ReleaseTag: %v\n%s", err, out)
	}

	if local, _ := pluginTags(t, root, "muprog"); local != "v5.3.2.01" {
		t.Errorf("muprog tags: %q", local)
	}

	if local, _ := pluginTags(t, root, "mulib"); local != "" {
		t.Errorf("mulib tagged: %q", local)
	}

	if _, err := runTagStep(ReleaseTag, root, "public/admin/tool/certificate", "tag\n"); err == nil ||
		!strings.Contains(err.Error(), "not a release-managed plugin") {
		t.Errorf("a plugin that is not release-managed: %v", err)
	}
}

func TestReleaseTagRefusesUnreleasedPlugins(t *testing.T) {
	cases := map[string]struct {
		release, notes, want string
	}{
		"development": {"v5.3.2.01+", "Unreleased", "is not a 503 release"},
		"no notes":    {"v5.3.2.02", "v5.3.2.01", "starts with [v5.3.2.01], expected release notes for v5.3.2.02"},
		"open notes":  {"v5.3.2.02", "Unreleased", "starts with [Unreleased]"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root := releaseTagFixture(t)

			commitVersion(t, root, "muprog", "tool_muprog", c.release, c.notes, "")

			out, err := runTagStep(ReleaseTag, root, "", "tag\n")
			if err == nil || !strings.Contains(out, c.want) {
				t.Fatalf("err = %v, output:\n%s", err, out)
			}

			if local, _ := pluginTags(t, root, "mulib"); local != "" {
				t.Errorf("tagged despite the problem: %q", local)
			}
		})
	}
}

func TestReleaseTagNeverMovesATag(t *testing.T) {
	root := releaseTagFixture(t)

	if out, err := runTagStep(ReleaseTag, root, "", "tag\n"); err != nil {
		t.Fatalf("ReleaseTag: %v\n%s", err, out)
	}

	dir := filepath.Join(root, "public", "admin", "tool", "muprog")
	runGit(t, dir, "commit", "--quiet", "--allow-empty", "--message", "forgot to bump")

	out, err := runTagStep(ReleaseTag, root, "", "tag\n")
	if err == nil || !strings.Contains(out, "already exists on another commit") {
		t.Fatalf("err = %v, output:\n%s", err, out)
	}
}
