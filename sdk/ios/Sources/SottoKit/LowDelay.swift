/// Rewrites the other side's description as step 2 of "On iOS" in webrtc/README.md says. A sender follows what the other
/// side's description asks for
nonisolated enum LowDelay {
    private static let bandwidthEstimation = ["transport-cc", "transport-wide-cc", "abs-send-time"]

    static func rewrite(_ sdp: String) -> String {
        let lines = sdp.split(whereSeparator: \.isNewline)
        guard let opus = lines.first(where: { $0.hasPrefix("a=rtpmap:") && $0.hasSuffix(" opus/48000/2") }) else { return sdp }
        let payload = opus.dropFirst("a=rtpmap:".count).prefix { $0.isNumber }

        return lines
            .filter { line in
                !line.hasPrefix("a=ptime:")
                    && !line.hasPrefix("a=fmtp:\(payload) ")
                    && !bandwidthEstimation.contains { line.contains($0) }
            }
            .flatMap { line in
                line == opus
                    ? [line, "a=fmtp:\(payload) minptime=3;useinbandfec=0;maxaveragebitrate=48000", "a=ptime:5"]
                    : [line]
            }
            .map { $0 + "\r\n" }
            .joined()
    }
}
