// Package relay joins two callers without showing either one the other's address.
//
// Each caller gets a socket. The first packet that arrives on it tells the relay where that caller is. Whatever comes in
// on one socket goes out of the other, untouched: the media stays encrypted end to end.
//
// Missing for production: a token in the first packet (here anyone could claim a socket), address change when a phone
// moves from Wi-Fi to a mobile network, idle timeout, and many calls on one socket.
package relay

import (
	"net"
	"net/netip"
	"sync/atomic"
)

type Relay struct {
	side [2]struct {
		conn *net.UDPConn
		peer atomic.Pointer[netip.AddrPort]
		hook Hook
	}
}

// Hook gets each packet that came in on one socket, with its control data, in place of the direct way out. It may call
// send later, or never. packet is only valid until it returns.
type Hook func(packet, control []byte, send func([]byte))

// Run starts forwarding between two open sockets, until Close. A nil hook forwards at once.
func Run(conn [2]*net.UDPConn, hook [2]Hook) *Relay {
	r := &Relay{}
	for i := range r.side {
		r.side[i].conn, r.side[i].hook = conn[i], hook[i]
	}
	go r.forward(0)
	go r.forward(1)
	return r
}

func (r *Relay) Port(side int) int { return r.side[side].conn.LocalAddr().(*net.UDPAddr).Port }

func (r *Relay) Close() {
	r.side[0].conn.Close()
	r.side[1].conn.Close()
}

func (r *Relay) forward(from int) {
	in, out := &r.side[from], &r.side[1-from]
	send := func(p []byte) {
		if to := out.peer.Load(); to != nil {
			out.conn.WriteToUDPAddrPort(p, *to)
		}
	}
	buf, control := make([]byte, 2048), make([]byte, 128)
	for {
		n, cn, _, addr, err := in.conn.ReadMsgUDPAddrPort(buf, control)
		if err != nil {
			return
		}
		if in.peer.Load() == nil {
			in.peer.Store(&addr)
		}
		if in.hook != nil {
			in.hook(buf[:n], control[:cn], send)
		} else {
			send(buf[:n])
		}
	}
}
