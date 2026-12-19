import AVFoundation

/// Totals since the call started, and current values. Taken once a second
public nonisolated struct SottoReading: Equatable, Sendable {
    public var packetsReceived = 0
    public var packetsLost = 0
    public var packetsSent = 0
    /// Current, in seconds. To the other phone and back, through the relay
    public var peerRoundTrip: Double?
    /// Current, in seconds. Only to the relay and back
    public var relayRoundTrip: Double?
    /// Both ends of the chosen path. "relay-relay" if only relays are used
    public var path: String?
    public var sound = Sound()

    var jitterBufferDelay = 0.0
    var jitterBufferEmitted = 0.0
    var samplesReceived = 0.0
    var samplesConcealed = 0.0
    var samplesConcealedSilently = 0.0
    /// In seconds
    var microphoneDuration = 0.0

    /// What iOS really gave. It can differ from what was asked for
    public struct Sound: Equatable, Sendable {
        public var ioBufferDuration = 0.0
        public var sampleRate = 0.0
        public var inputLatency = 0.0
        public var outputLatency = 0.0
        public var route = ""
    }

    /// What happened between two readings
    public struct Interval: Equatable, Sendable {
        public var jitterBufferDelay: Double?
        /// Share of the received sound that was made up, because the real one was late or lost (0...1)
        public var madeUp: Double?
        public var packetsReceived: Int
        public var packetsLost: Int
        public var packetsSent: Int

        public init(jitterBufferDelay: Double?, madeUp: Double?, packetsReceived: Int, packetsLost: Int, packetsSent: Int) {
            self.jitterBufferDelay = jitterBufferDelay
            self.madeUp = madeUp
            self.packetsReceived = packetsReceived
            self.packetsLost = packetsLost
            self.packetsSent = packetsSent
        }
    }

    public func since(_ earlier: SottoReading) -> Interval {
        let emitted = jitterBufferEmitted - earlier.jitterBufferEmitted
        let samples = samplesReceived - earlier.samplesReceived
        let concealed = (samplesConcealed - samplesConcealedSilently)
            - (earlier.samplesConcealed - earlier.samplesConcealedSilently)
        return Interval(
            jitterBufferDelay: emitted > 0 ? (jitterBufferDelay - earlier.jitterBufferDelay) / emitted : nil,
            madeUp: samples > 0 ? concealed / samples : nil,
            packetsReceived: packetsReceived - earlier.packetsReceived,
            packetsLost: packetsLost - earlier.packetsLost,
            packetsSent: packetsSent - earlier.packetsSent
        )
    }

    public init() {}

    /// `stats` holds the entries of getStats by their id
    init(stats: [String: (type: String, values: [String: NSObject])]) {
        func number(_ values: [String: NSObject]?, _ key: String) -> Double? { (values?[key] as? NSNumber)?.doubleValue }
        func first(_ type: String) -> [String: NSObject]? { stats.values.first { $0.type == type }?.values }
        func linked(_ values: [String: NSObject]?, _ key: String) -> [String: NSObject]? {
            (values?[key] as? String).flatMap { stats[$0]?.values }
        }

        let inbound = first("inbound-rtp")
        packetsReceived = Int(number(inbound, "packetsReceived") ?? 0)
        packetsLost = Int(number(inbound, "packetsLost") ?? 0)
        jitterBufferDelay = number(inbound, "jitterBufferDelay") ?? 0
        jitterBufferEmitted = number(inbound, "jitterBufferEmittedCount") ?? 0
        samplesReceived = number(inbound, "totalSamplesReceived") ?? 0
        samplesConcealed = number(inbound, "concealedSamples") ?? 0
        samplesConcealedSilently = number(inbound, "silentConcealedSamples") ?? 0
        packetsSent = Int(number(first("outbound-rtp"), "packetsSent") ?? 0)
        microphoneDuration = number(first("media-source"), "totalSamplesDuration") ?? 0

        let pair = linked(first("transport"), "selectedCandidatePairId")
        peerRoundTrip = number(pair, "currentRoundTripTime")
        let ends = ["localCandidateId", "remoteCandidateId"].compactMap { linked(pair, $0)?["candidateType"] as? String }
        path = ends.isEmpty ? nil : ends.joined(separator: "-")
    }
}

nonisolated extension SottoReading.Sound {
    init(_ session: AVAudioSession) {
        ioBufferDuration = session.ioBufferDuration
        sampleRate = session.sampleRate
        inputLatency = session.inputLatency
        outputLatency = session.outputLatency
        route = session.currentRoute.outputs.map(\.portType.rawValue).joined(separator: "+")
    }
}
