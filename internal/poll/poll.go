// Package poll ties BLE and the register maps together: it finds the target
// devices, keeps connections open between polls and produces Status values.
package poll

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rguziy/blstat/internal/ble"
	"github.com/rguziy/blstat/internal/device"
)

// Target is one configured power station.
type Target struct {
	Name  string
	MAC   string
	Model string // optional override
}

// Options tunes timing.
type Options struct {
	ScanTime    time.Duration
	ConnTimeout time.Duration
	ReqTimeout  time.Duration
	Retries     int
	// KeepOpen keeps connections between polls (watch mode). Otherwise each
	// station is disconnected right after it was read, so only one BLE
	// connection exists at a time — weak adapters abort parallel ones.
	KeepOpen bool
}

// settle is the pause after a disconnect before the next connect; BlueZ
// needs a moment to tear the link down. retryWait is the backoff between
// attempts for one station.
const (
	settle    = 800 * time.Millisecond
	retryWait = 2 * time.Second
)

// Poller keeps state between polls (watch mode).
type Poller struct {
	mu    sync.Mutex // guards conns (Close may run from a signal handler)
	ad    *ble.Adapter
	opt   Options
	found map[string]ble.Found
	seen  map[string]time.Time // when a scan last saw each MAC
	conns map[string]*ble.Conn
	model map[string]device.Model
}

// freshScan: a device seen this recently is connected without scanning again.
const freshScan = time.Minute

// New creates a poller on an opened adapter.
func New(ad *ble.Adapter, opt Options) *Poller {
	return &Poller{
		ad:    ad,
		opt:   opt,
		found: map[string]ble.Found{},
		seen:  map[string]time.Time{},
		conns: map[string]*ble.Conn{},
		model: map[string]device.Model{},
	}
}

// Discover scans for all Bluetti devices nearby and returns them as targets,
// sorted by name.
func (p *Poller) Discover() ([]Target, error) {
	found, err := p.ad.Scan(p.opt.ScanTime, nil, device.LooksLikeBluetti)
	if err != nil {
		return nil, err
	}
	var ts []Target
	for mac, f := range found {
		p.remember(f)
		model, _, _ := device.ParseBLEName(f.Name)
		ts = append(ts, Target{Name: model, MAC: mac})
	}
	sort.Slice(ts, func(i, j int) bool {
		if ts[i].Name != ts[j].Name {
			return ts[i].Name < ts[j].Name
		}
		return ts[i].MAC < ts[j].MAC
	})
	return ts, nil
}

// Found returns what the last scans saw for a MAC.
func (p *Poller) Found(mac string) (ble.Found, bool) {
	f, ok := p.found[mac]
	return f, ok
}

// Poll reads every target once. Devices are handled one after another: BLE
// adapters and Bluetti devices both cope badly with parallel connections.
func (p *Poller) Poll(targets []Target) []device.Status {
	missing := map[string]bool{}
	for _, t := range targets {
		if p.conn(t.MAC) == nil && time.Since(p.seen[t.MAC]) > freshScan {
			missing[t.MAC] = true
		}
	}
	var scanErr error
	if len(missing) > 0 {
		var found map[string]ble.Found
		found, scanErr = p.ad.Scan(p.opt.ScanTime, missing, nil)
		for _, f := range found {
			p.remember(f)
		}
	}

	out := make([]device.Status, 0, len(targets))
	for _, t := range targets {
		s := device.Status{Name: t.Name, MAC: t.MAC, Model: strings.ToUpper(t.Model), Time: time.Now()}
		err := p.pollOne(t, &s)
		if !p.opt.KeepOpen {
			p.release(t.MAC)
		}
		if err != nil {
			if scanErr != nil && errors.Is(err, ble.ErrNotFound) {
				err = scanErr
			}
			s.Error = err.Error()
			device.Derive(&s)
		}
		if s.Name == "" {
			s.Name = s.Model
		}
		out = append(out, s)
	}
	return out
}

func (p *Poller) pollOne(t Target, s *device.Status) error {
	var err error
	for attempt := 0; attempt <= p.opt.Retries; attempt++ {
		if err = p.tryOne(t, s); err == nil {
			return nil
		}
		p.drop(t.MAC)
		delete(p.seen, t.MAC) // rescan before the next attempt
		if errors.Is(err, ble.ErrNotFound) {
			return err
		}
		if attempt < p.opt.Retries {
			time.Sleep(retryWait)
		}
	}
	return err
}

func (p *Poller) tryOne(t Target, s *device.Status) error {
	f, seen := p.found[t.MAC]
	if seen {
		s.RSSI = f.RSSI
	}
	c := p.conn(t.MAC)
	if c == nil {
		if !seen {
			return ble.ErrNotFound
		}
		var err error
		c, err = p.ad.Connect(f, p.opt.ConnTimeout)
		if err != nil {
			return err
		}
		c.Timeout = p.opt.ReqTimeout
		warmUp(c)
		p.mu.Lock()
		p.conns[t.MAC] = c
		p.mu.Unlock()
	}

	m, ok := p.model[t.MAC]
	if !ok {
		m = p.resolveModel(t, f, c)
		p.model[t.MAC] = m
	}
	if s.Model == "" {
		s.Model = m.Name
	}
	vals, err := device.ReadFields(c, m.Fields)
	if err != nil {
		return fmt.Errorf("read: %w", err)
	}
	if _, ok := vals[device.KSOC]; !ok {
		return errors.New("read: device returned no battery data")
	}
	// The type register may name a known model even if detection failed
	// earlier: switch to the full map and read again.
	if _, known := device.Lookup(m.Name); !known {
		if typ, _ := vals[device.KType].(string); typ != "" {
			if full, ok := device.Lookup(typ); ok {
				p.model[t.MAC] = full
				m = full
				if vals, err = device.ReadFields(c, m.Fields); err != nil {
					return fmt.Errorf("read: %w", err)
				}
			}
		}
	}
	device.Build(s, m, vals)
	if _, serial, ok := device.ParseBLEName(f.Name); ok && s.Serial == "" {
		s.Serial = serial
	}
	return nil
}

// resolveModel: explicit override, then the advertised BLE name, then the
// device type register, then the generic v1 map.
func (p *Poller) resolveModel(t Target, f ble.Found, c *ble.Conn) device.Model {
	if t.Model != "" {
		if m, ok := device.Lookup(t.Model); ok {
			return m
		}
	}
	if name, _, ok := device.ParseBLEName(f.Name); ok {
		if m, ok := device.Lookup(name); ok {
			return m
		}
	}
	if name, err := device.DetectModel(c); err == nil {
		if m, ok := device.Lookup(name); ok {
			return m
		}
		g := device.Generic
		g.Name = name
		return g
	}
	return device.Generic
}

func (p *Poller) remember(f ble.Found) {
	if prev, ok := p.found[f.MAC]; ok && f.Name == "" {
		f.Name = prev.Name
	}
	p.found[f.MAC] = f
	p.seen[f.MAC] = time.Now()
}

// warmUp sends a harmless read until the device answers. Some stations
// (AC200PL) ignore the first request after a connection.
func warmUp(c *ble.Conn) {
	for i := 0; i < 3; i++ {
		if _, err := c.ReadRegisters(10, 6); err == nil || !errors.Is(err, ble.ErrTimeout) {
			return
		}
	}
}

func (p *Poller) conn(mac string) *ble.Conn {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.conns[mac]
}

// release disconnects but remembers the model, so the next poll skips detection.
func (p *Poller) release(mac string) {
	p.mu.Lock()
	c, ok := p.conns[mac]
	delete(p.conns, mac)
	p.mu.Unlock()
	if ok {
		c.Close()
		time.Sleep(settle)
	}
}

func (p *Poller) drop(mac string) {
	p.mu.Lock()
	c, ok := p.conns[mac]
	delete(p.conns, mac)
	p.mu.Unlock()
	if ok {
		c.Close()
	}
	delete(p.model, mac)
}

// Close disconnects everything. Always call it: a connection left open keeps
// the BLUETTI app (and other clients) out. Safe to call from another goroutine.
func (p *Poller) Close() {
	p.mu.Lock()
	conns := p.conns
	p.conns = map[string]*ble.Conn{}
	p.mu.Unlock()
	for _, c := range conns {
		c.Close()
	}
}
