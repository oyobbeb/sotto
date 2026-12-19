/// One signal that two phones send each other
public nonisolated struct SottoSignal: Codable, Equatable, Sendable {
    public enum Kind: String, Codable, Sendable { case hello, offer, answer, candidate, bye }

    public var from: String
    /// If nil, the signal is for everyone in the same room
    public var to: String?
    public var type: Kind
    /// The description of an offer or answer, or the line of a candidate
    public var sdp: String?
    public var mid: String?
    public var line: Int32?

    public init(from: String, to: String? = nil, type: Kind, sdp: String? = nil, mid: String? = nil, line: Int32? = nil) {
        self.from = from
        self.to = to
        self.type = type
        self.sdp = sdp
        self.mid = mid
        self.line = line
    }
}

/// Decides who the peer is and who makes the offer. The signalling server only passes frames on, and not always in order
nonisolated struct Handshake {
    enum Step: Equatable {
        case greet
        case offer
        case accept(offer: String)
        case complete(answer: String)
        case add(SottoSignal)
        case end
    }

    let me: String
    private(set) var peer: String?
    private var isDescribed = false
    private var early: [SottoSignal] = []

    init(me: String) {
        self.me = me
    }

    /// The phone with the smaller id makes the offer
    var offers: Bool { peer.map { me < $0 } ?? false }

    mutating func receive(_ signal: SottoSignal) -> [Step] {
        guard signal.from != me, signal.to == nil || signal.to == me else { return [] }
        if signal.type == .candidate, !isDescribed {
            early.append(signal)
            return []
        }
        let isNew = peer == nil && (signal.type == .hello || signal.type == .offer)
        if isNew { peer = signal.from }
        guard signal.from == peer else { return [] }

        switch signal.type {
        case .hello:
            guard isNew else { return [] }
            // A hello that names me is an answer from someone who already knows me
            return (signal.to == nil ? [.greet] : []) + (offers ? [.offer] : [])
        case .offer:
            guard !offers, let sdp = signal.sdp else { return [] }
            return describe(.accept(offer: sdp))
        case .answer:
            guard offers, let sdp = signal.sdp else { return [] }
            return describe(.complete(answer: sdp))
        case .candidate:
            return [.add(signal)]
        case .bye:
            return [.end]
        }
    }

    private mutating func describe(_ step: Step) -> [Step] {
        guard !isDescribed else { return [] }
        isDescribed = true
        defer { early = [] }
        return [step] + early.filter { $0.from == peer }.map(Step.add)
    }
}
