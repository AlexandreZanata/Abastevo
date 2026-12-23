import Foundation

/// B-BR-C07. The row of actions inside a community price card, for a person with an account.
/// It changes only after the server answered; the last numbers stay in place, disabled, while something is sent.
public struct CommunityPriceActions: Equatable, Sendable {
    public enum Display: Equatable, Sendable {
        case loading
        case votes(CommunityHelpfulnessTally, enabled: Bool)
        case own(CommunityHelpfulnessTally?)
        case rejected
    }

    public private(set) var confirmed = false
    public private(set) var reported = false
    /// The service received a confirmation or a report.
    public private(set) var received = false
    private var tally: CommunityHelpfulnessTally?
    private var busy = true
    private var own = false
    private var rejected = false

    public init() {}

    public var display: Display {
        if own { return .own(tally) }
        if rejected { return .rejected }
        guard let tally else { return .loading }
        return .votes(tally, enabled: !busy)
    }

    public mutating func began() {
        if rejected { tally = nil }
        busy = true
        rejected = false
        received = false
    }

    public mutating func loaded(_ value: CommunityHelpfulnessTally) {
        tally = value
        own = value.ownContribution == true
        busy = false
    }

    public mutating func accepted(_ receipt: CommunityObservationReceipt) {
        busy = false
        switch receipt {
        case .confirmation:
            confirmed = true
            received = true
        case .dispute:
            reported = true
            received = true
        case .helpfulness(let value), .removedHelpfulness(let value):
            tally = value
        }
    }

    public mutating func failed(_ error: Error) {
        busy = false
        if let refusal = error as? SignedTransportError, case .refused(_, let code?, _) = refusal {
            switch code {
            case "community.self-vote", "community.self-confirmation":
                own = true
                return
            case "community.already-confirmed":
                confirmed = true
                return
            default: break
            }
        }
        rejected = true
    }
}
