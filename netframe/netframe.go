package netframe

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
)

const (
	opAdd byte = 1
	opGet byte = 2

	statusOK byte = 0

	maxKeyLen   = 255
	maxAttempts = 4
)

// ErrMismatchedReply reports that a reply carried a request ID other than the
// one in flight, indicating stream desynchronization on a reused connection.
var ErrMismatchedReply = errors.New("netframe: mismatched reply id")

// Server serves framed counter RPCs and deduplicates retried Add requests by
// request ID.
type Server struct {
	mu      sync.Mutex
	data    map[string]int64
	applied map[uint64]int64
}

// NewServer returns an empty Server.
func NewServer() *Server {
	return &Server{
		data:    make(map[string]int64),
		applied: make(map[uint64]int64),
	}
}

// Balance returns the current counter value for key.
func (s *Server) Balance(key string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data[key]
}

// ServeConn serves framed requests from conn until conn returns EOF or an
// I/O error.
func (s *Server) ServeConn(conn net.Conn) error {
	defer conn.Close()
	for {
		op, reqID, delta, key, err := readRequest(conn)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		var bal int64
		s.mu.Lock()
		switch op {
		case opAdd:
			if prev, ok := s.applied[reqID]; ok {
				bal = prev
			} else {
				s.data[key] += delta
				bal = s.data[key]
				s.applied[reqID] = bal
			}
		case opGet:
			bal = s.data[key]
		default:
			s.mu.Unlock()
			return fmt.Errorf("netframe: unknown op %d", op)
		}
		s.mu.Unlock()

		if err := writeReply(conn, statusOK, reqID, bal); err != nil {
			return err
		}
	}
}

// Client sends framed counter RPCs over connections obtained from dial. On
// transport errors it closes the broken connection, redials, and retries with
// the original request ID.
type Client struct {
	dial   func() (net.Conn, error)
	conn   net.Conn
	nextID uint64

	// Planted bugs enabled only by canary tests.
	reuseOnTimeout bool
	newIDOnRetry   bool
}

// NewClient returns a Client that dials connections with dial.
func NewClient(dial func() (net.Conn, error)) *Client {
	return &Client{dial: dial, nextID: 1}
}

// Close closes the active connection, if any.
func (c *Client) Close() error {
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn = nil
	return err
}

// Add adds delta to key and returns the resulting balance.
func (c *Client) Add(key string, delta int64) (int64, error) {
	return c.call(opAdd, key, delta)
}

// Get returns the current balance for key.
func (c *Client) Get(key string) (int64, error) {
	return c.call(opGet, key, 0)
}

func (c *Client) call(op byte, key string, delta int64) (int64, error) {
	if len(key) > maxKeyLen {
		return 0, fmt.Errorf("netframe: key length %d exceeds %d", len(key), maxKeyLen)
	}
	reqID := c.nextID
	c.nextID++

	var lastErr error
	for attempt := range maxAttempts {
		if attempt > 0 && c.newIDOnRetry {
			reqID = c.nextID
			c.nextID++
		}
		if c.conn == nil {
			conn, err := c.dial()
			if err != nil {
				return 0, fmt.Errorf("dial: %w", err)
			}
			c.conn = conn
		}
		if err := writeRequest(c.conn, op, reqID, delta, key); err != nil {
			lastErr = err
			c.dropConn()
			continue
		}
		gotID, bal, err := readReply(c.conn)
		if err != nil {
			lastErr = err
			if c.reuseOnTimeout && isTimeout(err) {
				// Planted bug: treat a read timeout as transient and keep the
				// connection open, leaving any late reply bytes in the stream.
				return 0, err
			}
			c.dropConn()
			continue
		}
		if gotID != reqID {
			c.dropConn()
			return 0, fmt.Errorf("%w: got %d, want %d", ErrMismatchedReply, gotID, reqID)
		}
		return bal, nil
	}
	return 0, fmt.Errorf("netframe: exhausted retries: %w", lastErr)
}

func (c *Client) dropConn() {
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
}

func isTimeout(err error) bool {
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// Request wire format: [op:1][reqID:8][delta:8][keyLen:2][key:keyLen].
func writeRequest(w io.Writer, op byte, reqID uint64, delta int64, key string) error {
	buf := make([]byte, 1+8+8+2+len(key))
	buf[0] = op
	binary.BigEndian.PutUint64(buf[1:9], reqID)
	binary.BigEndian.PutUint64(buf[9:17], uint64(delta))
	binary.BigEndian.PutUint16(buf[17:19], uint16(len(key)))
	copy(buf[19:], key)
	n, err := w.Write(buf)
	if err != nil {
		return err
	}
	if n != len(buf) {
		return io.ErrShortWrite
	}
	return nil
}

func readRequest(r io.Reader) (op byte, reqID uint64, delta int64, key string, err error) {
	var hdr [19]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, 0, 0, "", err
	}
	op = hdr[0]
	reqID = binary.BigEndian.Uint64(hdr[1:9])
	delta = int64(binary.BigEndian.Uint64(hdr[9:17]))
	klen := int(binary.BigEndian.Uint16(hdr[17:19]))
	if klen > maxKeyLen {
		return 0, 0, 0, "", fmt.Errorf("netframe: key length %d exceeds %d", klen, maxKeyLen)
	}
	kb := make([]byte, klen)
	if _, err := io.ReadFull(r, kb); err != nil {
		return 0, 0, 0, "", err
	}
	return op, reqID, delta, string(kb), nil
}

// Reply wire format: [status:1][reqID:8][balance:8].
func writeReply(w io.Writer, status byte, reqID uint64, bal int64) error {
	var buf [17]byte
	buf[0] = status
	binary.BigEndian.PutUint64(buf[1:9], reqID)
	binary.BigEndian.PutUint64(buf[9:17], uint64(bal))
	n, err := w.Write(buf[:])
	if err != nil {
		return err
	}
	if n != len(buf) {
		return io.ErrShortWrite
	}
	return nil
}

func readReply(r io.Reader) (reqID uint64, bal int64, err error) {
	var buf [17]byte
	if _, err := io.ReadFull(r, buf[:]); err != nil {
		return 0, 0, err
	}
	if buf[0] != statusOK {
		return 0, 0, fmt.Errorf("netframe: bad status %d", buf[0])
	}
	reqID = binary.BigEndian.Uint64(buf[1:9])
	bal = int64(binary.BigEndian.Uint64(buf[9:17]))
	return reqID, bal, nil
}
