import AVFoundation
import Foundation
import Observation
import os
@preconcurrency import WebRTC

public nonisolated struct SottoIceServer: Decodable, Equatable, Sendable {
    public var urls: [String]
    public var username: String
    public var credential: String
}

/// One voice call, through relays only. Make a new one to call again. Letting go of it hangs up.
///
/// `state`, `isMuted`, `isSpeakerOn`, `connect` and `reading` are its state. Read them, and a SwiftUI view that does
/// follows them. Other code follows one with `values(of:)`. Only the call changes them: ask it with its functions
@Observable
public final class SottoCall: NSObject {
    public nonisolated enum State: Equatable, Sendable {
        case waiting
        case connecting
        case connected
        case ended(Ending)
    }

    public nonisolated enum Ending: Equatable, Sendable { case hungUp, peerLeft, failed }

    public nonisolated static var version: String {
        Bundle(for: RTCPeerConnection.self).object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "?"
    }

    public private(set) var state: State = .waiting
    public private(set) var isMuted = false
    /// Whether the call's sound is set to the loudspeaker. Goes off by itself when iOS takes the loudspeaker away, as it
    /// does when earphones go in or out, and stays off when iOS refuses it
    public private(set) var isSpeakerOn = false
    /// Fills up while the call connects. All of it is there at the second reading
    public private(set) var connect = SottoConnect()
    /// The newest one. A new one comes once a second while connected
    public private(set) var reading: SottoReading?
    /// Whether this phone makes the offer
    public var offers: Bool { handshake.offers }

    private static let logger = Logger(subsystem: "SottoKit", category: "SottoCall")
    private static let connectTimeout: Duration = .seconds(20)

    private let iceServers: [SottoIceServer]
    private let isSilent: Bool
    private let send: (SottoSignal) -> Void
    private var handshake = Handshake(me: UUID().uuidString.lowercased())
    private var factory: RTCPeerConnectionFactory?
    private var connection: RTCPeerConnection?
    private var microphone: RTCAudioTrack?
    /// WebRTC reports the first packet only to the newest object for a receiver, and only while that lives
    private var receiver: RTCRtpReceiver?
    /// The same moment on two clocks. getStats uses the wall clock
    private var began: (clock: ContinuousClock.Instant, wall: Date)?
    private var relayPing: RelayPing?
    private var ticks: Task<Void, Never>?
    private var deadline: Task<Void, Never>?
    private var borrowed: (category: AVAudioSession.Category, mode: AVAudioSession.Mode, options: AVAudioSession.CategoryOptions)?
    /// Whether iOS was last asked for the loudspeaker
    private var hasSpeaker = false
    /// Asks iOS. The simulator never says no, so a test puts its own here
    @ObservationIgnored var overrideOutput: (AVAudioSession.PortOverride) throws -> Void = { port in
        let session = RTCAudioSession.sharedInstance()
        session.lockForConfiguration()
        defer { session.unlockForConfiguration() }
        try session.overrideOutputAudioPort(port)
    }

    /// With `isSilent` the call sends silence and plays nothing. The simulator uses the microphone and speaker of the Mac
    public init(iceServers: [SottoIceServer], isSilent: Bool, send: @escaping (SottoSignal) -> Void) {
        self.iceServers = iceServers
        self.isSilent = isSilent
        self.send = send
    }

    /// On the main actor, whichever thread lets go last: WebRTC must not be closed from one of its own
    isolated deinit {
        end(.hungUp)
    }

    /// The value now, and again each time it changes, until the call has ended or is let go. One who reads slowly gets
    /// the newest only. For code that is not a SwiftUI view. From iOS 26 on, `Observations` of Swift does the same
    public func values<Value: Equatable & Sendable>(of path: KeyPath<SottoCall, Value>) -> AsyncStream<Value> {
        let (values, continuation) = AsyncStream.makeStream(of: Value.self, bufferingPolicy: .bufferingNewest(1))
        Follower(of: self, into: continuation) { $0[keyPath: path] }.step()
        return values
    }

    public func setMuted(_ isMuted: Bool) {
        self.isMuted = isMuted
        applyMute()
    }

    /// Before the call has sound this is kept, and used when it has
    public func setSpeakerOn(_ isSpeakerOn: Bool) {
        self.isSpeakerOn = isSpeakerOn
        applySpeaker()
    }

    /// Borrows the audio session. Call it before the first signal goes out or comes in
    public func prepare() async throws {
        let sound = RTCAudioSessionConfiguration.webRTC()
        sound.ioBufferDuration = 0.0025
        RTCAudioSessionConfiguration.setWebRTC(sound)

        let session = AVAudioSession.sharedInstance()
        borrowed = (session.category, session.mode, session.categoryOptions)
        let asked = ContinuousClock.now
        try session.setCategory(.playAndRecord, mode: .voiceChat, options: sound.categoryOptions)
        connect.setCategory = (ContinuousClock.now - asked) / .milliseconds(1)
        #if targetEnvironment(simulator)
        // Without the pause iOS can wait for itself and stop the app after 9 s. See "Limits" in webrtc/README.md
        try await Task.sleep(for: .seconds(1))
        #endif
    }

    /// Call it each time the signalling connection opens
    public func greet() {
        guard handshake.peer == nil else { return }
        send(SottoSignal(from: handshake.me, type: .hello))
    }

    /// Takes one signal at a time. Wait until it returns before you pass the next one
    public func receive(_ signal: SottoSignal) async {
        for step in handshake.receive(signal) {
            if case .ended = state { return }
            do {
                try await perform(step)
            } catch {
                Self.logger.error("\(String(describing: signal.type)) failed: \(error)")
                end(.failed)
            }
        }
    }

    public func hangUp() {
        end(.hungUp)
    }

    private func perform(_ step: Handshake.Step) async throws {
        switch step {
        case .greet:
            becomeConnecting()
            reply(.hello)
        case .offer:
            becomeConnecting()
            let connection = try makeConnection()
            let offer = try await connection.offer(for: Self.noConstraints)
            try await connection.setLocalDescription(offer)
            reach(.localDescription)
            reply(.offer, sdp: offer.sdp)
        case .accept(let offer):
            becomeConnecting()
            let connection = try makeConnection()
            try await connection.setRemoteDescription(RTCSessionDescription(type: .offer, sdp: LowDelay.rewrite(offer)))
            reach(.remoteDescription)
            let answer = try await connection.answer(for: Self.noConstraints)
            reach(.soundAsked)
            try await connection.setLocalDescription(answer)
            reach(.localDescription)
            reply(.answer, sdp: answer.sdp)
        case .complete(let answer):
            reach(.soundAsked)
            try await connection?.setRemoteDescription(RTCSessionDescription(type: .answer, sdp: LowDelay.rewrite(answer)))
            reach(.remoteDescription)
        case .add(let candidate):
            try await connection?.add(
                RTCIceCandidate(sdp: candidate.sdp ?? "", sdpMLineIndex: candidate.line ?? 0, sdpMid: candidate.mid)
            )
        case .end:
            end(.peerLeft)
        }
    }

    private static var noConstraints: RTCMediaConstraints {
        RTCMediaConstraints(mandatoryConstraints: nil, optionalConstraints: nil)
    }

    private func reply(_ type: SottoSignal.Kind, sdp: String? = nil, mid: String? = nil, line: Int32? = nil) {
        send(SottoSignal(from: handshake.me, to: handshake.peer, type: type, sdp: sdp, mid: mid, line: line))
    }

    private func becomeConnecting() {
        guard state == .waiting else { return }
        began = (.now, .now)
        state = .connecting
        deadline = Task { [weak self] in
            try? await Task.sleep(for: Self.connectTimeout)
            guard !Task.isCancelled else { return }
            self?.end(.failed)
        }
    }

    /// For all threads of WebRTC. Takes the time before it waits for the main actor
    private nonisolated func reach(_ step: SottoConnect.Step) {
        let now = ContinuousClock.now
        Task { @MainActor in
            guard let began else { return }
            connect.reach(step, at: (now - began.clock) / .milliseconds(1))
        }
    }

    private func makeConnection() throws -> RTCPeerConnection {
        let factory = RTCPeerConnectionFactory()
        let configuration = RTCConfiguration()
        configuration.sdpSemantics = .unifiedPlan
        configuration.iceTransportPolicy = .relay
        // The keys do not wait for the checks, two trips less. See "One setting helps" in bench/results/relay-facts.md
        configuration.shouldPresumeWritableWhenFullyRelayed = true
        configuration.iceServers = iceServers.map {
            RTCIceServer(urlStrings: $0.urls, username: $0.username, credential: $0.credential)
        }
        guard let connection = factory.peerConnection(with: configuration, constraints: Self.noConstraints, delegate: self)
        else { throw CocoaError(.featureUnsupported) }

        let microphone = factory.audioTrack(withTrackId: "microphone")
        self.microphone = microphone
        applyMute()
        connection.add(microphone, streamIds: ["sotto"])
        connection.transceivers.forEach { silenceIfNeeded($0.receiver) }

        RTCAudioSession.sharedInstance().add(self)
        self.factory = factory
        self.connection = connection
        relayPing = iceServers.first?.urls.first.flatMap(RelayPing.init)
        return connection
    }

    private func applyMute() {
        microphone?.isEnabled = !(isMuted || isSilent)
    }

    private nonisolated func silenceIfNeeded(_ receiver: RTCRtpReceiver) {
        guard isSilent else { return }
        (receiver.track as? RTCAudioTrack)?.source.volume = 0
    }

    private func applySpeaker() {
        guard connection != nil else { return }
        do {
            try overrideOutput(isSpeakerOn ? .speaker : .none)
            hasSpeaker = isSpeakerOn
        } catch {
            Self.logger.error("could not switch the speaker: \(error)")
            isSpeakerOn = hasSpeaker
        }
    }

    /// iOS keeps the loudspeaker only until the route changes. Other changes, as when the call starts, are WebRTC's own
    nonisolated static func lostSpeaker(_ reason: AVAudioSession.RouteChangeReason, outputs: [AVAudioSession.Port]) -> Bool {
        (reason == .newDeviceAvailable || reason == .oldDeviceUnavailable) && !outputs.contains(.builtInSpeaker)
    }

    private func routeChanged(_ reason: AVAudioSession.RouteChangeReason) {
        let outputs = AVAudioSession.sharedInstance().currentRoute.outputs.map(\.portType)
        guard hasSpeaker, Self.lostSpeaker(reason, outputs: outputs) else { return }
        setSpeakerOn(false)
    }

    private func connectionChanged() {
        switch connection?.connectionState {
        case .connected:
            deadline?.cancel()
            state = .connected
            if isSpeakerOn { applySpeaker() }
            if ticks == nil { startTicks() }
        case .disconnected:
            state = .connecting
        case .failed:
            end(.failed)
        default:
            break
        }
    }

    private func startTicks() {
        ticks = Task { [weak self] in
            while !Task.isCancelled {
                await self?.tick()
                try? await Task.sleep(for: .seconds(1))
            }
        }
    }

    private func readStats() async -> SottoReading? {
        guard let connection, let began else { return nil }
        let report = await connection.statistics()
        let reading = SottoReading(stats: report.statistics.mapValues { ($0.type, $0.values) })
        connect.reach(reading, at: report.timestamp_us / 1000 - began.wall.timeIntervalSince1970 * 1000)
        return reading
    }

    private func tick() async {
        guard var reading = await readStats(), !Task.isCancelled else { return }
        reading.relayRoundTrip = relayPing?.next()
        reading.sound = SottoReading.Sound(AVAudioSession.sharedInstance())
        self.reading = reading
    }

    fileprivate var hasEnded: Bool {
        if case .ended = state { true } else { false }
    }

    private func end(_ ending: Ending) {
        if hasEnded { return }
        if ending != .peerLeft, handshake.peer != nil { reply(.bye) }
        ticks?.cancel()
        deadline?.cancel()
        connection?.close()
        RTCAudioSession.sharedInstance().remove(self)
        connection = nil
        microphone = nil
        receiver = nil
        factory = nil
        relayPing = nil
        returnAudioSession()
        state = .ended(ending)
    }

    /// WebRTC turns the session off. This only puts back the category that it had before
    private func returnAudioSession() {
        guard let borrowed else { return }
        self.borrowed = nil
        do {
            try AVAudioSession.sharedInstance().setCategory(borrowed.category, mode: borrowed.mode, options: borrowed.options)
        } catch {
            Self.logger.error("could not give the audio session back: \(error)")
        }
        Self.logger.info("gave the audio session back: \(borrowed.category.rawValue), active=\(RTCAudioSession.sharedInstance().isActive)")
    }
}

/// Passes one value of a call on each time it changes. The call holds it until the next change, and no longer than itself
private final class Follower<Value: Equatable & Sendable> {
    private weak var call: SottoCall?
    private let continuation: AsyncStream<Value>.Continuation
    private let read: (SottoCall) -> Value
    private var last: Value?

    init(of call: SottoCall, into continuation: AsyncStream<Value>.Continuation, read: @escaping (SottoCall) -> Value) {
        self.call = call
        self.continuation = continuation
        self.read = read
    }

    func step() {
        guard let call else { return continuation.finish() }
        let (value, hasEnded) = withObservationTracking {
            (read(call), call.hasEnded)
        } onChange: { [self] in
            Task { @MainActor in step() }
        }
        if value != last {
            last = value
            continuation.yield(value)
        }
        if hasEnded { continuation.finish() }
    }
}

extension SottoCall: RTCPeerConnectionDelegate {
    public nonisolated func peerConnection(_ peerConnection: RTCPeerConnection, didChange newState: RTCPeerConnectionState) {
        if newState == .connected { reach(.dtlsConnected) }
        Task { @MainActor in connectionChanged() }
    }

    /// Not the one without "standardized": that says connected only after DTLS
    public nonisolated func peerConnection(
        _ peerConnection: RTCPeerConnection, didChangeStandardizedIceConnectionState newState: RTCIceConnectionState
    ) {
        if newState == .connected { reach(.iceConnected) }
    }

    public nonisolated func peerConnection(_ peerConnection: RTCPeerConnection, didGenerate candidate: RTCIceCandidate) {
        reach(.relayCandidate)
        let (sdp, mid, line) = (candidate.sdp, candidate.sdpMid, candidate.sdpMLineIndex)
        Task { @MainActor in reply(.candidate, sdp: sdp, mid: mid, line: line) }
    }

    public nonisolated func peerConnection(
        _ peerConnection: RTCPeerConnection, didAdd rtpReceiver: RTCRtpReceiver, streams mediaStreams: [RTCMediaStream]
    ) {
        silenceIfNeeded(rtpReceiver)
        rtpReceiver.delegate = self
        Task { @MainActor in receiver = rtpReceiver }
    }

    public nonisolated func peerConnection(_ peerConnection: RTCPeerConnection, didChange stateChanged: RTCSignalingState) {}
    public nonisolated func peerConnection(_ peerConnection: RTCPeerConnection, didAdd stream: RTCMediaStream) {}
    public nonisolated func peerConnection(_ peerConnection: RTCPeerConnection, didRemove stream: RTCMediaStream) {}
    public nonisolated func peerConnectionShouldNegotiate(_ peerConnection: RTCPeerConnection) {}
    public nonisolated func peerConnection(_ peerConnection: RTCPeerConnection, didChange newState: RTCIceConnectionState) {}
    public nonisolated func peerConnection(_ peerConnection: RTCPeerConnection, didChange newState: RTCIceGatheringState) {}
    public nonisolated func peerConnection(_ peerConnection: RTCPeerConnection, didRemove candidates: [RTCIceCandidate]) {}
    public nonisolated func peerConnection(_ peerConnection: RTCPeerConnection, didOpen dataChannel: RTCDataChannel) {}
}

extension SottoCall: RTCRtpReceiverDelegate {
    public nonisolated func rtpReceiver(_ rtpReceiver: RTCRtpReceiver, didReceiveFirstPacketFor mediaType: RTCRtpMediaType) {
        reach(.firstPacket)
        Task { @MainActor in
            // Long enough for the first sound to be played
            try? await Task.sleep(for: .milliseconds(100))
            _ = await readStats()
        }
    }
}

extension SottoCall: RTCAudioSessionDelegate {
    public nonisolated func audioSessionDidStartPlayOrRecord(_ session: RTCAudioSession) {
        reach(.sessionAsked)
    }

    public nonisolated func audioSession(_ audioSession: RTCAudioSession, didSetActive active: Bool) {
        if active { reach(.sessionActive) }
    }

    public nonisolated func audioSessionDidChangeRoute(
        _ session: RTCAudioSession, reason: AVAudioSession.RouteChangeReason, previousRoute: AVAudioSessionRouteDescription
    ) {
        Task { @MainActor in routeChanged(reason) }
    }
}
