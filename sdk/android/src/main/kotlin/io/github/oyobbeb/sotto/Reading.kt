package io.github.oyobbeb.sotto

/** Totals since the call started, and current values. Taken once a second */
data class SottoReading(
    val packetsReceived: Int = 0,
    val packetsLost: Int = 0,
    val packetsSent: Int = 0,
    /** Current, in seconds. To the other phone and back, through the relay */
    val peerRoundTrip: Double? = null,
    /** Current, in seconds. Only to the relay and back */
    val relayRoundTrip: Double? = null,
    /** Both ends of the chosen path. "relay-relay" if only relays are used */
    val path: String? = null,
    internal val jitterBufferDelay: Double = 0.0,
    internal val jitterBufferEmitted: Double = 0.0,
    internal val samplesReceived: Double = 0.0,
    internal val samplesConcealed: Double = 0.0,
    internal val samplesConcealedSilently: Double = 0.0,
    /** In seconds */
    internal val microphoneDuration: Double = 0.0,
) {
    /** What happened between two readings */
    data class Interval(
        val jitterBufferDelay: Double?,
        /** Share of the received sound that was made up, because the real one was late or lost (0...1) */
        val madeUp: Double?,
        val packetsReceived: Int,
        val packetsLost: Int,
        val packetsSent: Int,
    )

    fun since(earlier: SottoReading): Interval {
        val emitted = jitterBufferEmitted - earlier.jitterBufferEmitted
        val samples = samplesReceived - earlier.samplesReceived
        val concealed = (samplesConcealed - samplesConcealedSilently) -
            (earlier.samplesConcealed - earlier.samplesConcealedSilently)
        return Interval(
            jitterBufferDelay = if (emitted > 0) (jitterBufferDelay - earlier.jitterBufferDelay) / emitted else null,
            madeUp = if (samples > 0) concealed / samples else null,
            packetsReceived = packetsReceived - earlier.packetsReceived,
            packetsLost = packetsLost - earlier.packetsLost,
            packetsSent = packetsSent - earlier.packetsSent,
        )
    }

    /** One entry of getStats */
    internal class Stat(val type: String, val values: Map<String, Any?>)

    internal companion object {
        /** `stats` holds the entries of getStats by their id */
        fun of(stats: Map<String, Stat>): SottoReading {
            fun number(values: Map<String, Any?>?, key: String) = (values?.get(key) as? Number)?.toDouble()
            fun first(type: String) = stats.values.firstOrNull { it.type == type }?.values
            fun linked(values: Map<String, Any?>?, key: String) = (values?.get(key) as? String)?.let { stats[it]?.values }

            val inbound = first("inbound-rtp")
            val pair = linked(first("transport"), "selectedCandidatePairId")
            val ends = listOf("localCandidateId", "remoteCandidateId").mapNotNull { linked(pair, it)?.get("candidateType") as? String }
            return SottoReading(
                packetsReceived = (number(inbound, "packetsReceived") ?: 0.0).toInt(),
                packetsLost = (number(inbound, "packetsLost") ?: 0.0).toInt(),
                packetsSent = (number(first("outbound-rtp"), "packetsSent") ?: 0.0).toInt(),
                peerRoundTrip = number(pair, "currentRoundTripTime"),
                path = ends.takeIf { it.isNotEmpty() }?.joinToString("-"),
                jitterBufferDelay = number(inbound, "jitterBufferDelay") ?: 0.0,
                jitterBufferEmitted = number(inbound, "jitterBufferEmittedCount") ?: 0.0,
                samplesReceived = number(inbound, "totalSamplesReceived") ?: 0.0,
                samplesConcealed = number(inbound, "concealedSamples") ?: 0.0,
                samplesConcealedSilently = number(inbound, "silentConcealedSamples") ?: 0.0,
                microphoneDuration = number(first("media-source"), "totalSamplesDuration") ?: 0.0,
            )
        }
    }
}
