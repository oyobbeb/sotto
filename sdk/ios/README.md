# SottoKit

One voice call between two iPhones through a TURN relay, as a Swift package for iOS 18 and later. `SottoCall` makes the call,
`SottoSignal` is what the two phones send each other over a connection of yours, and `SottoReading` holds the numbers of a
running call. The package sets the sound block and the 5 ms packets that [On iOS](../../webrtc/README.md#on-ios) asks for.

Build the library first, from the top folder of this repo: `webrtc/build.sh <path>/webrtc-checkout/src ios`. It puts
`WebRTC.xcframework` into `vendor/ios`, where `Package.swift` in the top folder looks for it. `vendor/` is not in git, so an
app has to add the package as a folder on disk. By its address the package does not resolve yet.
