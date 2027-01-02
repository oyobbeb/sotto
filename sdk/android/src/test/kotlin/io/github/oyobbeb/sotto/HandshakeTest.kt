package io.github.oyobbeb.sotto

import io.github.oyobbeb.sotto.Handshake.Step
import io.github.oyobbeb.sotto.SottoSignal.Kind
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull

class HandshakeTest {
    private fun hello(from: String, to: String? = null) = SottoSignal(from = from, to = to, type = Kind.Hello)

    @Test fun smallerIdMakesTheOfferWhoeverCameFirst() {
        assertEquals(listOf(Step.Greet, Step.Offer), Handshake("a").receive(hello("b")))
        assertEquals(listOf<Step>(Step.Offer), Handshake("a").receive(hello("b", to = "a")))

        val larger = Handshake("b")
        assertEquals(listOf<Step>(Step.Greet), larger.receive(hello("a")))
        assertFalse(larger.offers)
    }

    @Test fun dropsOwnFramesAndRepeatedHellos() {
        val handshake = Handshake("b")
        assertEquals(emptyList(), handshake.receive(hello("b")))
        assertEquals(listOf<Step>(Step.Greet), handshake.receive(hello("a")))
        assertEquals(emptyList(), handshake.receive(hello("a")))
    }

    @Test fun acceptsAnOfferThatComesBeforeTheHello() {
        val handshake = Handshake("b")
        assertEquals(listOf<Step>(Step.Accept("o")), handshake.receive(SottoSignal("a", "b", Kind.Offer, sdp = "o")))
        assertEquals(emptyList(), handshake.receive(hello("a", to = "b")))
        assertEquals("a", handshake.peer)
    }

    @Test fun addsCandidatesThatComeBeforeTheDescriptionAfterIt() {
        val early = SottoSignal("b", "a", Kind.Candidate, sdp = "c1", mid = "0", line = 0)
        val late = SottoSignal("b", "a", Kind.Candidate, sdp = "c2", mid = "0", line = 0)
        val handshake = Handshake("a")
        assertEquals(emptyList(), handshake.receive(early))
        handshake.receive(hello("b"))
        assertEquals(listOf(Step.Complete("s"), Step.Add(early)), handshake.receive(SottoSignal("b", "a", Kind.Answer, sdp = "s")))
        assertEquals(listOf<Step>(Step.Add(late)), handshake.receive(late))
    }

    @Test fun ignoresAThirdPhone() {
        val handshake = Handshake("a")
        handshake.receive(hello("b"))
        handshake.receive(SottoSignal("c", type = Kind.Candidate, sdp = "x"))
        assertEquals(emptyList(), handshake.receive(hello("c")))
        assertEquals(emptyList(), handshake.receive(SottoSignal("c", type = Kind.Bye)))
        assertEquals(listOf<Step>(Step.Complete("s")), handshake.receive(SottoSignal("b", "a", Kind.Answer, sdp = "s")))
        assertEquals(listOf<Step>(Step.End), handshake.receive(SottoSignal("b", "a", Kind.Bye)))

        val third = Handshake("c")
        assertEquals(emptyList(), third.receive(SottoSignal("a", "b", Kind.Offer, sdp = "o")))
        assertNull(third.peer)
    }
}
