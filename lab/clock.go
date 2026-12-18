package main

/*
#include <mach/mach.h>
#include <mach/mach_time.h>
#include <pthread.h>
#include <time.h>

static unsigned long long now_ns(void) { return clock_gettime_nsec_np(CLOCK_UPTIME_RAW); }

static void wait_until(unsigned long long ns) {
  mach_timebase_info_data_t tb;
  mach_timebase_info(&tb);
  mach_wait_until(ns * tb.denom / tb.numer);
}

static void boost(void) {
  thread_act_array_t th;
  mach_msg_type_number_t n;
  if (task_threads(mach_task_self(), &th, &n)) return;
  mach_timebase_info_data_t tb;
  mach_timebase_info(&tb);
  double f = (double)tb.denom / tb.numer;
  thread_time_constraint_policy_data_t p = {0, 300000 * f, 1000000 * f, 1};
  for (unsigned i = 0; i < n; i++) {
    thread_policy_set(th[i], THREAD_TIME_CONSTRAINT_POLICY, (thread_policy_t)&p, THREAD_TIME_CONSTRAINT_POLICY_COUNT);
    mach_port_deallocate(mach_task_self(), th[i]);
  }
  vm_deallocate(mach_task_self(), (vm_address_t)th, n * sizeof(*th));
}
*/
import "C"

// The bench and the relay read the same hardware clock, so their times compare directly.
func nowNs() int64 { return int64(C.now_ns()) }

func waitUntil(ns int64) { C.wait_until(C.ulonglong(ns)) }

// boost gives every thread of this process audio-class scheduling, so that a busy Mac does not delay packets.
func boost() { C.boost() }
