package main

import (
	"embed"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"net"
	"runtime"
	"strings"

	"github.com/oyobbeb/sotto/bench/relay"
)

// Profile is one path, mouth side to ear side. Every delay is one way, in milliseconds.
type Profile struct {
	Name             string
	Source           string // where the numbers come from
	Base             float64
	Legs             int     // radio hops that each draw their own jitter
	Exp              float64 // mean of an exponential wait, per leg
	Slot             float64 // wait for the next radio slot, uniform in [0, Slot), per leg
	RetxP            float64 // chance of one radio retransmission, per leg
	Retx             float64 // what it costs
	Stalls           float64 // stalls per second: the link holds everything, then lets it go at once
	StallLo, StallHi float64
	Loss             float64 // chance that a packet is lost, independent
	At               float64 // ms of media time at which the next three happen
	Stall, Longer    float64 // one stall of this many ms, and how much longer the way is for good from then on
	Stop             float64 // the speakers ask for no sound for this many ms. Not the network, but a moment like the others
	Turn             bool    // no emulation: the line this Mac is on, through the TURN server that the environment names
	Line             string  // a measured line from lines/: each packet takes what a real one took, in the order measured. Two names: both at once
}

// lines are round trips between one place in Korea and a public server in Seoul, in ms, 100 a second in sending order. null
// is a packet that never came back. One person's way up plus the other's way down is one such round trip.
//
//go:embed lines
var lines embed.FS

func line(name string) (out []*float64) {
	b, err := lines.ReadFile("lines/" + name + ".json")
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	if err != nil {
		panic(err)
	}
	return out
}

const slotMs = 10 // the weather changes every 10 ms of media time

// Weather is the profile played out for one seed: for each 10 ms of media time, how long a packet takes and whether
// it arrives. It depends on media time only, so the same seed gives the same network whatever the frame length,
// and whatever the scheduler did.
type Weather struct {
	extra []float64
	lost  []bool
}

func (p Profile) Weather(seed uint64, seconds int) Weather {
	r := rand.New(rand.NewPCG(seed, 1))
	n := seconds * 1000 / slotMs
	w := Weather{make([]float64, n), make([]bool, n)}
	for i := range n {
		d := 0.0
		for range p.Legs {
			// Every draw is taken even when unused, so profiles that share a seed share their dice.
			e, s, h := r.ExpFloat64(), r.Float64(), r.Float64()
			d += e*p.Exp + s*p.Slot
			if h < p.RetxP {
				d += p.Retx
			}
		}
		w.extra[i] = d
		w.lost[i] = r.Float64() < p.Loss
	}
	for k, name := range strings.Fields(p.Line) { // sent over all of them at once, the first copy counts
		from, l := r.Float64(), line(name)
		for i := range n {
			took := l[(int(from*float64(len(l)))+i)%len(l)]
			if took != nil && (k == 0 || w.lost[i] || *took < w.extra[i]) {
				w.extra[i], w.lost[i] = *took, false
			} else if k == 0 {
				w.lost[i] = true
			}
		}
	}
	for t := 0.0; p.Stalls > 0; {
		t += r.ExpFloat64() / p.Stalls * 1000
		end := t + p.StallLo + r.Float64()*(p.StallHi-p.StallLo)
		if int(end/slotMs) >= n {
			break
		}
		for i := int(math.Ceil(t / slotMs)); float64(i*slotMs) < end; i++ {
			w.extra[i] = math.Max(w.extra[i], end-float64(i*slotMs))
		}
		t = end
	}
	for i := int(p.At / slotMs); i < n && p.At > 0; i++ {
		w.extra[i] = max(w.extra[i]+p.Longer, p.At+p.Stall-float64(i*slotMs))
	}
	return w
}

// Packet is one media packet as the link saw it.
type Packet struct {
	Seq     uint16
	TS      uint32
	Size    int
	In, Out int64 // ns
	Due     int64 // when it should have gone out
	Lost    bool
	Padding bool // no sound in it: WebRTC fills up its bandwidth tests with these
}

// passed is one packet to or from a TURN server, as bench/shim.c wrote it down.
type passed struct {
	Ns, Waited    int64
	Size, In      int32
	Thread        uint64
	Type, Refused uint16
	Lifetime      uint32
	Start         [16]byte
}

// rtp reads the header of the sound inside, if it is sound.
func (p passed) rtp() (seq uint16, ts uint32, ok bool) {
	if p.Type != 0 && p.Type != sendIndication && p.Type != dataIndication {
		return 0, 0, false
	}
	return rtpHeader(p.Start[:])
}

// overTurn says of a call over a real line what the emulator would have written down about it. ofA is the SSRC of side A.
func overTurn(list []passed, ofA uint32) (logs [2][]*Packet) {
	type id struct {
		ssrc uint32
		seq  uint16
	}
	sent := map[id]*Packet{}
	for _, in := range []int32{0, 1} {
		for _, p := range list {
			seq, ts, ok := p.rtp()
			if !ok || p.In != in {
				continue
			}
			ssrc := binary.BigEndian.Uint32(p.Start[8:])
			k := sent[id{ssrc, seq}]
			if in == 0 {
				k = &Packet{Seq: seq, TS: ts, Size: int(p.Size), In: p.Ns, Lost: true, Padding: p.Start[0]&0x20 != 0}
				sent[id{ssrc, seq}] = k
				side := 1
				if ssrc == ofA {
					side = 0
				}
				logs[side] = append(logs[side], k)
			} else if k != nil && k.Lost { // the first copy counts
				k.Lost, k.Out, k.Due = false, p.Ns, p.Ns-p.Waited
			}
		}
	}
	return logs
}

// Link delays and drops packets in one direction. It keeps them in order, as one flow over one radio link does.
type Link struct {
	profile Profile
	weather Weather
	queue   chan queued
	last    int64
	first   *uint32
	Log     []*Packet // written by accept and deliver, read after the call has ended
}

type queued struct {
	data []byte
	due  int64
	log  *Packet // nil when not media
}

func NewLink(p Profile, seed uint64, seconds int) *Link {
	return &Link{profile: p, weather: p.Weather(seed, seconds), queue: make(chan queued, 1<<16)}
}

func (l *Link) accept(data []byte) {
	now := nowNs()
	q := queued{data: data, due: now + int64(l.profile.Base*1e6)}
	if seq, ts, ok := rtpHeader(data); ok {
		if l.first == nil {
			l.first = &ts
		}
		slot := int(int32(ts-*l.first)) / (48 * slotMs)
		k := &Packet{Seq: seq, TS: ts, Size: len(data), In: now, Padding: data[0]&0x20 != 0}
		if slot >= 0 && slot < len(l.weather.extra) {
			q.due += int64(l.weather.extra[slot] * 1e6)
			k.Lost = l.weather.lost[slot]
		}
		q.due = max(q.due, l.last)
		l.last = q.due
		k.Due = q.due
		l.Log = append(l.Log, k)
		q.log = k
		if k.Lost {
			return
		}
	}
	l.queue <- q
}

func (l *Link) deliver(send func([]byte)) {
	runtime.LockOSThread()
	for q := range l.queue {
		if q.due > nowNs() {
			waitUntil(q.due)
		}
		send(q.data)
		if q.log != nil {
			q.log.Out = nowNs()
		}
	}
}

// ports are the relay's two sides as the callers know them. WebRTC refuses ports below 1024.
var ports = [2]int{2001, 2002}

// emulate runs the relay with a link in each direction. Its sockets are files in dir, see bench/shim.c.
func emulate(links [2]*Link, dir string) error {
	var conn [2]net.PacketConn
	var hook [2]relay.Hook
	for i, l := range links {
		c, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: fmt.Sprint(dir, "/", ports[i]), Net: "unixgram"})
		if err != nil {
			return err
		}
		c.SetReadBuffer(1 << 18)
		conn[i] = c
		started := false
		hook[i] = func(packet []byte, send func([]byte)) {
			if !started {
				started = true
				go l.deliver(send)
			}
			l.accept(append([]byte(nil), packet...))
		}
	}
	relay.Run(conn, hook)
	return nil
}

// rtpHeader reads the fields SRTP leaves in the clear. ok is false for STUN, DTLS and RTCP, which share the port.
func rtpHeader(p []byte) (seq uint16, ts uint32, ok bool) {
	if len(p) < 12 || p[0]>>6 != 2 || (p[1]&0x7f >= 64 && p[1]&0x7f <= 95) {
		return 0, 0, false
	}
	return binary.BigEndian.Uint16(p[2:]), binary.BigEndian.Uint32(p[4:]), true
}
