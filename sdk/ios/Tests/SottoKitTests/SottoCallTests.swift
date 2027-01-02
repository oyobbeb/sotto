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

    @Test func saysByeOnce() async {
        var sent: [SottoSignal.Kind] = []
        var call: SottoCall? = SottoCall(iceServers: [], isSilent: true) { sent.append($0.type) }
        await call?.receive(hello(from: "!"))

        call?.hangUp()
        call = nil

        #expect(sent == [.hello, .bye])
    }
}
