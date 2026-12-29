import Foundation
import TailscaleKit
import UIKit

private struct TailnetBackend: Decodable {
    let BackendState: String
    let AuthURL: String?

    func progress(interactive: Bool) -> [String: String] {
        if BackendState == "NeedsMachineAuth" { return ["state": "needs_machine_auth"] }
        if interactive, BackendState == "NeedsLogin", let url = AuthURL,
           url.wholeMatch(of: #/https://login\.tailscale\.com/a/[A-Za-z0-9_-]+/#) != nil {
            return ["state": "needs_login", "authUrl": url]
        }
        return ["state": "starting"]
    }
}

/// Owns the app's single Tailscale node. TailscaleKit runs tsnet in-process
/// and serves a SOCKS5 proxy on loopback, so no VPN or entitlement is needed.
final class TailnetManager: @unchecked Sendable {
    static let shared = TailnetManager()

    private let lock = NSLock()
    private var lifecycle: Task<TailscaleNode?, Never>?
    private var snapshot: [String: Any] = ["state": "stopped"]

    private var stateDir: URL {
        FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("tailnet", isDirectory: true)
    }

    func status() -> [String: Any] {
        lock.withLock { snapshot }
    }

    func start(authKey: String?, hostName: String) -> [String: Any] {
        lock.withLock {
            guard snapshot["state"] as? String == "stopped" || snapshot["state"] as? String == "error" else { return snapshot }
            let previous = lifecycle
            publish(["state": "starting"])
            lifecycle = Task.detached {
                _ = await previous?.value
                guard !Task.isCancelled else { return nil }
                return await self.bringUp(authKey: authKey, hostName: hostName)
            }
            return snapshot
        }
    }

    func signOut() {
        lock.withLock {
            let previous = lifecycle
            previous?.cancel()
            // Serialize close and deletion with any immediate restart.
            lifecycle = Task.detached {
                if let node = await previous?.value { try? await node.close() }
                try? FileManager.default.removeItem(at: self.stateDir)
                return nil
            }
            publish(["state": "stopped"])
        }
    }

    private func bringUp(authKey: String?, hostName: String) async -> TailscaleNode? {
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
                controlURL: tailnetPrivateControlURL,
                ephemeral: false
            )
            let node = try TailscaleNode(config: config, logger: nil)
            // Initialisation starts tsnet. Never open loopback while signing in.
            var deadline: ContinuousClock.Instant? = .now + .seconds(90)
            while true {
                try Task.checkCancellation()
                let backend = try JSONDecoder().decode(TailnetBackend.self, from: await node.statusJSON())
                let progress = backend.progress(interactive: key == nil)
                lock.withLock {
                    if !Task.isCancelled, snapshot as? [String: String] != progress { publish(progress) }
                }
                if backend.BackendState == "Running" { break }
                if progress["state"] != "starting" {
                    deadline = nil
                } else if let deadline {
                    guard ContinuousClock.now < deadline else { throw URLError(.timedOut) }
                } else {
                    deadline = .now + .seconds(90)
                }
                try await Task.sleep(for: .seconds(1))
            }
            try Task.checkCancellation()
            // Running is already confirmed. up() could block sign-out indefinitely
            // if the node drops back to NeedsLogin between these calls.
            let loopback = try await node.loopback()
            let addrs = try await node.addrs()
            lock.withLock {
                guard !Task.isCancelled else { return }
                publish([
                    "state": "running",
                    "ip4": addrs.ip4 ?? "",
                    "ip6": addrs.ip6 ?? "",
                    "proxyHost": loopback.ip ?? "127.0.0.1",
                    "proxyPort": loopback.port ?? 0,
                    "proxyCredential": loopback.proxyCredential,
                ])
            }
            return node
        } catch {
            lock.withLock {
                if !Task.isCancelled { publish(["state": "error", "error": "Unable to join the tailnet."]) }
            }
            return nil
        }
    }

    // Called under lock. A queued login event must not reveal a superseded link.
    private func publish(_ s: [String: Any]) {
        snapshot = s
        var payload: [String: Any] = ["state": s["state"] ?? "stopped"]
        if let ip4 = s["ip4"] { payload["ip4"] = ip4 }
        if let error = s["error"] { payload["error"] = error }
        let link = s["authUrl"] as? String
        payload["authUrl"] = link
        DispatchQueue.main.async {
            if let link, self.status()["authUrl"] as? String != link { return }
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

    class OpenLogin: BridgeFunction {
        func execute(parameters: [String: Any]) throws -> [String: Any] {
            guard let link = TailnetManager.shared.status()["authUrl"] as? String, let url = URL(string: link) else {
                return BridgeResponse.success(data: ["opened": false])
            }
            DispatchQueue.main.async {
                guard TailnetManager.shared.status()["authUrl"] as? String == link else { return }
                UIApplication.shared.open(url)
            }
            return BridgeResponse.success(data: ["opened": true])
        }
    }

    class SignOut: BridgeFunction {
        func execute(parameters: [String: Any]) throws -> [String: Any] {
            TailnetManager.shared.signOut()
            return BridgeResponse.success(data: ["state": "stopped"])
        }
    }
}
