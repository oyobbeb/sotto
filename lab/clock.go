package main

/*
#include <mach/mach.h>
#include <mach/mach_time.h>
#include <pthread.h>
#include <time.h>

static unsigned long long now_ns(void) { return clock_gettime_nsec_np(CLOCK_UPTIME_RAW); }

static unsigned long long ticks_to_ns(unsigned long long t) {
  mach_timebase_info_data_t tb;
  mach_timebase_info(&tb);
  return t * tb.numer / tb.denom;
}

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

import (
	"encoding/binary"
	"net"
	"syscall"
)

// The bench and the relay read the same hardware clock, so their times compare directly.
func nowNs() int64 { return int64(C.now_ns()) }

func waitUntil(ns int64) { C.wait_until(C.ulonglong(ns)) }

// boost gives every thread of this process audio-class scheduling, so that a busy Mac does not delay packets.
func boost() { C.boost() }

// stampArrivals asks the kernel to note when each packet came in, so that a late wake-up here costs no accuracy.
func stampArrivals(c *net.UDPConn) {
	raw, _ := c.SyscallConn()
	raw.Control(func(fd uintptr) {
		syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, 0x0800 /* SO_TIMESTAMP_MONOTONIC */, 1)
	})
}

// arrival reads that note. Control messages here are one header of 12 bytes and the time in clock ticks.
func arrival(oob []byte) int64 {
	if len(oob) < 20 {
		return nowNs()
	}
	return int64(C.ticks_to_ns(C.ulonglong(binary.NativeEndian.Uint64(oob[12:]))))
}
