package device

import (
	"math"
	"time"
)

// Battery states.
const (
	StateCharging    = "charging"
	StateDischarging = "discharging"
	StateIdle        = "idle"
	StateFull        = "full"
	StateError       = "error"
)

// idleBand is the net power (W) treated as noise / standby consumption.
const idleBand = 30

// fullBand: with SOC at its upper limit, a surplus below this is standby
// consumption rather than real charging.
const fullBand = 100

// Status is the normalized view of one power station.
type Status struct {
	Name       string    `json:"name"`
	MAC        string    `json:"mac"`
	Model      string    `json:"model,omitempty"`
	Serial     string    `json:"serial,omitempty"`
	RSSI       int       `json:"rssi,omitempty"`
	Time       time.Time `json:"time"`
	CapacityWh int       `json:"capacity_wh,omitempty"`

	SOC    *int `json:"soc,omitempty"`
	SOCMin *int `json:"soc_min,omitempty"`
	SOCMax *int `json:"soc_max,omitempty"`

	ACIn  *int `json:"ac_in_w,omitempty"`
	DCIn  *int `json:"dc_in_w,omitempty"`
	ACOut *int `json:"ac_out_w,omitempty"`
	DCOut *int `json:"dc_out_w,omitempty"`
	Net   int  `json:"net_w"`

	State  string `json:"state"`
	ETAMin *int   `json:"eta_min,omitempty"`

	OutputMode   string `json:"output_mode,omitempty"`
	UPSMode      string `json:"ups_mode,omitempty"`
	ChargingMode string `json:"charging_mode,omitempty"`
	ACOutOn      *bool  `json:"ac_out_on,omitempty"`
	DCOutOn      *bool  `json:"dc_out_on,omitempty"`
	EcoOn        *bool  `json:"eco_on,omitempty"`

	GridV  *float64 `json:"grid_v,omitempty"`
	GridHz *float64 `json:"grid_hz,omitempty"`
	ACInV  *float64 `json:"ac_in_v,omitempty"`
	DCInV  *float64 `json:"dc_in_v,omitempty"`
	DCInA  *float64 `json:"dc_in_a,omitempty"`

	FwARM string `json:"fw_arm,omitempty"`
	FwDSP string `json:"fw_dsp,omitempty"`

	Error string `json:"error,omitempty"`
}

func intPtr(v Values, k Key) *int {
	if f, ok := v[k].(float64); ok {
		i := int(math.Round(f))
		return &i
	}
	return nil
}

func floatPtr(v Values, k Key) *float64 {
	if f, ok := v[k].(float64); ok {
		return &f
	}
	return nil
}

func boolPtr(v Values, k Key) *bool {
	if b, ok := v[k].(bool); ok {
		return &b
	}
	return nil
}

func str(v Values, k Key) string {
	s, _ := v[k].(string)
	return s
}

// Build fills a Status from decoded values.
func Build(s *Status, m Model, v Values) {
	if t := str(v, KType); t != "" {
		s.Model = t
	} else if s.Model == "" {
		s.Model = m.Name
	}
	if sn := str(v, KSerial); sn != "" {
		s.Serial = sn
	}
	s.CapacityWh = m.CapacityWh
	s.SOC = intPtr(v, KSOC)
	if s.SOC != nil && (*s.SOC < 0 || *s.SOC > 100) {
		s.SOC = nil
	}
	s.SOCMin = intPtr(v, KSOCMin)
	s.SOCMax = intPtr(v, KSOCMax)
	if s.SOCMin != nil && s.SOCMax != nil && (*s.SOCMax <= *s.SOCMin || *s.SOCMax > 100) {
		s.SOCMin, s.SOCMax = nil, nil
	}
	s.ACIn = intPtr(v, KACIn)
	s.DCIn = intPtr(v, KDCIn)
	s.ACOut = intPtr(v, KACOut)
	s.DCOut = intPtr(v, KDCOut)
	s.OutputMode = str(v, KOutputMode)
	s.UPSMode = str(v, KUPSMode)
	s.ChargingMode = str(v, KChargeMode)
	s.ACOutOn = boolPtr(v, KACSwitch)
	s.DCOutOn = boolPtr(v, KDCSwitch)
	s.EcoOn = boolPtr(v, KEcoMode)
	s.GridV = floatPtr(v, KGridV)
	s.GridHz = floatPtr(v, KGridHz)
	s.ACInV = floatPtr(v, KACInV)
	s.DCInV = floatPtr(v, KDCInV)
	s.DCInA = floatPtr(v, KDCInA)
	s.FwARM = str(v, KVerARM)
	s.FwDSP = str(v, KVerDSP)
	Derive(s)
}

func val(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

// In returns the total input power.
func (s *Status) In() int { return val(s.ACIn) + val(s.DCIn) }

// Out returns the total output power.
func (s *Status) Out() int { return val(s.ACOut) + val(s.DCOut) }

// Derive computes Net, State and ETA from the raw values.
func Derive(s *Status) {
	if s.Error != "" {
		s.State = StateError
		return
	}
	s.Net = s.In() - s.Out()
	upper := 100
	if s.SOCMax != nil {
		upper = *s.SOCMax
	}
	lower := 0
	if s.SOCMin != nil {
		lower = *s.SOCMin
	}
	atTop := s.SOC != nil && *s.SOC >= upper

	switch {
	case s.Net > idleBand && atTop && s.Net < fullBand:
		s.State = StateFull
	case s.Net > idleBand:
		s.State = StateCharging
	case s.Net < -idleBand:
		s.State = StateDischarging
	case atTop:
		s.State = StateFull
	default:
		s.State = StateIdle
	}

	s.ETAMin = nil
	if s.SOC == nil || s.CapacityWh == 0 {
		return
	}
	var pct float64
	switch s.State {
	case StateCharging:
		pct = float64(upper - *s.SOC)
	case StateDischarging:
		pct = float64(*s.SOC - lower)
	default:
		return
	}
	if pct <= 0 {
		return
	}
	hours := pct / 100 * float64(s.CapacityWh) / math.Abs(float64(s.Net))
	m := int(math.Round(hours * 60))
	s.ETAMin = &m
}
