package io.github.oyobbeb.sotto

import android.content.Context
import android.media.AudioManager
import android.os.SystemClock
import android.util.Log
import io.github.oyobbeb.sotto.SottoSignal.Kind
import java.util.UUID
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.serialization.Serializable
import org.webrtc.AudioSource
import org.webrtc.AudioTrack
import org.webrtc.DataChannel
import org.webrtc.IceCandidate
import org.webrtc.MediaConstraints
import org.webrtc.MediaStream
import org.webrtc.MediaStreamTrack
import org.webrtc.PeerConnection
import org.webrtc.PeerConnectionFactory
import org.webrtc.RtpReceiver
import org.webrtc.SdpObserver
import org.webrtc.SessionDescription
import org.webrtc.audio.AudioDeviceModule
import org.webrtc.audio.JavaAudioDeviceModule

@Serializable
data class SottoIceServer(val urls: List<String>, val username: String, val credential: String)

/**
 * One voice call, through relays only. Make a new one to call again, and hang up when you let go of it.
 *
 * `state`, `isMuted`, `isSpeakerOn`, `connect` and `reading` are its state: read them, or collect them to follow them.
 * Only the call changes them: ask it with its functions. Use the call from the main thread.
 *
 * With `isSilent` the call sends silence and plays nothing. `send` gets every signal for the other phone
 */
class SottoCall(
    context: Context,
    private val iceServers: List<SottoIceServer>,
    private val isSilent: Boolean = false,
    private val send: (SottoSignal) -> Unit,
) {
    sealed interface State {
        data object Waiting : State
        data object Connecting : State
        data object Connected : State
        data class Ended(val ending: Ending) : State
    }

    enum class Ending { HungUp, PeerLeft, Failed }

    private val mutableState = MutableStateFlow<State>(State.Waiting)
    private val mutableIsMuted = MutableStateFlow(false)
    private val mutableIsSpeakerOn = MutableStateFlow(false)
    private val mutableConnect = MutableStateFlow(SottoConnect())
    private val mutableReading = MutableStateFlow<SottoReading?>(null)

    val state = mutableState.asStateFlow()
    val isMuted = mutableIsMuted.asStateFlow()

    /** Whether the call's sound is set to the loudspeaker */
    val isSpeakerOn = mutableIsSpeakerOn.asStateFlow()

    /** Fills up while the call connects. All of it is there at the second reading */
    val connect = mutableConnect.asStateFlow()

    /** The newest one. A new one comes once a second while connected */
    val reading = mutableReading.asStateFlow()

    /** Whether this phone makes the offer */
    val offers: Boolean get() = handshake.offers

    private val context = context.applicationContext
    private val audio = this.context.getSystemService(AudioManager::class.java)
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    private val signals = Channel<SottoSignal>(Channel.UNLIMITED)
    private val handshake = Handshake(me = UUID.randomUUID().toString())
    private var factory: PeerConnectionFactory? = null
    private var audioDevice: AudioDeviceModule? = null
    private var connection: PeerConnection? = null
    private var source: AudioSource? = null
    private var microphone: AudioTrack? = null
    private var receiver: RtpReceiver? = null

    /** The same moment on two clocks, in ms. getStats uses the wall clock */
    private var began: Began? = null
    private var relayPing: RelayPing? = null
    private var ticks: Job? = null
    private var deadline: Job? = null

    /** What the phone's sound was set to before the call */
    private var borrowed: Borrowed? = null

    /** WebRTC said no */
    private class Refused(message: String) : Exception(message)
    private class Began(val clock: Double, val wall: Double)
    private class Borrowed(val mode: Int, val isSpeakerphoneOn: Boolean)

    init {
        // WebRTC's steps wait for each other, so one signal is worked on at a time, in the order they came in
        scope.launch { for (signal in signals) take(signal) }
    }

    /** Call it each time the signalling connection opens */
    fun greet() {
        if (handshake.peer == null) send(SottoSignal(from = handshake.me, type = Kind.Hello))
    }

    fun receive(signal: SottoSignal) {
        signals.trySend(signal)
    }

    fun setMuted(isMuted: Boolean) {
        mutableIsMuted.value = isMuted
        applyMute()
    }

    /** Before the call has sound this is kept, and used when it has */
    fun setSpeakerOn(isSpeakerOn: Boolean) {
        mutableIsSpeakerOn.value = isSpeakerOn
        applySpeaker()
    }

    fun hangUp() = end(Ending.HungUp)

    private suspend fun take(signal: SottoSignal) {
        for (step in handshake.receive(signal)) {
            if (state.value is State.Ended) return
            try {
                perform(step)
            } catch (error: Refused) {
                Log.e(TAG, "${signal.type} failed", error)
                end(Ending.Failed)
            }
        }
    }

    private suspend fun perform(step: Handshake.Step) {
        when (step) {
            Handshake.Step.Greet -> {
                becomeConnecting()
                reply(Kind.Hello)
            }
            Handshake.Step.Offer -> {
                becomeConnecting()
                val connection = makeConnection()
                val offer = describe { connection.createOffer(it, MediaConstraints()) }
                describe { connection.setLocalDescription(it, offer) }
                reach(SottoConnect.Step.LocalDescription)
                reply(Kind.Offer, sdp = offer?.description)
            }
            is Handshake.Step.Accept -> {
                becomeConnecting()
                val connection = makeConnection()
                describe { connection.setRemoteDescription(it, lowDelay(SessionDescription.Type.OFFER, step.offer)) }
                reach(SottoConnect.Step.RemoteDescription)
                val answer = describe { connection.createAnswer(it, MediaConstraints()) }
                reach(SottoConnect.Step.SoundAsked)
                describe { connection.setLocalDescription(it, answer) }
                reach(SottoConnect.Step.LocalDescription)
                reply(Kind.Answer, sdp = answer?.description)
            }
            is Handshake.Step.Complete -> {
                val connection = connection ?: return
                reach(SottoConnect.Step.SoundAsked)
                describe { connection.setRemoteDescription(it, lowDelay(SessionDescription.Type.ANSWER, step.answer)) }
                reach(SottoConnect.Step.RemoteDescription)
            }
            is Handshake.Step.Add -> {
                val candidate = step.candidate
                connection?.addIceCandidate(IceCandidate(candidate.mid, candidate.line ?: 0, candidate.sdp.orEmpty()))
            }
            Handshake.Step.End -> end(Ending.PeerLeft)
        }
    }

    private fun lowDelay(type: SessionDescription.Type, sdp: String) = SessionDescription(type, LowDelay.rewrite(sdp))

    /** Waits for WebRTC's answer to `ask`. It is a description only if one was asked for */
    private suspend fun describe(ask: (SdpObserver) -> Unit): SessionDescription? = suspendCancellableCoroutine { waiting ->
        ask(object : SdpObserver {
            override fun onCreateSuccess(description: SessionDescription) = waiting.resume(description)
            override fun onSetSuccess() = waiting.resume(null)
            override fun onCreateFailure(error: String) = waiting.resumeWithException(Refused(error))
            override fun onSetFailure(error: String) = waiting.resumeWithException(Refused(error))
        })
    }

    private fun reply(type: Kind, sdp: String? = null, mid: String? = null, line: Int? = null) {
        send(SottoSignal(handshake.me, handshake.peer, type, sdp, mid, line))
    }

    private fun becomeConnecting() {
        if (state.value != State.Waiting) return
        began = Began(clock = SystemClock.elapsedRealtimeNanos() / 1e6, wall = System.currentTimeMillis().toDouble())
        mutableState.value = State.Connecting
        deadline = scope.launch {
            delay(CONNECT_TIMEOUT_MS)
            end(Ending.Failed)
        }
    }

    /** For all threads of WebRTC. Takes the time before it waits for the main thread */
    private fun reach(step: SottoConnect.Step) {
        val now = SystemClock.elapsedRealtimeNanos() / 1e6
        scope.launch { began?.let { began -> mutableConnect.update { it.reach(step, now - began.clock) } } }
    }

    private fun makeConnection(): PeerConnection {
        initialize(context)
        borrowed = Borrowed(audio.mode, @Suppress("DEPRECATION") audio.isSpeakerphoneOn)
        audio.mode = AudioManager.MODE_IN_COMMUNICATION

        val audioDevice = JavaAudioDeviceModule.builder(context).createAudioDeviceModule()
        val factory = PeerConnectionFactory.builder().setAudioDeviceModule(audioDevice).createPeerConnectionFactory()
        this.audioDevice = audioDevice
        this.factory = factory

        val servers = iceServers.map {
            PeerConnection.IceServer.builder(it.urls).setUsername(it.username).setPassword(it.credential).createIceServer()
        }
        val configuration = PeerConnection.RTCConfiguration(servers).apply {
            sdpSemantics = PeerConnection.SdpSemantics.UNIFIED_PLAN
            iceTransportsType = PeerConnection.IceTransportsType.RELAY
            // The keys do not wait for the checks, two trips less. See "One setting helps" in bench/results/relay-facts.md
            presumeWritableWhenFullyRelayed = true
        }
        val connection = factory.createPeerConnection(configuration, Events()) ?: throw Refused("no connection")
        this.connection = connection

        val source = factory.createAudioSource(MediaConstraints())
        val microphone = factory.createAudioTrack("microphone", source)
        this.source = source
        this.microphone = microphone
        applyMute()
        connection.addTrack(microphone, listOf("sotto"))
        connection.transceivers.forEach { silenceIfNeeded(it.receiver) }

        applySpeaker()
        relayPing = iceServers.firstOrNull()?.urls?.firstOrNull()?.let(RelayPing::of)
        return connection
    }

    private fun applyMute() {
        microphone?.setEnabled(!(isMuted.value || isSilent))
    }

    private fun silenceIfNeeded(receiver: RtpReceiver) {
        if (isSilent) (receiver.track() as? AudioTrack)?.setVolume(0.0)
    }

    private fun applySpeaker() {
        if (connection == null) return
        @Suppress("DEPRECATION")
        audio.isSpeakerphoneOn = isSpeakerOn.value
    }

    private fun connectionChanged(newState: PeerConnection.PeerConnectionState) {
        when (newState) {
            PeerConnection.PeerConnectionState.CONNECTED -> {
                deadline?.cancel()
                mutableState.value = State.Connected
                if (ticks == null) ticks = scope.launch { while (isActive) { tick(); delay(1000) } }
            }
            PeerConnection.PeerConnectionState.DISCONNECTED -> mutableState.value = State.Connecting
            PeerConnection.PeerConnectionState.FAILED -> end(Ending.Failed)
            else -> Unit
        }
    }

    private suspend fun readStats(): SottoReading? {
        val connection = connection ?: return null
        val began = began ?: return null
        val report = suspendCancellableCoroutine { waiting -> connection.getStats { waiting.resume(it) } }
        val reading = SottoReading.of(report.statsMap.mapValues { SottoReading.Stat(it.value.type, it.value.members) })
        mutableConnect.update { it.reach(reading, report.timestampUs / 1000 - began.wall) }
        return reading
    }

    private suspend fun tick() {
        mutableReading.value = readStats()?.copy(relayRoundTrip = relayPing?.next()) ?: return
    }

    private fun end(ending: Ending) {
        if (state.value is State.Ended) return
        if (ending != Ending.PeerLeft && handshake.peer != null) reply(Kind.Bye)
        scope.cancel()
        signals.close()
        relayPing?.close()
        receiver?.dispose()
        connection?.dispose()
        microphone?.dispose()
        source?.dispose()
        factory?.dispose()
        audioDevice?.release()
        receiver = null
        connection = null
        microphone = null
        source = null
        factory = null
        audioDevice = null
        relayPing = null
        borrowed?.let {
            @Suppress("DEPRECATION")
            audio.isSpeakerphoneOn = it.isSpeakerphoneOn
            audio.mode = it.mode
        }
        borrowed = null
        mutableState.value = State.Ended(ending)
    }

    /** WebRTC calls these on a thread of its own */
    private inner class Events : PeerConnection.Observer {
        override fun onConnectionChange(newState: PeerConnection.PeerConnectionState) {
            if (newState == PeerConnection.PeerConnectionState.CONNECTED) reach(SottoConnect.Step.DtlsConnected)
            scope.launch { connectionChanged(newState) }
        }

        /** Not `onIceConnectionChange`: that says connected only after DTLS */
        override fun onStandardizedIceConnectionChange(newState: PeerConnection.IceConnectionState) {
            if (newState == PeerConnection.IceConnectionState.CONNECTED) reach(SottoConnect.Step.IceConnected)
        }

        override fun onIceCandidate(candidate: IceCandidate) {
            reach(SottoConnect.Step.RelayCandidate)
            scope.launch { reply(Kind.Candidate, candidate.sdp, candidate.sdpMid, candidate.sdpMLineIndex) }
        }

        override fun onAddTrack(receiver: RtpReceiver, mediaStreams: Array<MediaStream>) {
            silenceIfNeeded(receiver)
            scope.launch { this@SottoCall.receiver = receiver }
            receiver.SetObserver {
                reach(SottoConnect.Step.FirstPacket)
                scope.launch {
                    // Long enough for the first sound to be played
                    delay(100)
                    readStats()
                }
            }
        }

        override fun onSignalingChange(newState: PeerConnection.SignalingState) = Unit
        override fun onIceConnectionChange(newState: PeerConnection.IceConnectionState) = Unit
        override fun onIceConnectionReceivingChange(receiving: Boolean) = Unit
        override fun onIceGatheringChange(newState: PeerConnection.IceGatheringState) = Unit
        override fun onIceCandidatesRemoved(candidates: Array<IceCandidate>) = Unit
        override fun onAddStream(stream: MediaStream) = Unit
        override fun onRemoveStream(stream: MediaStream) = Unit
        override fun onDataChannel(dataChannel: DataChannel) = Unit
        override fun onRenegotiationNeeded() = Unit
    }

    private companion object {
        const val TAG = "SottoCall"
        const val CONNECT_TIMEOUT_MS = 20_000L
        var isInitialized = false

        /** Loads the library. Once is enough for the app */
        fun initialize(context: Context) {
            if (isInitialized) return
            PeerConnectionFactory.initialize(PeerConnectionFactory.InitializationOptions.builder(context).createInitializationOptions())
            isInitialized = true
        }
    }
}
