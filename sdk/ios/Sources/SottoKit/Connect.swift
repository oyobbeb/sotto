/// How long one connect took, step by step. Every time is in ms since the first signal of the other phone came in. That is
/// when both phones are there and the work starts, so waiting for the other phone is not in it
public nonisolated struct SottoConnect: Equatable, Sendable {
    /// The raw values are names for a log
    public enum Step: String, CaseIterable, Sendable {
        /// WebRTC has taken this phone's description
        case localDescription = "local_description"
        /// WebRTC has taken the other phone's description
        case remoteDescription = "remote_description"
        /// WebRTC gets the second of the two descriptions. It opens the sound device before it returns from that
        case soundAsked = "sound_asked"
        /// `audioSessionDidStartPlayOrRecord`: the audio unit is made, the audio session is next
        case sessionAsked = "session_asked"
        /// `audioSession(_:didSetActive:)`: iOS has turned the audio session on
        case sessionActive = "session_active"
        /// The audio unit runs and asked for its first block of sound
        case speakerRunning = "speaker_running"
        /// The first address at the relay
        case relayCandidate = "relay_candidate"
        case iceConnected = "ice_connected"
        case dtlsConnected = "dtls_connected"
        /// The first block of the microphone went to the encoder. WebRTC drops all blocks until DTLS is connected
        case microphoneRunning = "microphone_running"
        case firstPacket = "first_packet"
        /// The first received sound went to the audio unit. `outputLatency` later it can be heard
        case firstSound = "first_sound"
    }

    public private(set) var times: [Step: Double] = [:]
    /// How long `prepare` waited for `setCategory`. This is before the first signal, so it is in none of the times
    public var setCategory: Double?

    /// How long this phone took to start its microphone and speaker, without `setCategory`
    public var soundStart: Double? {
        guard let asked = times[.soundAsked], let running = times[.speakerRunning] else { return nil }
        return running - asked
    }

    public init(times: [Step: Double] = [:], setCategory: Double? = nil) {
        self.times = times
        self.setCategory = setCategory
    }

    /// Only the first time counts
    mutating func reach(_ step: Step, at time: Double) {
        if times[step] == nil { times[step] = time }
    }

    /// WebRTC has no event for the first block of sound, but getStats counts what has gone through. So the first one was that
    /// long before the report. `time` is when WebRTC made the report.
    ///
    /// Good to about 10 ms, and rather too early: the counts are a little younger than the report's time, and the player decodes
    /// whole packets. It also plays up to 1% faster or slower, so an early report is better
    mutating func reach(_ reading: SottoReading, at time: Double) {
        let samplesPerMillisecond = 48.0
        let lengths: [(Step, Double)] = [
            (.speakerRunning, reading.samplesReceived / samplesPerMillisecond),
            (.microphoneRunning, reading.microphoneDuration * 1000),
            (.firstSound, (reading.jitterBufferEmitted + reading.samplesConcealed) / samplesPerMillisecond),
        ]
        for (step, length) in lengths where length > 0 { reach(step, at: time - length) }
    }
}
