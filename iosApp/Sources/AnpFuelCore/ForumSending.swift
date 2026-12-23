import Foundation

// What the forum does with something the person sends: which command goes out, what stays after a failure and what
// the screen says meanwhile. The rules are Android's (`ForumDetailViewModel`, `ForumTopicFormViewModel`).

extension ForumPendingCommand {
    /// The command to send now. The same intent keeps the operation id of the one held, so a repetition is never applied
    /// twice; a changed one is a new operation. Nil while the wait asked by the server lasts.
    public static func next(_ intent: ForumCommand, held: ForumPendingCommand?, now: Date) -> ForumPendingCommand? {
        guard let held else { return ForumPendingCommand(intent: intent) }
        guard held.canRetry(at: now) else { return nil }
        return held.intent == intent ? held : ForumPendingCommand(intent: intent)
    }

    /// What stays to be sent again after a failure. A reaction does not: its count goes back and the next tap is a new one.
    public func keptAfterFailure(_ error: Error, now: Date) -> ForumPendingCommand? {
        if isReaction { return nil }
        var kept = self
        return kept.retainAfterFailure(error, now: now) ? kept : nil
    }

    /// The text changed on the server since it was read. A reaction has no revision to lose.
    public func needsReload(after error: Error) -> Bool {
        guard !isReaction, let refusal = error as? SignedTransportError, case .refused(409, _, _) = refusal else { return false }
        return true
    }

    private var isReaction: Bool {
        if case .reaction = intent { return true }
        return false
    }
}

public enum ForumThreads {
    /// A comment on the screen by its id: in the list, among the opened replies, or as the reply shown under a collapsed one.
    public static func comment(
        _ id: String, in comments: [ForumPublicComment], replies: [ForumPublicComment]
    ) -> ForumPublicComment? {
        comments.first { $0.id == id } ?? replies.first { $0.id == id }
            ?? comments.lazy.compactMap { $0.topReply?.comment }.first { $0.id == id }
    }
}

/// Where a topic sent from the form stands. The receipt comes only from the server.
public enum ForumTopicProgress: Equatable, Sendable {
    public enum Problem: Equatable, Sendable {
        case unavailable
        case rateLimited(untilMillis: Int64)
        case conflict
        case invalid
    }

    case sending
    case received
    case signInRequired
    case failed(Problem)

    /// `attemptsBefore` is how often the queue had tried when the person pressed the button, so an earlier failure is not
    /// taken for the answer to this press. A topic that nobody is sending counts as failed: the button never waits forever.
    public init?(_ item: CommunityOutboxItem?, attemptsBefore: Int, isDispatching: Bool) {
        guard let item else { return nil }
        switch item.status {
        case .accepted: self = .received
        case .draft: self = .signInRequired
        case .refused, .expired, .cancelled, .unconfirmed: self = .failed(Self.problem(item))
        case .pending:
            if item.attempts > attemptsBefore {
                self = Self.sessionEnded(item) ? .signInRequired : .failed(Self.problem(item))
            } else {
                self = isDispatching ? .sending : .failed(.unavailable)
            }
        }
    }

    /// The queue still holds this very topic. Anything else is a new one, as each change of the text is on Android.
    public static func sendsAgain(_ item: CommunityOutboxItem?, sameText: Bool) -> Bool {
        sameText && item?.status == .pending
    }

    private static func sessionEnded(_ item: CommunityOutboxItem) -> Bool {
        item.lastCode == "forum.auth-required" || item.lastCode == "http-401"
    }

    private static func problem(_ item: CommunityOutboxItem) -> Problem {
        switch item.lastCode ?? "" {
        case "forum.rate-limited", "forum.budget-exceeded", "http-429": return .rateLimited(untilMillis: item.nextEligibleMillis)
        case "forum.conflict", "http-409": return .conflict
        case "forum.bad-request", "forum.invalid", "http-400": return .invalid
        default: return .unavailable
        }
    }
}

/// The public name that the form proposes from the account. It stops as soon as the person writes another one.
public struct ForumAliasOffer: Equatable, Sendable {
    public private(set) var offered = ""

    public init() {}

    /// The text of the field once the account has this name, or none.
    public mutating func text(replacing current: String, with name: String?) -> String {
        guard current == offered else { return current }
        offered = name ?? ""
        return offered
    }
}

/// Whose text is in an open form. Signing in or out keeps it; another account or server starts again.
public struct ForumTopicDraftOwner: Equatable, Sendable {
    private let origin: String
    private let accountId: String?

    public init(origin: String, accountId: String?) {
        self.origin = origin
        self.accountId = accountId
    }

    public func keepsDraft(for next: ForumTopicDraftOwner) -> Bool {
        guard origin == next.origin else { return false }
        return accountId == nil || next.accountId == nil || accountId == next.accountId
    }
}

extension CommunityOutbox {
    /// Comments of this device that the server took and nobody can read yet.
    public static func commentsInModeration(_ items: [CommunityOutboxItem], postId: String) -> [CommunityOutboxItem] {
        items.filter {
            $0.kind == .forumComment && $0.status == .accepted && $0.serverState != "PUBLISHED" && $0.text?.postId == postId
        }
    }
}

extension HttpClientError {
    /// True without a connection. A server that answers with an error or asks to wait is not offline.
    public static func isOffline(_ error: Error) -> Bool {
        error is URLError || (error as? HttpClientError) == .unavailable
    }
}
