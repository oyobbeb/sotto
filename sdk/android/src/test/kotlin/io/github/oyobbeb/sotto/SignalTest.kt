package io.github.oyobbeb.sotto

import io.github.oyobbeb.sotto.SottoSignal.Kind
import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.encodeToJsonElement

class SignalTest {
    /** The iOS kit reads the same file in its tests */
    private val frames = File("../wire/signals.json").readText()

    @Test fun readsTheFramesThatEveryPlatformSends() {
        assertEquals(
            listOf(
                SottoSignal("2f1c", type = Kind.Hello),
                SottoSignal("9a0e", "2f1c", Kind.Hello),
                SottoSignal("2f1c", "9a0e", Kind.Offer, sdp = "v=0\r\n"),
                SottoSignal("9a0e", "2f1c", Kind.Answer, sdp = "v=0\r\n"),
                SottoSignal("9a0e", "2f1c", Kind.Candidate, "candidate:1 1 udp 41885439 192.0.2.7 50000 typ relay", "0", 0),
                SottoSignal("2f1c", "9a0e", Kind.Bye),
            ),
            Json.decodeFromString<List<SottoSignal>>(frames),
        )
    }

    @Test fun writesThemTheSameWay() {
        assertEquals(Json.parseToJsonElement(frames), Json.encodeToJsonElement(Json.decodeFromString<List<SottoSignal>>(frames)))
    }
}
