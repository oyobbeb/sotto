package relay

import (
	"net"
	"testing"
	"time"
)

func TestHidesCallersFromEachOther(t *testing.T) {
	open := func() net.PacketConn {
		c, err := net.ListenPacket("udp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	sides := [2]net.PacketConn{open(), open()}
	r := Run(sides, [2]Hook{})
	defer r.Close()
	a, b := open(), open()
	defer a.Close()
	defer b.Close()
	a.WriteTo([]byte("hello"), sides[0].LocalAddr())
	b.WriteTo([]byte("hello"), sides[1].LocalAddr())
	time.Sleep(50 * time.Millisecond) // both sides are known to the relay now
	a.WriteTo([]byte("voice"), sides[0].LocalAddr())
	b.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 100)
	for {
		n, from, err := b.ReadFrom(buf)
		if err != nil {
			t.Fatal(err)
		}
		if from.String() != sides[1].LocalAddr().String() {
			t.Fatalf("B sees %v, want the relay's %v", from, sides[1].LocalAddr())
		}
		if string(buf[:n]) == "voice" {
			return
		}
	}
}
