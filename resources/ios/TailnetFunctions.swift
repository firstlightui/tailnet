import Foundation
import TailscaleKit

/// Sends TailscaleKit's Swift logs to NSLog and tsnet's Go logs to stdout,
/// which Xcode and `log stream` both show.
struct TailnetLogger: LogSink {
    var logFileHandle: Int32? = STDOUT_FILENO

    func log(_ message: String) {
        NSLog("[Tailnet] %@", message)
    }
}

/// Owns the app's single Tailscale node. TailscaleKit runs tsnet in-process
/// and serves a SOCKS5 proxy on loopback, so no VPN or entitlement is needed.
final class TailnetManager: @unchecked Sendable {
    static let shared = TailnetManager()

    private let lock = NSLock()
    private var node: TailscaleNode?
    private var starting = false
    private var snapshot: [String: Any] = ["state": "stopped"]

    private var stateDir: URL {
        FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("tailnet", isDirectory: true)
    }

    func status() -> [String: Any] {
        lock.withLock { snapshot }
    }

    func start(authKey: String?, hostName: String) -> [String: Any] {
        let begin: Bool = lock.withLock {
            guard node == nil, !starting else { return false }
            starting = true
            snapshot = ["state": "starting"]
            return true
        }
        if begin {
            publish()
            Task.detached { await self.bringUp(authKey: authKey, hostName: hostName) }
        }
        return status()
    }

    func signOut() {
        let current: TailscaleNode? = lock.withLock {
            let n = node
            node = nil
            snapshot = ["state": "stopped"]
            return n
        }
        if let current {
            Task.detached { try? await current.close() }
        }
        try? FileManager.default.removeItem(at: stateDir)
        publish()
    }

    private func bringUp(authKey: String?, hostName: String) async {
        do {
            var dir = stateDir
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            // The node key is this device's tailnet identity: never back it up.
            var values = URLResourceValues()
            values.isExcludedFromBackup = true
            try dir.setResourceValues(values)

            let key = (authKey?.isEmpty ?? true) ? nil : authKey
            let config = Configuration(
                hostName: hostName,
                path: dir.path,
                authKey: key,
                controlURL: kDefaultControlURL,
                ephemeral: false
            )
            let node = try TailscaleNode(config: config, logger: TailnetLogger())
            lock.withLock { self.node = node }

            // Blocks until the node is logged in and connected.
            try await node.up()

            let loopback = try await node.loopback()
            let addrs = try await node.addrs()
            lock.withLock {
                starting = false
                snapshot = [
                    "state": "running",
                    "ip4": addrs.ip4 ?? "",
                    "ip6": addrs.ip6 ?? "",
                    "proxyHost": loopback.ip ?? "127.0.0.1",
                    "proxyPort": loopback.port ?? 0,
                    "proxyCredential": loopback.proxyCredential,
                ]
            }
        } catch {
            lock.withLock {
                starting = false
                node = nil
                snapshot = ["state": "error", "error": "\(error)"]
            }
        }
        publish()
    }

    private func publish() {
        let s = status()
        var payload: [String: Any] = ["state": s["state"] ?? "stopped"]
        if let ip4 = s["ip4"] { payload["ip4"] = ip4 }
        if let error = s["error"] { payload["error"] = error }
        DispatchQueue.main.async {
            LaravelBridge.shared.send?("FirstlightUI\\Tailnet\\Events\\TailnetStateChanged", payload)
        }
    }
}

enum TailnetFunctions {
    class Start: BridgeFunction {
        func execute(parameters: [String: Any]) throws -> [String: Any] {
            let authKey = parameters["authKey"] as? String
            let hostName = parameters["hostName"] as? String ?? "nativephp-app"
            return BridgeResponse.success(data: TailnetManager.shared.start(authKey: authKey, hostName: hostName))
        }
    }

    class Status: BridgeFunction {
        func execute(parameters: [String: Any]) throws -> [String: Any] {
            BridgeResponse.success(data: TailnetManager.shared.status())
        }
    }

    class SignOut: BridgeFunction {
        func execute(parameters: [String: Any]) throws -> [String: Any] {
            TailnetManager.shared.signOut()
            return BridgeResponse.success(data: ["state": "stopped"])
        }
    }
}
