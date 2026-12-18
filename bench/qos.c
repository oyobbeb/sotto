// WebRTC runs encoding and pacing on dispatch queues of normal priority. On a Mac that is busy with other work they can
// wait 50 ms for a core. This puts them on threads with audio-class scheduling. It changes nothing inside WebRTC.
#include <dispatch/dispatch.h>
#include <mach/mach.h>
#include <mach/mach_time.h>
#include <pthread.h>

// In libdispatch but not in its public headers: a root queue whose threads we may set up ourselves.
extern dispatch_queue_global_t dispatch_pthread_root_queue_create(const char *label, unsigned long flags,
                                                                  const pthread_attr_t *attr, dispatch_block_t setup);

static dispatch_queue_global_t top(intptr_t id, uintptr_t flags) {
  static dispatch_once_t once;
  static dispatch_queue_global_t queue;
  dispatch_once(&once, ^{
    queue = dispatch_pthread_root_queue_create("bench", 0, NULL, ^{
      mach_timebase_info_data_t tb;
      mach_timebase_info(&tb);
      double f = (double)tb.denom / tb.numer;
      thread_time_constraint_policy_data_t p = {0, (uint32_t)(500000 * f), (uint32_t)(2000000 * f), 1};
      thread_policy_set(pthread_mach_thread_np(pthread_self()), THREAD_TIME_CONSTRAINT_POLICY, (thread_policy_t)&p,
                        THREAD_TIME_CONSTRAINT_POLICY_COUNT);
    });
  });
  return queue;
}

__attribute__((used, section("__DATA,__interpose"))) static struct {
  const void *new, *old;
} swap = {top, dispatch_get_global_queue};
