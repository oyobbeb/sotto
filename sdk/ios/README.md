# SottoKit

One voice call between two iPhones through a TURN relay, as a Swift package for iOS 18 and later. `SottoCall` makes the call,
`SottoSignal` is what the two phones send each other over a connection of yours, `SottoReading` holds the numbers of a
running call, and `SottoConnect` how long it took to connect. The package sets the sound block and the 5 ms packets that
[On iOS](../../webrtc/README.md#on-ios) asks for.

A call keeps its state as state: `state`, `isMuted`, `isSpeakerOn`, `connect` and `reading`. A SwiftUI view that reads
them follows them, and other code follows one with `for await state in call.values(of: \.state)`, which ends when the call
has. Only the call changes them, and the app asks it with `setMuted`, `setSpeakerOn` and `hangUp`. The
[Android kit](../android) has the same state and the same functions.

Build the library first, from the top folder of this repo: `webrtc/build.sh <path>/webrtc-checkout/src ios`. It puts
`WebRTC.xcframework` into `vendor/ios`, where `Package.swift` in the top folder looks for it. `vendor/` is not in git, so an
app has to add the package as a folder on disk. By its address the package does not resolve yet.

## How long a connect took

`SottoCall.connect` has the time of every step, in ms since the first signal of the other phone came in. It fills up while
the call connects and is complete at the second reading, about a second after `connected`.

| Step | Taken from |
|---|---|
| `localDescription`, `remoteDescription` | The completion of `setLocalDescription` and `setRemoteDescription` |
| `soundAsked` | Just before the second of the two. WebRTC starts the sound device before that one completes |
| `sessionAsked` | `audioSessionDidStartPlayOrRecord` of `RTCAudioSessionDelegate`. It comes after the audio unit is made and before the audio session is touched, so it does not mean that sound runs |
| `sessionActive` | `audioSession(_:didSetActive:)` of the same delegate |
| `speakerRunning` | getStats, `totalSamplesReceived`: the report's time minus the length of sound that the audio unit has asked for |
| `microphoneRunning` | getStats, `totalSamplesDuration` of the `media-source`, in the same way. WebRTC drops the microphone until `dtlsConnected`, so this is not how fast the hardware is |
| `relayCandidate` | The first `didGenerate` |
| `iceConnected` | `didChangeStandardizedIceConnectionState`. The older `didChange RTCIceConnectionState` waits for DTLS |
| `dtlsConnected` | `didChange RTCPeerConnectionState`, which needs both |
| `firstPacket` | `didReceiveFirstPacketForMediaType` of `RTCRtpReceiverDelegate` |
| `firstSound` | getStats, `jitterBufferEmittedCount` and `concealedSamples`, in the same way as the speaker |

The three from getStats are good to about 10 ms and rather too early, so `firstSound` can come out just before `firstPacket`.
In three simulator calls, on both sides, `speakerRunning` was within 5 ms of "Started audio unit" in WebRTC's own log.

`soundStart` is `speakerRunning` minus `soundAsked`. `setCategory` is the one part of the sound that runs before the first
signal, in `prepare`. The delay of the speaker itself is not in here, see `outputLatency` in `SottoReading`.
