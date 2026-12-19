package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Config is everything about a call except the network.
type Config struct {
	Name  string
	Ptime float64           // frame length asked for in SDP, ms
	Args  map[string]string // extra bench options, see bench/main.m
	Build string            // which library in vendor/, see webrtc/build.sh. Empty: stock
	Look  float64           // codec look-ahead in ms, measured by `lab codec`
	PCMU  bool
}

// Call is one bench run: one config on one network with one seed. It yields two Directions.
type Call struct {
	Config  Config
	Profile Profile
	Seed    uint64
	PhaseMs float64 // how far B's speaker clock sits from A's microphone clock
	Seconds int
	Direct  int      // >0: no WebRTC, a plain sample queue with this many samples in it
	Pcm     bool     // no WebRTC, raw samples in UDP packets through the relay
	env     []string // secrets go this way, where no list of processes shows them
}

// Calls still running need cores of their own, so few are analysed at once.
var analysis = make(chan struct{}, 3)

const warmup = 6 // seconds from the start that do not count: ICE, DTLS and the jitter buffer settling

type ticks struct {
	Ticks, First int64
	MaxLateMs    float64
}
type sideMeta struct {
	SrcOffset, CapPhaseNs, PlayPhaseNs int64
	Cap, Play                          ticks
}
type statSet map[string]map[string]any
type meta struct {
	T0          int64
	Io          int64
	ConnectedAt float64
	Seconds     float64
	PlayPpm     float64
	A, B        sideMeta
	Stats       []struct {
		T    float64
		A, B statSet
	}
	Buffers []struct{ T, A, B float64 }
	Events  []struct {
		Ns         int64
		Side, What string
	}
}

// Direction is what one listener got.
type Direction struct {
	Delay                []float64 // mouth to ear for each 20 ms window with speech, ms
	At                   []float64 // when, s from the start
	Began                float64   // when the first packet left, s from the start
	Early                float64   // median delay in the first 3 s after connecting, ms
	Match                float64   // mean waveform match, a check on the ruler
	Found                float64   // share of speech windows where a delay was found
	Stoi                 float64
	Pieces               [][2]string // what was said and what was heard, for score.go
	Speech, Audio        []float64   // listening quality of each piece, 1 to 5
	Split                Split
	Concealed, Stretched float64 // share of played samples
	Target               float64 // NetEq's own target, ms
	Kbps                 float64 // on the wire, with UDP and IP headers
	Packets, Lost        int
	Padding              int     // packets without sound
	SendMax              float64 // longest send, ms: a big number means this Mac was busy, not WebRTC
	LinkLate             float64 // worst lateness of the emulator, or of this Mac in picking up a packet from a real line, ms
	DevLate              float64 // worst lateness of an audio tick, ms
}

// Split is the mean delay cut into parts that are each measured on their own. Rest is what they fail to explain.
type Split struct {
	Framing, Look, Send, Net, Buffer, Rest, Total float64
}

func (c Call) dir() string {
	return filepath.Join("out", fmt.Sprintf("%s_%s_%d_%g", c.Config.Name, c.Profile.Name, c.Seed, c.PhaseMs))
}

// record leaves what the call sounded like in out/. The call runs in a process of its own, at audio priority. The numbers
// are worked out in this one, which is not: hours of correlation at audio priority would stall the Mac and other calls.
func (c Call) record() error {
	spec, _ := json.Marshal(c)
	cmd := exec.Command("bin/lab", "record", string(spec))
	cmd.Env = append(os.Environ(), c.env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w\n%s", c.dir(), err, tail(string(out), 5))
	}
	if os.Getenv("KEEP") != "" {
		return os.WriteFile(filepath.Join(c.dir(), "log.txt"), out, 0o644)
	}
	return nil
}

func (c Call) run() ([]Direction, error) {
	if err := c.record(); err != nil {
		return nil, err
	}
	return c.analyze(c.dir())
}

// record runs the relay and the bench for one call and leaves what they saw in out/.
func record() error {
	var c Call
	if err := json.Unmarshal([]byte(os.Args[2]), &c); err != nil {
		return err
	}
	dir := c.dir()
	os.RemoveAll(dir) // a stopped run leaves its sockets behind
	os.MkdirAll(dir, 0o755)
	args := []string{"out=" + dir, fmt.Sprint("seconds=", c.Seconds), fmt.Sprint("phase_ms=", c.PhaseMs)}
	var links [2]*Link
	if c.Direct > 0 {
		args = append(args, fmt.Sprint("direct=", c.Direct))
	} else if c.Profile.Turn {
		args = append(args, fmt.Sprint("ptime=", math.Ceil(c.Config.Ptime)))
	} else {
		for i := range links {
			links[i] = NewLink(c.Profile, c.Seed*2+uint64(i), c.Seconds+5)
		}
		if err := emulate(links, dir); err != nil {
			return err
		}
		if c.Pcm {
			args = append(args, "direct=0")
		}
		args = append(args, fmt.Sprint("port_a=", ports[0]), fmt.Sprint("port_b=", ports[1]),
			fmt.Sprint("ptime=", math.Ceil(c.Config.Ptime))) // 2.5 is written as 3, see RFC 7587
	}
	for k, v := range c.Config.Args {
		args = append(args, k+"="+v)
	}
	if c.Profile.Stop > 0 {
		args = append(args, fmt.Sprint("stop_at=", c.Profile.At+1000), fmt.Sprint("stop_ms=", c.Profile.Stop))
	}
	cmd := exec.Command("bin/bench", args...)
	cmd.Env = os.Environ()
	if !c.Profile.Turn {
		cmd.Env = append(cmd.Env, "BENCH_SOCKETS="+dir)
	}
	if c.Config.Build != "" {
		cmd.Env = append(cmd.Env, "DYLD_FRAMEWORK_PATH=../vendor/"+c.Config.Build)
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	go func() { // threads come and go, so keep at it
		for ; ; time.Sleep(100 * time.Millisecond) {
			boost()
		}
	}()
	if err := cmd.Run(); err != nil {
		return err
	}
	var logs [2][]*Packet
	for i, l := range links {
		if l != nil {
			logs[i] = l.Log
		}
	}
	if c.Profile.Turn {
		var err error
		if logs, err = readPassed(dir); err != nil {
			return err
		}
	}
	b, _ := json.Marshal(logs)
	return os.WriteFile(filepath.Join(dir, "relay.json"), b, 0o644)
}

func readMeta(dir string) (m meta, err error) {
	b, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err == nil {
		err = json.Unmarshal(b, &m)
	}
	return m, err
}

// readTurn loads what one call over a real line left in dir.
func readTurn(dir string) (m meta, list []passed, err error) {
	if m, err = readMeta(dir); err != nil {
		return m, nil, err
	}
	b, err := os.ReadFile(filepath.Join(dir, "packets.bin"))
	if err != nil {
		return m, nil, err
	}
	list = make([]passed, len(b)/binary.Size(passed{}))
	_, err = binary.Decode(b, binary.LittleEndian, list)
	return m, list, err
}

func readPassed(dir string) (logs [2][]*Packet, err error) {
	m, list, err := readTurn(dir)
	if err != nil {
		return logs, err
	}
	logs = overTurn(list, uint32(num(m.Stats[len(m.Stats)-1].A["outbound-rtp"]["ssrc"])))
	if len(logs[0]) == 0 || len(logs[1]) == 0 {
		return logs, errors.New("no sound went through the TURN server")
	}
	return logs, nil
}

func (c Call) analyze(dir string) ([]Direction, error) {
	analysis <- struct{}{}
	defer func() { <-analysis }()
	var m meta
	var logs [2][]Packet
	for name, v := range map[string]any{"meta.json": &m, "relay.json": &logs} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err == nil {
			err = json.Unmarshal(b, v)
		}
		if err != nil {
			return nil, err
		}
	}
	wav, err := readS16("signal/speech.s16")
	if err != nil {
		return nil, err
	}
	var out []Direction
	for i := range 2 {
		if i == 1 && c.Config.Args["mute_b"] == "1" {
			break
		}
		mouth, ear, file := m.A, m.B, "heard_by_b.s16"
		if i == 1 {
			mouth, ear, file = m.B, m.A, "heard_by_a.s16"
		}
		if c.Direct > 0 { // each device hears itself
			mouth = ear
		}
		heard, err := readS16(filepath.Join(dir, file))
		if err != nil {
			return nil, err
		}
		out = append(out, c.direction(m, mouth, ear, i, wav, heard, logs[i]))
	}
	if os.Getenv("KEEP") == "" {
		os.RemoveAll(dir) // 5 MB of sound per call
	}
	return out, nil
}

// disturbed says that this Mac, not the settings under test, added delay: an audio tick or the emulator ran 3 ms late, or
// a packet took longer to leave than WebRTC's own pacer ever makes it wait (one frame, every 5 s).
func (c Config) disturbed(d Direction) bool {
	return d.DevLate > 3 || d.LinkLate > 3 || d.SendMax > max(c.Ptime, 10)+5
}

func (c Call) direction(m meta, mouth, ear sideMeta, i int, wav, heard []float32, log []Packet) Direction {
	said := make([]float32, len(heard))
	for n := range said {
		said[n] = wav[(mouth.SrcOffset+int64(n))%int64(len(wav))]
	}
	ioMs := float64(m.Io) * 1000 / rate
	// Sample n was spoken at T0 + CapPhase - io + n/48 kHz: the block that holds it is handed over once it is full.
	// Sample k starts to sound at T0 + PlayPhase + k/48 kHz.
	fixed := float64(ear.PlayPhaseNs-mouth.CapPhaseNs)/1e6 + ioMs
	from, to := (warmup+int(m.ConnectedAt))*rate, len(heard)-rate/2
	find := func(from, to int) []Heard { return track(said, heard, from, to, int(-fixed*rate/1000), 900*rate/1000) }
	h := find(from, to)

	var d Direction
	var early []float64
	begin := int(m.ConnectedAt * rate)
	for _, w := range find(begin, begin+3*rate) {
		early = append(early, w.Lag*1000/rate+fixed)
	}
	if len(early) > 0 {
		d.Early = quantile(early, .5)
	}
	speech := 0
	for k := from; k+winLen < to; k += winHop {
		if rms(heard[k:k+winLen]) >= quiet {
			speech++
		}
	}
	d.Found = float64(len(h)) / float64(max(speech, 1))
	if len(h) == 0 {
		return d
	}
	for _, w := range h {
		drift := float64(w.At) * 1000 / rate * m.PlayPpm * 1e-6
		d.Delay = append(d.Delay, w.Lag*1000/rate+fixed-drift)
		d.At = append(d.At, float64(w.At)/rate)
		d.Match += w.Match / float64(len(h))
	}
	d.Stoi = stoi(alignTo(said, h, from, to), heard[from:to])
	if err := d.cut(fmt.Sprint(filepath.Base(c.dir()), "_", i), said, heard, h); err != nil {
		panic(err)
	}
	d.DevLate = max(mouth.Cap.MaxLateMs, ear.Play.MaxLateMs)
	if c.Pcm { // no pacer and no encoder here, so all lateness on the way to the relay is this Mac's too
		for _, k := range log {
			grid := float64(m.T0+mouth.CapPhaseNs) + math.Round((float64(k.In-m.T0-mouth.CapPhaseNs)-5e6)/1e7)*1e7
			d.LinkLate = max(d.LinkLate, (math.Max(0, float64(k.In)-grid)+float64(k.Out-k.Due))/1e6)
		}
	}
	if c.Direct > 0 || c.Pcm {
		return d
	}
	d.split(c, m, mouth, ear, i, log)
	return d
}

func (d *Direction) split(c Call, m meta, mouth, ear sideMeta, i int, log []Packet) {
	capEpoch := m.T0 + mouth.CapPhaseNs
	ioNs := float64(m.Io) * 1e9 / rate
	var steps []float64 // what WebRTC really sends, which is not always what was asked for
	for k := 1; k < len(log); k++ {
		if log[k].Seq == log[k-1].Seq+1 && log[k].TS != log[k-1].TS {
			steps = append(steps, float64(log[k].TS-log[k-1].TS))
		}
	}
	p := int(quantile(steps, .5))
	begin, end := m.T0+int64(d.At[0]*1e9), m.T0+int64(d.At[len(d.At)-1]*1e9)
	// Tie RTP time to microphone samples: a frame cannot leave before its last block came in, and the tightest
	// packet leaves in the same tick.
	offset := int64(math.MinInt64)
	blocks := func(in int64) int64 { return int64(float64(in-capEpoch)/ioNs) + 1 }
	for _, k := range log {
		if k.Padding {
			continue
		}
		offset = max(offset, int64(k.TS)+int64(p)-blocks(k.In)*m.Io)
	}
	var framing, send, net []float64
	bytes := 0
	for _, k := range log {
		if k.In < begin || k.In > end {
			continue
		}
		bytes += k.Size + 28
		if k.Padding {
			d.Padding++
			continue
		}
		d.Packets++
		if k.Lost {
			d.Lost++
			continue
		}
		first := int64(k.TS) - offset
		spoken := float64(capEpoch) - ioNs + float64(first)*1e9/rate
		ready := float64(capEpoch) + (math.Ceil(float64(first+int64(p))/float64(m.Io))-1)*ioNs
		framing = append(framing, (ready-spoken)/1e6)
		send = append(send, (float64(k.In)-ready)/1e6)
		d.SendMax = max(d.SendMax, send[len(send)-1])
		net = append(net, float64(k.Out-k.In)/1e6)
		d.LinkLate = max(d.LinkLate, float64(k.Out-k.Due)/1e6)
	}
	d.Began = float64(log[0].In-m.T0) / 1e9
	d.Kbps = float64(bytes) * 8 / (float64(end-begin) / 1e9) / 1000

	var s0, s1 map[string]any
	for _, s := range m.Stats {
		if s.T < d.At[0] {
			continue
		}
		side := s.B
		if i == 1 {
			side = s.A
		}
		if s0 == nil {
			s0 = side["inbound-rtp"]
		}
		s1 = side["inbound-rtp"]
	}
	diff := func(k string) float64 { return num(s1[k]) - num(s0[k]) }
	emitted, played := diff("jitterBufferEmittedCount"), diff("totalSamplesReceived")
	d.Concealed = diff("concealedSamples") / played
	d.Stretched = (diff("insertedSamplesForDeceleration") + diff("removedSamplesForAcceleration")) / played
	d.Target = diff("jitterBufferTargetDelay") / emitted * 1000
	var held []float64
	for _, b := range m.Buffers {
		if b.T >= d.At[0] && b.T <= d.At[len(d.At)-1] {
			held = append(held, []float64{b.B, b.A}[i]+0.5) // reported in whole ms, rounded down
		}
	}
	// What the buffer holds at a random moment, on average, is how long a packet waits in it. A packet longer than the
	// 10 ms tick sits in there whole while its first part already plays.
	s := Split{Framing: mean(framing), Look: c.Config.Look, Send: mean(send), Net: mean(net),
		Buffer: mean(held) - (float64(p)/48/2 - 5), Total: mean(d.Delay)}
	if c.Config.Build == "sotto" { // our player says it exactly
		s.Buffer = diff("jitterBufferDelay") / emitted * 1000
	}
	s.Rest = s.Total - s.Framing - s.Look - s.Send - s.Net - s.Buffer
	d.Split = s
}

func num(v any) float64 {
	f, _ := v.(float64)
	return f
}

func tail(s string, n int) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	return strings.Join(l[max(0, len(l)-n):], "\n")
}
