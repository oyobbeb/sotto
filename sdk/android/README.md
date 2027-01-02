# SottoKit for Android

The [iOS kit](../ios) in Kotlin, for Android 8 and later: `SottoCall` makes one voice call through a TURN relay,
`SottoSignal` is what the two phones send each other over a connection of yours, `SottoReading` holds the numbers of a
running call, and `SottoConnect` how long it took to connect.

A call keeps its state as state, the same way as on iOS. `state`, `isMuted`, `isSpeakerOn`, `connect` and `reading` are
`StateFlow`s to read or collect. Only the call changes them, and the app asks it with its functions:

```kotlin
val call = SottoCall(context, iceServers) { signal -> socket.send(Json.encodeToString(signal)) }
call.greet()                                  // each time the signalling connection opens
call.receive(Json.decodeFromString(frame))    // every frame that comes in
call.setMuted(true)
call.state.collect { if (it is SottoCall.State.Ended) leave() }
call.hangUp()                                 // always, when you let go of it
```

The app asks the person for the microphone before the call.

## Where it stands

No call has connected with it yet. On an emulator and with the real library, `SottoCall` makes an offer, answers the
offer of the iOS kit, borrows the phone's sound and gives it back, and hangs up. The other parts are tested on the JVM.
Both use the same signals and the same real offer as the iOS kit ([`sdk/wire`](../wire)):

```sh
cd sdk/android
./gradlew testDebugUnitTest
./gradlew phoneDebugAndroidTest   # starts an emulator with no window and no sound, and stops it again
```

What is missing next to the iOS kit:

- The library. WebRTC builds for Android on Linux only, so `webrtc/build.sh <checkout>/src android` runs there, and
  [android.yml](../../.github/workflows/android.yml) runs it on GitHub. The kit looks for `vendor/android/libwebrtc.aar`.
- Short blocks. The Android library is the `player` build: our jitter buffer, blocks of 10 ms, and WebRTC's own echo
  cancelling. Blocks of 2.5 ms need Android's fast sound path (AAudio), which the Java API of WebRTC does not reach.
- The loudspeaker does not go off by itself when earphones go in, and other apps' sound is not asked to stop.
