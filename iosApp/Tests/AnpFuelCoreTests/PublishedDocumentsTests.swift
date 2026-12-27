import Foundation
import XCTest
@testable import AnpFuelCore

final class PublishedDocumentsTests: XCTestCase {
    func testOfflineEditionsBindBothVersionsAndKeepEverySection() throws {
        let documents = try XCTUnwrap(PublishedDocuments.current)
        XCTAssertEqual(documents.terms.version, TermsAcceptance.currentTerms)
        XCTAssertEqual(documents.privacy.version, TermsAcceptance.currentPrivacy)
        XCTAssertEqual(documents.terms.blocks.filter { $0.kind == .h2 }.count, 9)
        XCTAssertEqual(documents.privacy.blocks.filter { $0.kind == .h2 }.count, 14)
        XCTAssertTrue(documents.terms.blocks.contains { $0.text.contains("Piloto gratuito do Abastevo Empresas") })
        XCTAssertTrue(documents.terms.blocks.contains { $0.text.contains("Assinatura do Abastevo Pauta") })
        XCTAssertTrue(documents.terms.blocks.contains { $0.kind == .h2 && $0.text.contains("Abastevo Coins") })
        XCTAssertTrue(documents.privacy.blocks.contains { $0.anchor?.fragment == "abastevo-coins" })
        XCTAssertTrue(documents.terms.blocks.contains { $0.kind == .h2 && $0.text.contains("Ajuda e chamados") })
        XCTAssertTrue(documents.privacy.blocks.contains { $0.anchor?.fragment == "ajuda-e-chamados" })
        XCTAssertTrue(documents.privacy.blocks.contains { $0.anchor?.fragment == "retencao-ajuda-e-chamados" })
        XCTAssertTrue(documents.privacy.blocks.contains { $0.text.contains("Versão \(TermsAcceptance.currentPrivacy)") })
        for article in [documents.terms, documents.privacy] {
            XCTAssertTrue(article.blocks.allSatisfy { !$0.text.isEmpty })
            XCTAssertTrue(article.blocks.flatMap(\.links).allSatisfy { $0.url.scheme == "https" || $0.url.scheme == "tel" })
        }
        let bytes = try JSONEncoder().encode(documents)
        let old = String(decoding: bytes, as: UTF8.self).replacingOccurrences(of: "2026-12", with: "2026-11")
        XCTAssertNil(PublishedDocuments.validated(Data(old.utf8)))
        let wrong = String(decoding: bytes, as: UTF8.self).replacingOccurrences(of: "https:", with: "file:")
        XCTAssertNil(PublishedDocuments.validated(Data(wrong.utf8)))
        XCTAssertNil(PublishedDocuments.validated(Data("null".utf8)))
    }

    func testLinkSelectionMatchesTheSourceAndEveryLocalJumpResolves() throws {
        let policy = try XCTUnwrap(PublishedDocuments.current?.privacy)
        let paragraph = try XCTUnwrap(policy.blocks.first { $0.text.contains("Processadores de pagamento") })
        let link = try XCTUnwrap(paragraph.links.first { $0.title == "Stripe" })
        XCTAssertEqual(link.range(in: paragraph.text), paragraph.text.range(of: "Stripe", options: .backwards))
        for link in policy.blocks.flatMap(\.links) where link.url.absoluteString.hasPrefix(policy.website.absoluteString + "#") {
            XCTAssertTrue(policy.blocks.contains { $0.anchor == link.url })
        }
    }

    func testBadReferenceInEitherDocumentRejectsThePair() throws {
        let documents = try XCTUnwrap(PublishedDocuments.current)
        let data = try JSONEncoder().encode(documents)
        let original = String(decoding: data, as: UTF8.self)
        for (needle, replacement) in [("tel:+", "file:+"), ("\"version\":\"\(TermsAcceptance.currentPrivacy)\"", "\"version\":\"1.1\""),
                                      ("\"offset\":", "\"offset\":-9")] {
            let invalid = original.replacingOccurrences(of: needle, with: replacement)
            XCTAssertNotEqual(invalid, original)
            XCTAssertNil(PublishedDocuments.validated(Data(invalid.utf8)))
        }
    }
}
