// Package ble talks to Bluetti power stations over Bluetooth Low Energy:
// scanning, connecting, and Modbus request/response over the Bluetti GATT
// characteristics (write 0xFF02, notify 0xFF01).
package ble

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"tinygo.org/x/bluetooth"

	"github.com/rguziy/blstat/internal/modbus"
)

var (
	notifyUUID = bluetooth.New16BitUUID(0xFF01)
	writeUUID  = bluetooth.New16BitUUID(0xFF02)
)

// Errors with user-facing meaning.
var (
	ErrNotFound       = errors.New("not found in scan (asleep, out of range or already connected to the BLUETTI app?)")
	ErrConnectTimeout = errors.New("connect timed out (device busy? close the BLUETTI app)")
	ErrNoService      = errors.New("Bluetti GATT characteristics not found")
	ErrTimeout        = errors.New("no response from device")
)

// Found is a device seen during a scan.
type Found struct {
	MAC  string
	Name string
	RSSI int
	addr bluetooth.Address
}

// Adapter wraps the system Bluetooth adapter.
type Adapter struct {
	a *bluetooth.Adapter
}

// Open enables the default adapter.
func Open() (*Adapter, error) {
	a := bluetooth.DefaultAdapter
	if err := a.Enable(); err != nil {
		return nil, fmt.Errorf("enable bluetooth adapter: %w", err)
	}
	return &Adapter{a: a}, nil
}

// NormalizeMAC upper-cases and validates a MAC address.
func NormalizeMAC(s string) (string, error) {
	mac, err := bluetooth.ParseMAC(strings.ToUpper(strings.TrimSpace(s)))
	if err != nil {
		return "", fmt.Errorf("invalid MAC %q", s)
	}
	return strings.ToUpper(mac.String()), nil
}

// Scan listens for advertisements for up to d. When want is non-empty the
// scan ends as soon as all wanted MACs were seen; otherwise every device whose
// name passes match is collected for the whole duration.
func (ad *Adapter) Scan(d time.Duration, want map[string]bool, match func(name string) bool) (map[string]Found, error) {
	var mu sync.Mutex
	found := map[string]Found{}
	done := make(chan struct{})
	var once sync.Once
	stop := func() { once.Do(func() { close(done); _ = ad.a.StopScan() }) }

	errc := make(chan error, 1)
	go func() {
		errc <- ad.a.Scan(func(_ *bluetooth.Adapter, r bluetooth.ScanResult) {
			mac := strings.ToUpper(r.Address.String())
			name := r.LocalName()
			mu.Lock()
			defer mu.Unlock()
			prev, seen := found[mac]
			if name == "" {
				name = prev.Name
			}
			wanted := want[mac]
			if !wanted && (len(want) > 0 || match == nil || !match(name)) {
				return
			}
			found[mac] = Found{MAC: mac, Name: name, RSSI: int(r.RSSI), addr: r.Address}
			if len(want) > 0 && !seen {
				all := true
				for m := range want {
					if _, ok := found[m]; !ok {
						all = false
						break
					}
				}
				if all {
					go stop()
				}
			}
		})
	}()

	select {
	case <-time.After(d):
		stop()
	case <-done:
	case err := <-errc:
		if err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
	}
	select {
	case err := <-errc:
		if err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
	case <-time.After(3 * time.Second):
	}

	mu.Lock()
	defer mu.Unlock()
	out := make(map[string]Found, len(found))
	for k, v := range found {
		out[k] = v
	}
	return out, nil
}

// Conn is an open connection to one device.
type Conn struct {
	dev   bluetooth.Device
	write bluetooth.DeviceCharacteristic

	reqMu sync.Mutex // one request in flight

	mu      sync.Mutex
	buf     []byte
	waitQty uint16
	ready   chan struct{}

	Timeout time.Duration // per-request response timeout
}

type connResult struct {
	c   *Conn
	err error
}

// Connect opens a connection and subscribes to notifications.
func (ad *Adapter) Connect(f Found, timeout time.Duration) (*Conn, error) {
	res := make(chan connResult, 1)
	go func() {
		c, err := ad.connect(f, timeout)
		res <- connResult{c, err}
	}()
	select {
	case r := <-res:
		return r.c, r.err
	case <-time.After(timeout):
		// Let the late connection, if it ever completes, be torn down.
		go func() {
			if r := <-res; r.c != nil {
				r.c.Close()
			}
		}()
		return nil, ErrConnectTimeout
	}
}

func (ad *Adapter) connect(f Found, timeout time.Duration) (*Conn, error) {
	params := bluetooth.ConnectionParams{}
	if timeout > 0 && timeout < 40*time.Second {
		params.ConnectionTimeout = bluetooth.NewDuration(timeout)
	}
	dev, err := ad.a.Connect(f.addr, params)
	if err != nil {
		if strings.Contains(err.Error(), "abort-by-local") {
			return nil, fmt.Errorf("connection aborted by the local adapter (weak signal, %d dBm?)", f.RSSI)
		}
		return nil, fmt.Errorf("connect: %w", err)
	}
	c := &Conn{dev: dev, Timeout: 5 * time.Second}
	if err := c.setup(); err != nil {
		_ = dev.Disconnect()
		return nil, err
	}
	return c, nil
}

func (c *Conn) setup() error {
	services, err := c.dev.DiscoverServices(nil)
	if err != nil {
		return fmt.Errorf("discover services: %w", err)
	}
	var notify *bluetooth.DeviceCharacteristic
	var write *bluetooth.DeviceCharacteristic
	for _, s := range services {
		chars, err := s.DiscoverCharacteristics(nil)
		if err != nil {
			continue
		}
		for i := range chars {
			switch chars[i].UUID() {
			case notifyUUID:
				ch := chars[i]
				notify = &ch
			case writeUUID:
				ch := chars[i]
				write = &ch
			}
		}
		if notify != nil && write != nil {
			break
		}
	}
	if notify == nil || write == nil {
		return ErrNoService
	}
	c.write = *write
	if err := notify.EnableNotifications(c.onNotify); err != nil {
		return fmt.Errorf("enable notifications: %w", err)
	}
	return nil
}

func (c *Conn) onNotify(b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ready == nil {
		return // unsolicited or late data
	}
	c.buf = append(c.buf, b...)
	if modbus.Complete(c.buf, c.waitQty) {
		close(c.ready)
		c.ready = nil
	}
}

// ReadRegisters performs one Modbus "read holding registers" exchange.
func (c *Conn) ReadRegisters(addr, count uint16) ([]byte, error) {
	c.reqMu.Lock()
	defer c.reqMu.Unlock()

	ready := make(chan struct{})
	c.mu.Lock()
	c.buf = c.buf[:0]
	c.waitQty = count
	c.ready = ready
	c.mu.Unlock()

	req := modbus.ReadRequest(modbus.DefaultSlave, addr, count)
	if _, err := c.write.WriteWithoutResponse(req); err != nil {
		if _, err2 := c.write.Write(req); err2 != nil {
			c.abort()
			return nil, fmt.Errorf("write request: %w", err)
		}
	}

	select {
	case <-ready:
	case <-time.After(c.Timeout):
		c.abort()
		return nil, ErrTimeout
	}
	c.mu.Lock()
	resp := append([]byte(nil), c.buf...)
	c.mu.Unlock()
	return modbus.ParseReadResponse(resp, count)
}

func (c *Conn) abort() {
	c.mu.Lock()
	c.ready = nil
	c.buf = c.buf[:0]
	c.mu.Unlock()
}

// Close disconnects from the device.
func (c *Conn) Close() {
	if c == nil {
		return
	}
	_ = c.dev.Disconnect()
}
