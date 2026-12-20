import Foundation
import XCTest
import ImageIO
import CoreGraphics
@testable import AnpFuelCore

final class CommunityDriverTests: XCTestCase {
    private static let one = #"{"public_alias":"abcd-efgh-jkmn","contributions":7,"has_photo":false}"#
    private static let two = #"{"public_alias":"zzzz-1111-2222","contributions":7,"has_photo":true}"#
    private static let family = "11111111-1111-4111-8111-111111111111"
    private static let account = "33333333-3333-4333-8333-333333333333"

    func testPublicRankingUsesOnlyTheSelectedStationRegion() throws {
        let city = Municipality(ibgeCode: "5103403", name: "Cuiabá", state: .MT)
        let expected: [(CommunityDriverArea, String)] = [
            (.city, "state=MT&municipality_code=5103403&limit=20"), (.state, "state=MT&limit=20"), (.brazil, "limit=20")
        ]
        for (area, query) in expected {
            let request = try DriverDirectoryRequest.ranking(area, city).request(environment: .staging)
            XCTAssertEqual(request.url?.path, "/v1/community/drivers/ranking")
            XCTAssertEqual(request.url?.query, query)
            XCTAssertNil(request.value(forHTTPHeaderField: "Authorization"))
            XCTAssertNil(request.value(forHTTPHeaderField: "Cookie"))
            XCTAssertEqual(request.value(forHTTPHeaderField: "Cache-Control"), "no-store")
        }
        let wrong = Municipality(ibgeCode: city.ibgeCode, name: city.name, state: .SP)
        XCTAssertThrowsError(try DriverDirectoryRequest.ranking(.city, wrong).request(environment: .staging))
        XCTAssertThrowsError(try DriverDirectoryRequest.ranking(.state, nil).request(environment: .staging))
        XCTAssertThrowsError(try DriverDirectoryRequest.ranking(.city, nil).request(environment: .staging))
        XCTAssertThrowsError(try DriverDirectoryRequest.profile("../me").request(environment: .staging))
        XCTAssertThrowsError(try DriverDirectoryRequest.photo(Self.account).request(environment: .staging))
    }

    func testRankingRefusesDuplicatePrivateUnorderedOrInvalidData() throws {
        func rank(_ rows: [String]) throws -> [CommunityDriver] {
            try CommunityDriverDirectory.decodeRanking(Data("{\"items\":[\(rows.joined(separator: ","))]}".utf8))
        }
        XCTAssertEqual(try rank([]), [])
        XCTAssertEqual(try rank([Self.one, Self.two]).map(\.alias), ["abcd-efgh-jkmn", "zzzz-1111-2222"])
        for rows in [
            [Self.one, Self.one], [Self.two, Self.one], Array(repeating: Self.two, count: 21),
            [Self.one.replacingOccurrences(of: "abcd-efgh-jkmn", with: Self.account)],
            [Self.one.replacingOccurrences(of: ":7", with: ":0")],
            [Self.one.replacingOccurrences(of: ":7", with: ":-1")],
            [Self.one.replacingOccurrences(of: ":7", with: ":true")],
            [Self.one.replacingOccurrences(of: ":7", with: ":1.2")],
            [Self.one, Self.two.replacingOccurrences(of: ":7", with: ":8")],
        ] {
            XCTAssertThrowsError(try rank(rows))
        }
        let zero = Data(Self.one.replacingOccurrences(of: ":7", with: ":0").utf8)
        XCTAssertEqual(try CommunityDriverDirectory.decodeProfile(zero, expected: "abcd-efgh-jkmn").contributions, 0)
        XCTAssertThrowsError(try CommunityDriverDirectory.decodeProfile(zero, expected: "zzzz-1111-2222"))
    }

    func testSimilarityIncludesPartialBlocksAndEveryChannel() throws {
        let source = [UInt8](repeating: 255, count: 9 * 9 * 4)
        var edge = source
        edge[80 * 4] = 0
        let exact = try CommunityAvatar.similarity(source, source, width: 9, height: 9)
        XCTAssertEqual(exact, 1, accuracy: 0.000001)
        let changed = try CommunityAvatar.similarity(source, edge, width: 9, height: 9)
        XCTAssertLessThan(changed, exact)
        XCTAssertGreaterThan(changed, 0.99)
        let dark = [UInt8](repeating: 0, count: source.count)
        XCTAssertLessThan(try CommunityAvatar.similarity(source, dark, width: 9, height: 9), 0.90)
        XCTAssertThrowsError(try CommunityAvatar.similarity([], dark, width: 9, height: 9))
    }

    private func optimizedFixture() throws -> CommunityAvatar {
        let space = try XCTUnwrap(CGColorSpace(name: CGColorSpace.sRGB))
        let canvas = try XCTUnwrap(CGContext(
            data: nil, width: 640, height: 320, bitsPerComponent: 8, bytesPerRow: 0,
            space: space, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
        ))
        canvas.setFillColor(red: 0.2, green: 0.5, blue: 0.1, alpha: 1)
        canvas.fill(CGRect(x: 0, y: 0, width: 640, height: 320))
        let raw = NSMutableData()
        let destination = try XCTUnwrap(CGImageDestinationCreateWithData(raw as CFMutableData, "public.jpeg" as CFString, 1, nil))
        let properties: [CFString: Any] = [
            kCGImagePropertyOrientation: 6,
            kCGImagePropertyTIFFDictionary: [kCGImagePropertyTIFFArtist: "synthetic-metadata"]
        ]
        CGImageDestinationAddImage(destination, try XCTUnwrap(canvas.makeImage()), properties as CFDictionary)
        XCTAssertTrue(CGImageDestinationFinalize(destination))
        return try CommunityAvatar.optimize(raw as Data)
    }

    func testUprightPreviewIsBoundedAndMetadataFree() throws {
        let photo = try optimizedFixture()
        XCTAssertTrue([90, 94, 98, 100].contains(photo.quality))
        XCTAssertGreaterThanOrEqual(photo.score, 0.90)
        XCTAssertLessThanOrEqual(photo.jpeg.count, 512 * 1024)
        XCTAssertNil(photo.jpeg.range(of: Data("synthetic-metadata".utf8)))
        let preview = try CommunityAvatar.display(photo.jpeg, thumbnail: false)
        XCTAssertEqual(preview.width, 256)
        XCTAssertEqual(preview.height, 512)
        XCTAssertThrowsError(try CommunityAvatar.optimize(Data([1, 2, 3])))
        XCTAssertThrowsError(try CommunityAvatar.optimize(Data(count: 16 * 1024 * 1024 + 1)))
        XCTAssertThrowsError(try CommunityAvatar.display(photo.jpeg + Data([0]), thumbnail: true))
        XCTAssertThrowsError(try CommunityAvatar.display(Data(count: 512 * 1024 + 1), thumbnail: true))
    }

    func testOnlyTheKeptSquareReachesTheAvatarEvenAfterTurningClockwise() throws {
        func input(outside: CGFloat) throws -> CommunityAvatar.Source {
            let space = try XCTUnwrap(CGColorSpace(name: CGColorSpace.sRGB))
            let context = try XCTUnwrap(CGContext(
                data: nil, width: 1200, height: 600, bitsPerComponent: 8, bytesPerRow: 0,
                space: space, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
            ))
            context.setFillColor(red: 0.1, green: 0.7, blue: 0.2, alpha: 1)
            context.fill(CGRect(x: 0, y: 0, width: 600, height: 600))
            context.setFillColor(red: outside, green: 0, blue: 0.2, alpha: 1)
            context.fill(CGRect(x: 600, y: 0, width: 600, height: 600))
            return try CommunityAvatar.Source(image: XCTUnwrap(context.makeImage()))
        }
        let first = try input(outside: 1)
        let second = try input(outside: 0)
        var left = first.initialFrame
        left.adjust(horizontal: -1, vertical: 0)
        let result = try first.encode(left)
        XCTAssertEqual(result.jpeg, try second.encode(left).jpeg)
        let shown = try CommunityAvatar.display(result.jpeg, thumbnail: false)
        XCTAssertEqual(shown.width, 512)
        XCTAssertEqual(shown.height, 512)
        let turned = try first.clockwise()
        XCTAssertEqual(turned.image.height, 1200)
        var top = turned.initialFrame
        top.adjust(horizontal: 0, vertical: -1)
        XCTAssertEqual(try turned.encode(top).jpeg, result.jpeg)
        XCTAssertThrowsError(try turned.encode(left))
        top.adjust(horizontal: 0, vertical: 1)
        XCTAssertNotEqual(try turned.encode(top).jpeg, result.jpeg)
    }

    private static func session(family: String = CommunityDriverTests.family) -> PortableAuth.Session {
        PortableAuth.Session(
            familyId: family, accountId: account, accessToken: "fixture-access", refreshToken: "fixture-refresh",
            accessExpiresAt: 2_000_000_000, absoluteExpiresAt: 2_100_000_000
        )
    }

    private func client(
        sessions: StaticSessions, reply: @escaping @Sendable (URLRequest) -> ScriptedExchange.Reply
    ) throws -> (CommunityWriteClient, ScriptedExchange, AccountDataExportScope) {
        let exchange = ScriptedExchange { FakeIdentityBackend.reply($0, fallback: reply) }
        let transport = SignedRequestTransport(
            origin: ApiEnvironment.staging.origin, signer: try IdentityVectors.signer(),
            identityStore: IosDeviceIdentityKeychainStore(useMemoryOnly: true), exchange: exchange,
            sessions: sessions, nowEpochSeconds: { 1_763_892_000 }
        )
        let scope = try XCTUnwrap(AccountDataExportScope(
            origin: transport.origin, ownerScope: XCTUnwrap(transport.ownerScope()), sessionFamilyId: Self.family
        ))
        return (CommunityWriteClient(transport: transport, exchange: exchange, sessions: sessions, photoBytes: { _ in nil }), exchange, scope)
    }

    func testOwnerSignsExactPreviewAndExplicitRemovalOnlyWithinSameFamily() async throws {
        let sessions = StaticSessions(session: Self.session())
        let (client, exchange, scope) = try client(sessions: sessions) { request in
            let hasPhoto = request.url?.lastPathComponent == "photo"
            return .init(200, hasPhoto ? Self.one.replacingOccurrences(of: "false", with: "true") : Self.one)
        }
        let owner = try await client.ownPublicDriver(scope: scope)
        let avatar = try optimizedFixture()
        do {
            _ = try await client.changeDriverPhoto(owner: owner, change: .publish(avatar), confirmed: false)
            XCTFail("No publication before confirmation")
        } catch {}
        let updated = try await client.changeDriverPhoto(owner: owner, change: .publish(avatar), confirmed: true)
        XCTAssertTrue(updated.driver.hasPhoto)
        do {
            _ = try await client.changeDriverPhoto(owner: updated, change: .remove, confirmed: false)
            XCTFail("No removal before confirmation")
        } catch {}
        let removed = try await client.changeDriverPhoto(owner: updated, change: .remove, confirmed: true)
        XCTAssertFalse(removed.driver.hasPhoto)
        sessions.set(Self.session(family: "44444444-4444-4444-8444-444444444444"))
        do {
            _ = try await client.changeDriverPhoto(owner: owner, change: .publish(avatar), confirmed: true)
            XCTFail("An edit cannot cross sign-in families")
        } catch {}
        let records = exchange.requests.filter { $0.url?.path.hasPrefix("/v1/community/drivers/") == true }
        XCTAssertEqual(records.map { $0.url?.lastPathComponent }, ["me", "photo", "remove"])
        for request in records {
            XCTAssertNotNil(request.value(forHTTPHeaderField: "Signature"))
            XCTAssertEqual(request.value(forHTTPHeaderField: "Cache-Control"), "no-store")
            XCTAssertNil(request.url?.query)
            let body = FakeIdentityBackend.json(request)
            let publish = request.url?.lastPathComponent == "photo"
            XCTAssertEqual(body["family_id"] as? String, Self.family)
            XCTAssertNil(body["account_id"])
            XCTAssertNil(body["public_alias"])
            XCTAssertNil(body["refresh_token"])
            XCTAssertEqual(body["jpeg_base64"] as? String, publish ? avatar.jpeg.base64EncodedString() : nil)
            XCTAssertEqual(body["publish"] as? Bool, publish ? true : nil)
        }
    }

    func testUncertainWriteIsNeverAutomaticallyReplayed() async throws {
        let (client, exchange, scope) = try client(sessions: StaticSessions(session: Self.session())) { request in
            request.url?.lastPathComponent == "me" ? .init(200, Self.two) : .init(503, "{}")
        }
        let owner = try await client.ownPublicDriver(scope: scope)
        do {
            _ = try await client.changeDriverPhoto(owner: owner, change: .remove, confirmed: true)
            XCTFail("A failed response must not be presented as a completed edit")
        } catch {}
        XCTAssertEqual(exchange.requests.filter { $0.url?.lastPathComponent == "remove" }.count, 1)
    }

    func testPhotoReportSignsOnlyTheReasonAndReadsEveryOutcome() async throws {
        let shown = try CommunityDriverDirectory.decodeProfile(Data(Self.two.utf8), expected: nil)
        func refusal(_ code: String) -> String { #"{"error":{"code":"\#(code)","message":"m","trace_id":"t"}}"# }
        func receipt(_ replayed: Bool) -> String {
            #"{"receipt":{"report_id":"r","reason":"HATE","created_at":"2026-12-16T12:00:00Z","replayed":\#(replayed)}}"#
        }
        let answers: [(Int, String, DriverPhotoReportOutcome)] = [
            (200, receipt(false), .received), (200, receipt(true), .repeated),
            (400, refusal("driver-profile.own-photo"), .own), (404, refusal("driver-profile.not-found"), .gone),
            (429, refusal("driver-profile.rate-limited"), .limit),
        ]
        for (status, body, expected) in answers {
            let (client, exchange, scope) = try self.client(sessions: StaticSessions(session: Self.session())) { _ in .init(status, body) }
            let outcome = try await client.reportDriverPhoto(shown, reason: .hate, scope: scope)
            XCTAssertEqual(outcome, expected)
            let request = try XCTUnwrap(exchange.requests.last)
            XCTAssertEqual(request.url?.path, "/v1/community/drivers/zzzz-1111-2222/photo/report")
            XCTAssertNotNil(request.value(forHTTPHeaderField: "Signature"))
            let sent = FakeIdentityBackend.json(request)
            XCTAssertEqual(Set(sent.keys), ["family_id", "access_token", "reason"])
            XCTAssertEqual(sent["reason"] as? String, "HATE")
        }
        // An unknown answer is a failure, never a false confirmation.
        for (status, body) in [(400, refusal("driver-profile.invalid")), (503, "{}"), (200, "{}"), (401, "{}")] {
            let (client, _, scope) = try self.client(sessions: StaticSessions(session: Self.session())) { _ in .init(status, body) }
            do {
                _ = try await client.reportDriverPhoto(shown, reason: .spam, scope: scope)
                XCTFail("status \(status) must not look like a received report")
            } catch {
                XCTAssertEqual((error as? CommunityWriteError) == .signInRequired, status == 401)
            }
        }
        let accepted = receipt(false)
        let hidden = try CommunityDriverDirectory.decodeProfile(Data(Self.one.utf8), expected: nil)
        let (client, exchange, scope) = try self.client(sessions: StaticSessions(session: Self.session())) { _ in .init(200, accepted) }
        do {
            _ = try await client.reportDriverPhoto(hidden, reason: .spam, scope: scope)
            XCTFail("A profile without a photo has nothing to report")
        } catch {}
        XCTAssertTrue(exchange.requests.isEmpty)
    }

    func testImageRemovedByModerationIsADistinctRefusal() async throws {
        let refused = #"{"error":{"code":"driver-profile.photo-removed","message":"m","trace_id":"t"}}"#
        let (client, _, scope) = try self.client(sessions: StaticSessions(session: Self.session())) { request in
            request.url?.lastPathComponent == "me" ? .init(200, Self.one) : .init(409, refused)
        }
        let owner = try await client.ownPublicDriver(scope: scope)
        let avatar = try optimizedFixture()
        do {
            _ = try await client.changeDriverPhoto(owner: owner, change: .publish(avatar), confirmed: true)
            XCTFail("The removed image must be refused")
        } catch {
            XCTAssertTrue(error is DriverPhotoRemoved)
        }
    }
}
