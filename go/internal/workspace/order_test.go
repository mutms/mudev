package workspace

import (
	"os"
	"slices"
	"testing"
)

func TestAncestorsFirstOtherwiseKeepsRecipeOrder(t *testing.T) {
	var plugins []resolvedPlugin

	for _, path := range []string{"mod/z", "tool/cert/element/a", "tool/b", "tool/cert", "auth/a"} {
		plugins = append(plugins, resolvedPlugin{Path: path})
	}

	var got []string

	for _, p := range ancestorsFirst(plugins) {
		got = append(got, p.Path)
	}

	want := []string{"mod/z", "tool/cert", "tool/cert/element/a", "tool/b", "auth/a"}

	if !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

// A resumed workspace records its plugins in another order than the recipe now
// has; reordering must fix that and keep what the recipe does not name.
func TestReorderAndEnumerateFollowTheRecipe(t *testing.T) {
	entry := func(name, relpath string) map[string]any {
		return map[string]any{
			"name":    name,
			"relpath": relpath,
			"source": map[string]any{"git": map[string]any{
				"remotes": map[string]any{"origin": "https://example.com/x.git"},
				"ref":     "origin/main",
			}},
		}
	}

	live := &Live{
		Base: map[string]any{
			"mdlbranch": "503",
			"source": map[string]any{"git": map[string]any{
				"remotes": map[string]any{"origin": "https://example.com/core.git"},
				"ref":     "origin/main",
			}},
		},
		Plugins: []map[string]any{
			entry("mutms/tool_added", "public/admin/tool/added"),
			entry("mutms/tool_a", "public/admin/tool/a"),
			entry("mutms/tool_z", "public/admin/tool/z"),
		},
	}

	live.Reorder([]string{"mutms/tool_z", "mutms/tool_a"})

	root := t.TempDir()

	if err := live.Save(root); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(LivePath(root)); err != nil {
		t.Fatal(err)
	}

	ws, err := Enumerate(root)
	if err != nil {
		t.Fatalf("Enumerate: %v", err)
	}

	var got []string

	for _, repo := range ws.Repos {
		got = append(got, repo.Name)
	}

	want := []string{"", "mutms/tool_z", "mutms/tool_a", "mutms/tool_added"}

	if !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}
