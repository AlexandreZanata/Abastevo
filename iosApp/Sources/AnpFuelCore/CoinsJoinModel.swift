import Foundation
import Observation

/// One tap on "Participar": sign-in when needed, then the location question of the system, then joining (B-BR-COIN-01).
/// A refused permission still joins; the wallet says that visits without location earn nothing.
@MainActor
@Observable
public final class CoinsJoinModel {
    public enum Step: Equatable, Sendable {
        case reading
        /// The screen opens the sign-in and calls `signInOpened`.
        case signIn
        case joining, joined
    }

    public private(set) var step = Step.reading
    public private(set) var error: CoinsFailure?
    public var isBusy: Bool { step != .reading }

    private let services: CoinsServices
    private var awaitsSignIn = false

    public init(_ services: CoinsServices) { self.services = services }

    public func participate() async {
        guard !isBusy else { return }
        guard services.account.isSignedIn else { return show(.signIn) }
        await afterSignIn()
    }

    /// The sign-in screen is open; its result is known when this screen comes back.
    public func signInOpened() {
        awaitsSignIn = true
        show(.reading)
    }

    /// The screen is in front again. A sign-in that this screen did not ask for is no consent.
    public func returned() async {
        guard awaitsSignIn else { return }
        awaitsSignIn = false
        if services.account.isSignedIn { await afterSignIn(returned: true) }
    }

    /// `returned` from the sign-in: a session that still fails is told, never sent there again by itself.
    private func afterSignIn(returned: Bool = false) async {
        show(.joining)
        switch await services.account.wallet() {
        case .current(let wallet):
            guard wallet.enabled else { return show(.reading, .off) }
            // Someone who joined on another phone or before a new sign-in has nothing to decide here.
            guard !wallet.membership.joined else { return show(.joined) }
            // The question of the system comes only before a joining that can work. Whatever the answer, the choice stands.
            if !services.location.isPrecise { await services.location.ask() }
            let answer = await services.account.join(termsVersion: CoinsPolicy.termsVersion)
            show(answer.failure == nil ? .joined : .reading, answer.failure)
        case .failed(let failure), .lastKnown(_, _, let failure):
            failure == .sessionRequired && !returned ? show(.signIn) : show(.reading, failure)
        case nil:
            returned ? show(.reading, .sessionRequired) : show(.signIn)
        }
    }

    private func show(_ step: Step, _ error: CoinsFailure? = nil) {
        self.step = step
        self.error = error
    }
}
