package netframe_test

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"

	"github.com/tmc/fuzztape-examples/netframe"
	"github.com/tmc/fuzztape/faults"
)

func Example() {
	srv := netframe.NewServer()
	var active *faults.Conn
	dial := func() (net.Conn, error) {
		c, s := net.Pipe()
		go srv.ServeConn(s)
		active = faults.NewConn(c)
		return active, nil
	}

	cli := netframe.NewClient(dial)
	defer cli.Close()

	// Establish the connection, then cut the next reply after 4 bytes.
	bal, err := cli.Add("acct", 10)
	fmt.Println("first add:", bal, err)

	active.FailReadAfter(4, io.ErrUnexpectedEOF)
	bal, err = cli.Add("acct", 5)
	fmt.Println("after mid-reply cut:", bal, err)

	active.TimeoutRead()
	bal, err = cli.Get("acct")
	fmt.Println("after read timeout:", bal, err)
	// Output:
	// first add: 10 <nil>
	// after mid-reply cut: 15 <nil>
	// after read timeout: 15 <nil>
}

func ExampleErrMismatchedReply() {
	cli := netframe.NewClient(func() (net.Conn, error) {
		c, s := net.Pipe()
		go func() {
			defer s.Close()
			_, _ = io.ReadFull(s, make([]byte, 20)) // request for 1-byte key "k"
			var reply [17]byte
			binary.BigEndian.PutUint64(reply[1:9], 99) // mismatched request ID
			_, _ = s.Write(reply[:])
		}()
		return c, nil
	})
	defer cli.Close()

	_, err := cli.Get("k")
	fmt.Println(errors.Is(err, netframe.ErrMismatchedReply))
	// Output:
	// true
}

func ExampleServer() {
	srv := netframe.NewServer()
	cli := netframe.NewClient(func() (net.Conn, error) {
		c, s := net.Pipe()
		go srv.ServeConn(s)
		return c, nil
	})
	defer cli.Close()

	_, _ = cli.Add("hits", 3)
	fmt.Println(srv.Balance("hits"))
	// Output:
	// 3
}

func ExampleNewServer() {
	srv := netframe.NewServer()
	fmt.Println(srv.Balance("acct"))
	// Output:
	// 0
}

func ExampleServer_Balance() {
	srv := netframe.NewServer()
	cli := netframe.NewClient(func() (net.Conn, error) {
		c, s := net.Pipe()
		go srv.ServeConn(s)
		return c, nil
	})
	defer cli.Close()

	_, _ = cli.Add("acct", 7)
	fmt.Println(srv.Balance("acct"))
	// Output:
	// 7
}

func ExampleServer_ServeConn() {
	srv := netframe.NewServer()
	done := make(chan error, 1)
	cli := netframe.NewClient(func() (net.Conn, error) {
		c, s := net.Pipe()
		go func() { done <- srv.ServeConn(s) }()
		return c, nil
	})

	bal, _ := cli.Add("acct", 4)
	_ = cli.Close()
	fmt.Println(bal, <-done)
	// Output:
	// 4 <nil>
}

func ExampleClient() {
	srv := netframe.NewServer()
	cli := netframe.NewClient(func() (net.Conn, error) {
		c, s := net.Pipe()
		go srv.ServeConn(s)
		return c, nil
	})
	defer cli.Close()

	bal, err := cli.Add("acct", 12)
	fmt.Println(bal, err)
	// Output:
	// 12 <nil>
}

func ExampleNewClient() {
	srv := netframe.NewServer()
	cli := netframe.NewClient(func() (net.Conn, error) {
		c, s := net.Pipe()
		go srv.ServeConn(s)
		return c, nil
	})
	defer cli.Close()

	bal, err := cli.Get("acct")
	fmt.Println(bal, err)
	// Output:
	// 0 <nil>
}

func ExampleClient_Add() {
	srv := netframe.NewServer()
	cli := netframe.NewClient(func() (net.Conn, error) {
		c, s := net.Pipe()
		go srv.ServeConn(s)
		return c, nil
	})
	defer cli.Close()

	bal, err := cli.Add("acct", 10)
	fmt.Println(bal, err)
	bal, err = cli.Add("acct", -3)
	fmt.Println(bal, err)
	// Output:
	// 10 <nil>
	// 7 <nil>
}

func ExampleClient_Get() {
	srv := netframe.NewServer()
	cli := netframe.NewClient(func() (net.Conn, error) {
		c, s := net.Pipe()
		go srv.ServeConn(s)
		return c, nil
	})
	defer cli.Close()

	_, _ = cli.Add("acct", 5)
	bal, err := cli.Get("acct")
	fmt.Println(bal, err)
	// Output:
	// 5 <nil>
}

func ExampleClient_Close() {
	srv := netframe.NewServer()
	cli := netframe.NewClient(func() (net.Conn, error) {
		c, s := net.Pipe()
		go srv.ServeConn(s)
		return c, nil
	})

	_, _ = cli.Get("acct")
	fmt.Println(cli.Close())
	// Output:
	// <nil>
}
