package io.github.oyobbeb.sotto

/**
 * How long one connect took, step by step. Every time is in ms since the first signal of the other phone came in. That is
 * when both phones are there and the work starts, so waiting for the other phone is not in it
 */
data class SottoConnect(val times: Map<Step, Double> = emptyMap()) {
    /** The names are for a log, and the same as on iOS. iOS has two more, for its audio session */
    enum class Step(val logName: String) {
        /** WebRTC has taken this phone's description */
        LocalDescription("local_description"),

        /** WebRTC has taken the other phone's description */
        RemoteDescription("remote_description"),

        /** WebRTC gets the second of the two descriptions. It opens the sound device before it returns from that */
        SoundAsked("sound_asked"),

        /** The speaker runs and asked for its first block of sound */
        SpeakerRunning("speaker_running"),

        /** The first address at the relay */
        RelayCandidate("relay_candidate"),
        IceConnected("ice_connected"),
        DtlsConnected("dtls_connected"),

        /** The first block of the microphone went to the encoder. WebRTC drops all blocks until DTLS is connected */
        MicrophoneRunning("microphone_running"),
        FirstPacket("first_packet"),

        /** The first received sound went to the speaker */
        FirstSound("first_sound"),
    }

    /** How long this phone took to start its microphone and speaker */
    val soundStart: Double?
        get() {
            val asked = times[Step.SoundAsked] ?: return null
            val running = times[Step.SpeakerRunning] ?: return null
            return running - asked
        }

    /** Only the first time counts */
    internal fun reach(step: Step, time: Double): SottoConnect = if (step in times) this else copy(times = times + (step to time))

    /**
     * WebRTC has no event for the first block of sound, but getStats counts what has gone through. So the first one was that
     * long before the report. `time` is when WebRTC made the report.
     *
     * Good to about 10 ms, and rather too early: the counts are a little younger than the report's time, and the player
     * decodes whole packets. It also plays up to 1% faster or slower, so an early report is better
     */
    internal fun reach(reading: SottoReading, time: Double): SottoConnect {
        val samplesPerMillisecond = 48.0
        val lengths = listOf(
            Step.SpeakerRunning to reading.samplesReceived / samplesPerMillisecond,
            Step.MicrophoneRunning to reading.microphoneDuration * 1000,
            Step.FirstSound to (reading.jitterBufferEmitted + reading.samplesConcealed) / samplesPerMillisecond,
        )
        return lengths.filter { it.second > 0 }.fold(this) { connect, (step, length) -> connect.reach(step, time - length) }
    }
}
