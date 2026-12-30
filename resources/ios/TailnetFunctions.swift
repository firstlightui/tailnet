import Foundation
import Network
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
    private var hostName: String?
    private var checking = false
    private var revision = 0

    private init() {
        NotificationCenter.default.addObserver(forName: UIApplication.willEnterForegroundNotification,
                                               object: nil, queue: nil) { [weak self] _ in
            _ = self?.restart(checkFirst: true)
        }
    }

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
            self.hostName = hostName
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

    func restart(checkFirst: Bool = false) -> [String: Any] {
        lock.withLock {
            guard let hostName, let previous = lifecycle else { return snapshot }
            if checking && !checkFirst { checking = false }
            guard snapshot["state"] as? String == "running" ||
                    (!checkFirst && snapshot["state"] as? String == "error") else { return snapshot }
            checking = checkFirst
            publish(["state": "starting"])
            lifecycle = Task.detached {
                if let node = await previous.value {
                    if checkFirst, (try? await self.publishRunning(node, checking: true)) == true {
                        return node
                    }
                    try? await node.close()
                }
                self.lock.withLock { self.checking = false }
                guard !Task.isCancelled else { return nil }
                return await self.bringUp(authKey: nil, hostName: hostName)
            }
            return snapshot
        }
    }

    func signOut() {
        lock.withLock {
            hostName = nil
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
        var opened: TailscaleNode?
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
            opened = node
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
            guard try await publishRunning(node, checking: false) else { throw URLError(.cannotConnectToHost) }
            return node
        } catch {
            try? await opened?.close()
            lock.withLock {
                if !Task.isCancelled { publish(["state": "error", "error": "Unable to join the tailnet."]) }
            }
            return nil
        }
    }

    private func publishRunning(_ node: TailscaleNode, checking: Bool) async throws -> Bool {
        // Never query LocalAPI over the listener we are trying to diagnose.
        let backend = try JSONDecoder().decode(TailnetBackend.self, from: await node.statusJSON())
        guard backend.BackendState == "Running" else { return false }
        let addrs = try await node.addrs()
        let proxy = try await node.loopback()
        guard addrs.ip4 != nil || addrs.ip6 != nil,
              let host = proxy.ip, host == "127.0.0.1" || host == "::1",
              let port = proxy.port, let number = UInt16(exactly: port), number != 0,
              !proxy.proxyCredential.isEmpty else { return false }

        // Require SOCKS5 username/password negotiation, not just an open port.
        let connection = NWConnection(host: .init(host), port: .init(rawValue: number)!, using: .tcp)
        let queue = DispatchQueue.global()
        let ready = await withCheckedContinuation { continuation in
            connection.start(queue: queue)
            queue.asyncAfter(deadline: .now() + 2) { connection.cancel() }
            connection.send(content: Data([5, 1, 2]), completion: .idempotent)
            connection.receive(minimumIncompleteLength: 2, maximumLength: 2) { data, _, _, _ in
                connection.cancel()
                continuation.resume(returning: data == Data([5, 2]))
            }
        }
        return lock.withLock {
            guard ready, !Task.isCancelled, !checking || self.checking else { return false }
            self.checking = false
            publish(["state": "running", "ip4": addrs.ip4 ?? "", "ip6": addrs.ip6 ?? "",
                     "proxyHost": host, "proxyPort": port, "proxyCredential": proxy.proxyCredential])
            return true
        }
    }

    // Called under lock. Drop superseded login links and proxy credentials.
    private func publish(_ s: [String: Any]) {
        snapshot = s
        revision += 1
        let expected = revision
        DispatchQueue.main.async {
            if s["authUrl"] != nil || s["proxyCredential"] != nil,
               self.lock.withLock({ self.revision != expected }) { return }
            LaravelBridge.shared.send?("FirstlightUI\\Tailnet\\Events\\TailnetStateChanged", s)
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

    class Restart: BridgeFunction {
        func execute(parameters: [String: Any]) throws -> [String: Any] {
            BridgeResponse.success(data: TailnetManager.shared.restart())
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
