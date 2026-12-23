import Foundation
import XCTest
@testable import AnpFuelCore

final class ForumSendingTests: XCTestCase {
    private let commentId = "33333333-3333-4333-8333-333333333333"
    private let replyId = "55555555-5555-4555-8555-555555555555"
    private let postId = "44444444-4444-4444-8444-444444444444"
    private let now = Date(timeIntervalSince1970: 1_000)

    // MARK: - Commands

    private func edit(_ text: String) -> ForumCommand { .editComment(commentId: commentId, revision: 1, text: text) }

    func testAChangedTextIsANewCommandAndTheSameOneKeepsItsId() throws {
        let first = try XCTUnwrap(ForumPendingCommand.next(edit("um"), held: nil, now: now))
        let held = try XCTUnwrap(first.keptAfterFailure(SignedTransportError.offline, now: now))
        XCTAssertEqual(ForumPendingCommand.next(edit("um"), held: held, now: now)?.operationId, first.operationId)
        let changed = try XCTUnwrap(ForumPendingCommand.next(edit("dois"), held: held, now: now))
        XCTAssertNotEqual(changed.operationId, first.operationId)
        XCTAssertEqual(changed.intent, edit("dois"))
        let removal = ForumCommand.removeTopic(topicId: postId, revision: 3)
        XCTAssertEqual(ForumPendingCommand.next(removal, held: held, now: now)?.intent, removal)
    }

    func testTheWaitOfTheServerHoldsForAChangedTextToo() throws {
        let first = try XCTUnwrap(ForumPendingCommand.next(edit("um"), held: nil, now: now))
        let refusal = SignedTransportError.refused(status: 429, code: "forum.rate-limited", retryAfterSeconds: 30)
        let held = try XCTUnwrap(first.keptAfterFailure(refusal, now: now))
        XCTAssertNil(ForumPendingCommand.next(edit("dois"), held: held, now: now.addingTimeInterval(29)))
        XCTAssertNil(ForumPendingCommand.next(edit("um"), held: held, now: now.addingTimeInterval(29)))
        XCTAssertNotNil(ForumPendingCommand.next(edit("dois"), held: held, now: now.addingTimeInterval(30)))
    }

    func testAReactionThatFailsIsNotKept() {
        let like = ForumPendingCommand(intent: .reaction(target: .post(postId), reaction: .like))
        XCTAssertNil(like.keptAfterFailure(SignedTransportError.offline, now: now))
        XCTAssertNil(like.keptAfterFailure(
            SignedTransportError.refused(status: 429, code: nil, retryAfterSeconds: 30), now: now
        ))
        let conflict = SignedTransportError.refused(status: 409, code: "forum.conflict", retryAfterSeconds: nil)
        XCTAssertNil(ForumPendingCommand(intent: edit("um")).keptAfterFailure(conflict, now: now))
        XCTAssertTrue(ForumPendingCommand(intent: edit("um")).needsReload(after: conflict))
        XCTAssertFalse(like.needsReload(after: conflict))
        XCTAssertFalse(ForumPendingCommand(intent: edit("um")).needsReload(after: SignedTransportError.offline))
    }

    // MARK: - Comments on screen

    private func comment(_ id: String, parent: String? = nil, preview: ForumPublicReplyPreview? = nil) -> ForumPublicComment {
        ForumPublicComment(
            id: id, postId: postId, parentId: parent, publicAlias: "Ana", bodyText: "Texto", createdAt: "2026-12-22T10:00:00Z",
            depth: parent == nil ? 0 : 1, revision: 2, replyCount: preview == nil ? 0 : 3, likeCount: 0, dislikeCount: 0,
            topReply: preview
        )
    }

    func testTheReplyShownUnderACollapsedCommentIsFoundWithItsRevision() {
        let preview = ForumPublicReplyPreview(
            id: replyId, postId: postId, parentId: commentId, publicAlias: "Ana", bodyText: "Resposta",
            createdAt: "2026-12-22T10:00:00Z", depth: 1, revision: 7, replyCount: 0, likeCount: 0, dislikeCount: 0
        )
        let parent = comment(commentId, preview: preview)
        XCTAssertEqual(ForumThreads.comment(replyId, in: [parent], replies: [])?.revision, 7)
        XCTAssertEqual(ForumThreads.comment(replyId, in: [parent], replies: [])?.parentId, commentId)
        XCTAssertEqual(ForumThreads.comment(commentId, in: [parent], replies: [])?.revision, 2)
        let opened = comment(replyId, parent: commentId)
        XCTAssertEqual(ForumThreads.comment(replyId, in: [parent], replies: [opened])?.revision, 2, "the loaded reply is newer")
        XCTAssertNil(ForumThreads.comment(postId, in: [parent], replies: [opened]))
        XCTAssertEqual(parent.removing(replyId: replyId).replyCount, 2)
        XCTAssertNil(parent.removing(replyId: replyId).topReply)
    }

    // MARK: - A new topic

    private func topic(
        _ status: CommunityItemStatus = .pending, attempts: Int = 0, code: String? = nil, next: Int64 = 0, state: String? = nil
    ) -> CommunityOutboxItem {
        CommunityOutboxItem(
            id: "topic", kind: .forumTopic, ownerScope: "account:a:b", origin: "https://example.invalid", createdAtMillis: 0,
            text: CommunityTextDraft(text: "Texto", categoryCode: "prices", title: "Título"), status: status,
            attempts: attempts, nextEligibleMillis: next, serverState: state, lastCode: code
        )
    }

    private func progress(_ item: CommunityOutboxItem?, before: Int = 0, sending: Bool = true) -> ForumTopicProgress? {
        ForumTopicProgress(item, attemptsBefore: before, isDispatching: sending)
    }

    func testTheReceiptComesOnlyFromTheServer() {
        XCTAssertNil(progress(nil))
        XCTAssertEqual(progress(topic()), .sending)
        XCTAssertEqual(progress(topic(.accepted, state: "PENDING_REVIEW")), .received)
        XCTAssertEqual(progress(topic(.accepted, attempts: 3, state: "PUBLISHED"), before: 1), .received)
    }

    func testAFailureIsSaidAlsoWhenTheQueueWillTryAgain() {
        XCTAssertEqual(progress(topic(attempts: 1, code: "community.offline")), .failed(.unavailable))
        XCTAssertEqual(
            progress(topic(attempts: 1, code: "forum.rate-limited", next: 31_000)), .failed(.rateLimited(untilMillis: 31_000))
        )
        XCTAssertEqual(
            progress(topic(attempts: 1, code: "forum.budget-exceeded", next: 9)), .failed(.rateLimited(untilMillis: 9))
        )
        XCTAssertEqual(progress(topic(.refused, code: "forum.conflict")), .failed(.conflict))
        XCTAssertEqual(progress(topic(.refused, code: "forum.bad-request")), .failed(.invalid))
        XCTAssertEqual(progress(topic(.refused, code: "http-403")), .failed(.unavailable))
        XCTAssertEqual(progress(topic(.expired, code: CommunityOutbox.attemptsExhaustedCode)), .failed(.unavailable))
    }

    func testATopicThatNobodySendsNeverKeepsTheButtonWaiting() {
        XCTAssertEqual(progress(topic(), sending: false), .failed(.unavailable), "offline mode never dispatches")
    }

    func testASecondPressWaitsForItsOwnAnswer() {
        XCTAssertEqual(progress(topic(attempts: 1, code: "community.offline"), before: 1), .sending)
        XCTAssertEqual(progress(topic(attempts: 2, code: "community.offline"), before: 1), .failed(.unavailable))
    }

    func testAnEndedSessionAsksForSignIn() {
        XCTAssertEqual(progress(topic(.draft, code: CommunityOutbox.signInRequiredCode)), .signInRequired)
        XCTAssertEqual(progress(topic(attempts: 1, code: "forum.auth-required")), .signInRequired)
    }

    func testOnlyTheSameWaitingTopicIsSentAgain() {
        XCTAssertTrue(ForumTopicProgress.sendsAgain(topic(attempts: 1, code: "community.offline"), sameText: true))
        XCTAssertFalse(ForumTopicProgress.sendsAgain(topic(attempts: 1, code: "community.offline"), sameText: false))
        XCTAssertFalse(ForumTopicProgress.sendsAgain(topic(.refused, code: "forum.bad-request"), sameText: true))
        XCTAssertFalse(ForumTopicProgress.sendsAgain(nil, sameText: true))
    }

    func testTheFormProposesTheNameOfTheAccountUntilThePersonWritesOne() {
        var name = ForumAliasOffer()
        XCTAssertEqual(name.text(replacing: "", with: "Ana Exemplo"), "Ana Exemplo")
        XCTAssertEqual(name.offered, "Ana Exemplo")
        XCTAssertEqual(name.text(replacing: "Ana Exemplo", with: "Beto Exemplo"), "Beto Exemplo", "another account")
        XCTAssertEqual(name.text(replacing: "Beto Exemplo", with: nil), "", "nobody is signed in")
        XCTAssertEqual(name.text(replacing: "Motorista", with: "Ana Exemplo"), "Motorista")
        XCTAssertEqual(name.offered, "", "a name typed by the person is not an offer")
    }

    func testAFormSurvivesOnlyASignInOnTheSameServer() {
        let site = "https://example.invalid"
        XCTAssertTrue(ForumTopicDraftOwner(origin: site, accountId: nil).keepsDraft(for: .init(origin: site, accountId: "a")))
        XCTAssertTrue(ForumTopicDraftOwner(origin: site, accountId: "a").keepsDraft(for: .init(origin: site, accountId: nil)))
        XCTAssertTrue(ForumTopicDraftOwner(origin: site, accountId: "a").keepsDraft(for: .init(origin: site, accountId: "a")))
        XCTAssertFalse(ForumTopicDraftOwner(origin: site, accountId: "a").keepsDraft(for: .init(origin: site, accountId: "b")))
        XCTAssertFalse(ForumTopicDraftOwner(origin: site, accountId: nil).keepsDraft(for: .init(origin: "other", accountId: nil)))
    }

    // MARK: - Receipts and reads

    func testOnlyCommentsThatWaitForModerationShowAReceipt() {
        func comment(_ id: String, _ status: CommunityItemStatus, state: String? = nil, post: String? = nil) -> CommunityOutboxItem {
            CommunityOutboxItem(
                id: id, kind: .forumComment, ownerScope: "account:a:b", origin: "https://example.invalid", createdAtMillis: 0,
                text: CommunityTextDraft(text: "Texto", postId: post ?? postId), status: status, serverState: state
            )
        }
        let items = [
            comment("waits", .accepted, state: "PENDING_REVIEW"), comment("public", .accepted, state: "PUBLISHED"),
            comment("queued", .pending), comment("refused", .refused), comment("elsewhere", .accepted, post: replyId),
        ]
        XCTAssertEqual(CommunityOutbox.commentsInModeration(items, postId: postId).map(\.id), ["waits"])
    }

    func testOnlyAMissingConnectionCountsAsOffline() {
        XCTAssertTrue(HttpClientError.isOffline(URLError(.notConnectedToInternet)))
        XCTAssertTrue(HttpClientError.isOffline(URLError(.timedOut)))
        XCTAssertTrue(HttpClientError.isOffline(HttpClientError.unavailable))
        for error in [HttpClientError.httpStatus(429, "forum.rate-limited"), .httpStatus(503, nil), .invalidJson] {
            XCTAssertFalse(HttpClientError.isOffline(error))
        }
    }
}
