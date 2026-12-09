package render

import (
	"fmt"
	"io"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/rguziy/blstat/internal/device"
)

type cell struct {
	text  string
	style string
	right bool
}

// Table prints the status table.
func Table(w io.Writer, p Painter, list []device.Status) {
	head := []string{"NAME", "MODEL", "BATTERY", "STATE", "IN", "OUT", "NET", "ETA", "MODE", "RSSI"}
	rows := make([][]cell, 0, len(list))
	for _, s := range list {
		rows = append(rows, row(s))
	}

	width := make([]int, len(head))
	for i, h := range head {
		width[i] = utf8.RuneCountInString(h)
	}
	for _, r := range rows {
		if len(r) != len(head) {
			continue // error rows span; they do not size columns past MODEL
		}
		for i, c := range r {
			if n := utf8.RuneCountInString(c.text); n > width[i] {
				width[i] = n
			}
		}
	}
	for _, r := range rows {
		for i := 0; i < 2 && i < len(r); i++ {
			if n := utf8.RuneCountInString(r[i].text); n > width[i] {
				width[i] = n
			}
		}
	}

	var hb strings.Builder
	for i, h := range head {
		hb.WriteString(pad(cell{text: h, right: i >= 4 && i <= 7}, width[i]))
		if i < len(head)-1 {
			hb.WriteString("  ")
		}
	}
	fmt.Fprintln(w, p.c(bold, strings.TrimRight(hb.String(), " ")))

	for _, r := range rows {
		var b strings.Builder
		for i, c := range r {
			last := i == len(r)-1
			text := c.text
			if !last {
				text = pad(c, width[i])
			} else if c.right {
				text = pad(c, width[i])
			}
			b.WriteString(p.c(c.style, text))
			if !last {
				b.WriteString("  ")
			}
		}
		fmt.Fprintln(w, strings.TrimRight(b.String(), " "))
	}
}

func pad(c cell, w int) string {
	n := w - utf8.RuneCountInString(c.text)
	if n <= 0 {
		return c.text
	}
	if c.right {
		return strings.Repeat(" ", n) + c.text
	}
	return c.text + strings.Repeat(" ", n)
}

func row(s device.Status) []cell {
	name := cell{text: s.Name, style: bold}
	model := cell{text: dash(s.Model), style: cyan}
	if s.Error != "" {
		return []cell{name, model, {text: "✗ " + s.Error, style: red}}
	}
	return []cell{
		name,
		model,
		battery(s),
		state(s),
		power(s.ACIn, s.DCIn, true),
		power(s.ACOut, s.DCOut, false),
		net(s),
		eta(s),
		{text: dash(mode(s)), style: blue},
		rssi(s.RSSI),
	}
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func socStyle(s device.Status) string {
	soc := *s.SOC
	switch {
	case s.SOCMax != nil && soc >= *s.SOCMax:
		return green
	case soc < 20:
		return red
	case soc < 50:
		return yellow
	}
	return green
}

func battery(s device.Status) cell {
	if s.SOC == nil {
		return cell{text: "?", style: gray}
	}
	filled := int(math.Round(float64(*s.SOC) / 10))
	bar := strings.Repeat("█", filled) + strings.Repeat("░", 10-filled)
	return cell{text: fmt.Sprintf("%s %3d%%", bar, *s.SOC), style: socStyle(s)}
}

func state(s device.Status) cell {
	switch s.State {
	case device.StateCharging:
		return cell{text: "▲ charging", style: green}
	case device.StateDischarging:
		return cell{text: "▼ discharging", style: yellow}
	case device.StateFull:
		return cell{text: "● full", style: green}
	}
	return cell{text: "● idle", style: gray}
}

func power(ac, dc *int, input bool) cell {
	a, d := 0, 0
	if ac != nil {
		a = *ac
	}
	if dc != nil {
		d = *dc
	}
	total := a + d
	if total == 0 {
		return cell{text: "0 W", style: gray, right: true}
	}
	src := ""
	switch {
	case a > 0 && d > 0:
		src = "AC+DC"
	case a > 0:
		src = "AC"
	default:
		src = "DC"
	}
	style := ""
	if input {
		style = green
	}
	return cell{text: fmt.Sprintf("%s %d W", src, total), style: style, right: true}
}

func net(s device.Status) cell {
	switch s.State {
	case device.StateCharging:
		return cell{text: fmt.Sprintf("+%d W", s.Net), style: green, right: true}
	case device.StateDischarging:
		return cell{text: fmt.Sprintf("%d W", s.Net), style: yellow, right: true}
	}
	return cell{text: fmt.Sprintf("%+d W", s.Net), style: gray, right: true}
}

// Duration formats minutes as 45m / 3h05m / 2d04h.
func Duration(min int) string {
	switch {
	case min < 60:
		return fmt.Sprintf("%dm", min)
	case min < 48*60:
		return fmt.Sprintf("%dh%02dm", min/60, min%60)
	}
	return fmt.Sprintf("%dd%02dh", min/1440, (min%1440)/60)
}

func eta(s device.Status) cell {
	if s.ETAMin == nil {
		return cell{text: "-", style: gray, right: true}
	}
	target := 100
	if s.State == device.StateCharging && s.SOCMax != nil {
		target = *s.SOCMax
	}
	if s.State == device.StateDischarging {
		target = 0
		if s.SOCMin != nil {
			target = *s.SOCMin
		}
	}
	return cell{text: fmt.Sprintf("~%s→%d%%", Duration(*s.ETAMin), target), right: true}
}

func mode(s device.Status) string {
	if s.OutputMode != "" {
		return s.OutputMode
	}
	return s.ChargingMode
}

func rssi(v int) cell {
	if v == 0 {
		return cell{text: "-", style: gray, right: true}
	}
	style := green
	switch {
	case v < -85:
		style = red
	case v < -70:
		style = yellow
	}
	return cell{text: fmt.Sprintf("%d dBm", v), style: style, right: true}
}
