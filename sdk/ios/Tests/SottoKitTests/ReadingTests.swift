import Foundation
import Testing
@testable import SottoKit

@MainActor
struct ReadingTests {
    private func reading(
        delay: Double, emitted: Int, received: Int, concealed: Int, silent: Int, packets: Int, lost: Int
    ) -> SottoReading {
        SottoReading(stats: [
            "in": ("inbound-rtp", [
                "jitterBufferDelay": NSNumber(value: delay), "jitterBufferEmittedCount": NSNumber(value: emitted),
                "totalSamplesReceived": NSNumber(value: received), "concealedSamples": NSNumber(value: concealed),
                "silentConcealedSamples": NSNumber(value: silent),
                "packetsReceived": NSNumber(value: packets), "packetsLost": NSNumber(value: lost),
            ]),
            "out": ("outbound-rtp", ["packetsSent": NSNumber(value: 7)]),
            "t": ("transport", ["selectedCandidatePairId": "p2" as NSString]),
            "p1": ("candidate-pair", ["currentRoundTripTime": NSNumber(value: 9.0)]),
            "p2": ("candidate-pair", [
                "currentRoundTripTime": NSNumber(value: 0.042),
                "localCandidateId": "l" as NSString, "remoteCandidateId": "r" as NSString,
            ]),
            "l": ("local-candidate", ["candidateType": "relay" as NSString]),
            "r": ("remote-candidate", ["candidateType": "prflx" as NSString]),
        ])
    }

    @Test func countsOnlyWhatHappenedBetweenTwoReadings() throws {
        let earlier = reading(delay: 100, emitted: 48_000, received: 48_000, concealed: 4_800, silent: 800, packets: 200, lost: 5)
        let later = reading(delay: 100 + 480, emitted: 96_000, received: 96_000, concealed: 5_760, silent: 1_280, packets: 398, lost: 7)
        let interval = later.since(earlier)

        #expect(abs(try #require(interval.jitterBufferDelay) - 0.010) < 1e-9)
        #expect(abs(try #require(interval.madeUp) - 0.010) < 1e-9)
        #expect(interval.packetsReceived == 198)
        #expect(interval.packetsLost == 2)
    }

    @Test func hasNoValuesWhenNoSoundCame() {
        let same = reading(delay: 1, emitted: 480, received: 480, concealed: 0, silent: 0, packets: 2, lost: 0)
        #expect(same.since(same).jitterBufferDelay == nil)
        #expect(same.since(same).madeUp == nil)
    }

    @Test func takesTheRoundTripOfTheChosenPath() {
        let reading = reading(delay: 0, emitted: 0, received: 0, concealed: 0, silent: 0, packets: 0, lost: 0)
        #expect(reading.peerRoundTrip == 0.042)
        #expect(reading.path == "relay-prflx")
        #expect(reading.packetsSent == 7)
    }
}
