// Turns the packets of one Opus stream into sound with as little waiting as the network allows. Stands in for WebRTC's
// own jitter buffer (NetEq) behind the same interface.
//
// Every sample of the stream has a number, its RTP time. The player keeps a short piece of decoded sound and a position
// in it. Three things can happen when the speaker asks for samples:
//   - The next packet is there: decode it, play on.
//   - It is not: Opus continues the sound by itself, and the packet is given up. If it comes in a moment later, nobody
//     wants to hear it any more, but the decoder still needs it: every Opus frame builds on the one before. So before
//     real sound goes on, the decoder is taken back to the gap and gets the frames it missed.
//   - The timing can be better (see lead.h): play about one percent faster or slower until it is. At that size nobody hears
//     it, and unlike cutting out whole pitch periods it needs no sound in stock.
// If the speaker itself stops for a moment, what came in meanwhile is dropped, so that it does not stay behind for good.
// While it stays off, only the last 2 s of packets are kept.

#ifndef SOTTO_PLAYER_PLAYER_H_
#define SOTTO_PLAYER_PLAYER_H_

#include <cstdint>
#include <map>
#include <optional>
#include <span>
#include <string>
#include <vector>

#include "api/environment/environment.h"
#include "api/neteq/neteq.h"
#include "rtc_base/numerics/sequence_number_unwrapper.h"
#include "sotto/lead.h"

struct OpusDecoder;

namespace sotto {

// The field trial "Sotto-Player" can change these, for the bench: "late_cost:500,glide:0.02"
struct Settings {
  static Settings Parse(const std::string& trial);

  double late_cost_ms = 500;   // delay worth taking to get all packets in time instead of none
  int window_ms = 5000;        // how far back the timing looks
  double glide = 0.01;         // how much faster or slower it plays while the timing changes
  double worth_ms = 0.25;      // smallest change worth making
  int changed_ms = 100;        // only late packets for this long: the way got longer for good
  int skip_ms = 100;           // a change of timing this big is made at once
  int stopped_ms = 50;         // the speaker is this late for its next block: it had stopped
};

class Player : public webrtc::NetEq {
 public:
  explicit Player(const webrtc::Environment& env);
  Player(const webrtc::Environment& env, const Settings& settings);
  ~Player() override;

  int InsertPacket(const webrtc::RTPHeader& header, std::span<const uint8_t> payload,
                   const webrtc::RtpPacketInfo& info) override;
  int GetAudio(webrtc::AudioFrame* out, bool* muted, int* sample_rate, std::optional<Operation>) override;
  void SetCodecs(const std::map<int, webrtc::SdpAudioFormat>& codecs) override { codecs_ = codecs; }
  bool RegisterPayloadType(int type, const webrtc::SdpAudioFormat& format) override;
  int RemovePayloadType(uint8_t type) override { return codecs_.erase(type) ? 0 : -1; }
  void RemoveAllPayloadTypes() override { codecs_.clear(); }
  void FlushBuffers() override;

  webrtc::NetEqLifetimeStatistics GetLifetimeStatistics() const override { return life_; }
  webrtc::NetEqOperationsAndState GetOperationsAndState() const override;
  webrtc::NetEqNetworkStatistics CurrentNetworkStatistics() const override;
  int NetworkStatistics(webrtc::NetEqNetworkStatistics* stats) override;
  std::optional<uint32_t> GetPlayoutTimestamp() const override;
  std::optional<DecoderFormat> GetCurrentDecoderFormat() const override;
  int last_output_sample_rate_hz() const override { return 48000; }
  int FilteredCurrentDelayMs() const override { return static_cast<int>(held_ms_); }
  int TargetDelayMs() const override { return FilteredCurrentDelayMs(); }
  int SyncBufferSizeMs() const override { return static_cast<int>(Stock() / 48); }

  // The timing is the player's own business.
  void SetMaximumBufferPackets(size_t) override {}
  void SetFastAccelerate(bool) override {}
  bool SetMinimumDelay(int) override { return true; }
  bool SetMaximumDelay(int) override { return true; }
  bool SetBaseMinimumDelayMs(int) override { return true; }
  int GetBaseMinimumDelayMs() const override { return 0; }

 private:
  struct Packet {
    std::vector<uint8_t> data;
    double arrived_ms;
    webrtc::RtpPacketInfo info;
  };

  void AddSound(webrtc::AudioFrame* out, double now_ms, int into_block);
  int Decode(const std::vector<uint8_t>& data, int16_t* to);
  void Hide(int16_t* to, int samples);
  const int16_t* Guess(int samples);
  void StepBack(double samples);
  void Rewind(bool end);
  double Stock() const { return pcm_.size() - at_; }       // decoded and not yet played, in samples
  double Playing() const { return next_ - Stock(); }       // number of the sample that plays next
  double NowMs() const;
  int64_t Taken(double now_ms) const;

  const webrtc::Environment env_;
  const Settings set_;
  OpusDecoder* const opus_;
  std::map<int, webrtc::SdpAudioFormat> codecs_;
  int opus_type_ = -1;
  webrtc::RtpTimestampUnwrapper unwrap_;

  std::map<int64_t, Packet> packets_;  // waiting, by first sample
  Lead lead_;
  bool playing_ = false;
  int64_t taken_ = 0;                  // samples the speaker has had, and those it would have had while it stopped
  double due_ms_ = 0;                  // when it comes for the next ones, going by its own pace
  int64_t next_ = 0;                   // number of the sample after the last decoded one
  int frame_ = 480;                    // samples in a packet
  std::vector<int16_t> pcm_;           // decoded sound. A little of what was played stays, for the interpolation
  double at_ = 0;                      // where in pcm_ the next sample is taken from
  double target_ = 0;                  // lead to go for
  size_t judged_ = 0;                  // packets that came in since the timing was last looked at
  bool hiding_ = false;                // the last thing decoded was a guess
  int64_t missing_ = 0;                // first sample that the decoder still has to be given
  std::vector<uint8_t> before_;        // the decoder as it was there
  std::vector<int16_t> guess_;         // made-up sound from there on
  int64_t guessed_ = 0;                // how much of it has been used
  std::map<int64_t, std::vector<uint8_t>> late_;  // what came in after its turn since then
  double late_since_ms_ = -1;          // since when there are only late packets
  int64_t late_from_ = 0;              // the first of them
  uint64_t buffer_flushes_ = 0;

  webrtc::NetEqLifetimeStatistics life_;
  double delay_sum_ms_ = 0, held_ms_ = 0;
};

}  // namespace sotto

#endif  // SOTTO_PLAYER_PLAYER_H_
