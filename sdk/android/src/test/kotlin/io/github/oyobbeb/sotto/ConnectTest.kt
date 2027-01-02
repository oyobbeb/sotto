package io.github.oyobbeb.sotto

import io.github.oyobbeb.sotto.SottoConnect.Step
import io.github.oyobbeb.sotto.SottoReading.Stat
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ConnectTest {
    /** 900 ms after the first signal: the speaker runs for 700 ms, the microphone for 400, and sound comes since 300 */
    private fun reading(emitted: Int, concealed: Int) = SottoReading.of(
        mapOf(
            "in" to Stat(
                "inbound-rtp",
                mapOf("totalSamplesReceived" to 33_600, "jitterBufferEmittedCount" to emitted, "concealedSamples" to concealed),
            ),
            "mic" to Stat("media-source", mapOf("totalSamplesDuration" to 0.4)),
        ),
    )

    @Test fun countsBackFromWhatHasGoneThrough() {
        val asked = SottoConnect(mapOf(Step.SoundAsked to 120.0))
        assertNull(asked.soundStart)
        val connect = asked.reach(reading(emitted = 14_160, concealed = 240), 900.0)

        assertEquals(200.0, connect.times.getValue(Step.SpeakerRunning), 1e-6)
        assertEquals(500.0, connect.times.getValue(Step.MicrophoneRunning), 1e-6)
        assertEquals(600.0, connect.times.getValue(Step.FirstSound), 1e-6)
        assertEquals(80.0, assertNotNull(connect.soundStart), 1e-6)
    }

    @Test fun keepsTheFirstTimeAndLeavesOutWhatHasNotHappened() {
        assertTrue(SottoConnect().reach(SottoReading.of(emptyMap()), 50.0).times.isEmpty())

        val silent = SottoConnect().reach(reading(emitted = 0, concealed = 0), 900.0)
        assertNull(silent.times[Step.FirstSound])
        assertNotNull(silent.times[Step.SpeakerRunning])

        val connect = silent.reach(Step.FirstPacket, 610.0).reach(Step.FirstPacket, 999.0)
        assertEquals(610.0, connect.times[Step.FirstPacket])
    }
}
