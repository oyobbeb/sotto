#include "sotto/player.h"

#include <algorithm>
#include <cmath>
#include <cstring>

#include "absl/strings/match.h"
#include "api/audio/audio_frame.h"
#include "rtc_base/logging.h"
#include "third_party/opus/src/include/opus.h"

namespace sotto {
namespace {

constexpr int kRate = 48000, kMs = kRate / 1000;
constexpr int64_t kJump = 2 * kRate;  // a packet this far ahead of what is playing is a new start
constexpr int kPast = 4;              // played samples to keep
constexpr int kFade = 120;            // samples to blend from a guess into real sound
constexpr int kGiveUp = 400 * kMs;   // gaps longer than this are not mended
constexpr int kLongest = 5760;        // samples in the longest Opus packet

}  // namespace

Settings Settings::Parse(const std::string& trial) {
  Settings s;
  auto read = [&](const char* name, auto& value) {
    const size_t at = ("," + trial).find(std::string(",") + name + ":");
    if (at != std::string::npos) value = std::atof(trial.c_str() + trial.find(':', at) + 1);
  };
  read("late_cost", s.late_cost_ms);
  read("window", s.window_ms);
  read("glide", s.glide);
  read("worth", s.worth_ms);
  read("changed", s.changed_ms);
  read("skip", s.skip_ms);
  read("stopped", s.stopped_ms);
  return s;
}

Player::Player(const webrtc::Environment& env)
    : Player(env, Settings::Parse(env.field_trials().Lookup("Sotto-Player"))) {}

Player::Player(const webrtc::Environment& env, const Settings& settings)
    : env_(env),
      set_(settings),
      opus_(opus_decoder_create(kRate, 1, nullptr)),
      lead_(settings.window_ms * kMs, settings.late_cost_ms * kMs),
      before_(opus_decoder_get_size(1)) {}

Player::~Player() { opus_decoder_destroy(opus_); }

double Player::NowMs() const { return env_.clock().CurrentTime().us() / 1000.0; }

// Where the speaker is in the sound. A phone asks for nothing for a moment when the sound moves to another speaker. The
// other side talks on, so this has to run on as well: otherwise every packet from then on looks early next to those before,
// and for seconds the player believes the ones before.
int64_t Player::Taken(double now_ms) const {
  const double late = now_ms - due_ms_;
  return late > set_.stopped_ms ? taken_ + std::llround(late * kMs) : taken_;
}

bool Player::RegisterPayloadType(int type, const webrtc::SdpAudioFormat& format) {
  return codecs_.insert_or_assign(type, format).second;
}

int Player::InsertPacket(const webrtc::RTPHeader& header, std::span<const uint8_t> payload,
                         const webrtc::RtpPacketInfo& info) {
  auto codec = codecs_.find(header.payloadType);
  if (codec == codecs_.end() || !absl::EqualsIgnoreCase(codec->second.name, "opus") || payload.empty()) return kFail;
  ++life_.jitter_buffer_packets_received;
  opus_type_ = header.payloadType;
  const int64_t start = unwrap_.Unwrap(header.timestamp);
  if (playing_ && start - next_ > kJump) FlushBuffers();
  lead_.Arrived(start, Taken(NowMs()));
  ++judged_;
  if (playing_ && start < next_) {  // too late, or sent twice
    ++life_.packets_discarded;
    if (!hiding_) return kOK;
    late_.try_emplace(start, payload.begin(), payload.end());
    if (late_since_ms_ < 0) {
      late_since_ms_ = NowMs();
      late_from_ = start;
    } else if (NowMs() - late_since_ms_ >= set_.changed_ms) {
      // After a stall the held packets come all at once, and then one that is in time. Here only late ones keep coming, so
      // the way got longer for good, or the other side had paused. What was before says nothing any more.
      lead_.ForgetBefore(late_from_);
      late_since_ms_ = -1;
    }
    return kOK;
  }
  late_since_ms_ = -1;
  packets_.try_emplace(start, Packet{{payload.begin(), payload.end()}, NowMs(), info});
  // While nobody asks for sound, nothing takes the packets out. One this far behind a new one is never played.
  packets_.erase(packets_.begin(), packets_.lower_bound(start - kJump));
  return kOK;
}

int Player::Decode(const std::vector<uint8_t>& data, int16_t* to) {
  return opus_decode(opus_, data.data(), data.size(), to, kLongest, 0);
}

// Lets Opus continue the sound by itself. It can do that in steps of 2.5 ms.
void Player::Hide(int16_t* to, int samples) {
  if (opus_decode(opus_, nullptr, 0, to, samples, 0) <= 0) std::fill_n(to, samples, 0);
}

// The next `samples` of the guess for the gap.
const int16_t* Player::Guess(int samples) {
  constexpr int step = 10 * kMs;  // Opus fades the guess a little with each step, however short it is
  while (static_cast<int64_t>(guess_.size()) < guessed_ + samples) {
    guess_.resize(guess_.size() + step);
    Hide(&guess_[guess_.size() - step], step);
  }
  return guess_.data() + guessed_;
}

// Takes the decoder back to the start of the gap and gives it what came in too late. At the `end` of the gap it guesses
// the rest, so that it is ready for the packet at next_.
void Player::Rewind(bool end) {
  std::memcpy(opus_, before_.data(), before_.size());
  std::vector<int16_t> unheard(kLongest);
  while (missing_ < next_) {
    int got = 0;
    if (auto it = late_.find(missing_); it != late_.end()) got = Decode(it->second, unheard.data());
    if (got <= 0) {
      if (!end) break;
      got = std::min<int64_t>(next_ - missing_, frame_);
      Hide(unheard.data(), got);
    }
    missing_ += got;
  }
  std::memcpy(before_.data(), opus_, before_.size());
  guess_.clear();
  guessed_ = std::max<int64_t>(next_ - missing_, 0);
}

// Makes the delay longer while the sound is made up anyway, so that nobody hears the step. Sound that came in too late and
// is still ahead of the new position gets its turn after all.
void Player::StepBack(double samples) {
  int64_t to = next_ - static_cast<int64_t>(std::ceil(samples));
  for (auto it = late_.upper_bound(to - frame_); it != late_.end(); ++it) {
    packets_.try_emplace(it->first, Packet{it->second, NowMs(), {}});
  }
  if (!packets_.empty() && packets_.begin()->first < to) to = packets_.begin()->first;
  next_ = to;
  missing_ = std::min(missing_, next_);
}

// Puts the next packet, or a guess if it is not there, at the end of pcm_.
void Player::AddSound(webrtc::AudioFrame* out, double now_ms, int into_block) {
  if (hiding_ && next_ - missing_ > kGiveUp) {  // too much to mend
    missing_ = next_;
    guess_.clear();
    guessed_ = 0;
    late_.erase(late_.begin(), late_.lower_bound(next_ - kJump));
  }
  const auto it = packets_.begin();
  const bool here = it != packets_.end() && it->first == next_;
  const bool rewind = hiding_ && (here || late_.contains(missing_));
  int16_t fade[kFade];  // how the guess would have gone on
  if (rewind) {
    std::copy_n(Guess(kFade), kFade, fade);
    Rewind(here);
  }
  const size_t old = pcm_.size();
  pcm_.resize(old + kLongest);
  int got = 0;
  if (here) {
    const Packet& p = it->second;
    got = Decode(p.data, &pcm_[old]);
    hiding_ = false;
    late_.clear();
    if (got > 0) {
      frame_ = got;
      // From the arrival of the packet until its first sample sounds.
      const double held = now_ms + static_cast<double>(into_block) / kMs - p.arrived_ms;
      held_ms_ += (held - held_ms_) * 0.05;
      delay_sum_ms_ += held * got;
      life_.jitter_buffer_delay_ms = delay_sum_ms_;
      life_.jitter_buffer_target_delay_ms = delay_sum_ms_;
      life_.jitter_buffer_minimum_delay_ms = delay_sum_ms_;
      life_.jitter_buffer_emitted_count += got;
      out->packet_infos_ = webrtc::RtpPacketInfos({p.info});
    }
    packets_.erase(it);
  }
  if (got <= 0) {
    if (!hiding_) {
      hiding_ = true;
      missing_ = next_;
      guessed_ = 0;
      std::memcpy(before_.data(), opus_, before_.size());
      guess_.clear();
      ++life_.concealment_events;
    }
    got = frame_;
    if (!packets_.empty() && packets_.begin()->first > next_) got = std::min<int64_t>(got, packets_.begin()->first - next_);
    std::copy_n(Guess(got), got, &pcm_[old]);
    guessed_ += got;
    life_.concealed_samples += got;
  }
  for (int i = 0; rewind && i < kFade; ++i) {
    pcm_[old + i] += (fade[i] - pcm_[old + i]) * (kFade - i) / (kFade + 1);
  }
  pcm_.resize(old + got);
  next_ += got;
  while (!packets_.empty() && packets_.begin()->first < next_) packets_.erase(packets_.begin());
}

int Player::GetAudio(webrtc::AudioFrame* out, bool* muted, int* sample_rate, std::optional<Operation>) {
  // The speaker gets exactly what it asks for, see the patches. Without them the frame comes in empty, which means 10 ms.
  const bool asked = out->sample_rate_hz_ == kRate && out->samples_per_channel_ > 0;
  const int n = asked ? out->samples_per_channel_ : kRate / 100;
  out->ResetWithoutMuting();
  out->sample_rate_hz_ = kRate;
  if (muted) *muted = false;
  if (sample_rate) *sample_rate = kRate;
  auto to = out->mutable_data(n, 1);
  life_.total_samples_received += n;

  const double now = NowMs();
  const bool stopped = Taken(now) != taken_;
  taken_ = Taken(now);
  // A phone can ask at uneven times or for several blocks at once, so this follows the pace and not the single call.
  due_ms_ = (stopped ? now : due_ms_ + (now - due_ms_) * 0.01) + static_cast<double>(n) / kMs;

  if (!playing_) {
    if (packets_.empty()) {
      std::fill_n(to.data().data(), n, 0);
      taken_ += n;
      return kOK;
    }
    playing_ = true;
    next_ = packets_.begin()->first;
    pcm_.assign(kPast, 0);
    at_ = kPast;
    target_ = next_ - taken_;
  }

  double lead = Playing() - taken_;
  if (judged_ * frame_ >= 20 * kMs || (judged_ && lead_.size() < 50)) {
    judged_ = 0;
    target_ = lead_.Best(lead, set_.worth_ms * kMs);
  }
  if (hiding_ && lead > target_) {
    StepBack(lead - target_);
    lead = Playing() - taken_;
  }
  // Far behind, as after a stall: one skip instead of many seconds of hurry. If the speaker had stopped, the sound is
  // broken anyway and any skip is good.
  if (target_ - lead >= (stopped ? 0 : set_.skip_ms * kMs)) {
    auto it = packets_.lower_bound(static_cast<int64_t>(target_) + taken_);
    if (stopped && it == packets_.end() && it != packets_.begin()) --it;
    if (it != packets_.end()) {
      packets_.erase(packets_.begin(), it);
      next_ = it->first;
      pcm_.assign(kPast, 0);
      at_ = kPast;
      hiding_ = false;
      late_.clear();
      lead = next_ - taken_;
    }
  }

  const double most = set_.glide * n;
  double take = n + std::clamp(target_ - lead, -most, most);
  if (Stock() >= n && Stock() < take && (packets_.empty() || packets_.begin()->first != next_)) {
    take = std::max<double>(n, std::floor(Stock()));  // never guess sound only to play faster
  }
  while (Stock() < take - 1e-6) AddSound(out, now, std::max(0.0, Stock()));

  const double step = take / n;
  const int last = pcm_.size() - 1;
  if (step == 1 && at_ == std::floor(at_)) {
    std::copy_n(pcm_.begin() + static_cast<int>(at_), n, to.data().data());
  } else {
    auto p = [&](int i) { return static_cast<double>(pcm_[std::clamp(i, 0, last)]); };
    for (int i = 0; i < n; ++i) {
      const double x = at_ + i * step;
      const int k = static_cast<int>(x);
      const double f = x - k, a = p(k - 1), b = p(k), c = p(k + 1), d = p(k + 2);
      const double y = b + 0.5 * f * (c - a + f * (2 * a - 5 * b + 4 * c - d + f * (3 * (b - c) + d - a)));
      to[i] = static_cast<int16_t>(std::clamp(std::lround(y), -32768l, 32767l));
    }
  }
  at_ += take;
  if (take > n) life_.removed_samples_for_acceleration += std::lround((take - n) * 100) / 100.0;
  if (take < n) life_.inserted_samples_for_deceleration += std::lround((n - take) * 100) / 100.0;
  if (std::abs(at_ - std::round(at_)) < 1e-6) at_ = std::round(at_);
  if (const int drop = static_cast<int>(at_) - kPast; drop > 0) {
    pcm_.erase(pcm_.begin(), pcm_.begin() + drop);
    at_ -= drop;
  }
  taken_ += n;
  out->timestamp_ = static_cast<uint32_t>(static_cast<int64_t>(Playing()) - n);
  out->speech_type_ = hiding_ ? webrtc::AudioFrame::kPLC : webrtc::AudioFrame::kNormalSpeech;
  return kOK;
}

void Player::FlushBuffers() {
  packets_.clear();
  lead_.Clear();
  pcm_.clear();
  at_ = 0;
  playing_ = hiding_ = false;
  late_since_ms_ = -1;
  late_.clear();
  opus_decoder_ctl(opus_, OPUS_RESET_STATE);
  ++buffer_flushes_;
}

webrtc::NetEqOperationsAndState Player::GetOperationsAndState() const {
  webrtc::NetEqOperationsAndState s;
  s.packet_buffer_flushes = buffer_flushes_;
  s.current_buffer_size_ms = static_cast<uint64_t>(held_ms_);
  s.current_frame_size_ms = frame_ / kMs;
  s.next_packet_available = !packets_.empty() && packets_.begin()->first == next_;
  return s;
}

webrtc::NetEqNetworkStatistics Player::CurrentNetworkStatistics() const {
  webrtc::NetEqNetworkStatistics s;
  s.current_buffer_size_ms = s.preferred_buffer_size_ms = static_cast<uint16_t>(std::max(0.0, held_ms_));
  return s;
}

int Player::NetworkStatistics(webrtc::NetEqNetworkStatistics* stats) {
  *stats = CurrentNetworkStatistics();
  return kOK;
}

std::optional<uint32_t> Player::GetPlayoutTimestamp() const {
  if (!playing_) return std::nullopt;
  return static_cast<uint32_t>(static_cast<int64_t>(Playing()));
}

std::optional<webrtc::NetEq::DecoderFormat> Player::GetCurrentDecoderFormat() const {
  auto it = codecs_.find(opus_type_);
  if (it == codecs_.end()) return std::nullopt;
  return DecoderFormat{.payload_type = opus_type_, .sample_rate_hz = kRate, .num_channels = 1, .sdp_format = it->second};
}

}  // namespace sotto
