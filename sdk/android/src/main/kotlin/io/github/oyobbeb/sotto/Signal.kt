package io.github.oyobbeb.sotto

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

/** One signal that two phones send each other. As JSON it is the same on every platform, see sdk/wire/signals.json */
@Serializable
data class SottoSignal(
    val from: String,
    /** If null, the signal is for everyone in the same room */
    val to: String? = null,
    val type: Kind,
    /** The description of an offer or answer, or the line of a candidate */
    val sdp: String? = null,
    val mid: String? = null,
    val line: Int? = null,
) {
    @Serializable
    enum class Kind {
        @SerialName("hello") Hello,
        @SerialName("offer") Offer,
        @SerialName("answer") Answer,
        @SerialName("candidate") Candidate,
        @SerialName("bye") Bye,
    }
}

/** Decides who the peer is and who makes the offer. The signalling server only passes frames on, and not always in order */
internal class Handshake(val me: String) {
    sealed interface Step {
        data object Greet : Step
        data object Offer : Step
        data class Accept(val offer: String) : Step
        data class Complete(val answer: String) : Step
        data class Add(val candidate: SottoSignal) : Step
        data object End : Step
    }

    var peer: String? = null
        private set
    private var isDescribed = false
    private val early = mutableListOf<SottoSignal>()

    /** The phone with the smaller id makes the offer */
    val offers: Boolean get() = peer?.let { me < it } ?: false

    fun receive(signal: SottoSignal): List<Step> {
        if (signal.from == me || (signal.to != null && signal.to != me)) return emptyList()
        if (signal.type == SottoSignal.Kind.Candidate && !isDescribed) {
            early += signal
            return emptyList()
        }
        val isNew = peer == null && (signal.type == SottoSignal.Kind.Hello || signal.type == SottoSignal.Kind.Offer)
        if (isNew) peer = signal.from
        if (signal.from != peer) return emptyList()

        return when (signal.type) {
            // A hello that names me is an answer from someone who already knows me
            SottoSignal.Kind.Hello ->
                if (isNew) listOfNotNull(Step.Greet.takeIf { signal.to == null }, Step.Offer.takeIf { offers }) else emptyList()
            SottoSignal.Kind.Offer -> if (!offers && signal.sdp != null) describe(Step.Accept(signal.sdp)) else emptyList()
            SottoSignal.Kind.Answer -> if (offers && signal.sdp != null) describe(Step.Complete(signal.sdp)) else emptyList()
            SottoSignal.Kind.Candidate -> listOf(Step.Add(signal))
            SottoSignal.Kind.Bye -> listOf(Step.End)
        }
    }

    private fun describe(step: Step): List<Step> {
        if (isDescribed) return emptyList()
        isDescribed = true
        val held = early.filter { it.from == peer }.map(Step::Add)
        early.clear()
        return listOf(step) + held
    }
}
