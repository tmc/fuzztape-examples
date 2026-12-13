package netframe

import (
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/faults"
	"github.com/tmc/fuzztape/stats"
)

type bugMode int

const (
	bugNone bugMode = iota
	bugReuseOnTimeout
	bugNewIDOnRetry
)

var rpcKeys = []string{"a", "b", "c"}

type rpcState struct {
	srv      *Server
	cli      *Client
	conn     *faults.Conn
	ref      map[string]int64
	dials    int
	prevDone chan struct{}
	wg       sync.WaitGroup
}

func rpcMachine(bug bugMode) fuzztape.Machine[*rpcState] {
	connFault := faults.ConnOp("conn_fault", func(s *rpcState) *faults.Conn { return s.conn }, io.ErrUnexpectedEOF, io.ErrClosedPipe)
	connFault.When = func(s *rpcState) bool { return s.conn != nil }
	connFault.Weight = 2

	return fuzztape.Machine[*rpcState]{
		Name:   "FuzzNetFrame",
		MaxOps: 24,
		Init: func(t *fuzztape.T) *rpcState {
			s := &rpcState{
				srv: NewServer(),
				ref: make(map[string]int64),
			}
			dial := func() (net.Conn, error) {
				if s.prevDone != nil {
					<-s.prevDone
				}
				c, srvConn := bufferedPipe()
				done := make(chan struct{})
				s.prevDone = done
				s.wg.Add(1)
				go func() {
					defer close(done)
					defer s.wg.Done()
					_ = s.srv.ServeConn(srvConn)
				}()
				s.dials++
				s.conn = faults.NewConn(c)
				return s.conn, nil
			}
			s.cli = NewClient(dial)
			s.cli.reuseOnTimeout = bug == bugReuseOnTimeout
			s.cli.newIDOnRetry = bug == bugNewIDOnRetry
			t.Cleanup(func() {
				_ = s.cli.Close()
				s.wg.Wait()
			})
			return s
		},
		Ops: []fuzztape.Op[*rpcState]{
			{
				Name:   "add",
				Weight: 3,
				Apply: func(t *fuzztape.T, s *rpcState) {
					key := fuzztape.Pick(t.Tape, rpcKeys)
					delta := int64(t.IntN(7)) - 3 // [-3, 3]
					got, err := s.cli.Add(key, delta)
					if err != nil {
						t.Fatalf("Add(%q, %d) failed: %v", key, delta, err)
					}
					s.ref[key] += delta
					if want := s.ref[key]; got != want {
						t.Fatalf("Add(%q, %d) = %d, want %d", key, delta, got, want)
					}
				},
			},
			{
				Name:   "get",
				Weight: 2,
				Apply: func(t *fuzztape.T, s *rpcState) {
					key := fuzztape.Pick(t.Tape, rpcKeys)
					got, err := s.cli.Get(key)
					if err != nil {
						t.Fatalf("Get(%q) failed: %v", key, err)
					}
					if want := s.ref[key]; got != want {
						t.Fatalf("Get(%q) = %d, want %d", key, got, want)
					}
				},
			},
			connFault,
			{
				Name: "reset_faults",
				When: func(s *rpcState) bool { return s.conn != nil },
				Apply: func(_ *fuzztape.T, s *rpcState) {
					s.conn.Reset()
				},
			},
		},
		Check: func(t *fuzztape.T, s *rpcState) {
			for _, k := range rpcKeys {
				if got, want := s.srv.Balance(k), s.ref[k]; got != want {
					t.Fatalf("server balance[%q] = %d, want %d", k, got, want)
				}
			}
		},
	}
}

func TestNetFrame(t *testing.T) {
	m := rpcMachine(bugNone)
	var rep *stats.Report
	m.Ops, rep = stats.Wrap(m.Ops)

	var reconnects atomic.Int64
	init := m.Init
	m.Init = func(t *fuzztape.T) *rpcState {
		s := init(t)
		t.Cleanup(func() {
			if s.dials > 1 {
				reconnects.Add(int64(s.dials - 1))
			}
		})
		return s
	}

	m.Run(t, 400)
	rep.Check(t)
	if reconnects.Load() == 0 {
		t.Fatal("expected at least one reconnect after armed faults, got 0")
	}
}

func FuzzNetFrame(f *testing.F) {
	rpcMachine(bugNone).Fuzz(f)
}
