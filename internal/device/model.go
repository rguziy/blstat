// Package device knows the Bluetti register maps (IoT protocol v1), reads them
// through any register reader and turns them into a normalized Status.
package device

import (
	"regexp"
	"strings"
)

// Kind describes how a register field is decoded.
type Kind int

const (
	KindUint    Kind = iota // one 16-bit word, scaled by Factor
	KindString              // N words of ASCII, NUL padded
	KindSerial              // 4 words, little-endian word order
	KindVersion             // 2 words, little-endian word order, /100
	KindEnum                // one word mapped through Enum
	KindBool                // one word, 1 = on
)

// Key names a decoded value.
type Key string

const (
	KType        Key = "type"
	KSerial      Key = "serial"
	KVerARM      Key = "ver_arm"
	KVerDSP      Key = "ver_dsp"
	KDCIn        Key = "dc_in_w"
	KACIn        Key = "ac_in_w"
	KACOut       Key = "ac_out_w"
	KDCOut       Key = "dc_out_w"
	KSOC         Key = "soc"
	KOutputMode  Key = "output_mode"
	KGridV       Key = "grid_v"
	KGridHz      Key = "grid_hz"
	KACInV       Key = "ac_in_v"
	KDCInV       Key = "dc_in_v"
	KDCInW       Key = "dc_in_internal_w"
	KDCInA       Key = "dc_in_a"
	KUPSMode     Key = "ups_mode"
	KACSwitch    Key = "ac_out_on"
	KDCSwitch    Key = "dc_out_on"
	KSOCMin      Key = "soc_min"
	KSOCMax      Key = "soc_max"
	KChargeMode  Key = "charging_mode"
	KEcoMode     Key = "eco_on"
	KPowerLifter Key = "power_lifting_on"
)

// Field is one value in a device's register map.
type Field struct {
	Key    Key
	Addr   uint16
	Kind   Kind
	Words  uint16  // register count; defaults per kind when 0
	Factor float64 // multiplier for KindUint; 0 means 1
	Enum   map[int]string
}

// Size returns the number of registers the field occupies.
func (f Field) Size() uint16 {
	if f.Words > 0 {
		return f.Words
	}
	switch f.Kind {
	case KindSerial:
		return 4
	case KindVersion:
		return 2
	case KindString:
		return 6
	}
	return 1
}

// Model is a device type with its register map.
type Model struct {
	Name       string
	CapacityWh int // nominal battery capacity, used for ETA
	Fields     []Field
}

var outputModes = map[int]string{
	0: "stop",
	1: "inverter",
	2: "bypass",
	3: "bypass",
	4: "load match",
}

var upsModes = map[int]string{
	1: "custom",
	2: "pv priority",
	3: "standard",
	4: "time control",
}

var chargingModes = map[int]string{
	0: "standard",
	1: "silent",
	2: "turbo",
}

// baseV1 are the fields shared by every IoT v1 device.
var baseV1 = []Field{
	{Key: KType, Addr: 10, Kind: KindString},
	{Key: KSerial, Addr: 17, Kind: KindSerial},
	{Key: KDCIn, Addr: 36, Kind: KindUint},
	{Key: KACIn, Addr: 37, Kind: KindUint},
	{Key: KACOut, Addr: 38, Kind: KindUint},
	{Key: KDCOut, Addr: 39, Kind: KindUint},
	{Key: KSOC, Addr: 43, Kind: KindUint},
}

var versions = []Field{
	{Key: KVerARM, Addr: 23, Kind: KindVersion},
	{Key: KVerDSP, Addr: 25, Kind: KindVersion},
}

func with(extra ...[]Field) []Field {
	out := append([]Field{}, baseV1...)
	for _, e := range extra {
		out = append(out, e...)
	}
	return out
}

// ac200l covers AC200L / AC200PL (verified on an AC200PL).
var ac200l = with(versions, []Field{
	{Key: KOutputMode, Addr: 70, Kind: KindEnum, Enum: outputModes},
	{Key: KGridV, Addr: 71, Kind: KindUint, Factor: 1},
	{Key: KGridHz, Addr: 74, Kind: KindUint, Factor: 0.1},
	{Key: KDCInV, Addr: 86, Kind: KindUint, Factor: 0.1},
	{Key: KDCInW, Addr: 87, Kind: KindUint, Factor: 1},
	{Key: KDCInA, Addr: 88, Kind: KindUint, Factor: 0.01},
	{Key: KUPSMode, Addr: 3001, Kind: KindEnum, Enum: upsModes},
	{Key: KACSwitch, Addr: 3007, Kind: KindBool},
	{Key: KDCSwitch, Addr: 3008, Kind: KindBool},
	{Key: KSOCMin, Addr: 3015, Kind: KindUint},
	{Key: KSOCMax, Addr: 3016, Kind: KindUint},
})

var eb3a = with(versions, []Field{
	{Key: KACInV, Addr: 77, Kind: KindUint, Factor: 0.1},
	{Key: KDCInV, Addr: 86, Kind: KindUint, Factor: 0.01},
	{Key: KACSwitch, Addr: 3007, Kind: KindBool},
	{Key: KDCSwitch, Addr: 3008, Kind: KindBool},
	{Key: KEcoMode, Addr: 3063, Kind: KindBool},
	{Key: KChargeMode, Addr: 3065, Kind: KindEnum, Enum: chargingModes},
	{Key: KPowerLifter, Addr: 3066, Kind: KindBool},
})

var models = map[string]Model{
	"AC200PL": {Name: "AC200PL", CapacityWh: 2048, Fields: ac200l},
	"AC200L":  {Name: "AC200L", CapacityWh: 2048, Fields: ac200l},
	"EB3A":    {Name: "EB3A", CapacityWh: 268, Fields: eb3a},
}

// Generic is used for unknown IoT v1 devices: only the shared fields.
var Generic = Model{Name: "", Fields: baseV1}

// Lookup returns the model for a type name (case-insensitive).
func Lookup(name string) (Model, bool) {
	m, ok := models[strings.ToUpper(strings.TrimSpace(name))]
	return m, ok
}

// Known lists the supported model names.
func Known() []string {
	return []string{"AC200L", "AC200PL", "EB3A"}
}

// Bluetti BLE names are "<MODEL><13-digit serial>", e.g. EB3A2249001853924.
var bleName = regexp.MustCompile(`^([A-Z][A-Z0-9]*?)(\d{13})$`)

// ParseBLEName splits an advertised name into model and serial.
func ParseBLEName(name string) (model, serial string, ok bool) {
	m := bleName.FindStringSubmatch(strings.TrimSpace(name))
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// LooksLikeBluetti reports whether an advertised name belongs to a Bluetti device.
func LooksLikeBluetti(name string) bool {
	model, _, ok := ParseBLEName(name)
	if !ok {
		return false
	}
	for _, p := range []string{"AC", "EB", "EP", "EL", "AP", "PR", "HANDSFREE"} {
		if strings.HasPrefix(model, p) {
			return true
		}
	}
	return false
}
