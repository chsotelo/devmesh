package mesh

import (
	"regexp"
	"strconv"
)

var (
	nameRE     = regexp.MustCompile(`^[a-z][a-z0-9-]{0,15}$`)
	lanRE      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,15}$`)
	tokenRE    = regexp.MustCompile(`^[0-9]{1,12}$`)
	durationRE = regexp.MustCompile(`^([0-9]{1,3})([mh])$`)
	// The last 16 characters of an OpenSSH SHA256 fingerprint (unpadded base64).
	codeRE = regexp.MustCompile(`^[A-Za-z0-9+/]{16}$`)
)

// Power actions.
const (
	PowerSuspend = "suspend"
	PowerOff     = "off"
	PowerWake    = "wake"
)

// MaxDoorSeconds is the longest a door stays open.
const MaxDoorSeconds = 4 * 3600

// ValidName reports whether s can be a device name.
func ValidName(s string) bool { return nameRE.MatchString(s) }

// ValidNewName is ValidName for a device that does not exist yet: the hub's own names and the
// "-b" suffix of the tunnel aliases are reserved.
func ValidNewName(s string) bool {
	if !ValidName(s) || len(s) >= 3 && s[:3] == "hub" {
		return false
	}
	return len(s) < 2 || s[len(s)-2:] != "-b"
}

// ValidLAN reports whether s can be a LAN label.
func ValidLAN(s string) bool { return lanRE.MatchString(s) }

// ValidPort reports whether n is a TCP port.
func ValidPort(n int) bool { return n >= 1 && n <= 65535 }

// ValidPowerAction reports whether s is something a machine can be asked to do.
func ValidPowerAction(s string) bool {
	return s == PowerSuspend || s == PowerOff || s == PowerWake
}

// ValidDuration reports whether s is a door time such as "30m" or "2h", one minute to four hours.
func ValidDuration(s string) bool { return DurationSeconds(s) > 0 }

// DurationSeconds is a door time in seconds, or 0 when s is not a valid one.
func DurationSeconds(s string) int {
	m := durationRE.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0
	}
	secs := n * 60
	if m[2] == "h" {
		secs = n * 3600
	}
	if secs < 60 || secs > MaxDoorSeconds {
		return 0
	}
	return secs
}

// MaxReason is the longest reason a knock carries, in characters.
const MaxReason = 140

// ValidReason reports whether s can be the reason of a knock: one short plain line.
func ValidReason(s string) bool {
	n := 0
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
		n++
	}
	return n <= MaxReason
}

// ValidToken reports whether s names a list of knocks.
func ValidToken(s string) bool { return tokenRE.MatchString(s) }

// ValidCode reports whether s looks like the tail of a key fingerprint.
func ValidCode(s string) bool { return codeRE.MatchString(s) }

// ValidNotifyAction reports whether s is a notification command.
func ValidNotifyAction(s string) bool { return s == "on" || s == "off" || s == "status" }
