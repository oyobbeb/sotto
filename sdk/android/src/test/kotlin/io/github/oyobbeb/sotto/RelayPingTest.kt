package io.github.oyobbeb.sotto

import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import kotlin.concurrent.thread
import kotlin.test.Test
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class RelayPingTest {
    /** Answers Binding requests as a TURN server does, `after` ms late. With `wrongId` the answer is for another request */
    private fun relay(after: Long = 0, wrongId: Boolean = false): DatagramSocket {
        val socket = DatagramSocket(0, InetAddress.getLoopbackAddress())
        thread(isDaemon = true) {
            val packet = DatagramPacket(ByteArray(64), 64)
            while (runCatching { socket.receive(packet) }.isSuccess) {
                Thread.sleep(after)
                val answer = byteArrayOf(1, 1, 0, 0) + packet.data.copyOfRange(4, 20)
                if (wrongId) answer[19] = (answer[19] + 1).toByte()
                runCatching { socket.send(DatagramPacket(answer, answer.size, packet.socketAddress)) }
            }
        }
        return socket
    }

    /** Asks until an answer to an earlier request is there */
    private fun RelayPing.measure(): Double? {
        repeat(40) {
            next()?.let { return it }
            Thread.sleep(50)
        }
        return null
    }

    @Test fun timesTheAnswerToItsOwnRequest() {
        relay(after = 20).use { relay ->
            assertNotNull(RelayPing.of("turn:127.0.0.1:${relay.localPort}?transport=udp")).use { ping ->
                assertNull(ping.next())
                // The shortest of five, so a slow moment of this machine does not count. An answer cannot come before the
                // relay's 20 ms. Counted from the request before, 50 ms earlier, it would be 70 ms or more
                val seconds = List(5) { assertNotNull(ping.measure()) }.min()
                assertTrue(seconds >= 0.020 && seconds < 0.070, "$seconds s")
            }
        }
    }

    @Test fun dropsAnAnswerToAnotherRequest() {
        relay(wrongId = true).use { relay ->
            assertNotNull(RelayPing.of("turn:127.0.0.1:${relay.localPort}?transport=udp")).use { ping ->
                assertNull(ping.measure())
            }
        }
    }

    @Test fun takesOnlyAddressesOfARelay() {
        assertNull(RelayPing.of("stun:127.0.0.1:3478"))
        assertNull(RelayPing.of("turn:127.0.0.1"))
        assertNull(RelayPing.of("turns:relay.example:5349?transport=tcp"))
    }
}
