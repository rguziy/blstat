package modbus

import (
	"bytes"
	"errors"
	"testing"
)

func TestCRC16Known(t *testing.T) {
	// Classic Modbus example: 01 03 00 00 00 0A -> CRC C5CD (bytes CD C5 on the wire).
	if got := CRC16([]byte{0x01, 0x03, 0x00, 0x00, 0x00, 0x0A}); got != 0xCDC5 {
		t.Fatalf("CRC16 = %04X, want CDC5", got)
	}
}

func TestReadRequest(t *testing.T) {
	got := ReadRequest(1, 0, 10)
	want := []byte{0x01, 0x03, 0x00, 0x00, 0x00, 0x0A, 0xC5, 0xCD}
	if !bytes.Equal(got, want) {
		t.Fatalf("ReadRequest = % X, want % X", got, want)
	}
}

func frame(body ...byte) []byte {
	crc := CRC16(body)
	return append(body, byte(crc), byte(crc>>8))
}

func TestParseReadResponse(t *testing.T) {
	resp := frame(0x01, 0x03, 0x04, 0x00, 0x50, 0x03, 0x9F) // 80, 927
	data, err := ParseReadResponse(resp, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, []byte{0x00, 0x50, 0x03, 0x9F}) {
		t.Fatalf("data = % X", data)
	}
	if !Complete(resp, 2) || Complete(resp[:5], 2) {
		t.Fatal("Complete misreports")
	}
}

func TestParseBadCRC(t *testing.T) {
	resp := frame(0x01, 0x03, 0x02, 0x00, 0x50)
	resp[len(resp)-1] ^= 0xFF
	if _, err := ParseReadResponse(resp, 1); !errors.Is(err, ErrCRC) {
		t.Fatalf("err = %v, want ErrCRC", err)
	}
}

func TestParseException(t *testing.T) {
	resp := frame(0x01, 0x83, 0x02)
	if !Complete(resp, 10) {
		t.Fatal("exception frame should be complete")
	}
	_, err := ParseReadResponse(resp, 10)
	var ex *ExceptionError
	if !errors.As(err, &ex) || ex.Code != 2 {
		t.Fatalf("err = %v, want exception 2", err)
	}
}
