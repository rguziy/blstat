package device

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/rguziy/blstat/internal/modbus"
)

// RegisterReader reads count holding registers starting at addr and returns
// their raw big-endian bytes.
type RegisterReader interface {
	ReadRegisters(addr, count uint16) ([]byte, error)
}

// Values holds decoded fields.
type Values map[Key]any

// block is a contiguous register range covering several fields.
type block struct {
	start, count uint16
	fields       []Field
}

const (
	maxGap   = 6  // merge fields at most this many unused registers apart
	maxBlock = 20 // never request more than this many registers at once
)

func plan(fields []Field) []block {
	fs := append([]Field{}, fields...)
	sort.Slice(fs, func(i, j int) bool { return fs[i].Addr < fs[j].Addr })
	var out []block
	for _, f := range fs {
		end := f.Addr + f.Size()
		if n := len(out); n > 0 {
			b := &out[n-1]
			bEnd := b.start + b.count
			if f.Addr <= bEnd+maxGap && end-b.start <= maxBlock {
				if end > bEnd {
					b.count = end - b.start
				}
				b.fields = append(b.fields, f)
				continue
			}
		}
		out = append(out, block{start: f.Addr, count: f.Size(), fields: []Field{f}})
	}
	return out
}

// ReadFields reads all fields, grouping them into as few requests as
// practical. A rejected group is retried field by field; fields the device
// refuses are simply left out. The first transport error aborts the read.
func ReadFields(r RegisterReader, fields []Field) (Values, error) {
	vals := Values{}
	for _, b := range plan(fields) {
		data, err := r.ReadRegisters(b.start, b.count)
		if err == nil {
			for _, f := range b.fields {
				off := 2 * int(f.Addr-b.start)
				decode(vals, f, data[off:off+2*int(f.Size())])
			}
			continue
		}
		var ex *modbus.ExceptionError
		if !errors.As(err, &ex) {
			return vals, err
		}
		for _, f := range b.fields {
			data, err := r.ReadRegisters(f.Addr, f.Size())
			if err != nil {
				if errors.As(err, &ex) {
					continue
				}
				return vals, err
			}
			decode(vals, f, data)
		}
	}
	return vals, nil
}

func decode(vals Values, f Field, data []byte) {
	word := func(i int) uint64 { return uint64(binary.BigEndian.Uint16(data[2*i:])) }
	switch f.Kind {
	case KindUint:
		factor := f.Factor
		if factor == 0 {
			factor = 1
		}
		vals[f.Key] = round2(float64(word(0)) * factor)
	case KindString:
		vals[f.Key] = strings.TrimSpace(strings.Map(func(r rune) rune {
			if r < 0x20 || r > 0x7e {
				return -1
			}
			return r
		}, string(data)))
	case KindSerial:
		v := word(0) | word(1)<<16 | word(2)<<32 | word(3)<<48
		vals[f.Key] = strconv.FormatUint(v, 10)
	case KindVersion:
		v := word(0) | word(1)<<16
		vals[f.Key] = fmt.Sprintf("%d.%02d", v/100, v%100)
	case KindEnum:
		if s, ok := f.Enum[int(word(0))]; ok {
			vals[f.Key] = s
		} else {
			vals[f.Key] = fmt.Sprintf("unknown(%d)", word(0))
		}
	case KindBool:
		vals[f.Key] = word(0) == 1
	}
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// DetectModel reads the device type register directly.
func DetectModel(r RegisterReader) (string, error) {
	vals, err := ReadFields(r, []Field{{Key: KType, Addr: 10, Kind: KindString}})
	if err != nil {
		return "", err
	}
	s, _ := vals[KType].(string)
	return s, nil
}
