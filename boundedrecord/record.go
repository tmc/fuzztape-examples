package boundedrecord

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const maxPayload = 256

var errTooLarge = errors.New("record too large")

// Read reads one record from r. A record has a two-byte big-endian length
// followed by at most 256 payload bytes. Empty payloads are valid.
//
// Read returns a nil payload on error. It returns an error wrapping io.EOF
// if no header bytes remain, or io.ErrUnexpectedEOF for a truncated record.
// An oversized length is rejected without reading its payload. Bytes after
// a complete record are left unread.
func Read(r io.Reader) ([]byte, error) {
	return read(r, false)
}

// read contains the planted variant used by the canary and its benign
// control. Its requested payload length is at most 65535 bytes (uint16).
func read(r io.Reader, lateCheck bool) ([]byte, error) {
	var header [2]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, fmt.Errorf("read record header: %w", err)
	}
	n := int(binary.BigEndian.Uint16(header[:]))
	if !lateCheck && n > maxPayload {
		return nil, fmt.Errorf("read record: %w: %d", errTooLarge, n)
	}
	payload := make([]byte, n)
	if n > maxPayload {
		return nil, fmt.Errorf("read record: %w: %d", errTooLarge, n)
	}
	if _, err := io.ReadFull(r, payload); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return nil, fmt.Errorf("read record payload: %w", err)
	}
	return payload, nil
}
