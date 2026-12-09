package render

import (
	"fmt"
	"strings"

	"github.com/rguziy/blstat/internal/device"
)

// Nagios-style exit codes.
const (
	OK       = 0
	Warning  = 1
	Critical = 2
	Unknown  = 3
)

// severity orders levels: OK < WARNING < UNKNOWN < CRITICAL.
var severity = map[int]int{OK: 0, Warning: 1, Unknown: 2, Critical: 3}

// Worse returns the more severe of two levels.
func Worse(a, b int) int {
	if severity[b] > severity[a] {
		return b
	}
	return a
}

var levelName = map[int]string{OK: "OK", Warning: "WARNING", Critical: "CRITICAL", Unknown: "UNKNOWN"}

// CheckOptions are the --check thresholds.
type CheckOptions struct {
	SOCWarn int  // SOC below this -> WARNING
	SOCCrit int  // SOC below this -> CRITICAL
	Grid    bool // no AC input -> WARNING (station runs on battery)
}

// Check evaluates every status and returns one line per device plus the
// worst exit code. Unreachable devices are UNKNOWN: a sleeping EB3A is not
// a battery problem.
func Check(list []device.Status, opts func(mac string) CheckOptions) ([]string, int) {
	worst := OK
	lines := make([]string, 0, len(list))
	for _, s := range list {
		o := opts(s.MAC)
		level, msgs := OK, []string{}
		raise := func(l int, m string) {
			level = Worse(level, l)
			msgs = append(msgs, m)
		}
		if s.Error != "" {
			raise(Unknown, "unreachable: "+s.Error)
		} else {
			if s.SOC != nil {
				switch {
				case o.SOCCrit > 0 && *s.SOC < o.SOCCrit:
					raise(Critical, fmt.Sprintf("SOC %d%% < %d%%", *s.SOC, o.SOCCrit))
				case o.SOCWarn > 0 && *s.SOC < o.SOCWarn:
					raise(Warning, fmt.Sprintf("SOC %d%% < %d%%", *s.SOC, o.SOCWarn))
				}
			}
			if o.Grid && s.ACIn != nil && *s.ACIn == 0 {
				raise(Warning, "no AC input (on battery)")
			}
			msgs = append(msgs, summary(s))
		}
		worst = Worse(worst, level)
		lines = append(lines, fmt.Sprintf("%s %s: %s", levelName[level], s.Name, strings.Join(msgs, ", ")))
	}
	return lines, worst
}

func summary(s device.Status) string {
	parts := []string{}
	if s.SOC != nil {
		parts = append(parts, fmt.Sprintf("%d%%", *s.SOC))
	}
	p := s.State
	switch s.State {
	case device.StateCharging:
		p += fmt.Sprintf(" +%d W", s.Net)
	case device.StateDischarging:
		p += fmt.Sprintf(" %d W", s.Net)
	}
	if s.ETAMin != nil {
		p += " ETA ~" + Duration(*s.ETAMin)
	}
	return strings.Join(append(parts, p), " ")
}
