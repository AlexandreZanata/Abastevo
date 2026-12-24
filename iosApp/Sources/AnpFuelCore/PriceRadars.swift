import Foundation

/// The radars of an account and what they already told (B-BR-NOTIF-11).
public struct PriceRadars: Codable, Equatable, Sendable {
    private static let mostCommunityTold = 200

    public private(set) var list: [PriceRadar] = []
    private var surveysTold: [String: String] = [:]
    private var communityTold: [RadarAnnouncement] = []
    /// When each city was last checked, by IBGE code.
    private var checks: [String: Int64] = [:]

    public init() {}

    public func of(_ city: Municipality) -> [PriceRadar] {
        list.filter { $0.city.ibgeCode == city.ibgeCode }
    }

    /// Takes the place of the radar being edited and of the one with the same city and fuel.
    /// False when the driver already has the most radars, and then nothing changes.
    public mutating func save(_ radar: PriceRadar, replacing edited: String? = nil) -> Bool {
        func leaves(_ other: PriceRadar) -> Bool { other.id == radar.id || other.id == edited }
        var next = list.filter { !leaves($0) }
        guard next.count < PriceRadar.mostSaved else { return false }
        next.insert(radar, at: list.firstIndex(where: leaves) ?? next.endIndex)
        list = next
        checks[radar.city.ibgeCode] = nil
        return true
    }

    /// What was told stays known: the same radar made again must not ring twice for one survey.
    public mutating func remove(id: String) {
        list.removeAll { $0.id == id }
    }

    /// The cities to check, the one that waits longest first. Each has its own time, so a check that the system cut
    /// short goes on with the cities it did not reach.
    public func due(now: Int64) -> [Municipality] {
        var seen: Set<String> = []
        // A time in the future comes from a clock that was wrong.
        func last(_ city: Municipality) -> Int64 { checks[city.ibgeCode].flatMap { $0 <= now ? $0 : nil } ?? .min }
        return list.map(\.city)
            .filter { city in
                guard seen.insert(city.ibgeCode).inserted else { return false }
                return last(city) == .min || now - last(city) >= PriceRadar.periodHours * 3_600_000
            }
            .enumerated()
            .sorted { (last($0.element), $0.offset) < (last($1.element), $1.offset) }
            .map(\.element)
    }

    /// A city with a failed reading does not wait the whole period: it is due again a minute later.
    public mutating func checked(_ city: Municipality, complete: Bool = true, now: Int64) {
        checks[city.ibgeCode] = complete ? now : now - PriceRadar.periodHours * 3_600_000 + 60_000
    }

    /// The ANP notice of a city, or nil. A fuel that did not load, or answers from two surveys, leave the city for the next run.
    public func official(
        in city: Municipality, surveys: [FuelProduct: RadarSurvey], today: String
    ) -> (notice: RadarNotice, week: AnpSurveyWeekRef)? {
        let radars = of(city)
        let read = radars.compactMap { surveys[$0.fuel] }
        guard read.count == radars.count, let week = read.first?.week, read.allSatisfy({ $0.week == week }) else { return nil }
        let notice = Self.notice(city, radars) { radar in
            PriceRadar.official(
                surveys[radar.fuel]?.stations ?? [], limit: radar.limitMilli, today: today, surveyEnd: week.endIso,
                announced: surveysTold[city.ibgeCode]
            )
        }
        return notice.map { ($0, week) }
    }

    /// The community notice of a city, with every price it stands for, or nil. The notice lists the cheapest ones, and the
    /// others were already there too, so they are not news later. A fuel that did not load does not hold the others.
    public func community(
        in city: Municipality, prices: [FuelProduct: [CachedCommunityItem]], now: Int64
    ) -> (notice: RadarNotice, told: [RadarAnnouncement])? {
        var told: [RadarAnnouncement] = []
        let notice = Self.notice(city, of(city)) { radar in
            let news = PriceRadar.community(prices[radar.fuel] ?? [], limit: radar.limitMilli, announced: communityTold, now: now)
            told += news.map { RadarAnnouncement(station: $0.id, fuel: radar.fuel, amountMilli: $0.amountMilli, at: now) }
            return Array(news.prefix(PriceRadar.detailStations))
        }
        return notice.map { ($0, told) }
    }

    private static func notice(
        _ city: Municipality, _ radars: [PriceRadar], pick: (PriceRadar) -> [RadarStation]
    ) -> RadarNotice? {
        let fuels = radars.map { RadarNotice.Fuel(fuel: $0.fuel, limitMilli: $0.limitMilli, stations: pick($0)) }
            .filter { !$0.stations.isEmpty }
        return fuels.isEmpty ? nil : RadarNotice(city: city, fuels: fuels)
    }

    public mutating func told(_ survey: AnpSurveyWeekRef, in city: Municipality) {
        surveysTold.merge([city.ibgeCode: survey.endIso], uniquingKeysWith: max)
    }

    public mutating func told(_ news: [RadarAnnouncement], now: Int64) {
        communityTold = Array((communityTold.filter { $0.isRecent(now: now) } + news).suffix(Self.mostCommunityTold))
    }
}

/// One protected file per origin and account, apart from the inbox: signing out and clearing the cache keep the radars
/// hidden on the device, and only erasing the account removes them.
public final class PriceRadarStore {
    private let root: URL

    public init(directory: URL = IosLocalStore.defaultDirectory()) {
        root = directory.appendingPathComponent("price-radars", isDirectory: true)
    }

    private func file(_ origin: String, _ account: String) -> URL {
        root.appendingPathComponent(IosDeviceProofSigner.sha256Hex(Data("\(origin)\u{0}\(account)".utf8)))
    }

    public func load(origin: String, account: String) throws -> PriceRadars {
        let file = file(origin, account)
        guard FileManager.default.fileExists(atPath: file.path) else { return PriceRadars() }
        return try JSONDecoder().decode(PriceRadars.self, from: Data(contentsOf: file))
    }

    public func save(_ radars: PriceRadars, origin: String, account: String) throws {
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        var folder = root
        var attributes = URLResourceValues()
        attributes.isExcludedFromBackup = true
        try folder.setResourceValues(attributes)
        let data = try JSONEncoder().encode(radars)
        #if os(iOS)
        try data.write(to: file(origin, account), options: [.atomic, .completeFileProtection])
        #else
        try data.write(to: file(origin, account), options: .atomic)
        #endif
    }

    public func erase(origin: String, account: String) {
        try? FileManager.default.removeItem(at: file(origin, account))
    }
}
