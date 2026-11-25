// Package update checks for and installs new breview releases.
package update

import (
	"regexp"
	"strconv"
	"strings"
)

// Version is a parsed semantic version.
type Version struct {
	Major, Minor, Patch uint64
	Pre                 []string // pre-release identifiers, empty for a release
}

var (
	semverRe = regexp.MustCompile(`^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z.-]+)?$`)
	// gitDescribeRe matches the pre-release part `git describe` produces for a
	// build that is ahead of a tag: "3-gabc1234".
	gitDescribeRe = regexp.MustCompile(`^\d+-g[0-9a-f]{4,}`)
)

// ParseVersion parses "1.2.3", "v1.2.3", "1.2.3-rc.1" (build metadata is ignored).
func ParseVersion(s string) (Version, bool) {
	m := semverRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return Version{}, false
	}
	var v Version
	v.Major, _ = strconv.ParseUint(m[1], 10, 64)
	v.Minor, _ = strconv.ParseUint(m[2], 10, 64)
	v.Patch, _ = strconv.ParseUint(m[3], 10, 64)
	if m[4] != "" {
		v.Pre = strings.Split(m[4], ".")
	}
	return v, true
}

// IsRelease reports whether s is the version of a published release build:
// valid semver that is not a dirty or git-describe development build. "dev",
// "" and "v0.2.0-3-gabc123-dirty" are not releases and never self-update.
func IsRelease(s string) bool {
	v, ok := ParseVersion(s)
	if !ok || strings.Contains(s, "dirty") {
		return false
	}
	return len(v.Pre) == 0 || !gitDescribeRe.MatchString(strings.Join(v.Pre, "."))
}

// Compare returns -1, 0 or 1 following semver precedence: a pre-release sorts
// before its release, and identifiers compare numerically when both are numeric.
func Compare(a, b Version) int {
	for _, p := range [][2]uint64{{a.Major, b.Major}, {a.Minor, b.Minor}, {a.Patch, b.Patch}} {
		if c := cmpUint(p[0], p[1]); c != 0 {
			return c
		}
	}
	switch {
	case len(a.Pre) == 0 && len(b.Pre) == 0:
		return 0
	case len(a.Pre) == 0:
		return 1
	case len(b.Pre) == 0:
		return -1
	}
	for i := 0; i < len(a.Pre) && i < len(b.Pre); i++ {
		if c := cmpIdent(a.Pre[i], b.Pre[i]); c != 0 {
			return c
		}
	}
	return cmpUint(uint64(len(a.Pre)), uint64(len(b.Pre)))
}

// CompareStrings compares two version strings; ok is false when either is not semver.
func CompareStrings(a, b string) (c int, ok bool) {
	va, oka := ParseVersion(a)
	vb, okb := ParseVersion(b)
	if !oka || !okb {
		return 0, false
	}
	return Compare(va, vb), true
}

func cmpUint(a, b uint64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func cmpIdent(a, b string) int {
	na, ea := strconv.ParseUint(a, 10, 64)
	nb, eb := strconv.ParseUint(b, 10, 64)
	switch {
	case ea == nil && eb == nil:
		return cmpUint(na, nb)
	case ea == nil:
		return -1 // numeric identifiers sort before alphanumeric ones
	case eb == nil:
		return 1
	}
	return strings.Compare(a, b)
}

// Normalize strips a leading "v": "v0.3.0" -> "0.3.0".
func Normalize(s string) string { return strings.TrimPrefix(strings.TrimSpace(s), "v") }

// Tag returns the git tag of a version: "0.3.0" -> "v0.3.0".
func Tag(s string) string { return "v" + Normalize(s) }
