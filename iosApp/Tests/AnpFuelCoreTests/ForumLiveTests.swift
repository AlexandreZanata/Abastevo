import Foundation
import XCTest
@testable import AnpFuelCore

final class ForumLiveTests: XCTestCase {
    private let postId = "44444444-4444-4444-8444-444444444444"
    private let parentId = "33333333-3333-4333-8333-333333333333"
    private let replyId = "55555555-5555-4555-8555-555555555555"

    private func frames(_ stream: String) throws -> [ForumLiveParser.Frame] {
        var parser = ForumLiveParser()
        return try stream.utf8.compactMap { try parser.feed($0) }
    }

    private func wire(_ id: String, parent: String? = nil, post: String? = nil, text: String = "Olá") -> [String: Any] {
        var value: [String: Any] = [
            "id": id, "post_id": post ?? postId, "public_alias": "Ana", "body_text": text,
            "created_at": "2026-12-15T12:00:00Z", "depth": parent == nil ? 0 : 1, "revision": 1,
            "reply_count": 0, "like_count": 0, "dislike_count": 0,
        ]
        if let parent { value["parent_id"] = parent }
        return value
    }

    private func event(_ name: String, _ body: [String: Any]) throws -> ForumLiveEvent? {
        ForumLiveEvent(name: name, data: try JSONSerialization.data(withJSONObject: body), postId: postId)
    }

    private func comment(_ id: String, parent: String? = nil, text: String = "Olá") throws -> ForumPublicComment {
        let decoded = try XCTUnwrap(event("comment", ["comment": wire(id, parent: parent, text: text)]))
        guard case .comment(let comment) = decoded else { throw HttpClientError.invalidJson }
        return comment
    }

    func testStreamSkipsHintsAndPingsAndJoinsTheLinesOfOneEvent() throws {
        let stream = "retry: 3000\nevent: ready\ndata: {}\n\n: ping\n\nevent:comment\r\ndata:{\"a\":\r\ndata: 1}\r\n\r\ndata: solto\n\nevent: cortado\ndata: x"
        XCTAssertEqual(try frames(stream), [
            .init(name: "ready", data: Data("{}".utf8)),
            .init(name: "comment", data: Data("{\"a\":\n1}".utf8)),
            .init(name: "message", data: Data("solto".utf8)),
        ])
    }

    func testStreamRefusesALineOrABodyThatNeverEnds() {
        let long = String(repeating: "x", count: ForumLiveParser.maximumBytes)
        XCTAssertThrowsError(try frames("data: " + long))
        let half = "data: " + String(repeating: "x", count: ForumLiveParser.maximumBytes / 2) + "\n"
        XCTAssertNoThrow(try frames(half))
        XCTAssertThrowsError(try frames(half + half))
    }

    func testEventsCarryOnlyThisConversation() throws {
        guard case .comment(let shown)? = try event("comment", ["comment": wire(parentId)]) else { return XCTFail("comment") }
        XCTAssertEqual(shown.id, parentId)
        XCTAssertNil(try event("comment", ["comment": wire(parentId, post: replyId)]))
        XCTAssertNil(try event("comment", ["outro": 1]))
        guard case .commentReactions(let target, let counts)? = try event(
            "comment_reactions", ["comment_id": parentId, "like_count": 4, "dislike_count": 1]
        ) else { return XCTFail("comment_reactions") }
        XCTAssertEqual(target, parentId)
        XCTAssertEqual(counts, ForumReactionCounts(likes: 4, dislikes: 1))
        XCTAssertNil(try event("comment_reactions", ["comment_id": parentId, "like_count": -1, "dislike_count": 1]))
        guard case .commentGone(let gone, let parent)? = try event(
            "comment_gone", ["comment_id": replyId, "parent_id": parentId]
        ) else { return XCTFail("comment_gone") }
        XCTAssertEqual(gone, replyId)
        XCTAssertEqual(parent, parentId)
        XCTAssertNil(try event("comment_gone", ["comment_id": "../posts"]))
        guard case .postReactions(let total)? = try event("post_reactions", ["like_count": 9, "dislike_count": 0]) else {
            return XCTFail("post_reactions")
        }
        XCTAssertEqual(total.likes, 9)
        XCTAssertNil(try event("novidade", [:]), "A newer server never breaks an older app.")
    }

    func testOnlyTheLastEventsEndTheStream() {
        let ends = ["ready", "reconnect", "resync", "post_gone"].map {
            ForumLiveEvent(name: $0, data: Data(), postId: postId)?.endsStream
        }
        XCTAssertEqual(ends, [false, true, true, true])
    }

    func testAParentCountsItsRepliesAndKeepsThemAfterAnEdit() throws {
        let parent = try comment(parentId)
        let reply = try comment(replyId, parent: parentId, text: "Resposta")
        let answered = parent.adding(reply)
        XCTAssertEqual(answered.replyCount, 1)
        XCTAssertEqual(answered.topReply?.comment.bodyText, "Resposta")
        XCTAssertEqual(answered.adding(reply).replyCount, 2)
        XCTAssertEqual(reply.adding(reply).replyCount, 0)
        let edited = try comment(parentId, text: "Editado").keepingReplies(of: answered)
        XCTAssertEqual(edited.bodyText, "Editado")
        XCTAssertEqual(edited.replyCount, 1)
        XCTAssertEqual(edited.topReply?.id, replyId)
        let alone = edited.removing(replyId: replyId)
        XCTAssertEqual(alone.replyCount, 0)
        XCTAssertNil(alone.topReply)
        XCTAssertEqual(alone.removing(replyId: replyId).replyCount, 0)
    }

    func testLoadedPagesTakeNewItemsWithoutRepeatingThem() throws {
        var page = ForumPageAccumulator<ForumPublicComment>()
        try page.replace([comment(parentId)], nextCursor: "next")
        try page.prepend([comment(replyId), comment(parentId)])
        XCTAssertEqual(page.items.map(\.id), [replyId, parentId])
        try page.add(comment(postId))
        try page.add(comment(postId))
        XCTAssertEqual(page.items.map(\.id), [replyId, parentId, postId])
        XCTAssertEqual(page.nextCursor, "next")
        let reply = try comment(replyId, parent: parentId)
        page.update(parentId) { $0.adding(reply) }
        XCTAssertEqual(page.items.map(\.replyCount), [0, 1, 0])
    }
}
