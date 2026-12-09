package render

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/rguziy/blstat/internal/device"
)

// Details prints a per-device block with everything that was read.
func Details(w io.Writer, p Painter, list []device.Status) {
	for _, s := range list {
		fmt.Fprintln(w)
		head := []string{p.c(bold, s.Name)}
		if s.Model != "" && s.Model != s.Name {
			head = append(head, p.c(cyan, s.Model))
		}
		head = append(head, p.c(gray, s.MAC))
		if s.Serial != "" {
			head = append(head, "SN "+s.Serial)
		}
		if s.FwARM != "" {
			head = append(head, fmt.Sprintf("FW %s / %s", s.FwARM, s.FwDSP))
		}
		fmt.Fprintln(w, strings.Join(head, "  "))
		if s.Error != "" {
			fmt.Fprintf(w, "  %s %s\n", p.c(gray, "error  "), p.c(red, s.Error))
			continue
		}

		var in []string
		if s.ACIn != nil {
			a := fmt.Sprintf("AC %d W", *s.ACIn)
			switch {
			case s.GridV != nil && s.GridHz != nil:
				a += fmt.Sprintf(" (grid %.1f V %.2f Hz)", *s.GridV, *s.GridHz)
			case s.ACInV != nil:
				a += fmt.Sprintf(" (%.1f V)", *s.ACInV)
			}
			in = append(in, a)
		}
		if s.DCIn != nil {
			d := fmt.Sprintf("DC %d W", *s.DCIn)
			if s.DCInV != nil {
				d += fmt.Sprintf(" (%.1f V", *s.DCInV)
				if s.DCInA != nil {
					d += fmt.Sprintf(" %.2f A", *s.DCInA)
				}
				d += ")"
			}
			in = append(in, d)
		}
		line(w, p, "input", in)

		var out []string
		if s.ACOut != nil {
			out = append(out, fmt.Sprintf("AC %d W%s", *s.ACOut, onoff(p, s.ACOutOn)))
		}
		if s.DCOut != nil {
			out = append(out, fmt.Sprintf("DC %d W%s", *s.DCOut, onoff(p, s.DCOutOn)))
		}
		line(w, p, "output", out)

		var bat []string
		if s.SOC != nil {
			b := fmt.Sprintf("%d%%", *s.SOC)
			if s.CapacityWh > 0 {
				b += fmt.Sprintf(" of %d Wh (≈%d Wh)", s.CapacityWh, s.CapacityWh**s.SOC/100)
			}
			bat = append(bat, b)
		}
		if s.SOCMin != nil && s.SOCMax != nil {
			bat = append(bat, fmt.Sprintf("range %d–%d%%", *s.SOCMin, *s.SOCMax))
		}
		bat = append(bat, s.State)
		if s.ETAMin != nil {
			bat = append(bat, "ETA ~"+Duration(*s.ETAMin))
		}
		line(w, p, "battery", bat)

		var modes []string
		if s.OutputMode != "" {
			modes = append(modes, "output "+s.OutputMode)
		}
		if s.UPSMode != "" {
			modes = append(modes, "ups "+s.UPSMode)
		}
		if s.ChargingMode != "" {
			modes = append(modes, "charging "+s.ChargingMode)
		}
		if s.EcoOn != nil {
			modes = append(modes, "eco"+onoff(p, s.EcoOn))
		}
		line(w, p, "mode", modes)
	}
}

func line(w io.Writer, p Painter, label string, parts []string) {
	if len(parts) == 0 {
		return
	}
	fmt.Fprintf(w, "  %s %s\n", p.c(gray, fmt.Sprintf("%-7s", label)), strings.Join(parts, p.c(gray, " · ")))
}

func onoff(p Painter, b *bool) string {
	if b == nil {
		return ""
	}
	if *b {
		return " " + p.c(green, "[on]")
	}
	return " " + p.c(gray, "[off]")
}

// JSON writes the list as indented JSON.
func JSON(w io.Writer, list []device.Status) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(list)
}
