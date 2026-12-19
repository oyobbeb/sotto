// One direction of a call without any real time in it: Opus encoder, packets that arrive when a file says so, the player.
// 26 s of sound take a fraction of a second, so settings can be tried by the hundred. `lab sim` drives it.
// usage: sim <speech.s16> <first sample> <samples> <samples per packet> <bits/s> <samples per speaker block>
//            <speaker phase ms> <trial> <arrivals> <out.s16> [<ms> <ms>]
// <arrivals> holds one number per packet, the time in ms at which it comes in, or -1. Sample n is spoken at n/48 ms.
// The last two stop the speaker: from when on, and for how long. Nobody asks for sound then.

#include <cstdio>
#include <cstdlib>
#include <fstream>
#include <vector>

#include "api/audio/audio_frame.h"
#include "api/environment/environment_factory.h"
#include "sotto/player.h"
#include "system_wrappers/include/clock.h"
#include "third_party/opus/src/include/opus.h"

int main(int argc, char** argv) {
  if (argc != 11 && argc != 13) return 2;
  const int first = atoi(argv[2]), total = atoi(argv[3]), frame = atoi(argv[4]), bitrate = atoi(argv[5]);
  const int block = atoi(argv[6]);
  const double phase = atof(argv[7]);
  const double stop = argc > 11 ? atof(argv[11]) : 0, go_on = argc > 11 ? stop + atof(argv[12]) : 0;

  std::ifstream wav(argv[1], std::ios::binary | std::ios::ate);
  std::vector<int16_t> speech(wav.tellg() / 2);
  wav.seekg(0).read(reinterpret_cast<char*>(speech.data()), speech.size() * 2);

  OpusEncoder* enc = opus_encoder_create(48000, 1, OPUS_APPLICATION_RESTRICTED_LOWDELAY, nullptr);
  opus_encoder_ctl(enc, OPUS_SET_BITRATE(bitrate));
  opus_encoder_ctl(enc, OPUS_SET_COMPLEXITY(9));

  struct Packet { double at; uint32_t ts; std::vector<uint8_t> data; };
  std::vector<Packet> packets;
  std::ifstream arrivals(argv[9]);
  size_t bytes = 0, count = 0;
  for (double at; arrivals >> at;) {
    const int k = count++;
    std::vector<int16_t> pcm(frame);
    for (int i = 0; i < frame; ++i) pcm[i] = speech[(first + static_cast<size_t>(k) * frame + i) % speech.size()];
    std::vector<uint8_t> data(1275);
    data.resize(std::max(opus_encode(enc, pcm.data(), frame, data.data(), data.size()), 0));
    bytes += data.size();
    if (at >= 0) packets.push_back({at, static_cast<uint32_t>(k * frame), data});
  }
  std::stable_sort(packets.begin(), packets.end(), [](const Packet& a, const Packet& b) { return a.at < b.at; });

  webrtc::SimulatedClock clock(1'000'000);
  auto env = webrtc::CreateEnvironment(&clock);
  sotto::Player player(env, sotto::Settings::Parse(argv[8]));
  player.SetCodecs({{111, {"opus", 48000, 2}}});
  std::vector<int16_t> heard(total);
  webrtc::NetEqLifetimeStatistics begin;
  size_t next = 0;
  auto go = [&](double ms) { clock.AdvanceTimeMicroseconds(1'000'000 + std::llround(ms * 1000) - clock.TimeInMicroseconds()); };
  for (int at = 0; at + block <= total; at += block) {
    const double now = phase + at / 48.0;
    if (now >= stop && now < go_on) continue;
    for (; next < packets.size() && packets[next].at <= now; ++next) {
      go(packets[next].at);
      webrtc::RTPHeader h;
      h.payloadType = 111;
      h.timestamp = packets[next].ts;
      player.InsertPacket(h, packets[next].data, webrtc::RtpPacketInfo());
    }
    go(now);
    webrtc::AudioFrame out;
    out.sample_rate_hz_ = 48000;
    out.samples_per_channel_ = block;
    player.GetAudio(&out, nullptr, nullptr, std::nullopt);
    std::copy_n(out.data(), block, &heard[at]);
    if (at / block == 6 * 48000 / block) begin = player.GetLifetimeStatistics();
  }
  std::ofstream(argv[10], std::ios::binary).write(reinterpret_cast<char*>(heard.data()), heard.size() * 2);
  const auto end = player.GetLifetimeStatistics();
  const double played = end.total_samples_received - begin.total_samples_received;
  printf("{\"Concealed\":%g,\"Stretched\":%g,\"Buffer\":%g,\"Bytes\":%g}\n",
         (end.concealed_samples - begin.concealed_samples) / played,
         (end.removed_samples_for_acceleration - begin.removed_samples_for_acceleration +
          end.inserted_samples_for_deceleration - begin.inserted_samples_for_deceleration) / played,
         1.0 * (end.jitter_buffer_delay_ms - begin.jitter_buffer_delay_ms) /
             (end.jitter_buffer_emitted_count - begin.jitter_buffer_emitted_count),
         1.0 * bytes / count);
}
