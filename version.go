package main

import (
	"fmt"
	"strconv"
	"strings"
)

// appVersion is replaced at release build time with -X main.appVersion=vX.Y.Z.
var appVersion = "dev"

func currentVersion() string {
	v := strings.TrimSpace(appVersion)
	if v == "" {
		return "dev"
	}
	return v
}

type semver struct {
	Major int
	Minor int
	Patch int
	Raw   string
}

func parseSemver(v string) (semver, error) {
	raw := strings.TrimSpace(v)
	s := strings.TrimPrefix(raw, "v")
	s = strings.TrimPrefix(s, "V")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 1 || len(parts) > 3 || parts[0] == "" {
		return semver{}, fmt.Errorf("无法识别版本号 %q", v)
	}
	nums := [3]int{}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return semver{}, fmt.Errorf("无法识别版本号 %q", v)
		}
		nums[i] = n
	}
	return semver{Major: nums[0], Minor: nums[1], Patch: nums[2], Raw: raw}, nil
}

// compareSemver returns -1 if a<b, 0 if equal, 1 if a>b.
// "dev" is treated as older than any numbered release.
func compareSemver(a, b string) (int, error) {
	if strings.EqualFold(strings.TrimSpace(a), "dev") && strings.EqualFold(strings.TrimSpace(b), "dev") {
		return 0, nil
	}
	if strings.EqualFold(strings.TrimSpace(a), "dev") {
		if _, err := parseSemver(b); err != nil {
			return 0, err
		}
		return -1, nil
	}
	if strings.EqualFold(strings.TrimSpace(b), "dev") {
		if _, err := parseSemver(a); err != nil {
			return 0, err
		}
		return 1, nil
	}
	av, err := parseSemver(a)
	if err != nil {
		return 0, err
	}
	bv, err := parseSemver(b)
	if err != nil {
		return 0, err
	}
	switch {
	case av.Major != bv.Major:
		if av.Major < bv.Major {
			return -1, nil
		}
		return 1, nil
	case av.Minor != bv.Minor:
		if av.Minor < bv.Minor {
			return -1, nil
		}
		return 1, nil
	case av.Patch != bv.Patch:
		if av.Patch < bv.Patch {
			return -1, nil
		}
		return 1, nil
	default:
		return 0, nil
	}
}

func versionNewer(latest, current string) (bool, error) {
	cmp, err := compareSemver(latest, current)
	if err != nil {
		return false, err
	}
	return cmp > 0, nil
}
