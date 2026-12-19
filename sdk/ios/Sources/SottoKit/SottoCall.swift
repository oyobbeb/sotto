import AVFoundation
import Foundation
import os
@preconcurrency import WebRTC

public nonisolated struct SottoIceServer: Decodable, Equatable, Sendable {
    public var urls: [String]
    public var username: String
    public var credential: String
}

/// One voice call, through relays only. Make a new one to call again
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

    public private(set) var state: State = .waiting {
        didSet { if state != oldValue { onState(state) } }
    }
    /// Whether this phone makes the offer
    public var offers: Bool { handshake.offers }
    public var isMuted = false {
        didSet { applyMute() }
    }
    public var isSpeakerOn = false {
        didSet { applySpeaker() }
    }
    public var onState: (State) -> Void = { _ in }
    /// Once a second while connected
    public var onReading: (SottoReading) -> Void = { _ in }

    private static let logger = Logger(subsystem: "SottoKit", category: "SottoCall")
    private static let connectTimeout: Duration = .seconds(20)

    private let iceServers: [SottoIceServer]
    private let isSilent: Bool
    private let send: (SottoSignal) -> Void
    private var handshake = Handshake(me: UUID().uuidString.lowercased())
    private var factory: RTCPeerConnectionFactory?
    private var connection: RTCPeerConnection?
    private var microphone: RTCAudioTrack?
    private var relayPing: RelayPing?
    private var ticks: Task<Void, Never>?
    private var deadline: Task<Void, Never>?
    private var borrowed: (category: AVAudioSession.Category, mode: AVAudioSession.Mode, options: AVAudioSession.CategoryOptions)?

    /// With `isSilent` the call sends silence and plays nothing. The simulator uses the microphone and speaker of the Mac
    public init(iceServers: [SottoIceServer], isSilent: Bool, send: @escaping (SottoSignal) -> Void) {
        self.iceServers = iceServers
        self.isSilent = isSilent
        self.send = send
    }

    /// Borrows the audio session. Call it before the first signal goes out or comes in
    public func prepare() async throws {
        let sound = RTCAudioSessionConfiguration.webRTC()
        sound.ioBufferDuration = 0.0025
        RTCAudioSessionConfiguration.setWebRTC(sound)

        let session = AVAudioSession.sharedInstance()
        borrowed = (session.category, session.mode, session.categoryOptions)
        try session.setCategory(.playAndRecord, mode: .voiceChat, options: sound.categoryOptions)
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
            reply(.offer, sdp: offer.sdp)
        case .accept(let offer):
            becomeConnecting()
            let connection = try makeConnection()
            try await connection.setRemoteDescription(RTCSessionDescription(type: .offer, sdp: LowDelay.rewrite(offer)))
            let answer = try await connection.answer(for: Self.noConstraints)
            try await connection.setLocalDescription(answer)
            reply(.answer, sdp: answer.sdp)
        case .complete(let answer):
            try await connection?.setRemoteDescription(RTCSessionDescription(type: .answer, sdp: LowDelay.rewrite(answer)))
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
        state = .connecting
        deadline = Task { [weak self] in
            try? await Task.sleep(for: Self.connectTimeout)
            guard !Task.isCancelled else { return }
            self?.end(.failed)
        }
    }

    private func makeConnection() throws -> RTCPeerConnection {
        let factory = RTCPeerConnectionFactory()
        let configuration = RTCConfiguration()
        configuration.sdpSemantics = .unifiedPlan
        configuration.iceTransportPolicy = .relay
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
        let session = RTCAudioSession.sharedInstance()
        session.lockForConfiguration()
        defer { session.unlockForConfiguration() }
        do {
            try session.overrideOutputAudioPort(isSpeakerOn ? .speaker : .none)
        } catch {
            Self.logger.error("could not switch the speaker: \(error)")
        }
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

    private func tick() async {
        guard let connection else { return }
        let report = await connection.statistics()
        guard !Task.isCancelled else { return }
        var reading = SottoReading(stats: report.statistics.mapValues { ($0.type, $0.values) })
        reading.relayRoundTrip = relayPing?.next()
        reading.sound = SottoReading.Sound(AVAudioSession.sharedInstance())
        onReading(reading)
    }

    private func end(_ ending: Ending) {
        if case .ended = state { return }
        if ending != .peerLeft, handshake.peer != nil { reply(.bye) }
        ticks?.cancel()
        deadline?.cancel()
        connection?.close()
        connection = nil
        microphone = nil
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

extension SottoCall: RTCPeerConnectionDelegate {
    public nonisolated func peerConnection(_ peerConnection: RTCPeerConnection, didChange newState: RTCPeerConnectionState) {
        Task { @MainActor in connectionChanged() }
    }

    public nonisolated func peerConnection(_ peerConnection: RTCPeerConnection, didGenerate candidate: RTCIceCandidate) {
        let (sdp, mid, line) = (candidate.sdp, candidate.sdpMid, candidate.sdpMLineIndex)
        Task { @MainActor in reply(.candidate, sdp: sdp, mid: mid, line: line) }
    }

    public nonisolated func peerConnection(
        _ peerConnection: RTCPeerConnection, didAdd rtpReceiver: RTCRtpReceiver, streams mediaStreams: [RTCMediaStream]
    ) {
        silenceIfNeeded(rtpReceiver)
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
