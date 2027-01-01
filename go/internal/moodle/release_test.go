package moodle

import (
	"strings"
	"testing"
)

func TestParseRelease(t *testing.T) {
	r, err := ParseRelease("v5.3.2.01+", "503")
	if err != nil || r.Point != 2 || r.Build != 1 || !r.Dev || r.String() != "v5.3.2.01+" {
		t.Fatalf("ParseRelease = %+v, %v", r, err)
	}

	if r.Final().String() != "v5.3.2.01" {
		t.Errorf("Final = %s", r.Final())
	}

	later, _ := ParseRelease("v5.3.10.01", "503")
	if !r.Before(later) || later.Before(r) {
		t.Error("v5.3.2.01 must come before v5.3.10.01")
	}

	for _, bad := range []string{"v5.2.2.01", "5.3.2.01", "v5.3.2.1", "v5.3.2.01++", "v5.3.2.01-beta"} {
		if _, err := ParseRelease(bad, "503"); err == nil {
			t.Errorf("ParseRelease(%q) should fail", bad)
		}
	}
}

func TestSetPluginRelease(t *testing.T) {
	got, err := SetPluginRelease([]byte("$plugin->release  = 'v5.3.2.01';\n"), "v5.3.2.01+")
	if err != nil || string(got) != "$plugin->release  = 'v5.3.2.01+';\n" {
		t.Errorf("SetPluginRelease = %q, %v", got, err)
	}

	if _, err := SetPluginRelease([]byte("$plugin->version = 1;\n"), "v5.3.2.01"); err == nil {
		t.Error("a version.php without a release must be refused")
	}
}

func TestChangelogEntries(t *testing.T) {
	log := []byte("# Change log\n\nIntro.\n\n## [v5.3.2.01](https://example.org/) - 2026-12-27\n\n- Initial release\n")

	if got := NewestEntry(log); got != "v5.3.2.01" {
		t.Errorf("NewestEntry = %q", got)
	}

	open, err := OpenUnreleased(log, "auth_musaml", "v5.3.2.01", "MOODLE_503_DEV")
	if err != nil {
		t.Fatal(err)
	}

	want := "# Change log\n\nIntro.\n\n" +
		"## [Unreleased](https://github.com/mutms/moodle-auth_musaml/compare/v5.3.2.01...MOODLE_503_DEV)\n\n- No changes\n\n" +
		"## [v5.3.2.01](https://example.org/) - 2026-12-27\n\n- Initial release\n"
	if string(open) != want {
		t.Errorf("OpenUnreleased:\n%s", open)
	}

	if _, err := OpenUnreleased(open, "auth_musaml", "v5.3.2.01", "MOODLE_503_DEV"); err == nil {
		t.Error("a second [Unreleased] must be refused")
	}

	closed, err := CloseUnreleased(open, "auth_musaml", "v5.3.2.01", "v5.3.2.02", "2027-01-05")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(closed), "\n## [v5.3.2.02](https://github.com/mutms/moodle-auth_musaml/compare/v5.3.2.01...v5.3.2.02) - 2027-01-05\n\n- No changes\n\n## [v5.3.2.01]") {
		t.Errorf("CloseUnreleased:\n%s", closed)
	}

	if _, err := CloseUnreleased(log, "auth_musaml", "v5.3.2.01", "v5.3.2.02", "2027-01-05"); err == nil {
		t.Error("closing without [Unreleased] must be refused")
	}

	fresh, err := OpenUnreleased([]byte("# Change log\n"), "auth_musaml", "v5.3.2.01", "MOODLE_503_DEV")
	if err != nil || NewestEntry(fresh) != UnreleasedEntry || !strings.HasSuffix(string(fresh), "- No changes\n") {
		t.Errorf("OpenUnreleased on an empty log = %q, %v", fresh, err)
	}
}
