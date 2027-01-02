package io.github.oyobbeb.sotto

import android.media.AudioManager
import androidx.test.platform.app.InstrumentationRegistry
import io.github.oyobbeb.sotto.SottoSignal.Kind
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue
import kotlin.test.fail
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeoutOrNull

/** Runs on a phone or an emulator, with the real library. No relay is given, so no call connects and no sound starts */
class SottoCallTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val audio = instrumentation.targetContext.getSystemService(AudioManager::class.java)
    private val sent = mutableListOf<SottoSignal>()
    private val kinds get() = sent.map { it.type }

    /** "!" sorts before every id, so the call waits for the offer. "~" sorts after every id, so the call makes it */
    private fun hello(from: String) = SottoSignal(from = from, type = Kind.Hello)

    private fun call() = SottoCall(instrumentation.targetContext, iceServers = emptyList(), isSilent = true) { sent += it }

    /** A call is used from the main thread */
    private fun onMain(test: suspend () -> Unit) {
        runBlocking(Dispatchers.Main) { test() }
    }

    private suspend fun until(what: String, isTrue: () -> Boolean) {
        withTimeoutOrNull(10_000) { while (!isTrue()) delay(10) } ?: fail("waited for $what. Sent $kinds")
    }

    @Test fun makesTheOfferAndHangsUp() = onMain {
        val call = call()
        call.receive(hello(from = "~"))
        until("the offer") { kinds == listOf(Kind.Hello, Kind.Offer) }

        assertTrue(call.offers)
        assertEquals(SottoCall.State.Connecting, call.state.value)
        assertTrue("opus/48000/2" in sent[1].sdp.orEmpty())
        assertTrue(SottoConnect.Step.LocalDescription in call.connect.value.times)

        call.hangUp()

        assertEquals(listOf(Kind.Hello, Kind.Offer, Kind.Bye), kinds)
        assertEquals(SottoCall.State.Ended(SottoCall.Ending.HungUp), call.state.value)
    }

    @Test fun answersTheOfferOfTheIosKit() = onMain {
        val offer = instrumentation.context.assets.open("offer.sdp").bufferedReader().use { it.readText() }
        val call = call()
        call.receive(hello(from = "!"))
        call.receive(SottoSignal(from = "!", type = Kind.Offer, sdp = offer))
        until("the answer") { kinds == listOf(Kind.Hello, Kind.Answer) }

        assertTrue("opus/48000/2" in sent[1].sdp.orEmpty())
        assertEquals(SottoCall.State.Connecting, call.state.value)

        call.hangUp()
    }

    @Test fun borrowsThePhonesSoundAndGivesItBack() = onMain {
        val before = audio.mode
        val call = call()
        call.setSpeakerOn(true)
        assertTrue(call.isSpeakerOn.value)

        call.receive(hello(from = "~"))
        until("the mode of a call") { audio.mode == AudioManager.MODE_IN_COMMUNICATION }
        @Suppress("DEPRECATION")
        until("the loudspeaker") { audio.isSpeakerphoneOn }

        call.hangUp()

        @Suppress("DEPRECATION")
        until("the sound it had before") { audio.mode == before && !audio.isSpeakerphoneOn }
    }
}
