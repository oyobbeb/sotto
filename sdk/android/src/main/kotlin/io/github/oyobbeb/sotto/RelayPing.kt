package io.github.oyobbeb.sotto

import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetSocketAddress
import java.security.SecureRandom
import java.util.concurrent.Executors
import kotlin.concurrent.thread

/**
 * The round trip to the relay alone. getStats only has the one to the other phone, so this one is measured with STUN
 * Binding requests, which a TURN server answers
 */
internal class RelayPing private constructor(host: String, port: Int) : AutoCloseable {
    private val socket = DatagramSocket()

    // Android lets no thread of the app's screen touch the network, so looking up the name and sending happen here
    private val sender = Executors.newSingleThreadExecutor { Thread(it, "RelayPing").apply { isDaemon = true } }
    private val lock = Any()
    private var id = ByteArray(0)
    private var sentAt = 0L
    private var roundTrip: Double? = null

    init {
        sender.execute {
            runCatching {
                socket.connect(InetSocketAddress(host, port))
                thread(isDaemon = true, name = "RelayPing answers", block = ::receive)
            }
        }
    }

    /** Returns the round trip of the last request, in seconds, and sends a new one. null if no answer has come yet */
    fun next(): Double? {
        val request = ByteArray(12).also(SecureRandom()::nextBytes)
        val last = synchronized(lock) {
            roundTrip.also {
                id = request
                roundTrip = null
            }
        }
        sender.execute {
            if (!socket.isConnected) return@execute
            synchronized(lock) { if (id === request) sentAt = System.nanoTime() }
            runCatching { socket.send(DatagramPacket(binding + request, 20)) }
        }
        return last
    }

    override fun close() {
        socket.close()
        sender.shutdown()
    }

    private fun receive() {
        val packet = DatagramPacket(ByteArray(1500), 1500)
        while (runCatching { socket.receive(packet) }.isSuccess) {
            val now = System.nanoTime()
            if (packet.length < 20) continue
            synchronized(lock) {
                if (packet.data.copyOfRange(8, 20).contentEquals(id)) roundTrip = (now - sentAt) / 1e9
            }
        }
    }

    companion object {
        private val binding = byteArrayOf(0, 1, 0, 0, 0x21, 0x12, 0xA4.toByte(), 0x42)

        /** `url` is "turn:<host>:<port>?transport=udp" */
        fun of(url: String): RelayPing? {
            val address = url.removePrefix("turn:").substringBefore("?").split(":")
            val port = address.getOrNull(1)?.toIntOrNull()
            if (!url.startsWith("turn:") || address.size != 2 || port == null || port !in 1..65535) return null
            return RelayPing(address[0], port)
        }
    }
}
