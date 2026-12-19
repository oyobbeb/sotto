// How early can the sound be played?
//
// The speaker takes samples at its own steady pace. Say it has taken `taken` of them so far, and the next one it gets is
// sample number taken + lead of what the other side said. `lead` is then the whole setting: one more is one sample less
// delay. If the speaker stops for a moment, `taken` has to run on as if it had not.
//
// A packet that begins with sample `start` and comes in when `taken` samples are gone would have been in time for every
// lead up to start - taken. So each packet says in one number how early the sound could have been played. There is no
// clock in this: steps of the speaker, jitter of the network and two sound cards that do not run equally fast are all in
// that number already.
//
// What is left is a choice. The highest lead that every packet would have made waits for the slowest one. Best() gives up
// the slowest ones as long as that pays: `late_cost` is how many samples of delay one is ready to take to have all
// packets in time instead of none.

#ifndef SOTTO_PLAYER_LEAD_H_
#define SOTTO_PLAYER_LEAD_H_

#include <algorithm>
#include <cmath>
#include <cstdint>
#include <map>
#include <vector>

namespace sotto {

class Lead {
 public:
  Lead(int64_t window, double late_cost) : window_(window), late_cost_(late_cost) {}

  // A later copy of the same sound does not count.
  void Arrived(int64_t start, int64_t taken) {
    seen_.try_emplace(start, start - taken);
    while (seen_.begin()->first < seen_.rbegin()->first - window_) seen_.erase(seen_.begin());
  }

  // The lead to go for, when playing at `now`. Stays at `now` unless the change is worth `worth` samples.
  double Best(double now, double worth) const {
    std::vector<int64_t> leads;
    leads.reserve(seen_.size());
    for (const auto& [start, lead] : seen_) leads.push_back(lead);
    std::sort(leads.begin(), leads.end());
    if (leads.empty()) return now;
    const double per_packet = late_cost_ / leads.size();
    size_t best = 0;
    for (size_t i = 1; i < leads.size(); ++i) {  // going for leads[i] misses the i packets before it
      if (leads[i] - per_packet * i > leads[best] - per_packet * best) best = i;
    }
    const size_t late = std::lower_bound(leads.begin(), leads.end(), static_cast<int64_t>(std::ceil(now))) - leads.begin();
    if (late == leads.size()) return static_cast<double>(leads[best]);  // nothing would be heard at all
    const double gain = (leads[best] - per_packet * best) - (now - per_packet * late);
    return gain > worth ? static_cast<double>(leads[best]) : now;
  }

  void ForgetBefore(int64_t start) { seen_.erase(seen_.begin(), seen_.lower_bound(start)); }

  size_t size() const { return seen_.size(); }
  void Clear() { seen_.clear(); }

 private:
  const int64_t window_;                 // how far back it looks, in samples of sound
  const double late_cost_;
  std::map<int64_t, int64_t> seen_;      // first sample of a packet -> the highest lead it would have made
};

}  // namespace sotto

#endif  // SOTTO_PLAYER_LEAD_H_
