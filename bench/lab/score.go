package main

import (
	"encoding/binary"
	"encoding/csv"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

// Listening quality from 1 to 5, as ViSQOL predicts it. Optional: only when VISQOL names its command, see bench/README.md.
// The calls are cut into pieces first. The scoring itself is heavy, so it runs when no call is running any more.

const pieces, pieceSec = 2, 9

func writeWav(path string, x []float32) error {
	b := make([]byte, 44, 44+2*len(x))
	copy(b, "RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+2*len(x)))
	binary.LittleEndian.PutUint32(b[24:], rate)
	binary.LittleEndian.PutUint32(b[28:], rate*2)
	copy(b[32:], "\x02\x00\x10\x00data")
	binary.LittleEndian.PutUint32(b[40:], uint32(2*len(x)))
	for _, v := range x {
		b = binary.LittleEndian.AppendUint16(b, uint16(int16(max(-32768, min(32767, v*32768)))))
	}
	return os.WriteFile(path, b, 0o644)
}

// cut saves the same seconds of what was said for every setting, and what was heard of them.
func (d *Direction) cut(id string, said, heard []float32, h []Heard) error {
	if os.Getenv("VISQOL") == "" || len(h) == 0 {
		return nil
	}
	dir := filepath.Join("out", "score")
	os.MkdirAll(dir, 0o755)
	var lags []float64
	for _, w := range h {
		lags = append(lags, w.Lag)
	}
	lag := int(quantile(lags, .5))
	for i := range pieces {
		from := (warmup + i*pieceSec) * rate
		to := from + pieceSec*rate
		if to+lag > len(heard) {
			break // a short call
		}
		p := [2]string{filepath.Join(dir, fmt.Sprintf("%s_%d_said.wav", id, i)), filepath.Join(dir, fmt.Sprintf("%s_%d_heard.wav", id, i))}
		for k, x := range [][]float32{said[from:to], heard[from+lag : to+lag]} {
			if err := writeWav(p[k], x); err != nil {
				return err
			}
		}
		d.Pieces = append(d.Pieces, p)
	}
	return nil
}

// score rates all pieces of all directions, once for speech up to 8 kHz and once for the whole band.
func score(dirs []*Direction) error {
	cmd := os.Getenv("VISQOL")
	if cmd == "" {
		return nil
	}
	defer os.RemoveAll(filepath.Join("out", "score"))
	list := [][]string{{"reference", "degraded"}}
	for _, d := range dirs {
		for _, p := range d.Pieces {
			list = append(list, p[:])
		}
	}
	dir, err := os.MkdirTemp("out", "visqol")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	in := filepath.Join(dir, "pairs.csv")
	f, err := os.Create(in)
	if err != nil {
		return err
	}
	csv.NewWriter(f).WriteAll(list)
	f.Close()
	for _, mode := range []string{"speech", "audio"} {
		out := filepath.Join(dir, mode+".csv")
		args := []string{cmd, "--batch_input_csv", in, "--results_csv", out}
		if mode == "speech" {
			args = append(args, "--use_speech_mode")
		}
		if b, err := exec.Command("nice", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("visqol: %w\n%s", err, tail(string(b), 5))
		}
		f, err := os.Open(out)
		if err != nil {
			return err
		}
		rows, err := csv.NewReader(f).ReadAll()
		f.Close()
		if err != nil || len(rows) != len(list) {
			return fmt.Errorf("visqol gave %d rows for %d pairs: %v", len(rows)-1, len(list)-1, err)
		}
		k := 1
		for _, d := range dirs {
			for range d.Pieces {
				v, err := strconv.ParseFloat(rows[k][2], 64)
				if err != nil {
					return err
				}
				if mode == "speech" {
					d.Speech = append(d.Speech, v)
				} else {
					d.Audio = append(d.Audio, v)
				}
				k++
			}
		}
	}
	return nil
}
