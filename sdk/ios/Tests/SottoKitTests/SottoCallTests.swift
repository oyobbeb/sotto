import AVFoundation
import Observation
import Testing
@testable import SottoKit

@MainActor
struct SottoCallTests {
    /// "!" sorts before every id, so this side waits for the offer and makes no connection. "~" sorts after every id
    private func hello(from peer: String) -> SottoSignal { SottoSignal(from: peer, type: .hello) }

    @Test func hangsUpWhenItIsLetGo() async {
        var sent: [SottoSignal.Kind] = []
        var states: [SottoCall.State] = []
        var call: SottoCall? = SottoCall(iceServers: [], isSilent: true) { sent.append($0.type) }
        call?.onState = { states.append($0) }
        await call?.receive(hello(from: "!"))

        call = nil

        #expect(sent == [.hello, .bye])
        #expect(states == [.connecting])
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

        call.isSpeakerOn = true
        await call.receive(hello(from: "!"))

        #expect(changed == ["speaker", "state"])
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
