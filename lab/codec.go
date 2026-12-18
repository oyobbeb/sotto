package main

/*
#cgo CFLAGS: -I/opt/homebrew/include
#cgo LDFLAGS: -L/opt/homebrew/lib -lopus
#include <opus/opus.h>

static int enc_set(OpusEncoder *e, int bitrate, int *look) {
  opus_encoder_ctl(e, OPUS_SET_BITRATE(bitrate));
  opus_encoder_ctl(e, OPUS_SET_COMPLEXITY(9));
  return opus_encoder_ctl(e, OPUS_GET_LOOKAHEAD(look));
}
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// codec runs Opus alone, outside WebRTC, to see what its delay and quality are in the modes WebRTC does not offer.
// It uses Homebrew's libopus 1.6.1; WebRTC carries its own copy of the same library.
func codec() error {
	said, err := readS16("signal/speech.s16")
	if err != nil {
		return err
	}
	fmt.Println("| mode | frame ms | Opus kbps | wire kbps | look-ahead ms, told | measured | frame + look-ahead | STOI |")
	fmt.Println("|---|---|---|---|---|---|---|---|")
	modes := []struct {
		name string
		app  C.int
	}{{"voip (WebRTC today)", C.OPUS_APPLICATION_VOIP}, {"restricted low delay", C.OPUS_APPLICATION_RESTRICTED_LOWDELAY}}
	for _, m := range modes {
		for _, frame := range []int{960, 480, 240, 120} {
			for _, kbps := range []int{24, 32, 48, 64, 96} {
				var e C.int
				enc := C.opus_encoder_create(rate, 1, m.app, &e)
				dec := C.opus_decoder_create(rate, 1, &e)
				var look C.int
				C.enc_set(enc, C.int(kbps*1000), &look)
				got := make([]float32, len(said)/frame*frame)
				buf := make([]byte, 1500)
				bytes, packets := 0, 0
				for i := 0; i+frame <= len(said); i += frame {
					n := C.opus_encode_float(enc, (*C.float)(&said[i]), C.int(frame), (*C.uchar)(unsafe.Pointer(&buf[0])), 1500)
					if n < 0 {
						return fmt.Errorf("opus encode: %d", n)
					}
					C.opus_decode_float(dec, (*C.uchar)(unsafe.Pointer(&buf[0])), n, (*C.float)(&got[i]), C.int(frame), 0)
					bytes += int(n)
					packets++
				}
				C.opus_encoder_destroy(enc)
				C.opus_decoder_destroy(dec)
				h := track(said[:len(got)], got, 0, len(got), 0, 2400)
				var lag []float64
				for _, w := range h {
					lag = append(lag, w.Lag/48)
				}
				sec := float64(len(got)) / rate
				// 12 RTP + 10 SRTP tag + 8 UDP + 20 IPv4, no header extensions
				wire := (float64(bytes) + float64(packets)*50) * 8 / sec / 1000
				ms := float64(frame) / 48
				fmt.Printf("| %s | %g | %.0f | %.0f | %.1f | %.2f | %.1f | %.3f |\n", m.name, ms, float64(bytes)*8/sec/1000,
					wire, float64(look)/48, quantile(lag, .5), ms+quantile(lag, .5), stoi(alignTo(said, h, 0, len(got)), got))
			}
		}
	}
	return nil
}
