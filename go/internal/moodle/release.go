package moodle

import (
	"fmt"
	"regexp"
	"strconv"
)

// Release is a MuTMS $plugin->release such as v5.3.2.01, or v5.3.2.01+ while
// the next release is being developed.
type Release struct {
	// Point is the Moodle point release the plugin release follows: 2 in
	// v5.3.2.01.
	Point int

	// Build counts the plugin releases after that Moodle release: 1 in
	// v5.3.2.01.
	Build int

	// Dev marks a development release, written with a trailing "+".
	Dev bool

	// branch is the Moodle branch code, 503 for v5.3.x.
	branch int
}

var releasePattern = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)\.(\d\d)(\+?)$`)

// ParseRelease reads a MuTMS release for a Moodle branch: v5.3.x.yy on 503,
// optionally followed by "+".
func ParseRelease(release, mdlbranch string) (Release, error) {
	code, err := strconv.Atoi(mdlbranch)
	if err != nil {
		return Release{}, fmt.Errorf("mdlbranch %q is not a Moodle branch code", mdlbranch)
	}

	match := releasePattern.FindStringSubmatch(release)
	if match == nil {
		return Release{}, fmt.Errorf("release %q is not v%d.%d.x.yy", release, code/100, code%100)
	}

	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])

	if major != code/100 || minor != code%100 {
		return Release{}, fmt.Errorf("release %q is not a %s release", release, mdlbranch)
	}

	point, _ := strconv.Atoi(match[3])
	build, _ := strconv.Atoi(match[4])

	return Release{Point: point, Build: build, Dev: match[5] == "+", branch: code}, nil
}

// String spells the release as version.php does.
func (r Release) String() string {
	plus := ""
	if r.Dev {
		plus = "+"
	}

	return fmt.Sprintf("v%d.%d.%d.%02d%s", r.branch/100, r.branch%100, r.Point, r.Build, plus)
}

// Final is the release without the development "+".
func (r Release) Final() Release {
	r.Dev = false

	return r
}

// Before reports whether r is an earlier release than other; the "+" does not
// count.
func (r Release) Before(other Release) bool {
	if r.Point != other.Point {
		return r.Point < other.Point
	}

	return r.Build < other.Build
}

// pluginReleaseAssignment matches the whole $plugin->release assignment value.
var pluginReleaseAssignment = regexp.MustCompile(`(\$plugin->release\s*=\s*)'[^']*'`)

// SetPluginRelease rewrites the $plugin->release of a version.php, which must
// have exactly one.
func SetPluginRelease(content []byte, release string) ([]byte, error) {
	matches := pluginReleaseAssignment.FindAllIndex(content, -1)

	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no $plugin->release assignment found")

	case 1:
		// The one expected case.

	default:
		return nil, fmt.Errorf("%d $plugin->release assignments found, expected one", len(matches))
	}

	return pluginReleaseAssignment.ReplaceAll(content, []byte("${1}'"+release+"'")), nil
}
