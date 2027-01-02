import Foundation
import Testing
@testable import SottoKit

/// A file of sdk/wire. The Android kit reads the same files in its tests
func wire(_ name: String, from file: String = #filePath) -> URL {
    URL(fileURLWithPath: file).deletingLastPathComponent().appendingPathComponent("../../../wire/\(name)").standardized
}

struct SignalTests {
    @Test func readsTheFramesThatEveryPlatformSends() throws {
        let signals = try JSONDecoder().decode([SottoSignal].self, from: Data(contentsOf: wire("signals.json")))
        #expect(signals == [
            SottoSignal(from: "2f1c", type: .hello),
            SottoSignal(from: "9a0e", to: "2f1c", type: .hello),
            SottoSignal(from: "2f1c", to: "9a0e", type: .offer, sdp: "v=0\r\n"),
            SottoSignal(from: "9a0e", to: "2f1c", type: .answer, sdp: "v=0\r\n"),
            SottoSignal(
                from: "9a0e", to: "2f1c", type: .candidate,
                sdp: "candidate:1 1 udp 41885439 192.0.2.7 50000 typ relay", mid: "0", line: 0
            ),
            SottoSignal(from: "2f1c", to: "9a0e", type: .bye),
        ])
    }

    @Test func writesThemTheSameWay() throws {
        let frames = try Data(contentsOf: wire("signals.json"))
        let written = try JSONEncoder().encode(JSONDecoder().decode([SottoSignal].self, from: frames))
        #expect(try JSONSerialization.jsonObject(with: written) as? NSArray == JSONSerialization.jsonObject(with: frames) as? NSArray)
    }
}
