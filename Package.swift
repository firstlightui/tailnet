// swift-tools-version:5.9
import PackageDescription

// This repository is also a Swift package, so NativePHP can add TailscaleKit
// (tailscale/libtailscale, BSD-3-Clause) to the app as a prebuilt binary and
// builds never need Go. The binary is an asset on the matching release; see
// "Rebuilding TailscaleKit" in README.md.
let package = Package(
    name: "TailscaleKit",
    platforms: [.iOS("18.1")],
    products: [.library(name: "TailscaleKit", targets: ["TailscaleKit"])],
    targets: [
        .binaryTarget(
            name: "TailscaleKit",
            url: "https://github.com/firstlightui/tailnet/releases/download/v1.0.0-beta3/TailscaleKit.xcframework.zip",
            checksum: "e97b41fd1e86dd3ad07037be0c70e4a442636b79b0d72aadc3a029fd307782be"
        ),
    ]
)
