package framedstream

import (
	"encoding/binary"
	"errors"
	"io"
)

const (
	maxMessage = 64
	maxPending = 1024
)

var (
	errMessageTooLarge = errors.New("message too large")
	errPendingFull     = errors.New("pending buffer full")
	errInvalidCount    = errors.New("invalid io byte count")
)

// A writer queues two-byte big-endian lengths followed by message bytes.
// Set dst before flushing. It is used by one goroutine at a time.
type writer struct {
	dst        io.Writer
	pending    []byte
	maxPending int  // 0 defaults to maxPending
	dropSuffix bool // planted bug, enabled only by the subprocess canary
}

func (w *writer) pendingLimit() int {
	if w.maxPending > 0 {
		return w.maxPending
	}
	return maxPending
}

// append copies p into the queue. A rejected append changes nothing.
func (w *writer) append(p []byte) error {
	if len(p) > maxMessage {
		return errMessageTooLarge
	}
	if len(w.pending)+2+len(p) > w.pendingLimit() {
		return errPendingFull
	}
	w.pending = binary.BigEndian.AppendUint16(w.pending, uint16(len(p)))
	w.pending = append(w.pending, p...)
	return nil
}

// flush makes at most one Write. It consumes n even when Write also returns
// an error, retaining exactly the suffix a later flush must retry. An empty
// queue succeeds without calling dst. A short nil error becomes ErrShortWrite;
// zero progress with nil error becomes ErrNoProgress instead of spinning.
func (w *writer) flush() error {
	if len(w.pending) == 0 {
		return nil
	}
	n, err := w.dst.Write(w.pending)
	if n < 0 || n > len(w.pending) {
		return errInvalidCount
	}
	if w.dropSuffix && n > 0 && n < len(w.pending) {
		// The bug treats partial progress as if it consumed the whole queue.
		w.pending = nil
	} else if n == len(w.pending) {
		w.pending = w.pending[:0]
	} else if n > 0 {
		w.pending = append(w.pending[:0], w.pending[n:]...)
	}
	if err != nil {
		return err
	}
	if len(w.pending) != 0 {
		if n == 0 {
			return io.ErrNoProgress
		}
		return io.ErrShortWrite
	}
	return nil
}

// A reader retains one partial frame across errors. Set src before reading.
// It reads only the missing header or body bytes, without reading ahead.
type reader struct {
	src     io.Reader
	pending []byte
}

// read returns one message. A non-nil message is complete, even if empty or
// accompanied by an error from the final Read. The caller must consume that
// message before handling the error. Incomplete messages return nil and keep
// their bytes for retry. EOF within a frame becomes ErrUnexpectedEOF. Invalid
// lengths are terminal: retry reports the same error without reading more.
func (r *reader) read() ([]byte, error) {
	var buf [maxMessage + 2]byte
	for {
		need := 2
		if len(r.pending) >= 2 {
			size := int(binary.BigEndian.Uint16(r.pending))
			if size > maxMessage {
				return nil, errMessageTooLarge
			}
			need += size
		}
		n, err := r.src.Read(buf[:need-len(r.pending)])
		if n < 0 || n > need-len(r.pending) {
			return nil, errInvalidCount
		}
		r.pending = append(r.pending, buf[:n]...)
		if len(r.pending) >= 2 {
			size := int(binary.BigEndian.Uint16(r.pending))
			if size > maxMessage {
				return nil, errMessageTooLarge
			}
			if len(r.pending) == size+2 {
				p := make([]byte, size)
				copy(p, r.pending[2:])
				r.pending = r.pending[:0]
				return p, err
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) && len(r.pending) > 0 {
				err = io.ErrUnexpectedEOF
			}
			return nil, err
		}
		if n == 0 {
			return nil, io.ErrNoProgress
		}
	}
}
