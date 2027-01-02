import Foundation
import Testing
import WebRTC
@testable import SottoKit

@MainActor
struct LowDelayTests {
    /// A real offer, made by the library now. No sound opens, because no description from another side comes in
    private func offer() async throws -> String {
        let factory = RTCPeerConnectionFactory()
        let configuration = RTCConfiguration()
        configuration.sdpSemantics = .unifiedPlan
        let constraints = RTCMediaConstraints(mandatoryConstraints: nil, optionalConstraints: nil)
        let connection = try #require(factory.peerConnection(with: configuration, constraints: constraints, delegate: nil))
        defer { connection.close() }
        connection.add(factory.audioTrack(withTrackId: "microphone"), streamIds: ["sotto"])
        return try await connection.offer(for: constraints).sdp
    }

    @Test func rewritesARealOfferToPacketsOf5ms() async throws {
        let before = try await offer()
        #expect(before.contains("useinbandfec=1"))
        #expect(before.contains("transport-cc"))
        #expect(before.contains("abs-send-time"))

        let lines = LowDelay.rewrite(before).components(separatedBy: "\r\n")
        let opus = try #require(lines.first { $0.hasSuffix(" opus/48000/2") }).dropFirst("a=rtpmap:".count).prefix { $0.isNumber }
        #expect(lines.filter { $0.hasPrefix("a=fmtp:\(opus) ") } == ["a=fmtp:\(opus) minptime=3;useinbandfec=0;maxaveragebitrate=48000"])
        #expect(lines.filter { $0.hasPrefix("a=ptime:") } == ["a=ptime:5"])
        for word in ["transport-cc", "transport-wide-cc", "abs-send-time"] {
            #expect(!lines.contains { $0.contains(word) }, "\(word)")
        }

        let touched = ["a=fmtp:\(opus) ", "a=ptime:", "a=rtcp-fb:\(opus) transport-cc", "a=extmap:"]
        func untouched(_ lines: [String]) -> [String] { lines.filter { line in !touched.contains { line.hasPrefix($0) } } }
        #expect(untouched(lines) == untouched(before.components(separatedBy: "\r\n")))
        #expect(LowDelay.rewrite(LowDelay.rewrite(before)) == LowDelay.rewrite(before))
    }

    /// The Android kit tests its rewrite on sdk/wire/offer.sdp. Only the keys and ids of one call may differ from a new offer
    @Test func stillMakesTheOfferThatTheAndroidKitIsTestedOn() async throws {
        let ofOneCall = ["o=", "a=ice-ufrag:", "a=ice-pwd:", "a=fingerprint:", "a=ssrc:"]
        func shared(_ sdp: String) -> [String] {
            sdp.components(separatedBy: "\r\n").filter { line in !ofOneCall.contains { line.hasPrefix($0) } }
        }
        #expect(shared(try await offer()) == shared(try String(contentsOf: wire("offer.sdp"), encoding: .utf8)))
    }

    @Test func replacesAPtimeThatIsThere() {
        let sdp = "m=audio 9 RTP/AVP 96\r\na=rtpmap:96 opus/48000/2\r\na=fmtp:96 minptime=10;useinbandfec=1\r\na=ptime:20\r\n"
        #expect(LowDelay.rewrite(sdp) == "m=audio 9 RTP/AVP 96\r\na=rtpmap:96 opus/48000/2\r\n"
            + "a=fmtp:96 minptime=3;useinbandfec=0;maxaveragebitrate=48000\r\na=ptime:5\r\n")
    }
}
