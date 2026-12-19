// swift-tools-version: 6.2
import PackageDescription

let swiftSettings: [SwiftSetting] = [
    .swiftLanguageMode(.v5),
    .defaultIsolation(MainActor.self),
]

let package = Package(
    name: "SottoKit",
    platforms: [.iOS(.v18)],
    products: [
        .library(name: "SottoKit", targets: ["SottoKit"]),
    ],
    targets: [
        // Not in git. webrtc/build.sh makes it, see sdk/ios/README.md
        .binaryTarget(name: "WebRTC", path: "vendor/ios/WebRTC.xcframework"),
        .target(name: "SottoKit", dependencies: ["WebRTC"], path: "sdk/ios/Sources/SottoKit", swiftSettings: swiftSettings),
        .testTarget(
            name: "SottoKitTests", dependencies: ["SottoKit", "WebRTC"], path: "sdk/ios/Tests/SottoKitTests", swiftSettings: swiftSettings
        ),
    ]
)
