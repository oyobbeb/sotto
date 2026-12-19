import Testing
@testable import SottoKit

@MainActor
struct HandshakeTests {
    private func hello(from: String, to: String? = nil) -> SottoSignal { SottoSignal(from: from, to: to, type: .hello) }

    @Test func smallerIdMakesTheOfferWhoeverCameFirst() {
        var first = Handshake(me: "a")
        #expect(first.receive(hello(from: "b")) == [.greet, .offer])
        var second = Handshake(me: "a")
        #expect(second.receive(hello(from: "b", to: "a")) == [.offer])

        var larger = Handshake(me: "b")
        #expect(larger.receive(hello(from: "a")) == [.greet])
        #expect(larger.offers == false)
    }

    @Test func dropsOwnFramesAndRepeatedHellos() {
        var handshake = Handshake(me: "b")
        #expect(handshake.receive(hello(from: "b")) == [])
        #expect(handshake.receive(hello(from: "a")) == [.greet])
        #expect(handshake.receive(hello(from: "a")) == [])
    }

    @Test func acceptsAnOfferThatComesBeforeTheHello() {
        var handshake = Handshake(me: "b")
        #expect(handshake.receive(SottoSignal(from: "a", to: "b", type: .offer, sdp: "o")) == [.accept(offer: "o")])
        #expect(handshake.receive(hello(from: "a", to: "b")) == [])
        #expect(handshake.peer == "a")
    }

    @Test func addsCandidatesThatComeBeforeTheDescriptionAfterIt() {
        let early = SottoSignal(from: "b", to: "a", type: .candidate, sdp: "c1", mid: "0", line: 0)
        let late = SottoSignal(from: "b", to: "a", type: .candidate, sdp: "c2", mid: "0", line: 0)
        var handshake = Handshake(me: "a")
        #expect(handshake.receive(early) == [])
        _ = handshake.receive(hello(from: "b"))
        #expect(handshake.receive(SottoSignal(from: "b", to: "a", type: .answer, sdp: "s")) == [.complete(answer: "s"), .add(early)])
        #expect(handshake.receive(late) == [.add(late)])
    }

    @Test func ignoresAThirdPhone() {
        var handshake = Handshake(me: "a")
        _ = handshake.receive(hello(from: "b"))
        _ = handshake.receive(SottoSignal(from: "c", type: .candidate, sdp: "x"))
        #expect(handshake.receive(hello(from: "c")) == [])
        #expect(handshake.receive(SottoSignal(from: "c", type: .bye)) == [])
        #expect(handshake.receive(SottoSignal(from: "b", to: "a", type: .answer, sdp: "s")) == [.complete(answer: "s")])
        #expect(handshake.receive(SottoSignal(from: "b", to: "a", type: .bye)) == [.end])

        var third = Handshake(me: "c")
        #expect(third.receive(SottoSignal(from: "a", to: "b", type: .offer, sdp: "o")) == [])
        #expect(third.peer == nil)
    }
}
