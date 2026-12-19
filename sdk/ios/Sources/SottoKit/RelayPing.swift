import Foundation
import Network
import os

/// The round trip to the relay alone. getStats only has the one to the other phone, so this one is measured with STUN
/// Binding requests, which a TURN server answers
nonisolated final class RelayPing: Sendable {
    private struct Flight {
        var id = Data()
        var sentAt = ContinuousClock.now
        var roundTrip: Double?
    }

    private let connection: NWConnection
    private let flight = OSAllocatedUnfairLock(initialState: Flight())

    /// `url` is "turn:<host>:<port>?transport=udp"
    init?(url: String) {
        let address = url.dropFirst("turn:".count).prefix { $0 != "?" }.split(separator: ":")
        guard url.hasPrefix("turn:"), address.count == 2, let port = NWEndpoint.Port(String(address[1])) else { return nil }
        connection = NWConnection(host: NWEndpoint.Host(String(address[0])), port: port, using: .udp)
        connection.start(queue: DispatchQueue(label: "RelayPing"))
        receive()
    }

    deinit {
        connection.cancel()
    }

    /// Returns the round trip of the last request, in seconds, and sends a new one. nil if no answer has come yet
    func next() -> Double? {
        let id = Data((0..<12).map { _ in UInt8.random(in: .min ... .max) })
        let last = flight.withLock { flight in
            defer { flight = Flight(id: id) }
            return flight.roundTrip
        }
        connection.send(content: Data([0, 1, 0, 0, 0x21, 0x12, 0xA4, 0x42]) + id, completion: .idempotent)
        return last
    }

    private func receive() {
        connection.receiveMessage { [weak self] data, _, _, error in
            let now = ContinuousClock.now
            guard let self, error == nil else { return }
            if let data, data.count >= 20 {
                flight.withLock { flight in
                    guard data.dropFirst(8).prefix(12) == flight.id else { return }
                    flight.roundTrip = (now - flight.sentAt) / .seconds(1)
                }
            }
            receive()
        }
    }
}
