package io.github.oyobbeb.sotto

import io.github.oyobbeb.sotto.SottoReading.Stat
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull

class ReadingTest {
    private fun reading(delay: Double, emitted: Int, received: Int, concealed: Int, silent: Int, packets: Int, lost: Int) =
        SottoReading.of(
            mapOf(
                "in" to Stat(
                    "inbound-rtp",
                    mapOf(
                        "jitterBufferDelay" to delay, "jitterBufferEmittedCount" to emitted,
                        "totalSamplesReceived" to received, "concealedSamples" to concealed,
                        "silentConcealedSamples" to silent, "packetsReceived" to packets, "packetsLost" to lost,
                    ),
                ),
                "out" to Stat("outbound-rtp", mapOf("packetsSent" to 7)),
                "t" to Stat("transport", mapOf("selectedCandidatePairId" to "p2")),
                "p1" to Stat("candidate-pair", mapOf("currentRoundTripTime" to 9.0)),
                "p2" to Stat(
                    "candidate-pair",
                    mapOf("currentRoundTripTime" to 0.042, "localCandidateId" to "l", "remoteCandidateId" to "r"),
                ),
                "l" to Stat("local-candidate", mapOf("candidateType" to "relay")),
                "r" to Stat("remote-candidate", mapOf("candidateType" to "prflx")),
            ),
        )

    @Test fun countsOnlyWhatHappenedBetweenTwoReadings() {
        val earlier = reading(100.0, emitted = 48_000, received = 48_000, concealed = 4_800, silent = 800, packets = 200, lost = 5)
        val later = reading(100.0 + 480, emitted = 96_000, received = 96_000, concealed = 5_760, silent = 1_280, packets = 398, lost = 7)
        val interval = later.since(earlier)

        assertEquals(0.010, assertNotNull(interval.jitterBufferDelay), 1e-9)
        assertEquals(0.010, assertNotNull(interval.madeUp), 1e-9)
        assertEquals(198, interval.packetsReceived)
        assertEquals(2, interval.packetsLost)
    }

    @Test fun hasNoValuesWhenNoSoundCame() {
        val same = reading(1.0, emitted = 480, received = 480, concealed = 0, silent = 0, packets = 2, lost = 0)
        assertNull(same.since(same).jitterBufferDelay)
        assertNull(same.since(same).madeUp)
    }

    @Test fun takesTheRoundTripOfTheChosenPath() {
        val reading = reading(0.0, emitted = 0, received = 0, concealed = 0, silent = 0, packets = 0, lost = 0)
        assertEquals(0.042, reading.peerRoundTrip)
        assertEquals("relay-prflx", reading.path)
        assertEquals(7, reading.packetsSent)
    }
}
