package io.github.oyobbeb.sotto

/**
 * Rewrites the other side's description as step 2 of "On iOS" in webrtc/README.md says. A sender follows what the other
 * side's description asks for
 */
internal object LowDelay {
    private val bandwidthEstimation = listOf("transport-cc", "transport-wide-cc", "abs-send-time")

    fun rewrite(sdp: String): String {
        val lines = sdp.lineSequence().filter { it.isNotEmpty() }.toList()
        val opus = lines.firstOrNull { it.startsWith("a=rtpmap:") && it.endsWith(" opus/48000/2") } ?: return sdp
        val payload = opus.removePrefix("a=rtpmap:").takeWhile { it.isDigit() }

        return lines
            .filter { line ->
                !line.startsWith("a=ptime:") &&
                    !line.startsWith("a=fmtp:$payload ") &&
                    bandwidthEstimation.none { it in line }
            }
            .flatMap { line ->
                if (line == opus) {
                    listOf(line, "a=fmtp:$payload minptime=3;useinbandfec=0;maxaveragebitrate=48000", "a=ptime:5")
                } else {
                    listOf(line)
                }
            }
            .joinToString("") { it + "\r\n" }
    }
}
