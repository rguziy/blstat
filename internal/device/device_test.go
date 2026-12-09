package device

import (
	"encoding/binary"
	"testing"

	"github.com/rguziy/blstat/internal/modbus"
)

// fakeRegs serves registers from a map; addresses in reject answer with a
// Modbus exception when they are part of a multi-register request.
type fakeRegs struct {
	regs   map[uint16]uint16
	reject map[uint16]bool
	calls  int
}

func (f *fakeRegs) ReadRegisters(addr, count uint16) ([]byte, error) {
	f.calls++
	out := make([]byte, 2*count)
	for i := uint16(0); i < count; i++ {
		if f.reject[addr+i] && count > 1 {
			return nil, &modbus.ExceptionError{Code: 2}
		}
		binary.BigEndian.PutUint16(out[2*i:], f.regs[addr+i])
	}
	return out, nil
}

func ascii(regs map[uint16]uint16, addr uint16, s string) {
	b := make([]byte, 12)
	copy(b, s)
	for i := 0; i < 6; i++ {
		regs[addr+uint16(i)] = binary.BigEndian.Uint16(b[2*i:])
	}
}

// ac200plDump reproduces the values bluetti-read printed for the user's AC200PL.
func ac200plDump() map[uint16]uint16 {
	r := map[uint16]uint16{}
	ascii(r, 10, "AC200PL")
	sn := uint64(2446002118613)
	for i := 0; i < 4; i++ {
		r[17+uint16(i)] = uint16(sn >> (16 * i))
	}
	r[23], r[24] = uint16(214005&0xffff), uint16(214005>>16)
	r[25], r[26] = uint16(213013&0xffff), uint16(213013>>16)
	r[36], r[37], r[38], r[39], r[43] = 0, 927, 54, 0, 80
	r[70], r[71], r[74] = 3, 226, 499
	r[3001], r[3007], r[3008], r[3015], r[3016] = 3, 1, 0, 20, 80
	return r
}

func TestAC200PLDecode(t *testing.T) {
	f := &fakeRegs{regs: ac200plDump()}
	m, _ := Lookup("ac200pl")
	vals, err := ReadFields(f, m.Fields)
	if err != nil {
		t.Fatal(err)
	}
	s := &Status{}
	Build(s, m, vals)
	if s.Model != "AC200PL" || s.Serial != "2446002118613" {
		t.Fatalf("model/serial = %q/%q", s.Model, s.Serial)
	}
	if s.FwARM != "2140.05" || s.FwDSP != "2130.13" {
		t.Fatalf("fw = %s/%s", s.FwARM, s.FwDSP)
	}
	if *s.SOC != 80 || *s.ACIn != 927 || *s.ACOut != 54 || s.Net != 873 {
		t.Fatalf("soc/in/out/net = %d/%d/%d/%d", *s.SOC, *s.ACIn, *s.ACOut, s.Net)
	}
	if *s.GridV != 226 || *s.GridHz != 49.9 {
		t.Fatalf("grid = %v V %v Hz", *s.GridV, *s.GridHz)
	}
	if s.OutputMode != "bypass" || s.UPSMode != "standard" || !*s.ACOutOn || *s.DCOutOn {
		t.Fatalf("modes = %s %s %v %v", s.OutputMode, s.UPSMode, *s.ACOutOn, *s.DCOutOn)
	}
	if *s.SOCMin != 20 || *s.SOCMax != 80 {
		t.Fatalf("soc range = %d-%d", *s.SOCMin, *s.SOCMax)
	}
	if s.State != StateCharging {
		t.Fatalf("state = %s", s.State)
	}
	if f.calls > 6 {
		t.Fatalf("too many requests: %d", f.calls)
	}
}

func TestRejectedBlockFallsBack(t *testing.T) {
	regs := ac200plDump()
	f := &fakeRegs{regs: regs, reject: map[uint16]bool{40: true}} // gap register inside 36..43
	m, _ := Lookup("AC200PL")
	vals, err := ReadFields(f, m.Fields)
	if err != nil {
		t.Fatal(err)
	}
	if vals[KSOC] != float64(80) || vals[KACIn] != float64(927) {
		t.Fatalf("fallback lost values: %v", vals)
	}
}

func ip(v int) *int { return &v }

func TestDerive(t *testing.T) {
	cases := []struct {
		name         string
		soc, in, out int
		max          *int
		state        string
		eta          int
	}{
		{"charging", 50, 400, 100, nil, StateCharging, 0},
		{"discharging", 50, 0, 134, nil, StateDischarging, 60},
		{"idle", 60, 0, 10, nil, StateIdle, 0},
		{"full standby", 80, 54 + 40, 54, ip(80), StateFull, 0},
		{"full idle", 100, 0, 0, nil, StateFull, 0},
	}
	for _, c := range cases {
		s := &Status{SOC: ip(c.soc), ACIn: ip(c.in), ACOut: ip(c.out), SOCMax: c.max, CapacityWh: 268}
		Derive(s)
		if s.State != c.state {
			t.Errorf("%s: state = %s, want %s", c.name, s.State, c.state)
		}
		if c.eta > 0 && (s.ETAMin == nil || *s.ETAMin != c.eta) {
			t.Errorf("%s: eta = %v, want %d", c.name, s.ETAMin, c.eta)
		}
	}
}

func TestParseBLEName(t *testing.T) {
	for name, want := range map[string]string{
		"EB3A2249001853924":    "EB3A",
		"AC200PL2446002118613": "AC200PL",
		"AC602345678901234":    "AC60",
	} {
		m, _, ok := ParseBLEName(name)
		if !ok || m != want {
			t.Errorf("%s -> %q %v, want %s", name, m, ok, want)
		}
		if !LooksLikeBluetti(name) {
			t.Errorf("%s not recognized", name)
		}
	}
	if LooksLikeBluetti("Mi Band 7") {
		t.Error("false positive")
	}
}
