import XCTest
@testable import AnpFuelCore

final class PortablePhotoFlowTests: XCTestCase {
    private final class StubDecoder: PhotoDecoder {
        var dims: PhotoDims? = PhotoDims(width: 4000, height: 3000)
        func probeDims(bytes: Data) -> PhotoDims? { dims }
    }

    private final class StubEncoder: PhotoEncoder {
        var encodedSize = 140_000
        func encode(source: Data, request: PhotoEncodeRequest) -> Data? {
            return Data(repeating: 0xAB, count: encodedSize)
        }
    }

    private final class StubCache: PhotoCache {
        var map: [String: (Data, Int64)] = [:]
        var writable = true
        func put(id: String, bytes: Data, capturedAtMillis: Int64) {
            if writable { map[id] = (bytes, capturedAtMillis) }
        }
        func get(id: String) -> Data? { map[id]?.0 }
        func delete(id: String) { map.removeValue(forKey: id) }
        func sweepExpired(nowMillis: Int64) -> Int {
            let before = map.count
            map = map.filter { !PortablePhoto.isTransientExpired(capturedAtMillis: $0.value.1, nowMillis: nowMillis) }
            return before - map.count
        }
    }

    private final class StubClock: PhotoClock {
        var now: Int64 = 1_700_000_000_000
        func nowMillis() -> Int64 { now }
    }

    private final class StubIds: PhotoIdSource {
        func nextId() -> String { "photo-1" }
    }

    func testPhotoFlowPrepareAnd24hExpirySweep() {
        let cache = StubCache()
        let clock = StubClock()
        let encoder = StubEncoder()
        let flow = PhotoFlow(ports: PhotoPorts(decoder: StubDecoder(), encoder: encoder, cache: cache, clock: clock, ids: StubIds()))

        let result = flow.prepare(intentBytes: Data([1, 2, 3]), mime: "image/heic")
        XCTAssertEqual(result, .ready(id: "photo-1", bytes: 140_000, attempts: 1))
        XCTAssertNotNil(cache.get(id: "photo-1"))

        clock.now += PortablePhoto.transientTTLMillis
        XCTAssertEqual(flow.sweepExpired(), 1)
        XCTAssertNil(cache.get(id: "photo-1"))
    }

    func testFailureToReadBackPhotoCannotReturnReady() {
        let cache = StubCache()
        cache.writable = false
        let flow = PhotoFlow(ports: PhotoPorts(decoder: StubDecoder(), encoder: StubEncoder(), cache: cache,
                                               clock: StubClock(), ids: StubIds()))
        XCTAssertEqual(flow.prepare(intentBytes: Data([1]), mime: "image/jpeg"), .refused(code: "photo.storage"))
    }

    func testPrivateCacheReadsAnOldEnvelopeAndExpiresItOnTheOriginalClock() throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: root) }
        let clock = StubClock()
        let cache = IosTransientPhotoCache(directory: root, clock: { clock.now })
        let path = root.appendingPathComponent("photo-1.json")
        let expected = Data([1, 2, 3])
        let bytes = try JSONSerialization.data(withJSONObject: [
            "capturedAtMillis": clock.now, "payloadBase64": expected.base64EncodedString()
        ])
        try bytes.write(to: path)
        XCTAssertEqual(try cache.checkedBytes(id: "photo-1"), expected)
        cache.put(id: "photo-1", bytes: Data(), capturedAtMillis: clock.now)
        XCTAssertEqual(cache.get(id: "photo-1"), expected)
        clock.now += PortablePhoto.transientTTLMillis
        XCTAssertNil(try cache.checkedBytes(id: "photo-1"))
        XCTAssertFalse(FileManager.default.fileExists(atPath: path.path))
        XCTAssertNil(try cache.checkedBytes(id: "photo-1"))
        XCTAssertNil(try cache.checkedBytes(id: "../photo-1"))
    }

    func testUnsupportedMimeAndOversizeRefuseBeforePublish() {
        let cache = StubCache()
        let clock = StubClock()
        let encoder = StubEncoder()
        encoder.encodedSize = Int(PortablePhoto.capBytes) + 1
        let flow = PhotoFlow(ports: PhotoPorts(decoder: StubDecoder(), encoder: encoder, cache: cache, clock: clock, ids: StubIds()))

        XCTAssertEqual(flow.prepare(intentBytes: Data([1]), mime: "image/gif"), .refused(code: PortablePhoto.unsupportedFormat))
        XCTAssertEqual(flow.prepare(intentBytes: Data([1]), mime: "image/jpeg"), .refused(code: PortablePhoto.overBudget))
        XCTAssertTrue(cache.map.isEmpty)
    }
}
