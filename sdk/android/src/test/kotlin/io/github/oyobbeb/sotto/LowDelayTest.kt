package io.github.oyobbeb.sotto

import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class LowDelayTest {
    /** A real offer of the library, as an iPhone sends it. The iOS kit checks in its tests that the library still makes it */
    private val offer = File("../wire/offer.sdp").readText()

    @Test fun rewritesARealOfferToPacketsOf5ms() {
        assertTrue("useinbandfec=1" in offer && "transport-cc" in offer && "abs-send-time" in offer)

        val lines = LowDelay.rewrite(offer).split("\r\n")
        val opus = lines.first { it.endsWith(" opus/48000/2") }.removePrefix("a=rtpmap:").takeWhile { it.isDigit() }
        assertEquals(
            listOf("a=fmtp:$opus minptime=3;useinbandfec=0;maxaveragebitrate=48000"),
            lines.filter { it.startsWith("a=fmtp:$opus ") },
        )
        assertEquals(listOf("a=ptime:5"), lines.filter { it.startsWith("a=ptime:") })
        for (word in listOf("transport-cc", "transport-wide-cc", "abs-send-time")) {
            assertFalse(lines.any { word in it }, word)
        }

        val touched = listOf("a=fmtp:$opus ", "a=ptime:", "a=rtcp-fb:$opus transport-cc", "a=extmap:")
        fun untouched(lines: List<String>) = lines.filter { line -> touched.none { line.startsWith(it) } }
        assertEquals(untouched(offer.split("\r\n")), untouched(lines))
        assertEquals(LowDelay.rewrite(offer), LowDelay.rewrite(LowDelay.rewrite(offer)))
    }

    @Test fun replacesAPtimeThatIsThere() {
        val sdp = "m=audio 9 RTP/AVP 96\r\na=rtpmap:96 opus/48000/2\r\na=fmtp:96 minptime=10;useinbandfec=1\r\na=ptime:20\r\n"
        assertEquals(
            "m=audio 9 RTP/AVP 96\r\na=rtpmap:96 opus/48000/2\r\n" +
                "a=fmtp:96 minptime=3;useinbandfec=0;maxaveragebitrate=48000\r\na=ptime:5\r\n",
            LowDelay.rewrite(sdp),
        )
    }
}
