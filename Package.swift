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
            url: "https://github.com/firstlightui/tailnet/releases/download/v1.0.0-beta2/TailscaleKit.xcframework.zip",
            checksum: "490391d7666fe9f55adbb141ac7ad6c034cbd743f41589bb355c42c63d9bacc5"
        ),
    ]
)
