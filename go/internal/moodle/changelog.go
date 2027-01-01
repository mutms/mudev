package moodle

import (
	"fmt"
	"regexp"
	"strings"
)

// ChangelogFile is the plugin's release notes, in the Keep a CHANGELOG format.
const ChangelogFile = "CHANGELOG.md"

// UnreleasedEntry is the name of the changelog entry collecting changes for
// the next release.
const UnreleasedEntry = "Unreleased"

// entryHeading matches a release heading: "## [v5.3.2.01](…) - 2026-12-27",
// "## [Unreleased](…)" or a heading without a link.
var entryHeading = regexp.MustCompile(`(?m)^## \[([^\]]+)\].*$`)

// NewestEntry is the name of the first release heading of a changelog, e.g.
// v5.3.2.01 or Unreleased; empty when there is none.
func NewestEntry(content []byte) string {
	match := entryHeading.FindSubmatch(content)
	if match == nil {
		return ""
	}

	return string(match[1])
}

// compareURL links the changes of one release in the plugin's repository.
func compareURL(component, from, to string) string {
	return fmt.Sprintf("https://github.com/mutms/moodle-%s/compare/%s...%s", component, from, to)
}

// OpenUnreleased adds an Unreleased entry above the newest release, comparing
// the release from with the development branch dev.
func OpenUnreleased(content []byte, component, from, dev string) ([]byte, error) {
	if NewestEntry(content) == UnreleasedEntry {
		return nil, fmt.Errorf("%s already starts with [%s]", ChangelogFile, UnreleasedEntry)
	}

	entry := fmt.Sprintf("## [%s](%s)\n\n- No changes\n\n", UnreleasedEntry, compareURL(component, from, dev))

	loc := entryHeading.FindIndex(content)
	if loc == nil {
		text := strings.TrimRight(string(content), "\n") + "\n\n" + entry

		return []byte(strings.TrimRight(text, "\n") + "\n"), nil
	}

	result := make([]byte, 0, len(content)+len(entry))
	result = append(result, content[:loc[0]]...)
	result = append(result, entry...)
	result = append(result, content[loc[0]:]...)

	return result, nil
}

// CloseUnreleased turns the Unreleased entry on top into the release to,
// dated date and comparing it with the release from.
func CloseUnreleased(content []byte, component, from, to, date string) ([]byte, error) {
	loc := entryHeading.FindSubmatchIndex(content)
	if loc == nil || string(content[loc[2]:loc[3]]) != UnreleasedEntry {
		return nil, fmt.Errorf("%s does not start with [%s], write the release notes first", ChangelogFile, UnreleasedEntry)
	}

	heading := fmt.Sprintf("## [%s](%s) - %s", to, compareURL(component, from, to), date)

	result := make([]byte, 0, len(content)+len(heading))
	result = append(result, content[:loc[0]]...)
	result = append(result, heading...)
	result = append(result, content[loc[1]:]...)

	return result, nil
}
