package database

import (
	"context"
	"net"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// checkConnection tells the pool which connections to ping before their use.
// The pool pings only those idle for a second, so after a fast restart of the
// database each connection used just before it cost one reader an error.
// Looking at the socket finds those without a round trip.
func checkConnection(_ context.Context, params pgxpool.ShouldPingParams) bool {
	return params.IdleDuration > time.Second || spoken(params.Conn.PgConn().Conn())
}

// spoken reports whether the server said something on an idle connection: its
// goodbye, the end of the stream, or a notice, which the ping then reads. It
// takes nothing from the socket. A connection it cannot look at counts as quiet.
func spoken(conn net.Conn) bool {
	if secure, ok := conn.(interface{ NetConn() net.Conn }); ok {
		conn = secure.NetConn()
	}
	socket, ok := conn.(syscall.Conn)
	if !ok {
		return false
	}
	raw, err := socket.SyscallConn()
	if err != nil {
		return true
	}
	quiet := false
	if err := raw.Control(func(fd uintptr) {
		var next [1]byte
		_, _, err := syscall.Recvfrom(int(fd), next[:], syscall.MSG_PEEK|syscall.MSG_DONTWAIT)
		quiet = err == syscall.EAGAIN || err == syscall.EINTR
	}); err != nil {
		return true
	}
	return !quiet
}
