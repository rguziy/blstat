// Package config handles the blstat.toml configuration file and targets given
// on the command line.
//
// Command-line target syntax: MAC | NAME=MAC | NAME=MAC@MODEL
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/rguziy/blstat/internal/ble"
	"github.com/rguziy/blstat/internal/poll"
)

// Station is one [[station]] entry.
type Station struct {
	Name    string `toml:"name"`
	MAC     string `toml:"mac"`
	Model   string `toml:"model"`
	SOCWarn *int   `toml:"soc_warn"`
	SOCCrit *int   `toml:"soc_crit"`
	Grid    *bool  `toml:"grid"`
}

// Config is the whole file. Global values are defaults; command-line flags
// override them, per-station values override both for -check.
type Config struct {
	ScanTime Duration  `toml:"scan_time"`
	Timeout  Duration  `toml:"timeout"`
	Retries  *int      `toml:"retries"`
	SOCWarn  *int      `toml:"soc_warn"`
	SOCCrit  *int      `toml:"soc_crit"`
	Grid     *bool     `toml:"grid"`
	Stations []Station `toml:"station"`
}

// Duration accepts TOML strings like "20s".
type Duration struct{ time.Duration }

// UnmarshalText implements encoding.TextUnmarshaler.
func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	d.Duration = v
	return err
}

// DefaultPath is ~/.config/blstat/blstat.toml on every platform
// ($XDG_CONFIG_HOME/blstat/blstat.toml when that is set).
func DefaultPath() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "blstat", "blstat.toml")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "blstat", "blstat.toml")
}

// Load reads a config file. A missing file yields an empty config when
// optional is true.
func Load(path string, optional bool) (*Config, error) {
	c := &Config{}
	_, err := toml.DecodeFile(path, c)
	if err != nil {
		if optional && errors.Is(err, fs.ErrNotExist) {
			return c, nil
		}
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for i, s := range c.Stations {
		mac, err := ble.NormalizeMAC(s.MAC)
		if err != nil {
			return nil, fmt.Errorf("%s: station %d: %w", path, i+1, err)
		}
		c.Stations[i].MAC = mac
		c.Stations[i].Model = strings.ToUpper(strings.TrimSpace(s.Model))
	}
	return c, nil
}

// Targets converts stations to poll targets.
func (c *Config) Targets() []poll.Target {
	out := make([]poll.Target, 0, len(c.Stations))
	for _, s := range c.Stations {
		out = append(out, poll.Target{Name: s.Name, MAC: s.MAC, Model: s.Model})
	}
	return Dedupe(out)
}

// Station returns the entry for a MAC, if any.
func (c *Config) Station(mac string) (Station, bool) {
	for _, s := range c.Stations {
		if s.MAC == mac {
			return s, true
		}
	}
	return Station{}, false
}

// ParseArg parses one NAME=MAC@MODEL style target.
func ParseArg(s string) (poll.Target, error) {
	var t poll.Target
	s = strings.TrimSpace(s)
	if name, rest, ok := strings.Cut(s, "="); ok {
		t.Name = strings.TrimSpace(name)
		s = rest
	}
	if mac, model, ok := strings.Cut(s, "@"); ok {
		s = mac
		t.Model = strings.ToUpper(strings.TrimSpace(model))
	}
	mac, err := ble.NormalizeMAC(s)
	if err != nil {
		return t, err
	}
	t.MAC = mac
	return t, nil
}

// Dedupe keeps the first target per MAC.
func Dedupe(ts []poll.Target) []poll.Target {
	seen := map[string]bool{}
	out := ts[:0]
	for _, t := range ts {
		if !seen[t.MAC] {
			seen[t.MAC] = true
			out = append(out, t)
		}
	}
	return out
}

const header = `# blstat configuration
#
# Global defaults; command-line flags override them.
# scan_time = "20s"   # how long to look for stations
# timeout   = "20s"   # connect timeout per station
# retries   = 1
#
# -check thresholds (can also be set per station):
# soc_warn = 30       # WARNING below this SOC %
# soc_crit = 15       # CRITICAL below this SOC %
# grid     = false    # WARNING when there is no AC input (running on battery)
`

func stationBlock(t poll.Target) string {
	return fmt.Sprintf(`
[[station]]
name = %q
mac  = %q
# model    = %q   # only if auto-detection fails
# soc_warn = 30
# soc_crit = 15
# grid     = true
`, t.Name, t.MAC, t.Model)
}

// AddStations writes found stations to the config file: it creates the file
// (and directory) when missing, otherwise appends only stations whose MAC is
// not there yet, keeping the existing text and comments. Names are made
// unique. It returns the targets that were added.
func AddStations(path string, found []poll.Target) ([]poll.Target, error) {
	cfg, err := Load(path, true)
	if err != nil {
		return nil, err
	}
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var buf bytes.Buffer
	if len(old) == 0 {
		buf.WriteString(header)
	} else {
		buf.Write(old)
		if !bytes.HasSuffix(old, []byte("\n")) {
			buf.WriteByte('\n')
		}
	}

	names := map[string]bool{}
	for _, s := range cfg.Stations {
		names[s.Name] = true
	}
	var added []poll.Target
	for _, t := range found {
		if _, ok := cfg.Station(t.MAC); ok {
			continue
		}
		base := t.Name
		if base == "" {
			base = "station"
		}
		name := base
		for i := 2; names[name]; i++ {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		names[name] = true
		t.Name = name
		if t.Model == "" {
			t.Model = base
		}
		buf.WriteString(stationBlock(t))
		added = append(added, t)
	}
	if len(added) == 0 && len(old) > 0 {
		return nil, nil
	}
	return added, writeAtomic(path, buf.Bytes())
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".blstat-*.toml")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}
