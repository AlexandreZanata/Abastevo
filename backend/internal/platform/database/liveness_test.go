package database

import (
	"net"
	"testing"
	"time"
)

type wrapped struct{ net.Conn }

func (w wrapped) NetConn() net.Conn { return w.Conn }

func TestSpokenReadsTheStateOfASocketWithoutTakingItsData(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	open := func() (client, server net.Conn) {
		t.Helper()
		client, err := net.Dial("tcp", listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		server, err = listener.Accept()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { client.Close(); server.Close() })
		return client, server
	}
	heard := func(conn net.Conn) bool {
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
			if spoken(conn) {
				return true
			}
		}
		return false
	}

	client, server := open()
	if spoken(client) || spoken(wrapped{client}) {
		t.Error("a quiet socket reads as spoken")
	}
	if _, err := server.Write([]byte("E")); err != nil {
		t.Fatal(err)
	}
	if !heard(client) || !spoken(wrapped{client}) {
		t.Error("pending data was not seen")
	}
	got := make([]byte, 2)
	if n, err := client.Read(got); err != nil || string(got[:n]) != "E" {
		t.Errorf("the look took data from the socket: %q, %v", got[:n], err)
	}
	server.Close()
	if !heard(client) {
		t.Error("the end of the stream was not seen")
	}
	client.Close()
	if !spoken(client) {
		t.Error("a socket closed on this side reads as usable")
	}
	if inside, _ := net.Pipe(); spoken(inside) {
		t.Error("a connection without a socket must count as quiet")
	}
}
