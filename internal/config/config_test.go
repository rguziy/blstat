package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rguziy/blstat/internal/poll"
)

func TestParseArg(t *testing.T) {
	cases := map[string][3]string{
		"d4:8c:49:1b:52:1e":            {"", "D4:8C:49:1B:52:1E", ""},
		"ups=D4:8C:49:1B:52:1E":        {"ups", "D4:8C:49:1B:52:1E", ""},
		"small=F0:B4:3D:D4:86:45@eb3a": {"small", "F0:B4:3D:D4:86:45", "EB3A"},
		"F0:B4:3D:D4:86:45@AC200PL":    {"", "F0:B4:3D:D4:86:45", "AC200PL"},
	}
	for in, want := range cases {
		got, err := ParseArg(in)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if got.Name != want[0] || got.MAC != want[1] || got.Model != want[2] {
			t.Errorf("%s -> %+v", in, got)
		}
	}
	if _, err := ParseArg("nope"); err == nil {
		t.Error("expected error for bad MAC")
	}
}

func TestAddStationsCreatesAndAppends(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "blstat.toml")

	added, err := AddStations(path, []poll.Target{{Name: "AC200PL", MAC: "D4:8C:49:1B:52:1E"}})
	if err != nil || len(added) != 1 {
		t.Fatalf("create: %v %v", added, err)
	}

	// Simulate a user edit, then a second scan that finds one known and two new EB3A.
	b, _ := os.ReadFile(path)
	b = append(b, []byte("\n# my note\n")...)
	os.WriteFile(path, b, 0o644)

	added, err = AddStations(path, []poll.Target{
		{Name: "AC200PL", MAC: "D4:8C:49:1B:52:1E"},
		{Name: "EB3A", MAC: "F0:B4:3D:D4:86:45"},
		{Name: "EB3A", MAC: "F0:B4:3D:D4:86:46"},
	})
	if err != nil || len(added) != 2 || added[1].Name != "EB3A-2" {
		t.Fatalf("append: %+v %v", added, err)
	}

	cfg, err := Load(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Stations) != 3 {
		t.Fatalf("stations = %+v", cfg.Stations)
	}
	b, _ = os.ReadFile(path)
	if !strings.Contains(string(b), "# my note") {
		t.Fatal("user edits lost")
	}

	if added, err := AddStations(path, []poll.Target{{Name: "EB3A", MAC: "F0:B4:3D:D4:86:45"}}); err != nil || added != nil {
		t.Fatalf("nothing new: %v %v", added, err)
	}
}

func TestLoadSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "blstat.toml")
	os.WriteFile(path, []byte(`
scan_time = "40s"
soc_warn = 25

[[station]]
name = "ups"
mac = "d4:8c:49:1b:52:1e"
model = "ac200pl"
grid = true
`), 0o644)
	cfg, err := Load(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ScanTime.Seconds() != 40 || *cfg.SOCWarn != 25 {
		t.Fatalf("globals: %+v", cfg)
	}
	s := cfg.Stations[0]
	if s.MAC != "D4:8C:49:1B:52:1E" || s.Model != "AC200PL" || s.Grid == nil || !*s.Grid {
		t.Fatalf("station: %+v", s)
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing.toml"), true); err != nil {
		t.Fatal("missing optional file should be fine")
	}
}
