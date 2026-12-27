package domain

import "regexp"

// Crash contains no exception text, file names, route arguments or identifiers.
type Crash struct {
	Version string   `json:"version"`
	Android int      `json:"android"`
	Model   string   `json:"model"`
	Screen  string   `json:"screen"`
	Frames  []string `json:"frames"`
}
type CrashGroup struct {
	Signature string `json:"signature"`
	Count     int64  `json:"count"`
	Report    Crash  `json:"report"`
}

var (
	versionPattern = regexp.MustCompile(`^[0-9]+([.][0-9]+){1,3}$`)
	modelPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.()+-]{0,47}$`)
	framePattern   = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$.]{0,127}\.([A-Za-z_$][A-Za-z0-9_$-]{0,79}|<init>|<clinit>):[0-9]{1,6}$`)
)

func (c Crash) Valid() bool {
	switch c.Screen {
	case "startup", "home", "map", "stations", "other":
	default:
		return false
	}
	if len(c.Version) > 24 || !versionPattern.MatchString(c.Version) || c.Android < 26 || c.Android > 100 || !modelPattern.MatchString(c.Model) || c.Frames == nil || len(c.Frames) > 24 {
		return false
	}
	for _, v := range c.Frames {
		if !framePattern.MatchString(v) {
			return false
		}
	}
	return true
}
