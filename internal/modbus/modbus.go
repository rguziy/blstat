// Package modbus implements the tiny subset of Modbus RTU framing that
// Bluetti power stations speak over their BLE GATT characteristics
// (IoT protocol v1): "read holding registers" (function 0x03) only.
package modbus

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// FuncReadHolding is the Modbus function code for reading holding registers.
const FuncReadHolding byte = 0x03

// DefaultSlave is the unit id Bluetti devices answer to.
const DefaultSlave byte = 0x01

// ExceptionError is returned when the device answers with a Modbus exception.
type ExceptionError struct {
	Code byte
}

func (e *ExceptionError) Error() string {
	return fmt.Sprintf("modbus exception 0x%02x", e.Code)
}

// ErrCRC is returned when a response fails the CRC check.
var ErrCRC = errors.New("modbus: bad CRC")

// CRC16 computes the Modbus CRC-16 (poly 0xA001, init 0xFFFF).
func CRC16(data []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, b := range data {
		crc ^= uint16(b)
		for i := 0; i < 8; i++ {
			if crc&1 != 0 {
				crc = (crc >> 1) ^ 0xA001
			} else {
				crc >>= 1
			}
		}
	}
	return crc
}

// ReadRequest builds a "read holding registers" request frame.
func ReadRequest(slave byte, addr, qty uint16) []byte {
	f := make([]byte, 8)
	f[0] = slave
	f[1] = FuncReadHolding
	binary.BigEndian.PutUint16(f[2:], addr)
	binary.BigEndian.PutUint16(f[4:], qty)
	binary.LittleEndian.PutUint16(f[6:], CRC16(f[:6]))
	return f
}

// ResponseSize is the full frame length of a successful read of qty registers:
// slave + func + byte count + data + CRC.
func ResponseSize(qty uint16) int {
	return 2*int(qty) + 5
}

// exceptionSize is the frame length of an exception response.
const exceptionSize = 5

// Complete reports whether buf holds a whole response for a read of qty
// registers (either a normal answer or an exception).
func Complete(buf []byte, qty uint16) bool {
	if len(buf) >= 2 && buf[1] == FuncReadHolding|0x80 {
		return len(buf) >= exceptionSize
	}
	return len(buf) >= ResponseSize(qty)
}

// ParseReadResponse validates a response frame and returns the register data
// (2*qty bytes, big-endian words).
func ParseReadResponse(resp []byte, qty uint16) ([]byte, error) {
	if len(resp) >= exceptionSize && resp[1] == FuncReadHolding|0x80 {
		if !crcOK(resp[:exceptionSize]) {
			return nil, ErrCRC
		}
		return nil, &ExceptionError{Code: resp[2]}
	}
	want := ResponseSize(qty)
	if len(resp) < want {
		return nil, fmt.Errorf("modbus: short response (%d of %d bytes)", len(resp), want)
	}
	resp = resp[:want]
	if resp[1] != FuncReadHolding {
		return nil, fmt.Errorf("modbus: unexpected function 0x%02x", resp[1])
	}
	if int(resp[2]) != 2*int(qty) {
		return nil, fmt.Errorf("modbus: byte count %d, want %d", resp[2], 2*qty)
	}
	if !crcOK(resp) {
		return nil, ErrCRC
	}
	return resp[3 : want-2], nil
}

func crcOK(frame []byte) bool {
	n := len(frame)
	return binary.LittleEndian.Uint16(frame[n-2:]) == CRC16(frame[:n-2])
}
