import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// Public road cost facts from the device and, at most once a day, from the service. Swift port of Android
/// `RoadCostHttpClient.kt` and `HttpRoadCostRepository.kt`. Zero postfix unwrap operators anywhere in this file.

/// A nil `body` means the copy named by the sent ETag is still current.
public struct RoadCostAnswer: Equatable, Sendable {
    public let body: Data?
    public let etag: String?

    public init(body: Data?, etag: String?) {
        self.body = body
        self.etag = etag
    }
}

public protocol RoadCostTransport: Sendable {
    /// Throws `RoadCostError`, or `CancellationError` when the person left.
    func get(_ route: String, query: [URLQueryItem], etag: String?) async throws -> RoadCostAnswer
}

/// Anonymous, bounded and origin-fixed reads. No account, device proof, cookie or position is attached.
public final class RoadCostHttpClient: RoadCostTransport, @unchecked Sendable {
    static let maxBodyBytes = 4 * 1_024 * 1_024
    static let maxEtagCharacters = 256
    /// The second one answers for a city without any road in the graph.
    private static let noRouteCodes = ["road-costs.no-route", "road-costs.unknown-municipality"]

    private let environment: ApiEnvironment
    private let session: URLSession

    public init(environment: ApiEnvironment, session: URLSession? = nil) {
        self.environment = environment
        self.session = session ?? Self.makeSession()
    }

    private static func makeSession() -> URLSession {
        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = 30
        config.timeoutIntervalForResource = 30
        config.httpCookieStorage = nil
        config.httpShouldSetCookies = false
        config.urlCache = nil
        return URLSession(configuration: config)
    }

    func request(_ route: String, query: [URLQueryItem], etag: String?) throws -> URLRequest {
        guard let base = environment.join("/v1/road-costs/" + route),
              var components = URLComponents(url: base, resolvingAgainstBaseURL: false) else { throw RoadCostError.unavailable }
        if !query.isEmpty { components.queryItems = query }
        guard let url = components.url else { throw RoadCostError.unavailable }
        var request = URLRequest(url: url)
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        if let etag { request.setValue(etag, forHTTPHeaderField: "If-None-Match") }
        return request
    }

    public func get(_ route: String, query: [URLQueryItem], etag: String?) async throws -> RoadCostAnswer {
        let request = try request(route, query: query, etag: etag)
        do {
            let (stream, response) = try await session.bytes(for: request, delegate: RedirectRefusal())
            guard let http = response as? HTTPURLResponse, http.url == request.url,
                  http.expectedContentLength <= Int64(Self.maxBodyBytes) else { throw RoadCostError.unavailable }
            var body = Data()
            for try await byte in stream {
                guard body.count < Self.maxBodyBytes else { throw RoadCostError.unavailable }
                body.append(byte)
            }
            return try Self.answer(
                status: http.statusCode, body: body, etag: http.value(forHTTPHeaderField: "ETag"), sentEtag: etag
            )
        } catch let error as RoadCostError {
            throw error
        } catch {
            try Task.checkCancellation()
            throw RoadCostError.unavailable
        }
    }

    static func answer(status: Int, body: Data, etag: String?, sentEtag: String?) throws -> RoadCostAnswer {
        if status == 304, let sentEtag { return RoadCostAnswer(body: nil, etag: sentEtag) }
        if status == 404, noRouteCodes.contains(where: { body.range(of: Data($0.utf8)) != nil }) { throw RoadCostError.noRoute }
        guard (200..<300).contains(status) else { throw RoadCostError.unavailable }
        return RoadCostAnswer(body: body, etag: etag.flatMap { $0.utf16.count <= maxEtagCharacters ? $0 : nil })
    }
}

/// Catalogs come from the newest of the last downloaded copy and the copy shipped with the app (`seed`), so the
/// first run works offline. The network is asked at most once a day per payload, and only by the explicit calls.
public actor RoadCostRepository: RoadCostReading {
    public static let refreshMillis: Int64 = 24 * 60 * 60 * 1_000
    public static let retryMillis: Int64 = 15 * 60 * 1_000

    private static let tollsName = "tolls"
    private static let operatorsName = "operators"
    private static let citiesName = "cities"

    private let transport: any RoadCostTransport
    private let store: RoadCostStore
    private let seed: @Sendable (String) -> Data?
    private let now: @Sendable () -> Int64
    private var heldTolls: TollCatalog?
    private var heldOperators: RoadOperatorDirectory?
    private var retryAt: Int64 = 0
    /// Downloads wait for each other; what the device already has never waits for them.
    private var lastDownload: Task<Void, Never>?

    public init(
        transport: any RoadCostTransport, store: RoadCostStore = RoadCostStore(),
        seed: @escaping @Sendable (String) -> Data? = { ShippedRoadCosts.read($0) },
        now: @escaping @Sendable () -> Int64 = { Int64(Date().timeIntervalSince1970 * 1_000) }
    ) {
        self.transport = transport
        self.store = store
        self.seed = seed
        self.now = now
    }

    public func tolls() -> TollCatalog {
        if let heldTolls { return heldTolls }
        let read = local(Self.tollsName, parse: RoadCostJson.tolls) ?? .empty
        heldTolls = read
        return read
    }

    public func operators() -> RoadOperatorDirectory {
        if let heldOperators { return heldOperators }
        let read = local(Self.operatorsName, parse: RoadCostJson.operators) ?? .empty
        heldOperators = read
        return read
    }

    public func refreshIfDue() async -> Bool {
        (try? await serial { try await self.refresh() }) ?? false
    }

    public func cities() async throws -> [RoadCity] {
        try await serial {
            try await self.fresh(Self.citiesName, route: Self.citiesName, query: []) { try RoadCostJson.cities($0) }
        }
    }

    public func trip(from: String, to: String) async throws -> RoadTrip {
        guard RoadCostJson.isIbge(from), RoadCostJson.isIbge(to) else { throw RoadCostError.unavailable }
        return try await serial {
            try await self.fresh(
                "\(RoadCostStore.tripPrefix)\(from)-\(to)", route: "trip",
                query: [URLQueryItem(name: "from", value: from), URLQueryItem(name: "to", value: to)],
                parse: { try RoadCostJson.trip($0) }
            )
        }
    }

    // MARK: - Copies

    /// Newest usable copy already on the device.
    private func local<Value>(_ name: String, parse: (Data) throws -> Value) -> Value? {
        let saved = store.load(name)?.body
        let shipped = seed(name)
        func day(_ body: Data?) -> String { body.flatMap(RoadCostJson.generatedOn) ?? "" }
        // Of two copies with the same date, the downloaded one answers.
        for copy in day(shipped) > day(saved) ? [shipped, saved] : [saved, shipped] {
            if let copy, let value = try? parse(copy) { return value }
        }
        return nil
    }

    private func refresh() async throws -> Bool {
        guard now() >= retryAt else { return false }
        // One list does not wait for the other: a refused one leaves only its own last copy in place.
        let newTolls = try await renew(Self.tollsName, parse: RoadCostJson.tolls)
        if newTolls { heldTolls = nil }
        let newOperators = try await renew(Self.operatorsName, parse: RoadCostJson.operators)
        if newOperators { heldOperators = nil }
        return newTolls || newOperators
    }

    private func renew<Value>(_ name: String, parse: (Data) throws -> Value) async throws -> Bool {
        do {
            return try await download(name, route: name, query: [], parse: parse)
        } catch is RoadCostError {
            retryAt = now() + Self.retryMillis
            return false
        }
    }

    /// Today's copy, or the last one when the service does not answer.
    private func fresh<Value: Sendable>(
        _ name: String, route: String, query: [URLQueryItem], parse: @Sendable (Data) throws -> Value
    ) async throws -> Value {
        do {
            _ = try await download(name, route: route, query: query, parse: parse)
        } catch RoadCostError.unavailable {
            guard let entry = store.load(name), let value = try? parse(entry.body) else { throw RoadCostError.unavailable }
            return value
        }
        guard let entry = store.load(name), let value = try? parse(entry.body) else { throw RoadCostError.unavailable }
        return value
    }

    /// True when a different payload was saved; it is parsed before it replaces the last one.
    private func download<Value>(
        _ name: String, route: String, query: [URLQueryItem], parse: (Data) throws -> Value
    ) async throws -> Bool {
        let saved = store.load(name)
        if let saved, (0..<Self.refreshMillis).contains(now() - saved.checkedAt) { return false }
        let answer = try await transport.get(route, query: query, etag: saved?.etag)
        do {
            guard let body = answer.body else {
                guard let saved else { throw RoadCostError.unavailable }
                try store.touch(name, entry: saved, checkedAt: now())
                return false
            }
            _ = try parse(body)
            try store.save(name, body: body, etag: answer.etag, checkedAt: now())
            return body != saved?.body
        } catch {
            throw RoadCostError.unavailable
        }
    }

    private func serial<Value: Sendable>(_ work: @escaping @Sendable () async throws -> Value) async throws -> Value {
        let previous = lastDownload
        let task = Task<Value, Error> {
            await previous?.value
            try Task.checkCancellation()
            return try await work()
        }
        lastDownload = Task { _ = try? await task.value }
        return try await withTaskCancellationHandler {
            try await task.value
        } onCancel: {
            task.cancel()
        }
    }
}
