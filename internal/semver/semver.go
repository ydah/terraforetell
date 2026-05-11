package semver

import (
	"regexp"
	"strconv"
)

type Version struct {
	Major    int
	Minor    int
	Patch    int
	Original string
}

var versionPattern = regexp.MustCompile(`v?(\d+)(?:\.(\d+))?(?:\.(\d+))?`)
var releaseVersionPattern = regexp.MustCompile(`v?(\d+\.\d+\.\d+(?:[-+][A-Za-z0-9_.-]+)?)`)

func Parse(value string) (Version, bool) {
	match := versionPattern.FindStringSubmatch(value)
	if match == nil {
		return Version{}, false
	}
	major, _ := strconv.Atoi(match[1])
	minor := 0
	patch := 0
	if match[2] != "" {
		minor, _ = strconv.Atoi(match[2])
	}
	if match[3] != "" {
		patch, _ = strconv.Atoi(match[3])
	}
	return Version{Major: major, Minor: minor, Patch: patch, Original: value}, true
}

func Compare(left, right string) int {
	a, okA := Parse(left)
	b, okB := Parse(right)
	if !okA || !okB {
		return 0
	}
	if a.Major != b.Major {
		if a.Major > b.Major {
			return 1
		}
		return -1
	}
	if a.Minor != b.Minor {
		if a.Minor > b.Minor {
			return 1
		}
		return -1
	}
	if a.Patch != b.Patch {
		if a.Patch > b.Patch {
			return 1
		}
		return -1
	}
	return 0
}

func Jump(fromVersion, toVersion string) string {
	from, okFrom := Parse(fromVersion)
	to, okTo := Parse(toVersion)
	if !okFrom || !okTo {
		return "unknown"
	}
	if from.Major != to.Major {
		return "major"
	}
	if from.Minor != to.Minor {
		return "minor"
	}
	if from.Patch != to.Patch {
		return "patch"
	}
	return "unknown"
}

func VersionFromConstraint(constraint string) string {
	parsed, ok := Parse(constraint)
	if !ok {
		return ""
	}
	return strconv.Itoa(parsed.Major) + "." + strconv.Itoa(parsed.Minor) + "." + strconv.Itoa(parsed.Patch)
}

func NormalizeReleaseVersion(value string) string {
	match := releaseVersionPattern.FindStringSubmatch(value)
	if match == nil {
		return ""
	}
	return match[1]
}

func InRange(version, fromVersion, toVersion string) bool {
	if fromVersion != "" && Compare(version, fromVersion) <= 0 {
		return false
	}
	if toVersion != "" && Compare(version, toVersion) > 0 {
		return false
	}
	return true
}
