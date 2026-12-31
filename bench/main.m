// Two WebRTC peers in one process, each with a fake sound card that runs on one shared clock.
// The fake microphone "speaks" a wav file on a fixed time grid. The fake speaker records what WebRTC hands it on
// another fixed grid. Both grids are written to meta.json, so the analyzer can turn "which sample" into "what time".
// Media goes through the UDP relay: each side is told the relay's port instead of the other side's port.
// Without ports it goes over the real line, through the TURN server that the environment names.
//
// usage: bench key=value ...   (see Opt() calls in main)

#import <Foundation/Foundation.h>
#import <WebRTC/WebRTC.h>
#import <mach/mach.h>
#import <mach/mach_time.h>
#import <pthread.h>
#import <netinet/in.h>
#import <stdatomic.h>
#import <sys/socket.h>

static const int kRate = 48000;

static uint64_t NowNs(void) { return clock_gettime_nsec_np(CLOCK_UPTIME_RAW); }

static void WaitUntilNs(uint64_t ns) {
  static mach_timebase_info_data_t tb;
  if (!tb.denom) mach_timebase_info(&tb);
  mach_wait_until(ns * tb.denom / tb.numer);
}

// Same scheduling class a real audio IO thread gets.
static void MakeRealtime(uint64_t periodNs) {
  mach_timebase_info_data_t tb;
  mach_timebase_info(&tb);
  double f = (double)tb.denom / tb.numer;
  thread_time_constraint_policy_data_t p = {
      .period = (uint32_t)(periodNs * f), .computation = (uint32_t)(500000 * f),
      .constraint = (uint32_t)(1000000 * f), .preemptible = 1};
  thread_policy_set(pthread_mach_thread_np(pthread_self()), THREAD_TIME_CONSTRAINT_POLICY, (thread_policy_t)&p,
                    THREAD_TIME_CONSTRAINT_POLICY_COUNT);
}

// This Mac is busy with other work, and WebRTC's own threads have normal priority, so they sometimes wait 20 ms for a
// core. That is this Mac's delay, not WebRTC's. Audio-class scheduling for every thread in here takes it away.
static void BoostAllThreads(void) {
  thread_act_array_t th;
  mach_msg_type_number_t n;
  if (task_threads(mach_task_self(), &th, &n)) return;
  mach_timebase_info_data_t tb;
  mach_timebase_info(&tb);
  double f = (double)tb.denom / tb.numer;
  for (mach_msg_type_number_t i = 0; i < n; i++) {
    thread_time_constraint_policy_data_t p = {
        .period = 0, .computation = (uint32_t)(500000 * f), .constraint = (uint32_t)(2000000 * f), .preemptible = 1};
    thread_policy_set(th[i], THREAD_TIME_CONSTRAINT_POLICY, (thread_policy_t)&p, THREAD_TIME_CONSTRAINT_POLICY_COUNT);
    mach_port_deallocate(mach_task_self(), th[i]);
  }
  vm_deallocate(mach_task_self(), (vm_address_t)th, n * sizeof(*th));
}

static NSDictionary<NSString *, NSString *> *gArgs;
static NSString *Opt(NSString *k, NSString *def) { return gArgs[k] ?: def; }
static BOOL OverTurn(void) { return !gArgs[@"port_a"]; }
extern void SavePackets(const char *path);  // bench/shim.c
extern void CutLine(void);
extern void LongerLine(double ms);

// What happened when, on the clock of the packets.
static NSMutableArray *gEvents;
static void Event(NSString *side, NSString *what) {
  uint64_t now = NowNs();
  @synchronized(gEvents) { [gEvents addObject:@{@"ns" : @(now), @"side" : side, @"what" : what}]; }
}

static int16_t *gWav;
static int64_t gWavLen;
static uint64_t gT0;        // both grids count from here
static double gSeconds;     // length of the recording from gT0
static atomic_bool gStop;

typedef struct {
  uint64_t maxLateNs;  // worst wake-up after the grid time
  int64_t ticks;
  int64_t firstTick;
} TickStats;

#pragma mark - fake sound card

@interface FakeDevice : NSObject <RTCAudioDevice>
@property int io;                 // frames per callback
@property int64_t srcOffset;      // where in the wav this mouth starts
@property BOOL mute;
@property uint64_t capPhaseNs, playPhaseNs;
@property double playPpm;         // speaker clock error against the microphone clock of the other side
@property(readonly) int16_t *rec; // everything the speaker was given, index 0 = gT0 + playPhase
@property(readonly) int64_t recLen;
@property(readonly) TickStats cap, play;
@end

@implementation FakeDevice {
  id<RTCAudioDeviceDelegate> _d;
  atomic_bool _recOn, _playOn;
  pthread_t _recT, _playT;
  TickStats _cap, _play;
}
- (instancetype)initWithIo:(int)io {
  self = [super init];
  _io = io;
  _recLen = (int64_t)((gSeconds + 1) * kRate);
  _rec = calloc(_recLen, 2);
  return self;
}
- (double)deviceInputSampleRate { return kRate; }
- (double)deviceOutputSampleRate { return kRate; }
- (NSTimeInterval)inputIOBufferDuration { return (double)_io / kRate; }
- (NSTimeInterval)outputIOBufferDuration { return (double)_io / kRate; }
- (NSInteger)inputNumberOfChannels { return 1; }
- (NSInteger)outputNumberOfChannels { return 1; }
- (NSTimeInterval)inputLatency { return 0; }
- (NSTimeInterval)outputLatency { return 0; }
- (BOOL)isInitialized { return _d != nil; }
- (BOOL)initializeWithDelegate:(id<RTCAudioDeviceDelegate>)d { _d = d; return YES; }
- (BOOL)terminateDevice { [self stopRecording]; [self stopPlayout]; _d = nil; return YES; }
- (BOOL)isPlayoutInitialized { return YES; }
- (BOOL)initializePlayout { return YES; }
- (BOOL)isRecordingInitialized { return YES; }
- (BOOL)initializeRecording { return YES; }
- (BOOL)isPlaying { return _playOn; }
- (BOOL)isRecording { return _recOn; }

static void Late(TickStats *s, int64_t k, uint64_t due) {
  uint64_t now = NowNs(), late = now > due ? now - due : 0;
  if (!s->ticks++) s->firstTick = k;
  if (late > s->maxLateNs) s->maxLateNs = late;
}

// Tick k fires at gT0 + capPhase + k*io and delivers the samples spoken during the io period that just ended.
static void *RecMain(void *arg) {
  FakeDevice *me = (__bridge_transfer FakeDevice *)arg;
  double period = 1e9 * me->_io / kRate;
  MakeRealtime(period);
  pthread_setname_np("fake-mic");
  RTCAudioDeviceDeliverRecordedDataBlock deliver = me->_d.deliverRecordedData;
  int16_t buf[4800];
  uint64_t epoch = gT0 + me->_capPhaseNs;
  int64_t k = NowNs() > epoch ? (NowNs() - epoch) / period + 2 : 0;
  for (; me->_recOn && !gStop; k++) {
    uint64_t due = epoch + (uint64_t)(k * period);
    WaitUntilNs(due);
    Late(&me->_cap, k, due);
    for (int i = 0; i < me->_io; i++) buf[i] = me->_mute ? 0 : gWav[(me->_srcOffset + k * me->_io + i) % gWavLen];
    AudioBufferList abl = {1, {{1, (UInt32)me->_io * 2, buf}}};
    AudioUnitRenderActionFlags fl = 0;
    AudioTimeStamp ts = {.mSampleTime = k * me->_io, .mHostTime = mach_absolute_time(),
                         .mFlags = kAudioTimeStampSampleHostTimeValid};
    deliver(&fl, &ts, 1, me->_io, &abl, NULL, nil);
  }
  return NULL;
}

// Tick j fires at gT0 + playPhase + j*io. The block it gets back starts to sound at that instant.
static void *PlayMain(void *arg) {
  FakeDevice *me = (__bridge_transfer FakeDevice *)arg;
  double period = 1e9 * me->_io / kRate / (1 + me->_playPpm * 1e-6);
  MakeRealtime(period);
  pthread_setname_np("fake-speaker");
  RTCAudioDeviceGetPlayoutDataBlock pull = me->_d.getPlayoutData;
  uint64_t epoch = gT0 + me->_playPhaseNs;
  int64_t j = NowNs() > epoch ? (NowNs() - epoch) / period + 2 : 0;
  // A phone's speaker asks for nothing while the sound moves from the earpiece to the loudspeaker.
  double stop = [Opt(@"stop_at", @"0") doubleValue] * 1e6, goOn = stop + [Opt(@"stop_ms", @"0") doubleValue] * 1e6;
  for (; me->_playOn && !gStop; j++) {
    if ((j + 1) * me->_io > me->_recLen) break;
    if (j * period >= stop && j * period < goOn) continue;
    uint64_t due = epoch + (uint64_t)(j * period);
    WaitUntilNs(due);
    Late(&me->_play, j, due);
    AudioBufferList abl = {1, {{1, (UInt32)me->_io * 2, me->_rec + j * me->_io}}};
    AudioUnitRenderActionFlags fl = 0;
    AudioTimeStamp ts = {.mSampleTime = j * me->_io, .mHostTime = mach_absolute_time(),
                         .mFlags = kAudioTimeStampSampleHostTimeValid};
    pull(&fl, &ts, 0, me->_io, &abl);
  }
  return NULL;
}

- (BOOL)startRecording {
  if (atomic_exchange(&_recOn, true)) return YES;
  return pthread_create(&_recT, NULL, RecMain, (__bridge_retained void *)self) == 0;
}
- (BOOL)stopRecording {
  if (atomic_exchange(&_recOn, false)) pthread_join(_recT, NULL);
  return YES;
}
- (BOOL)startPlayout {
  if (atomic_exchange(&_playOn, true)) return YES;
  return pthread_create(&_playT, NULL, PlayMain, (__bridge_retained void *)self) == 0;
}
- (BOOL)stopPlayout {
  if (atomic_exchange(&_playOn, false)) pthread_join(_playT, NULL);
  return YES;
}
@end

#pragma mark - no-codec paths, to prove the ruler

// A sample queue with a known number of silent samples put in first. Nothing here knows the delay it makes:
// the analyzer has to find prefill + one io period + the phase between the two grids.
@interface Pipe : NSObject <RTCAudioDeviceDelegate>
@end
@implementation Pipe {
  int16_t *_q;
  _Atomic int64_t _w, _r;
}
@synthesize deliverRecordedData = _deliver, getPlayoutData = _pull;
static const int64_t cap = 1 << 20;
- (void)push:(const int16_t *)x count:(UInt32)n {
  int64_t w = _w;
  for (UInt32 i = 0; i < n; i++) _q[(w + i) % cap] = x[i];
  _w = w + n;
}
- (instancetype)initWithPrefill:(int64_t)n {
  self = [super init];
  _q = calloc(cap, 2);
  _w = n;
  __unsafe_unretained Pipe *me = self;
  _deliver = ^OSStatus(AudioUnitRenderActionFlags *f, const AudioTimeStamp *t, NSInteger b, UInt32 n,
                       const AudioBufferList *in, void *c, RTCAudioDeviceRenderRecordedDataBlock r) {
    [me push:in->mBuffers[0].mData count:n];
    return noErr;
  };
  _pull = ^OSStatus(AudioUnitRenderActionFlags *f, const AudioTimeStamp *t, NSInteger b, UInt32 n,
                    AudioBufferList *out) {
    int64_t r = me->_r;
    if (me->_w - r < n) return noErr;  // underrun plays silence and shifts the delay, the test then fails
    for (UInt32 i = 0; i < n; i++) ((int16_t *)out->mBuffers[0].mData)[i] = me->_q[(r + i) % cap];
    me->_r = r + n;
    return noErr;
  };
  return self;
}
// Raw samples through the relay: what A says goes out as bare RTP packets and is queued at B as it comes in.
// The first block plays at the first speaker tick after it arrives, and nothing ever moves after that.
+ (void)join:(Pipe *)mouth to:(Pipe *)ear sendFd:(int)out recvFd:(int)in port:(int)port {
  __block uint32_t ts = 0;
  ear->_w = 0;
  mouth->_deliver = ^OSStatus(AudioUnitRenderActionFlags *f, const AudioTimeStamp *t, NSInteger b, UInt32 n,
                              const AudioBufferList *buf, void *c, RTCAudioDeviceRenderRecordedDataBlock r) {
    uint8_t p[12 + 960] = {0x80, 111};
    *(uint16_t *)(p + 2) = htons(ts / 480);
    *(uint32_t *)(p + 4) = htonl(ts);
    memcpy(p + 12, buf->mBuffers[0].mData, n * 2);
    struct sockaddr_in a = {.sin_family = AF_INET, .sin_port = htons(port), .sin_addr.s_addr = htonl(INADDR_LOOPBACK)};
    if (ts) sendto(out, p, 12 + n * 2, 0, (struct sockaddr *)&a, sizeof a);
    else sendto(out, "hi", 2, 0, (struct sockaddr *)&a, sizeof a);  // tells the relay where we are
    ts += n;
    return noErr;
  };
  [NSThread detachNewThreadWithBlock:^{
    MakeRealtime(10000000);
    uint8_t p[2048];
    for (ssize_t n; (n = recv(in, p, sizeof p, 0)) > 0;)
      if (n > 12 && ntohl(*(uint32_t *)(p + 4)) >= kRate)  // the first second is this process still starting up
        [ear push:(int16_t *)(p + 12) count:(UInt32)(n - 12) / 2];
  }];
}
- (double)preferredInputSampleRate { return kRate; }
- (double)preferredOutputSampleRate { return kRate; }
- (NSTimeInterval)preferredInputIOBufferDuration { return 0.01; }
- (NSTimeInterval)preferredOutputIOBufferDuration { return 0.01; }
- (void)notifyAudioInputParametersChange {}
- (void)notifyAudioOutputParametersChange {}
- (void)notifyAudioInputInterrupted {}
- (void)notifyAudioOutputInterrupted {}
- (void)dispatchAsync:(dispatch_block_t)b { b(); }
- (void)dispatchSync:(dispatch_block_t)b { b(); }
@end

#pragma mark - peer

static NSString *Reroute(NSString *candidate, int relayPort);

@interface Peer : NSObject <RTCPeerConnectionDelegate>
@property(strong) NSString *side;  // a makes the offer
@property(strong) RTCPeerConnectionFactory *factory;
@property(strong) RTCPeerConnection *pc;
@property(strong) RTCAudioTrack *voice;
@property(strong) FakeDevice *dev;
@property(strong) dispatch_semaphore_t connected;
@property(weak) Peer *other;
@property int port;  // where the relay takes what the other side sends to this one. 0 with a TURN server
@property(strong) NSMutableArray<RTCIceCandidate *> *early;  // candidates that came before the description. nil after it
@end

// The credential for one side. `round` counts up when the call gets new ones. Without a pair of its own it is the common one.
static NSArray<RTCIceServer *> *TurnServers(NSString *side, int round) {
  NSDictionary<NSString *, NSString *> *env = NSProcessInfo.processInfo.environment;
  NSString *own = [NSString stringWithFormat:@"_%@%d", side.uppercaseString, round];
  NSString * (^get)(NSString *) = ^(NSString *k) { return env[[k stringByAppendingString:own]] ?: env[k]; };
  NSMutableArray *urls = [NSMutableArray new];
  for (NSString *u in [get(@"SOTTO_TURN_URLS") componentsSeparatedByString:@","])
    if ([u hasPrefix:@"turn"] &&
        ([Opt(@"urls", @"udp") isEqual:@"all"] || ([u hasPrefix:@"turn:"] && ![u containsString:@"transport=tcp"])))
      [urls addObject:u];
  if (!urls.count) { fprintf(stderr, "bench: no turn: address for UDP in SOTTO_TURN_URLS\n"); exit(2); }
  return @[ [[RTCIceServer alloc] initWithURLStrings:urls
                                            username:get(@"SOTTO_TURN_USERNAME")
                                          credential:get(@"SOTTO_TURN_CREDENTIAL")] ];
}

@implementation Peer
- (void)peerConnection:(RTCPeerConnection *)pc didChangeSignalingState:(RTCSignalingState)s {}
- (void)peerConnection:(RTCPeerConnection *)pc didAddStream:(RTCMediaStream *)s {}
- (void)peerConnection:(RTCPeerConnection *)pc didRemoveStream:(RTCMediaStream *)s {}
- (void)peerConnectionShouldNegotiate:(RTCPeerConnection *)pc {}
- (void)peerConnection:(RTCPeerConnection *)pc didChangeIceConnectionState:(RTCIceConnectionState)s {
  Event(_side, [@"ice " stringByAppendingString:@[ @"new", @"checking", @"connected", @"completed", @"failed",
                                                   @"disconnected", @"closed", @"count" ][s]]);
}
- (void)peerConnection:(RTCPeerConnection *)pc didChangeIceGatheringState:(RTCIceGatheringState)s {}
- (void)peerConnection:(RTCPeerConnection *)pc didChangeConnectionState:(RTCPeerConnectionState)s {
  Event(_side, @[ @"new", @"connecting", @"connected", @"disconnected", @"failed", @"closed" ][s]);
  if (s == RTCPeerConnectionStateConnected) dispatch_semaphore_signal(_connected);
  if (s == RTCPeerConnectionStateFailed && ![Opt(@"may_fail", @"0") boolValue]) {
    fprintf(stderr, "bench: peer connection failed\n");
    exit(3);
  }
}
- (void)peerConnection:(RTCPeerConnection *)pc didGenerateIceCandidate:(RTCIceCandidate *)c {
  Event(_side, @"candidate");
  Peer *other = _other;  // not from this thread: both sides would wait for each other
  dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{ [other take:c]; });
}
- (void)peerConnection:(RTCPeerConnection *)pc didRemoveIceCandidates:(NSArray<RTCIceCandidate *> *)c {}
- (void)peerConnection:(RTCPeerConnection *)pc didOpenDataChannel:(RTCDataChannel *)c {}

- (void)take:(RTCIceCandidate *)c {
  @synchronized(self) {
    if (_early) return [_early addObject:c];
  }
  NSString *sdp = Reroute(c.sdp, _other.port);
  if (!sdp) return;
  [_pc addIceCandidate:[[RTCIceCandidate alloc] initWithSdp:sdp sdpMLineIndex:c.sdpMLineIndex sdpMid:c.sdpMid]
      completionHandler:^(NSError *e) {
        if (e) { fprintf(stderr, "bench: candidate: %s\n", e.description.UTF8String); exit(2); }
      }];
}

- (void)takeEarly {
  NSArray *early;
  @synchronized(self) {
    early = _early;
    _early = nil;
  }
  for (RTCIceCandidate *c in early) [self take:c];
}

- (instancetype)initWithSide:(NSString *)side device:(FakeDevice *)dev port:(int)port apm:(NSString *)apm {
  self = [super init];
  _side = side;
  _dev = dev;
  _port = port;
  _early = [NSMutableArray new];
  _connected = dispatch_semaphore_create(0);
  _factory = [[RTCPeerConnectionFactory alloc] initWithEncoderFactory:nil decoderFactory:nil audioDevice:dev];
  RTCPeerConnectionFactoryOptions *o = [RTCPeerConnectionFactoryOptions new];
  o.ignoreVPNNetworkAdapter = YES;
  o.ignoreLoopbackNetworkAdapter = OverTurn();  // otherwise loopback only: nothing leaves this Mac
  o.ignoreWiFiNetworkAdapter = o.ignoreEthernetNetworkAdapter = o.ignoreCellularNetworkAdapter = !OverTurn();
  [_factory setOptions:o];

  RTCConfiguration *c = [RTCConfiguration new];
  c.tcpCandidatePolicy = RTCTcpCandidatePolicyDisabled;
  c.bundlePolicy = RTCBundlePolicyMaxBundle;
  if (OverTurn()) {
    c.iceServers = TurnServers(side, 1);
    c.iceTransportPolicy = RTCIceTransportPolicyRelay;
  }
  c.shouldPresumeWritableWhenFullyRelayed = [Opt(@"presume", @"0") boolValue];
  if (gArgs[@"check_ms"]) c.iceCheckIntervalStrongConnectivity = @([gArgs[@"check_ms"] intValue]);
  if (gArgs[@"maxpackets"]) c.audioJitterBufferMaxPackets = [gArgs[@"maxpackets"] intValue];
  c.audioJitterBufferFastAccelerate = [Opt(@"fastaccel", @"0") boolValue];
  RTCMediaConstraints *none = [[RTCMediaConstraints alloc] initWithMandatoryConstraints:nil
                                                                        optionalConstraints:nil];
  _pc = [_factory peerConnectionWithConfiguration:c constraints:none delegate:self];
  NSString * (^has)(NSString *) = ^(NSString *k) { return [apm containsString:k] ? @"true" : @"false"; };
  RTCAudioSource *src = [_factory
      audioSourceWithConstraints:[[RTCMediaConstraints alloc] initWithMandatoryConstraints:@{
        @"googEchoCancellation" : has(@"aec"), @"googAutoGainControl" : has(@"agc"),
        @"googNoiseSuppression" : has(@"ns"), @"googHighpassFilter" : has(@"hpf")
      } optionalConstraints:nil]];
  _voice = [_factory audioTrackWithSource:src trackId:@"voice"];
  [_pc addTrack:_voice streamIds:@[ @"s" ]];
  return self;
}
@end

static void Wait(dispatch_semaphore_t s, const char *what) {
  if (dispatch_semaphore_wait(s, dispatch_time(DISPATCH_TIME_NOW, 10 * NSEC_PER_SEC))) {
    fprintf(stderr, "bench: timed out: %s, after", what);
    @synchronized(gEvents) {
      for (NSDictionary *e in gEvents) fprintf(stderr, " %s %s,", [e[@"side"] UTF8String], [e[@"what"] UTF8String]);
    }
    fprintf(stderr, "\n");
    exit(2);
  }
}

// What one side tells the other, as production signaling would carry it: the relay's address in place of its own. Port 0
// leaves the addresses the TURN server gave. nil if the other side has no use for it.
static NSString *Reroute(NSString *candidate, int relayPort) {
  NSMutableArray *f = [[candidate componentsSeparatedByString:@" "] mutableCopy];
  if (relayPort ? ![f[2] isEqual:@"udp"] || ![f[4] isEqual:@"127.0.0.1"] : ![f[7] isEqual:@"relay"]) return nil;
  if (relayPort) f[5] = [NSString stringWithFormat:@"%d", relayPort];
  return [f componentsJoinedByString:@" "];
}

// And the codec settings the other side must send with.
static NSString *Rewrite(NSString *sdp) {
  NSMutableArray *out = [NSMutableArray new];
  NSString *opus = nil, *red = nil;
  NSArray *lines = [sdp componentsSeparatedByString:@"\r\n"];
  for (NSString *l in lines) {
    if ([l hasPrefix:@"a=rtpmap:"]) {
      NSString *pt = [[l substringFromIndex:9] componentsSeparatedByString:@" "][0];
      if ([l containsString:@" opus/48000"]) opus = pt;
      if ([l containsString:@" red/48000"]) red = pt;
    }
  }
  BOOL useRed = [Opt(@"red", @"0") boolValue];
  for (NSString *l in lines) {
    if ([l hasPrefix:@"m=audio"]) {
      NSMutableArray *f = [[l componentsSeparatedByString:@" "] mutableCopy];
      [f removeObject:red];
      [f removeObject:opus];
      [f insertObject:opus atIndex:3];
      [f insertObject:red atIndex:useRed ? 3 : 4];  // the sender uses the first one listed
      [out addObject:[f componentsJoinedByString:@" "]];
    } else if ([l hasPrefix:[NSString stringWithFormat:@"a=fmtp:%@ ", opus]]) {
      [out addObject:[NSString stringWithFormat:@"a=fmtp:%@ %@", opus, Opt(@"fmtp", @"minptime=10;useinbandfec=1")]];
      [out addObject:[@"a=ptime:" stringByAppendingString:Opt(@"ptime", @"20")]];
    } else if ([Opt(@"tcc", @"1") isEqual:@"0"] &&
               ([l containsString:@"transport-cc"] || [l containsString:@"transport-wide-cc"] ||
                [l containsString:@"abs-send-time"])) {
      continue;  // no bandwidth estimation for a fixed-rate voice call
    } else if (![l hasPrefix:@"a=ptime:"]) {
      [out addObject:l];
    }
  }
  return [out componentsJoinedByString:@"\r\n"];
}

static void SetDesc(RTCPeerConnection *pc, BOOL local, RTCSdpType type, NSString *sdp) {
  dispatch_semaphore_t s = dispatch_semaphore_create(0);
  void (^done)(NSError *) = ^(NSError *e) {
    if (e) { fprintf(stderr, "bench: sdp: %s\n%s\n", e.description.UTF8String, sdp.UTF8String); exit(2); }
    dispatch_semaphore_signal(s);
  };
  RTCSessionDescription *d = [[RTCSessionDescription alloc] initWithType:type sdp:sdp];
  local ? [pc setLocalDescription:d completionHandler:done] : [pc setRemoteDescription:d completionHandler:done];
  Wait(s, "set description");
}

static NSString *Create(RTCPeerConnection *pc, BOOL offer) {
  __block NSString *sdp;
  dispatch_semaphore_t s = dispatch_semaphore_create(0);
  void (^done)(RTCSessionDescription *, NSError *) = ^(RTCSessionDescription *d, NSError *e) {
    if (e) { fprintf(stderr, "bench: create: %s\n", e.description.UTF8String); exit(2); }
    sdp = d.sdp;
    dispatch_semaphore_signal(s);
  };
  RTCMediaConstraints *c = [[RTCMediaConstraints alloc] initWithMandatoryConstraints:nil optionalConstraints:nil];
  offer ? [pc offerForConstraints:c completionHandler:done] : [pc answerForConstraints:c completionHandler:done];
  Wait(s, "create description");
  return sdp;
}

// One round of offer and answer. Addresses follow on their own as each side gets them, as between two phones.
static void Negotiate(Peer *a, Peer *b) {
  NSString *offer = Create(a.pc, YES);
  SetDesc(a.pc, YES, RTCSdpTypeOffer, offer);
  Event(@"a", @"offer");
  SetDesc(b.pc, NO, RTCSdpTypeOffer, Rewrite(offer));
  [b takeEarly];
  NSString *answer = Create(b.pc, NO);
  SetDesc(b.pc, YES, RTCSdpTypeAnswer, answer);
  Event(@"b", @"answer");
  SetDesc(a.pc, NO, RTCSdpTypeAnswer, Rewrite(answer));
  [a takeEarly];
}

// New credentials for a call that goes on.
static void Restart(Peer *a, Peer *b) {
  for (Peer *p in @[ a, b ]) {
    p.early = [NSMutableArray new];
    RTCConfiguration *c = p.pc.configuration;
    c.iceServers = TurnServers(p.side, 2);
    if (![p.pc setConfiguration:c]) { fprintf(stderr, "bench: new credentials refused\n"); exit(2); }
  }
  [a.pc restartIce];
  Negotiate(a, b);
}

// Runs at a moment of the call that an option names, in s.
static void At(NSString *option, dispatch_block_t what) {
  double s = [Opt(option, @"0") doubleValue];
  if (s <= 0) return;
  [NSThread detachNewThreadWithBlock:^{
    MakeRealtime(10000000);
    WaitUntilNs(gT0 + (uint64_t)(s * 1e9));
    what();
  }];
}

static NSDictionary *Stats(RTCPeerConnection *pc) {
  __block NSMutableDictionary *m = [NSMutableDictionary new];
  dispatch_semaphore_t s = dispatch_semaphore_create(0);
  [pc statisticsWithCompletionHandler:^(RTCStatisticsReport *r) {
    for (RTCStatistics *st in r.statistics.allValues)
      if ([@[ @"inbound-rtp", @"outbound-rtp", @"remote-outbound-rtp" ] containsObject:st.type]) {
        NSMutableDictionary *v = [st.values mutableCopy];
        v[@"atMs"] = @(st.timestamp_us / 1000);
        m[st.type] = v;
      }
    dispatch_semaphore_signal(s);
  }];
  Wait(s, "stats");
  return m;
}

// What the jitter buffer holds right now, decoded sound included, ms. Only the old statistics still tell.
static NSNumber *BufferNow(RTCPeerConnection *pc) {
  __block NSNumber *ms = @(-1);
  dispatch_semaphore_t s = dispatch_semaphore_create(0);
  [pc statsForTrack:nil statsOutputLevel:RTCStatsOutputLevelStandard
      completionHandler:^(NSArray<RTCLegacyStatsReport *> *reports) {
        for (RTCLegacyStatsReport *r in reports)
          if (r.values[@"googJitterBufferMs"]) ms = @(r.values[@"googJitterBufferMs"].intValue);
        dispatch_semaphore_signal(s);
      }];
  Wait(s, "old stats");
  return ms;
}

static NSDictionary *TickInfo(TickStats t) {
  return @{@"ticks" : @(t.ticks), @"first" : @(t.firstTick), @"maxLateMs" : @(t.maxLateNs / 1e6)};
}

int main(int argc, char **argv) {
  @autoreleasepool {
    NSMutableDictionary *a = [NSMutableDictionary new];
    for (int i = 1; i < argc; i++) {
      NSString *s = @(argv[i]);
      NSRange r = [s rangeOfString:@"="];
      if (r.location == NSNotFound) { fprintf(stderr, "bench: want key=value, got %s\n", argv[i]); return 2; }
      a[[s substringToIndex:r.location]] = [s substringFromIndex:r.location + 1];
    }
    gArgs = a;
    gEvents = [NSMutableArray new];
    NSString *outDir = Opt(@"out", @"out/one");
    gSeconds = [Opt(@"seconds", @"20") doubleValue];
    int io = [Opt(@"io", @"480") intValue];
    uint64_t phase = [Opt(@"phase_ms", @"0") doubleValue] * 1e6;

    NSData *wav = [NSData dataWithContentsOfFile:Opt(@"wav", @"signal/speech.s16")];
    if (wav.length < 2) { fprintf(stderr, "bench: no signal file\n"); return 2; }
    gWav = (int16_t *)wav.bytes;
    gWavLen = wav.length / 2;
    // Any level turns the whole log on, even "none". Never with a TURN server: its address is in there.
    if (gArgs[@"log"] && !OverTurn()) RTCSetMinDebugLogLevel(RTCLoggingSeverityInfo);
    NSArray *t = [Opt(@"trials", @"") componentsSeparatedByString:@"/"];  // name/value/name/value/
    NSMutableDictionary *trials = [NSMutableDictionary new];
    for (NSUInteger i = 0; i + 1 < t.count; i += 2) trials[t[i]] = t[i + 1];
    if (trials.count) RTCInitFieldTrialDictionary(trials);

    gT0 = NowNs() + 20000000;
    // The two directions get phases half a period apart, so one run already covers two points of the phase circle.
    FakeDevice *da = [[FakeDevice alloc] initWithIo:io], *db = [[FakeDevice alloc] initWithIo:io];
    db.srcOffset = gWavLen / 2;
    db.mute = [Opt(@"mute_b", @"0") boolValue];
    db.playPhaseNs = phase % 10000000;
    da.playPhaseNs = (phase + 5000000) % 10000000;
    da.playPpm = db.playPpm = [Opt(@"play_ppm", @"0") doubleValue];

    NSMutableArray *stats = [NSMutableArray new], *buffers = [NSMutableArray new];
    Pipe *ab = nil, *ba = nil;
    Peer *pa = nil, *pb = nil;
    double connectedAt = 0;
    if (gArgs[@"direct"]) {
      // Without ports each device talks to its own pipe, so the voice of A is heard by A.
      int64_t n = [gArgs[@"direct"] longLongValue];
      ab = [[Pipe alloc] initWithPrefill:n];
      ba = [[Pipe alloc] initWithPrefill:n];
      if (gArgs[@"port_a"]) {
        int fa = socket(AF_INET, SOCK_DGRAM, 0), fb = socket(AF_INET, SOCK_DGRAM, 0);
        struct sockaddr_in any = {.sin_family = AF_INET, .sin_addr.s_addr = htonl(INADDR_LOOPBACK)};
        bind(fa, (struct sockaddr *)&any, sizeof any);
        bind(fb, (struct sockaddr *)&any, sizeof any);
        [Pipe join:ab to:ba sendFd:fa recvFd:fb port:[gArgs[@"port_a"] intValue]];
        [Pipe join:ba to:ab sendFd:fb recvFd:fa port:[gArgs[@"port_b"] intValue]];
      }
      [da initializeWithDelegate:ab];
      [db initializeWithDelegate:ba];
      [da startRecording]; [da startPlayout]; [db startRecording]; [db startPlayout];
    } else {
      NSString *apm = Opt(@"apm", @"");  // WebRTC's software processing, any of aec,ns,agc,hpf
      if ([Opt(@"boost", @"1") boolValue])
        [NSThread detachNewThreadWithBlock:^{  // dispatch queues keep taking fresh threads, so keep at it
          for (; !gStop; usleep(50000)) BoostAllThreads();
        }];
      LongerLine([Opt(@"longer", @"0") doubleValue]);
      Event(@"", @"begin");
      // A sends to port_a to reach B.
      pa = [[Peer alloc] initWithSide:@"a" device:da port:[Opt(@"port_b", @"0") intValue] apm:apm];
      pb = [[Peer alloc] initWithSide:@"b" device:db port:[Opt(@"port_a", @"0") intValue] apm:apm];
      pa.other = pb;
      pb.other = pa;
      Negotiate(pa, pb);
      Wait(pa.connected, "connect A");
      Wait(pb.connected, "connect B");
      connectedAt = NowNs() > gT0 ? (NowNs() - gT0) / 1e9 : 0;  // the call can stand before the grids start
      At(@"mute_at", ^{ pa.voice.isEnabled = pb.voice.isEnabled = NO; });
      At(@"speak_at", ^{
        Event(@"", @"speak");
        pa.voice.isEnabled = pb.voice.isEnabled = YES;
      });
      At(@"restart_at", ^{
        Event(@"", @"restart");
        if ([Opt(@"cut", @"0") boolValue]) CutLine();
        Restart(pa, pb);
      });
    }
    // Every 97 ms, so that the looks spread evenly over the 10 ms tick of the speaker.
    for (int n = 1; n * 0.097 < gSeconds; n++) {
      WaitUntilNs(gT0 + n * 97000000ull);
      if (!pa) continue;
      [buffers addObject:@{@"t" : @(n * 0.097), @"a" : BufferNow(pa.pc), @"b" : BufferNow(pb.pc)}];
      if (n % 10 == 0) [stats addObject:@{@"t" : @(n * 0.097), @"a" : Stats(pa.pc), @"b" : Stats(pb.pc)}];
      if (pa.pc.connectionState == RTCPeerConnectionStateFailed && pb.pc.connectionState == RTCPeerConnectionStateFailed)
        gSeconds = n * 0.097;  // both have given up, nothing more will come
    }
    WaitUntilNs(gT0 + (uint64_t)(gSeconds * 1e9));
    gStop = true;
    usleep(50000);

    NSArray *events;
    @synchronized(gEvents) { events = [gEvents copy]; }
    NSDictionary *meta = @{
      @"t0" : @(gT0), @"io" : @(io), @"connectedAt" : @(connectedAt), @"seconds" : @(gSeconds), @"stats" : stats,
      @"buffers" : buffers, @"events" : events,
      @"a" : @{@"srcOffset" : @(da.srcOffset), @"capPhaseNs" : @(da.capPhaseNs), @"playPhaseNs" : @(da.playPhaseNs),
               @"cap" : TickInfo(da.cap), @"play" : TickInfo(da.play)},
      @"b" : @{@"srcOffset" : @(db.srcOffset), @"capPhaseNs" : @(db.capPhaseNs), @"playPhaseNs" : @(db.playPhaseNs),
               @"cap" : TickInfo(db.cap), @"play" : TickInfo(db.play)},
      @"playPpm" : @(da.playPpm)
    };
    [[NSFileManager defaultManager] createDirectoryAtPath:outDir withIntermediateDirectories:YES attributes:nil error:nil];
    [[NSJSONSerialization dataWithJSONObject:meta options:NSJSONWritingSortedKeys error:nil]
        writeToFile:[outDir stringByAppendingPathComponent:@"meta.json"] atomically:YES];
    if (pa && OverTurn()) SavePackets([outDir stringByAppendingPathComponent:@"packets.bin"].fileSystemRepresentation);
    int64_t n = (int64_t)(gSeconds * kRate);
    for (NSArray *p in @[ @[ da, @"a" ], @[ db, @"b" ] ])
      [[NSData dataWithBytesNoCopy:((FakeDevice *)p[0]).rec length:n * 2 freeWhenDone:NO]
          writeToFile:[outDir stringByAppendingPathComponent:[NSString stringWithFormat:@"heard_by_%@.s16", p[1]]]
           atomically:NO];
    fflush(stdout);
    _exit(0);  // tearing WebRTC down costs time and proves nothing here
  }
}
