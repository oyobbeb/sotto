// A busy Mac adds delay of its own. This library sits between WebRTC and macOS and takes out the two worst parts.
// It changes nothing inside WebRTC.
#include <arpa/inet.h>
#include <dispatch/dispatch.h>
#include <errno.h>
#include <fcntl.h>
#include <mach/mach.h>
#include <mach/mach_time.h>
#include <netinet/in.h>
#include <pthread.h>
#include <stdatomic.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/time.h>
#include <sys/un.h>
#include <unistd.h>

#define SWAP(new, old) \
  __attribute__((used, section("__DATA,__interpose"))) static const void *const swap_##old[2] = {new, old}

// 1. Threads. WebRTC runs encoding and pacing on dispatch queues of normal priority, which can wait 50 ms for a core.
// Here they get threads with audio-class scheduling.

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

SWAP(top, dispatch_get_global_queue);

// 2. Sockets. One sendto() on UDP loopback was seen to block for 27 ms, and a Unix datagram socket next to it for 0.03 ms.
// So a UDP socket bound to port P becomes the Unix socket $BENCH_SOCKETS/P. Addresses are translated both ways, and
// WebRTC does not notice.
static struct {
  int udp;  // the real socket, kept open so that nobody else gets the port. 0 = not swapped
  struct sockaddr_in addr;
} swapped[1024];

static int is_swapped(int fd) { return fd >= 0 && fd < 1024 && swapped[fd].udp; }

static struct sockaddr_un path_of(in_port_t port) {
  struct sockaddr_un un = {.sun_family = AF_UNIX};
  int n = snprintf(un.sun_path, sizeof un.sun_path, "%s/%d", getenv("BENCH_SOCKETS"), ntohs(port));
  if (n >= (int)sizeof un.sun_path) {
    fprintf(stderr, "bench: socket path too long: %s\n", un.sun_path);
    exit(2);
  }
  un.sun_len = SUN_LEN(&un);
  return un;
}

static int my_bind(int fd, const struct sockaddr *a, socklen_t n) {
  int r = bind(fd, a, n), type = 0, big = 1 << 18;
  socklen_t len = sizeof type;
  getsockopt(fd, SOL_SOCKET, SO_TYPE, &type, &len);
  if (r || !getenv("BENCH_SOCKETS") || a->sa_family != AF_INET || type != SOCK_DGRAM || fd >= 1024) return r;
  struct sockaddr_in in;
  len = sizeof in;
  getsockname(fd, (struct sockaddr *)&in, &len);
  int u = socket(AF_UNIX, SOCK_DGRAM, 0);
  setsockopt(u, SOL_SOCKET, SO_RCVBUF, &big, sizeof big);
  setsockopt(u, SOL_SOCKET, SO_SNDBUF, &big, sizeof big);
  fcntl(u, F_SETFL, fcntl(fd, F_GETFL));
  struct sockaddr_un un = path_of(in.sin_port);
  if (bind(u, (struct sockaddr *)&un, sizeof un)) {
    perror("bench: bind unix socket");
    exit(2);
  }
  swapped[fd].addr = in;
  swapped[fd].udp = dup(fd);
  dup2(u, fd);
  return close(u);
}
SWAP(my_bind, bind);

static int my_getsockname(int fd, struct sockaddr *a, socklen_t *n) {
  if (!is_swapped(fd)) return getsockname(fd, a, n);
  memcpy(a, &swapped[fd].addr, *n < sizeof(struct sockaddr_in) ? *n : sizeof(struct sockaddr_in));
  *n = sizeof(struct sockaddr_in);
  return 0;
}
SWAP(my_getsockname, getsockname);

static int my_setsockopt(int fd, int level, int name, const void *v, socklen_t n) {
  return is_swapped(fd) ? 0 : setsockopt(fd, level, name, v, n);
}
SWAP(my_setsockopt, setsockopt);

// 3. A list of packets. In a call over a real line no emulator writes down when each one left and arrived, so this does.
// Only what travels to and from a TURN server counts: sound has 4 bytes in front there (RFC 8656, section 12).
typedef struct {
  int64_t ns;      // when the Mac had taken the packet, or when WebRTC had it
  int64_t waited;  // ns that a packet lay in the Mac before WebRTC picked it up
  int32_t size, in;
  uint8_t rtp[16];  // the start of the RTP packet, the header is 12 bytes of it
} Passed;

static Passed passed[1 << 17];
static atomic_int passed_count;

static void note(const uint8_t *p, ssize_t n, int in, int64_t waited) {
  if (n < 4 + (ssize_t)sizeof passed->rtp || p[0] >> 6 != 1) return;
  int i = atomic_fetch_add(&passed_count, 1);
  if (i >= (int)(sizeof passed / sizeof *passed)) return;
  passed[i] = (Passed){.ns = clock_gettime_nsec_np(CLOCK_UPTIME_RAW), .waited = waited, .size = (int32_t)n, .in = in};
  memcpy(passed[i].rtp, p + 4, sizeof passed->rtp);
}

static int64_t waited(struct msghdr *m) {
  struct timeval now, came;
  gettimeofday(&now, NULL);
  for (struct cmsghdr *c = CMSG_FIRSTHDR(m); c; c = CMSG_NXTHDR(m, c))
    if (c->cmsg_level == SOL_SOCKET && c->cmsg_type == SCM_TIMESTAMP) {
      memcpy(&came, CMSG_DATA(c), sizeof came);
      return ((now.tv_sec - came.tv_sec) * 1000000ll + now.tv_usec - came.tv_usec) * 1000;
    }
  return 0;
}

void SavePackets(const char *path) {
  int n = passed_count, most = sizeof passed / sizeof *passed;
  FILE *f = fopen(path, "wb");
  if (!f || fwrite(passed, sizeof *passed, n < most ? n : most, f) == 0 || fclose(f)) {
    fprintf(stderr, "bench: no packets went through a TURN server\n");
    exit(2);
  }
}

static ssize_t my_sendto(int fd, const void *p, size_t n, int flags, const struct sockaddr *to, socklen_t len) {
  if (!is_swapped(fd) || !to) {
    ssize_t r = sendto(fd, p, n, flags, to, len);
    if (r > 0) note(p, r, 0, 0);
    return r;
  }
  struct sockaddr_un un = path_of(((const struct sockaddr_in *)to)->sin_port);
  ssize_t r = sendto(fd, p, n, flags, (struct sockaddr *)&un, sizeof un);
  return r < 0 && (errno == ENOENT || errno == ECONNREFUSED) ? (ssize_t)n : r;  // UDP does not say that nobody listens
}
SWAP(my_sendto, sendto);

static ssize_t my_recvmsg(int fd, struct msghdr *m, int flags) {
  if (!is_swapped(fd) || !m->msg_name) {
    ssize_t r = recvmsg(fd, m, flags);
    if (r > 0) note(m->msg_iov[0].iov_base, r, 1, waited(m));
    return r;
  }
  struct sockaddr_in *from = m->msg_name;
  struct sockaddr_un un = {0};
  m->msg_name = &un;
  m->msg_namelen = sizeof un - 1;
  ssize_t r = recvmsg(fd, m, flags);
  m->msg_name = from;
  m->msg_namelen = sizeof *from;
  if (r < 0) return r;
  const char *slash = strrchr(un.sun_path, '/');
  *from = (struct sockaddr_in){.sin_len = sizeof *from, .sin_family = AF_INET, .sin_addr.s_addr = htonl(INADDR_LOOPBACK),
                               .sin_port = htons(slash ? atoi(slash + 1) : 0)};
  return r;
}
SWAP(my_recvmsg, recvmsg);

static int my_close(int fd) {
  if (is_swapped(fd)) {
    close(swapped[fd].udp);
    swapped[fd].udp = 0;
  }
  return close(fd);
}
SWAP(my_close, close);
