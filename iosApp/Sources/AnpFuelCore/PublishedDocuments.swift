import Foundation

/// These two bundled editions must match the pair saved by TermsAcceptance.
public struct PublishedDocuments: Codable, Sendable {
    public struct Article: Codable, Identifiable, Sendable {
        public let version: String
        public let website: URL
        public let blocks: [Block]
        public var id: URL { website }
    }

    public struct Block: Codable, Sendable {
        public enum Kind: String, Codable, Sendable { case h1, h2, p, li, dt, dd }
        public let anchor: URL?
        public let kind: Kind
        public let text: String
        public let links: [Reference]
    }

    public struct Reference: Codable, Sendable {
        public let title: String
        public let url: URL
        private let offset: Int

        public func range(in text: String) -> Range<String.Index>? {
            let length = title.utf16.count
            guard length > 0, offset >= 0, offset <= text.utf16.count - length,
                  let span = Range(NSRange(location: offset, length: length), in: text),
                  text[span] == title else { return nil }
            return span
        }
    }

    public let terms: Article
    public let privacy: Article

    public static let current: PublishedDocuments? = {
        guard let url = CoreLocalization.bundle.url(forResource: "PublishedDocuments", withExtension: "json"),
              let bytes = try? Data(contentsOf: url) else { return nil }
        return validated(bytes)
    }()

    static func validated(_ bytes: Data) -> PublishedDocuments? {
        guard let pair = try? JSONDecoder().decode(Self.self, from: bytes),
              pair.terms.version == TermsAcceptance.currentTerms,
              pair.privacy.version == TermsAcceptance.currentPrivacy,
              pair.terms.website.absoluteString == "https://abastevo.com.br/termos/",
              pair.privacy.website.absoluteString == "https://abastevo.com.br/privacidade/" else { return nil }
        for article in [pair.terms, pair.privacy] {
            guard article.blocks.filter({ $0.kind == .h1 }).count == 1,
                  article.blocks.contains(where: { $0.kind == .h2 }),
                  article.blocks.contains(where: { $0.kind == .p }) else { return nil }
            for block in article.blocks {
                guard !block.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
                for link in block.links {
                    let url = link.url
                    guard link.range(in: block.text) != nil, url.user == nil, url.password == nil,
                          (url.scheme == "https" && url.host?.isEmpty == false) || url.scheme == "tel" else { return nil }
                }
            }
        }
        return pair
    }
}
