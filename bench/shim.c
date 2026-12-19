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
// Only what travels to and from a TURN server counts (RFC 8656). Sound has 4 bytes in front there, or a whole message as long
// as the short way is not agreed on yet. User names are not written down.
typedef struct {
  int64_t ns;        // when the Mac had taken the packet, or when WebRTC had it
  int64_t waited;    // ns that a packet lay in the Mac before WebRTC picked it up
  int32_t size, in;
  uint64_t thread;   // each caller has a network thread of its own
  uint16_t type;     // which TURN message, 0 for the short way
  uint16_t refused;  // error code of the server
  uint32_t lifetime; // s, as the server grants it
  uint8_t start[16]; // of what is inside: an RTP header, for example. In a request and its answer, the id they share
} Passed;

static Passed passed[1 << 21];  // 40 minutes of a call with 5 ms packets
static atomic_int passed_count;

static void note(const uint8_t *p, ssize_t n, int in, int64_t waited) {
  Passed x = {.waited = waited, .size = (int32_t)n, .in = in};
  const uint8_t *inside = p + 4;
  ssize_t len = n - 4;
  if (n >= 20 && p[0] >> 6 == 0 && !memcmp(p + 4, "\x21\x12\xa4\x42", 4)) {
    x.type = p[0] << 8 | p[1];
    inside = p + 8;
    len = 12;
    for (ssize_t i = 20, l; i + 4 <= n; i += 4 + ((l + 3) & ~3)) {
      const uint8_t *v = p + i + 4;
      int name = p[i] << 8 | p[i + 1];
      l = p[i + 2] << 8 | p[i + 3];
      if (i + 4 + l > n) break;
      if (name == 0x13) inside = v, len = l;
      if (name == 0x09 && l >= 4) x.refused = v[2] * 100 + v[3];
      if (name == 0x0d && l == 4) x.lifetime = v[0] << 24 | v[1] << 16 | v[2] << 8 | v[3];
    }
  } else if (n < 4 || p[0] >> 6 != 1) {
    return;
  }
  int i = atomic_fetch_add(&passed_count, 1);
  if (i >= (int)(sizeof passed / sizeof *passed)) return;
  memcpy(x.start, inside, len < (ssize_t)sizeof x.start ? len : sizeof x.start);
  pthread_threadid_np(NULL, &x.thread);
  x.ns = clock_gettime_nsec_np(CLOCK_UPTIME_RAW);
  passed[i] = x;
}

// From here on nothing gets through the sockets that are open now, as when a phone leaves its Wi-Fi.
static atomic_bool cut[1024];

void CutLine(void) {
  for (int fd = 0; fd < 1024; fd++) {
    int type = 0;
    socklen_t len = sizeof type;
    cut[fd] = !getsockopt(fd, SOL_SOCKET, SO_TYPE, &type, &len) && type == SOCK_DGRAM;
  }
}

static int is_cut(int fd) { return fd >= 0 && fd < 1024 && cut[fd]; }

// A longer line: each packet leaves this much later than WebRTC sent it. The way to the server and back takes that much
// longer then, and so does the way from caller to caller, as from a phone whose line is slower than this Mac's.
static int64_t longer_ns;
static pthread_mutex_t line_lock = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t line_filled = PTHREAD_COND_INITIALIZER;
static int line_in, line_out;
static struct {
  uint64_t due;
  int fd;
  size_t n;
  struct sockaddr_storage to;
  socklen_t len;
  uint8_t p[1500];
} line[4096];

static void *walk_line(void *unused) {
  mach_timebase_info_data_t tb;
  mach_timebase_info(&tb);
  for (;; line_out++) {
    pthread_mutex_lock(&line_lock);
    while (line_in == line_out) pthread_cond_wait(&line_filled, &line_lock);
    pthread_mutex_unlock(&line_lock);
    typeof(*line) *k = &line[line_out % 4096];
    mach_wait_until(k->due * tb.denom / tb.numer);
    sendto(k->fd, k->p, k->n, 0, (struct sockaddr *)&k->to, k->len);
  }
}

void LongerLine(double ms) {
  pthread_t t;
  longer_ns = ms * 1e6;
  if (longer_ns) pthread_create(&t, NULL, walk_line, NULL);
}

static ssize_t send_late(int fd, const void *p, size_t n, const struct sockaddr *to, socklen_t len) {
  pthread_mutex_lock(&line_lock);
  typeof(*line) *k = &line[line_in++ % 4096];
  k->due = clock_gettime_nsec_np(CLOCK_UPTIME_RAW) + longer_ns;
  k->fd = fd;
  k->n = n;
  memcpy(k->p, p, n);
  memcpy(&k->to, to, len);
  k->len = len;
  pthread_cond_signal(&line_filled);
  pthread_mutex_unlock(&line_lock);
  return n;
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
  if (is_cut(fd)) return n;
  if (!is_swapped(fd) || !to) {
    ssize_t r = longer_ns && to && n <= sizeof line->p ? send_late(fd, p, n, to, len) : sendto(fd, p, n, flags, to, len);
    if (r > 0 && to) note(p, r, 0, 0);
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
    if (is_cut(fd) && r > 0) {
      errno = EWOULDBLOCK;
      return -1;
    }
    if (r > 0 && m->msg_name) note(m->msg_iov[0].iov_base, r, 1, waited(m));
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
  if (is_cut(fd)) cut[fd] = false;
  return close(fd);
}
SWAP(my_close, close);
