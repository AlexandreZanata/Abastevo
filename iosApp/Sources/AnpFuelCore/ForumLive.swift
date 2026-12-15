import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// One change of an open conversation (B-BR-FOR-18). Only published, visible content travels in it.
public enum ForumLiveEvent: Sendable {
    case ready
    case comment(ForumPublicComment)
    case commentReactions(commentId: String, counts: ForumReactionCounts)
    case commentGone(commentId: String, parentId: String?)
    case postReactions(ForumReactionCounts)
    case postGone
    /// The app missed changes and reads the conversation again.
    case resync
    /// The server ends this stream on purpose; a new one follows soon.
    case reconnect

    private struct CommentBody: Decodable {
        let comment: ForumPublicComment
    }

    private struct ChangeBody: Decodable {
        let commentId: String?
        let parentId: String?
        let likeCount: Int64?
        let dislikeCount: Int64?
    }

    /// Nil for an unknown name or an unexpected body, so a newer server never breaks an older app.
    init?(name: String, data: Data, postId: String) {
        let decoder = AbastevoHttpClient.publicDecoder()
        switch name {
        case "ready": self = .ready
        case "post_gone": self = .postGone
        case "resync": self = .resync
        case "reconnect": self = .reconnect
        case "comment":
            guard let comment = try? decoder.decode(CommentBody.self, from: data).comment,
                  comment.belongsTo(postId: postId, parentId: comment.parentId) else { return nil }
            self = .comment(comment)
        case "comment_reactions", "comment_gone", "post_reactions":
            guard let body = try? decoder.decode(ChangeBody.self, from: data) else { return nil }
            let counts = ForumReactionCounts(likes: body.likeCount, dislikes: body.dislikeCount)
            if name == "post_reactions" {
                guard let counts else { return nil }
                self = .postReactions(counts)
                return
            }
            guard let commentId = body.commentId, CommunityWire.isUuid(commentId) else { return nil }
            if name == "comment_gone" {
                self = .commentGone(commentId: commentId, parentId: body.parentId)
            } else {
                guard let counts else { return nil }
                self = .commentReactions(commentId: commentId, counts: counts)
            }
        default: return nil
        }
    }

    /// The server closes the stream after these.
    var endsStream: Bool {
        switch self {
        case .postGone, .resync, .reconnect: return true
        case .ready, .comment, .commentReactions, .commentGone, .postReactions: return false
        }
    }
}

/// Splits server-sent events into names and bodies. URLSession's own line reader drops the blank lines that end each one.
struct ForumLiveParser {
    struct Frame: Equatable {
        let name: String
        let data: Data
    }

    /// One public comment is far below this.
    static let maximumBytes = 64 * 1024

    private var line = Data()
    private var name: String?
    private var body: String?

    mutating func feed(_ byte: UInt8) throws -> Frame? {
        guard byte == 10 else {
            guard line.count < Self.maximumBytes else { throw HttpClientError.oversizedResponse }
            line.append(byte)
            return nil
        }
        if line.last == 13 { line.removeLast() }
        let text = String(decoding: line, as: UTF8.self)
        line.removeAll(keepingCapacity: true)
        return try read(text)
    }

    private mutating func read(_ text: String) throws -> Frame? {
        if text.isEmpty {
            let ended: String? = name ?? (body == nil ? nil : "message")
            let content = Data((body ?? "").utf8)
            name = nil
            body = nil
            return ended.map { Frame(name: $0, data: content) }
        }
        if let value = Self.value(of: "event:", in: text) {
            name = value
        } else if let value = Self.value(of: "data:", in: text) {
            let joined = body.map { $0 + "\n" + value } ?? value
            guard joined.utf8.count <= Self.maximumBytes else { throw HttpClientError.oversizedResponse }
            body = joined
        }
        return nil
    }

    private static func value(of field: String, in text: String) -> String? {
        guard text.hasPrefix(field) else { return nil }
        let value = text.dropFirst(field.count)
        return String(value.hasPrefix(" ") ? value.dropFirst() : value)
    }
}

extension AbastevoHttpClient {
    /// Open streams outlive the short limits of the other reads. The server sends a sign of life every 20 seconds.
    private static let conversations: URLSession = {
        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = 60
        config.httpCookieStorage = nil
        config.httpShouldSetCookies = false
        config.urlCache = nil
        return URLSession(configuration: config)
    }()

    /// Follows `GET /v1/forum/posts/{id}/stream` (Android `ForumLiveClient`): anonymous, public and never cached.
    /// Returns when the server ends the stream and throws when it breaks.
    public func followForumConversation(
        postId: String, receive: @MainActor (ForumLiveEvent) async -> Void
    ) async throws {
#if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.isActive {
            try await InterfaceTestData.followForum(postId: postId, receive: receive)
            return
        }
#endif
        guard CommunityWire.isUuid(postId), let url = environment.join("/v1/forum/posts/\(postId)/stream") else {
            throw HttpClientError.invalidRequest
        }
        var request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData)
        request.setValue("text/event-stream", forHTTPHeaderField: "Accept")
        request.setValue("no-store", forHTTPHeaderField: "Cache-Control")
        let (bytes, response) = try await Self.conversations.bytes(for: request, delegate: RedirectRefusal())
        defer { bytes.task.cancel() }
        guard let http = response as? HTTPURLResponse else { throw HttpClientError.unavailable }
        guard http.statusCode == 200 else { throw HttpClientError.httpStatus(http.statusCode, nil) }
        var parser = ForumLiveParser()
        for try await byte in bytes {
            guard let frame = try parser.feed(byte),
                  let event = ForumLiveEvent(name: frame.name, data: frame.data, postId: postId) else { continue }
            await receive(event)
            if event.endsStream { return }
        }
    }
}

extension ForumPublicComment {
    /// The parent once one more of its replies is public; the first one becomes its preview.
    public func adding(_ reply: ForumPublicComment) -> ForumPublicComment {
        guard reply.parentId == id else { return self }
        let preview = topReply ?? ForumPublicReplyPreview(
            id: reply.id, postId: reply.postId, parentId: id, publicAlias: reply.publicAlias,
            bodyText: reply.bodyText, createdAt: reply.createdAt, depth: reply.depth, revision: reply.revision,
            replyCount: reply.replyCount, likeCount: reply.likeCount, dislikeCount: reply.dislikeCount
        )
        return with(replyCount: replyCount + 1, topReply: preview)
    }

    /// The parent once one of its replies left public reads.
    public func removing(replyId: String) -> ForumPublicComment {
        with(replyCount: max(0, replyCount - 1), topReply: topReply?.id == replyId ? nil : topReply)
    }

    /// A comment published again after an edit keeps the replies already on screen.
    public func keepingReplies(of previous: ForumPublicComment) -> ForumPublicComment {
        with(replyCount: previous.replyCount, topReply: previous.topReply)
    }

    private func with(replyCount: Int, topReply: ForumPublicReplyPreview?) -> ForumPublicComment {
        ForumPublicComment(
            id: id, postId: postId, parentId: parentId, publicAlias: publicAlias, bodyText: bodyText,
            createdAt: createdAt, depth: depth, revision: revision, replyCount: replyCount,
            likeCount: likeCount, dislikeCount: dislikeCount, topReply: topReply
        )
    }
}
