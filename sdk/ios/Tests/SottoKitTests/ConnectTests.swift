import Foundation
import Testing
@testable import SottoKit

struct ConnectTests {
    /// 900 ms after the first signal: the speaker runs for 700 ms, the microphone for 400, and sound comes since 300
    private func reading(emitted: Int, concealed: Int) -> SottoReading {
        SottoReading(stats: [
            "in": ("inbound-rtp", [
                "totalSamplesReceived": NSNumber(value: 33_600), "jitterBufferEmittedCount": NSNumber(value: emitted),
                "concealedSamples": NSNumber(value: concealed),
            ]),
            "mic": ("media-source", ["totalSamplesDuration": NSNumber(value: 0.4)]),
        ])
    }

    @Test func countsBackFromWhatHasGoneThrough() throws {
        var connect = SottoConnect(times: [.soundAsked: 120], setCategory: 5)
        #expect(connect.soundStart == nil)
        connect.reach(reading(emitted: 14_160, concealed: 240), at: 900)

        #expect(abs(try #require(connect.times[.speakerRunning]) - 200) < 1e-6)
        #expect(abs(try #require(connect.times[.microphoneRunning]) - 500) < 1e-6)
        #expect(abs(try #require(connect.times[.firstSound]) - 600) < 1e-6)
        #expect(abs(try #require(connect.soundStart) - 80) < 1e-6)
    }

    @Test func keepsTheFirstTimeAndLeavesOutWhatHasNotHappened() {
        var connect = SottoConnect()
        connect.reach(SottoReading(stats: [:]), at: 50)
        #expect(connect.times.isEmpty)

        connect.reach(reading(emitted: 0, concealed: 0), at: 900)
        #expect(connect.times[.firstSound] == nil)
        #expect(connect.times[.speakerRunning] != nil)

        connect.reach(.firstPacket, at: 610)
        connect.reach(.firstPacket, at: 999)
        #expect(connect.times[.firstPacket] == 610)
    }
}
