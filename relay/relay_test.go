package relay

import (
	"net"
	"testing"
	"time"
)

func TestHidesCallersFromEachOther(t *testing.T) {
	open := func() *net.UDPConn {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	r := Run([2]*net.UDPConn{open(), open()}, [2]Hook{})
	defer r.Close()
	at := func(side int) *net.UDPAddr { return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: r.Port(side)} }
	a, b := open(), open()
	defer a.Close()
	defer b.Close()
	a.WriteToUDP([]byte("hello"), at(0))
	b.WriteToUDP([]byte("hello"), at(1))
	time.Sleep(50 * time.Millisecond) // both sides are known to the relay now
	a.WriteToUDP([]byte("voice"), at(0))
	b.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 100)
	for {
		n, from, err := b.ReadFromUDP(buf)
		if err != nil {
			t.Fatal(err)
		}
		if from.Port != r.Port(1) {
			t.Fatalf("B sees port %d, want the relay's %d", from.Port, r.Port(1))
		}
		if string(buf[:n]) == "voice" {
			return
		}
	}
}
