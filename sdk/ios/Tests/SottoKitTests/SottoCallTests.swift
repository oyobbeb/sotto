import AVFoundation
import Observation
import Testing
@testable import SottoKit

@MainActor
struct SottoCallTests {
    /// "!" sorts before every id, so this side waits for the offer and makes no connection. "~" sorts after every id
    private func hello(from peer: String) -> SottoSignal { SottoSignal(from: peer, type: .hello) }

    @Test func hangsUpWhenItIsLetGo() async throws {
        var sent: [SottoSignal.Kind] = []
        var call: SottoCall? = SottoCall(iceServers: [], isSilent: true) { sent.append($0.type) }
        await call?.receive(hello(from: "!"))
        var states = try #require(call).values(of: \.state).makeAsyncIterator()
        #expect(await states.next() == .connecting)

        call = nil

        #expect(sent == [.hello, .bye])
        #expect(await states.next() == nil)
    }

    @Test func passesOnItsStateUntilItHasEnded() async {
        let call = SottoCall(iceServers: [], isSilent: true) { _ in }
        var states = call.values(of: \.state).makeAsyncIterator()
        #expect(await states.next() == .waiting)

        await call.receive(hello(from: "!"))
        #expect(await states.next() == .connecting)

        call.hangUp()
        #expect(await states.next() == .ended(.hungUp))
        #expect(await states.next() == nil)
    }

    @Test func passesOnEveryValueTheSameWay() async {
        let call = SottoCall(iceServers: [], isSilent: true) { _ in }
        var muted = call.values(of: \.isMuted).makeAsyncIterator()
        #expect(await muted.next() == false)

        call.setMuted(true)
        #expect(await muted.next() == true)

        call.hangUp()
        #expect(await muted.next() == nil)
    }

    @Test func closesItsConnectionWhenItIsLetGo() async throws {
        var sent: [SottoSignal.Kind] = []
        var call: SottoCall? = SottoCall(iceServers: [], isSilent: true) { sent.append($0.type) }
        await call?.receive(hello(from: "~"))
        #expect(sent == [.hello, .offer])

        // Steps of the connect that are still on their way hold the call for a moment
        weak var held = call
        call = nil
        for _ in 0..<1000 where held != nil { try await Task.sleep(for: .milliseconds(1)) }

        #expect(sent == [.hello, .offer, .bye])
    }

    @Test func showsItsStateToWhoeverReadsIt() async {
        var changed: [String] = []
        let call = SottoCall(iceServers: [], isSilent: true) { _ in }
        withObservationTracking { _ = call.isSpeakerOn } onChange: { changed.append("speaker") }
        withObservationTracking { _ = call.state } onChange: { changed.append("state") }

        call.setSpeakerOn(true)
        await call.receive(hello(from: "!"))

        #expect(changed == ["speaker", "state"])
        #expect(call.isSpeakerOn)
    }

    @Test func saysWhereTheSoundReallyGoesWhenIosRefuses() async {
        var asked: [AVAudioSession.PortOverride] = []
        var refuses = false
        let call = SottoCall(iceServers: [], isSilent: true) { _ in }
        call.overrideOutput = {
            asked.append($0)
            if refuses { throw CocoaError(.featureUnsupported) }
        }
        // Before there is a connection the choice is kept, and iOS is not asked
        call.setSpeakerOn(true)
        #expect(asked.isEmpty)
        await call.receive(hello(from: "~"))

        call.setSpeakerOn(true)
        #expect(asked == [.speaker])
        #expect(call.isSpeakerOn)

        refuses = true
        call.setSpeakerOn(false)
        #expect(call.isSpeakerOn)
    }

    @Test(arguments: [
        (AVAudioSession.RouteChangeReason.newDeviceAvailable, AVAudioSession.Port.headphones, true),
        (.oldDeviceUnavailable, .builtInReceiver, true),
        (.oldDeviceUnavailable, .builtInSpeaker, false),
        // WebRTC sets the category when the call starts. That is not the user
        (.categoryChange, .builtInReceiver, false),
        (.override, .builtInReceiver, false),
    ])
    func losesTheSpeakerWhenEarphonesGoInOrOut(reason: AVAudioSession.RouteChangeReason, output: AVAudioSession.Port, lost: Bool) {
        #expect(SottoCall.lostSpeaker(reason, outputs: [output]) == lost)
    }

    @Test func saysByeOnce() async {
        var sent: [SottoSignal.Kind] = []
        var call: SottoCall? = SottoCall(iceServers: [], isSilent: true) { sent.append($0.type) }
        await call?.receive(hello(from: "!"))

        call?.hangUp()
        call = nil

        #expect(sent == [.hello, .bye])
    }
}
