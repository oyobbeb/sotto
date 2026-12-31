package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// TURN messages, RFC 8656. An answer has 0x0100 on top, a refusal 0x0110.
const (
	allocate         = 0x0003
	refresh          = 0x0004
	sendIndication   = 0x0016
	dataIndication   = 0x0017
	createPermission = 0x0008
	channelBind      = 0x0009
	answered         = 0x0100
	refused          = 0x0110
)

var turnNames = map[uint16]string{allocate: "allocate", refresh: "refresh", createPermission: "permission", channelBind: "channel", 1: "ping"}

// kind names a packet by what it asks of the server, or by what is inside for the other side.
func (p passed) kind() string {
	if p.Type != 0 && p.Type != sendIndication && p.Type != dataIndication {
		return turnNames[p.Type&^refused]
	}
	if _, _, ok := p.rtp(); ok {
		return "sound"
	}
	switch b := p.Start[0]; {
	case b < 2:
		return map[uint16]string{1: "check", 0x101: "check ok"}[binary.BigEndian.Uint16(p.Start[:])]
	case b >= 20 && b < 64:
		return "dtls"
	}
	return "rtcp"
}

// The steps of a connect, in the order they end. Each one ends when both sides have got that far.
var steps = [...]string{"offer and answer", "asked the relay", "have an address there", "found each other", "agreed on keys", "first packet", "first sound"}

// Connect is one call from nothing to sound, in ms from the start.
type Connect struct {
	Setting string
	Issue   [2]Issue               // the credentials of both sides. The second one takes the connection that the first one opened
	Reached [len(steps)][2]float64 // when each side ended each step
	Trip    float64                // to the relay and back, the median of all requests before the first sound
	Net     float64                // one way from caller to caller, through the relay
	Left    [2]float64             // from switching the microphone on in a call that stands, to sound at the other side. Below 0 if it was not silent before
	Silent  [2]float64             // the longest time without a packet once the first one was there
	Late    float64                // worst lateness of the sound cards, or of this Mac in picking up a packet
}

// firstSound is the moment, on the clock of the packets, at which the speaker plays something louder than hiss, at `from` or after.
func firstSound(heard []float32, t0 int64, ear sideMeta, from int64) int64 {
	start := t0 + ear.PlayPhaseNs
	// from may be 0, for "from the start". That far below start, times rate, does not fit in 64 bits.
	for k := int(max(from-start, 0) * rate / 1e9); k < len(heard); k++ {
		if math.Abs(float64(heard[k])) > 0.01 {
			return start + int64(k)*1e9/rate
		}
	}
	return 0
}

// sides says which network thread belongs to side a (0) and which to side b (1), by the sound they send.
func sides(m meta, list []passed) map[uint64]int {
	ofA := uint32(num(m.Stats[len(m.Stats)-1].A["outbound-rtp"]["ssrc"]))
	out := map[uint64]int{}
	for _, p := range list {
		if _, _, ok := p.rtp(); ok && p.In == 0 {
			out[p.Thread] = 1
			if binary.BigEndian.Uint32(p.Start[8:]) == ofA {
				out[p.Thread] = 0
			}
		}
	}
	return out
}

// reach reads off a call when each side ended each step.
func reach(m meta, list []passed, heard [2][]float32) (c Connect, err error) {
	var begin, speak int64
	for _, e := range m.Events {
		switch e.What {
		case "begin":
			begin = e.Ns
		case "speak":
			speak = e.Ns
		}
	}
	threads := sides(m, list)
	asked := map[[12]byte]int64{}
	var at [len(steps)][2]int64
	mark := func(step, side int, ns int64) {
		if at[step][side] == 0 {
			at[step][side] = ns
		}
	}
	var trips []float64
	var last [2]int64
	for _, p := range list {
		side, known := threads[p.Thread]
		if !known {
			continue
		}
		id := [12]byte(p.Start[:12])
		switch {
		case p.Type == allocate:
			mark(1, side, p.Ns)
		case p.Type == allocate|answered:
			mark(2, side, p.Ns)
		}
		if _, _, ok := p.rtp(); ok && p.In == 1 {
			mark(5, side, p.Ns)
			if last[side] > 0 {
				c.Silent[side] = max(c.Silent[side], float64(p.Ns-last[side])/1e6)
			}
			last[side] = p.Ns
		}
		if p.In == 1 && p.kind() == "check ok" {
			mark(3, side, p.Ns)
		}
		if p.Type != 0 && p.Type != sendIndication && p.Type != dataIndication {
			if p.In == 0 {
				asked[id] = p.Ns
			} else if asked[id] > 0 {
				trips = append(trips, float64(p.Ns-p.Waited-asked[id])/1e6)
			}
		}
		if p.In == 1 {
			c.Late = max(c.Late, float64(p.Waited)/1e6)
		}
	}
	ears := [2]sideMeta{m.A, m.B}
	for _, e := range m.Events {
		side := strings.Index("ab", e.Side)
		switch e.What {
		case "offer", "answer":
			mark(0, side, e.Ns)
		case "connected":
			mark(4, side, e.Ns)
		}
	}
	for i := range 2 {
		mark(6, i, firstSound(heard[i], m.T0, ears[i], 0))
		if speak > 0 {
			c.Left[i] = float64(firstSound(heard[i], m.T0, ears[i], speak-50e6)-speak) / 1e6
		}
		c.Silent[i] = max(c.Silent[i], float64(list[len(list)-1].Ns-last[i])/1e6)
		c.Late = max(c.Late, ears[i].Cap.MaxLateMs, ears[i].Play.MaxLateMs)
		for k := range at {
			if at[k][i] == 0 {
				return c, fmt.Errorf("side %c never %s", 'a'+i, steps[k])
			}
			c.Reached[k][i] = float64(at[k][i]-begin) / 1e6
		}
	}
	c.Trip = quantile(trips, .5)
	var took []float64
	for _, log := range overTurn(list, 0) {
		for _, k := range log {
			if !k.Lost {
				took = append(took, float64(k.Out-k.In)/1e6)
			}
		}
	}
	c.Net = quantile(took, .5)
	return c, nil
}

// tone is a sound without a pause, so that the first thing to be heard is the first thing that came through.
func tone() (string, error) {
	const path = "out/tone.s16"
	b := make([]byte, 0, 2*rate)
	for i := range rate {
		b = binary.LittleEndian.AppendUint16(b, uint16(int16(10000*math.Sin(2*math.Pi*440*float64(i)/rate))))
	}
	os.MkdirAll("out", 0o755)
	return path, os.WriteFile(path, b, 0o644)
}

// overRelay makes one call between two credentials of its own and reads back what it left.
func overRelay(c Call) (m meta, list []passed, heard [2][]float32, err error) {
	if err = c.record(); err != nil {
		return
	}
	if m, list, err = readTurn(c.dir()); err != nil {
		return
	}
	for i, side := range []string{"a", "b"} {
		if heard[i], err = readS16(filepath.Join(c.dir(), "heard_by_"+side+".s16")); err != nil {
			return
		}
	}
	if os.Getenv("DBG") != "" {
		show(m, list)
	}
	if os.Getenv("KEEP") == "" {
		os.RemoveAll(c.dir())
	}
	return
}

// show prints everything but the sound, to see what a call waited for.
func show(m meta, list []passed) {
	begin := m.Events[0].Ns
	type line struct {
		ns   int64
		text string
	}
	var lines []line
	for _, e := range m.Events {
		lines = append(lines, line{e.Ns, fmt.Sprintf("%-2s   %s", e.Side, e.What)})
	}
	threads := sides(m, list)
	sound := map[string]bool{}
	for _, p := range list {
		side, k, way := string(rune('a'+threads[p.Thread])), p.kind(), "->"
		if p.In == 1 {
			way = "<-"
		}
		if k == "sound" || k == "rtcp" {
			if sound[side+way+k] {
				continue
			}
			sound[side+way+k] = true
		}
		text := fmt.Sprintf("%-2s %s %s", side, way, k)
		switch {
		case p.Refused > 0:
			text += fmt.Sprint(" refused ", p.Refused)
		case p.Type > answered:
			text += " ok"
		}
		if p.Lifetime > 0 {
			text += fmt.Sprint(" for ", p.Lifetime, " s")
		}
		lines = append(lines, line{p.Ns, text})
	}
	slices.SortStableFunc(lines, func(a, b line) int { return int(a.ns - b.ns) })
	var out strings.Builder
	for _, l := range lines {
		fmt.Fprintf(&out, "%10.1f  %s\n", float64(l.ns-begin)/1e6, l.text)
	}
	fmt.Fprint(os.Stderr, out.String())
}

// connect measures 20 calls from nothing to sound as a phone makes them, some with a setting that skips the checks, and some
// over a line that is longer by a known time. Each step has to get longer by a whole number of trips there.
func connect() error {
	wav, err := tone()
	if err != nil {
		return err
	}
	plain := with(ours, "", "sotto", 5, "wav="+wav, "urls=all")
	phone := with(plain, "as the phone does", "sotto", 5, "mute_at=1", "speak_at=3.5")
	sure := with(plain, "without waiting for the checks", "sotto", 5, "presume=1")
	longer := func(c Config, ms int) Config { // over UDP only: TCP would take the old, shorter way
		return with(c, strings.TrimPrefix(fmt.Sprintf("%s, line %d ms longer", c.Name, ms), ", "), "sotto", 5, "urls=udp", fmt.Sprint("longer=", ms))
	}
	var order []string
	all := map[string][]Connect{}
	for r := range 20 {
		round := []Config{phone}
		if r%2 == 0 {
			round = append(round, sure)
		}
		if r < 16 {
			round = append(round, longer(plain, 20*(r%4)))
		}
		if r < 4 {
			round = append(round, longer(sure, 40))
		}
		for _, s := range round {
			n := 1
			for _, cs := range all {
				n += len(cs)
			}
			c, err := connectOnce(s, n, 5*(float64(r)+0.5)/20)
			if err != nil {
				return err
			}
			if all[s.Name] == nil {
				order = append(order, s.Name)
			}
			all[s.Name] = append(all[s.Name], c)
		}
	}
	var list []Connect
	for _, name := range order {
		list = append(list, all[name]...)
		fmt.Printf("%s, %d calls\n", name, len(all[name]))
		var before []float64
		for i, what := range steps {
			var at, took []float64
			for k, c := range all[name] {
				t := max(c.Reached[i][0], c.Reached[i][1])
				at = append(at, t)
				if i > 0 {
					took = append(took, t-before[k])
				} else {
					took = append(took, t)
				}
			}
			before = at
			fmt.Printf("  %-26s at %6.1f (%5.1f to %5.1f)  took %6.1f (%5.1f to %5.1f)\n", what, quantile(at, .5), quantile(at, 0), quantile(at, 1),
				quantile(took, .5), quantile(took, 0), quantile(took, 1))
		}
		var left []float64
		for _, c := range all[name] {
			for i, l := range c.Left {
				if l > 0 {
					left = append(left, l)
				}
				if c.Silent[i] > 1000 {
					fmt.Printf("  %s: no packet got to side %c for %.0f ms\n", c.Issue[0].Name, 'a'+i, c.Silent[i])
				}
			}
		}
		if len(left) > 0 {
			fmt.Printf("  from microphone on to sound in a call that stands: %.1f (%.1f to %.1f), %d times\n", quantile(left, .5), quantile(left, 0), quantile(left, 1), len(left))
		}
	}
	b, _ := json.MarshalIndent(list, "", " ")
	return os.WriteFile("results/connect.json", b, 0o644)
}

func connectOnce(s Config, n int, phase float64) (c Connect, err error) {
	open := &http.Client{Transport: &http.Transport{}, Timeout: 10 * time.Second}
	defer open.CloseIdleConnections()
	var took [2]Issue
	var env []string
	for i, side := range []string{"A", "B"} {
		k, err := issue(open, fmt.Sprintf("bench-connect-%02d%s", n, strings.ToLower(side)), 60)
		if err != nil {
			return c, err
		}
		env = append(env, k.lend(side, 1)...)
		took[i] = k.Took
	}
	seconds := 2
	if s.Args["speak_at"] != "" {
		seconds = 4
	}
	m, list, heard, err := overRelay(Call{Config: s, Profile: Profile{Name: "connect", Turn: true}, Seed: uint64(n), PhaseMs: phase, Seconds: seconds, env: env})
	if err != nil {
		return c, err
	}
	c, err = reach(m, list, heard)
	c.Setting, c.Issue = s.Name, took
	return c, err
}
