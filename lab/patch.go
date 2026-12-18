package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Some limits sit in WebRTC's code as plain numbers. Until there is a source build, a copy of the library with those
// numbers changed shows what the source change would buy. Only for this bench: the addresses fit one exact build
// (livekit/webrtc-xcframework 150.7871.08, arm64) and patch refuses any other.
type edit struct {
	at       int
	old, new uint32 // arm64 instructions
}

func movW(reg, v uint32) uint32 { return 0x52800000 | v<<5 | reg }
func addX9X8(v uint32) uint32   { return 0x91000000 | v<<10 | 8<<5 | 9 }

var changes = map[string][]edit{
	// neteq/underrun_optimizer.cc, kBucketSizeMs: the buffer's target moves in steps of 5 ms, not 20.
	"step5": {{0x4c07a4, 0x9363fd09, 0x9361fd09}, {0x4c07d4, movW(8, 20), movW(8, 5)}},
	// neteq/decision_logic.cc, kDelayAdjustmentGranularityMs: how far above its target the buffer may sit before it
	// speeds the sound up. 20 in WebRTC.
	"slack5": {{0x4ab8e0, addX9X8(20), addX9X8(5)}},
	// neteq/delay_manager.cc, kStartDelayMs: the target before anything is known about the network. 80 in WebRTC.
	"start20": {{0x4ad2a4, movW(8, 80), movW(8, 20)}, {0x4ad304, movW(9, 80), movW(9, 20)},
		{0x4ad32c, movW(9, 80), movW(9, 20)}, {0x4ad390, movW(8, 80), movW(8, 20)}},
	// codecs/opus/opus_interface.cc: OPUS_APPLICATION_RESTRICTED_LOWDELAY in place of VOIP.
	"low": {{0x9ec3ec, movW(23, 0x800), movW(23, 0x803)}},
}

func buildDir(name string) string { return filepath.Join("vendor", "patched", name) }

// patch makes the copy of the library that a config asks for, for example "step5,low".
func patch(name string) error {
	dir := filepath.Join(buildDir(name), "LiveKitWebRTC.framework")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	lib := filepath.Join(buildDir(name), "lib") // codesign wants a whole bundle once it sits in a .framework
	if out, err := exec.Command("lipo", "vendor/LiveKitWebRTC.framework/LiveKitWebRTC", "-thin", "arm64", "-output", lib).CombinedOutput(); err != nil {
		return fmt.Errorf("lipo: %w %s", err, out)
	}
	b, err := os.ReadFile(lib)
	if err != nil {
		return err
	}
	for part := range strings.SplitSeq(name, ",") {
		if changes[part] == nil {
			return fmt.Errorf("no such change: %s", part)
		}
		for _, e := range changes[part] {
			if got := binary.LittleEndian.Uint32(b[e.at:]); got != e.old {
				return fmt.Errorf("%s: at %#x want %08x, found %08x. This is another build of the library", part, e.at, e.old, got)
			}
			binary.LittleEndian.PutUint32(b[e.at:], e.new)
		}
	}
	if err := os.WriteFile(lib, b, 0o755); err != nil {
		return err
	}
	if out, err := exec.Command("codesign", "-f", "-s", "-", lib).CombinedOutput(); err != nil {
		return fmt.Errorf("codesign: %w %s", err, out)
	}
	return os.Rename(lib, filepath.Join(dir, "LiveKitWebRTC"))
}
