import Foundation

/// The three levels of INMET, mildest first.
public enum WeatherSeverity: String, Codable, CaseIterable, Comparable, Sendable {
    case potentialDanger = "POTENTIAL_DANGER"
    case danger = "DANGER"
    case greatDanger = "GREAT_DANGER"

    private var rank: Int { Self.allCases.firstIndex(of: self) ?? 0 }

    public static func < (left: WeatherSeverity, right: WeatherSeverity) -> Bool { left.rank < right.rank }
}

/// One INMET warning for a municipality. The texts are INMET's, in Portuguese.
public struct WeatherAlert: Codable, Equatable, Sendable {
    public let id: String
    public let event: String
    public let severity: WeatherSeverity
    public let startsAt: Int64
    public let endsAt: Int64
    public let risks: [String]
    public let instructions: [String]
    public let sourceUrl: URL?

    public init?(
        id: String, event: String, severity: WeatherSeverity, startsAt: Int64, endsAt: Int64,
        risks: [String], instructions: [String], sourceUrl: URL?
    ) {
        func blank(_ text: String) -> Bool { text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
        guard !blank(id), !blank(event), endsAt > startsAt else { return nil }
        self.id = id
        self.event = event
        self.severity = severity
        self.startsAt = startsAt
        self.endsAt = endsAt
        self.risks = risks
        self.instructions = instructions
        self.sourceUrl = sourceUrl
    }

    public func isOver(now: Int64) -> Bool { endsAt <= now }
}

/// B-BR-NOTIF-10: which INMET alerts become a new notice on the device.
public enum WeatherAlertRule {
    /// Drops the alerts that are over or whose id was already told. The most severe comes first.
    public static func toNotify(_ alerts: [WeatherAlert], known: Set<String>, now: Int64) -> [WeatherAlert] {
        var seen = known
        return alerts.filter { !$0.isOver(now: now) && seen.insert($0.id).inserted }.sorted {
            if $0.severity != $1.severity { return $0.severity > $1.severity }
            return $0.startsAt == $1.startsAt ? $0.id < $1.id : $0.startsAt < $1.startsAt
        }
    }
}

/// The person's choice on this device, off until an explicit tap. It holds no location, only the code of the chosen city.
public struct WeatherAlertChoice: Codable, Equatable, Sendable {
    static let period: Int64 = 3 * 3_600_000

    private struct Ring: Codable, Equatable, Sendable {
        let id: String
        let endsAt: Int64
    }

    public private(set) var isOn = false
    private var checkedAt: Int64?
    private var checkedCity: String?
    private var rung: [Ring] = []

    public init() {}

    public mutating func set(_ on: Bool) {
        isOn = on
        checkedAt = nil
        checkedCity = nil
    }

    /// One read every three hours for a city. Turning the alerts on or choosing another city asks at once.
    public func isDue(cityCode: String?, now: Int64) -> Bool {
        guard isOn, let cityCode else { return false }
        guard checkedCity == cityCode, let checkedAt, checkedAt <= now else { return true }
        return now - checkedAt >= Self.period
    }

    public mutating func checked(cityCode: String, now: Int64) {
        checkedAt = now
        checkedCity = cityCode
    }

    /// An alert rings once on the device, also when another account opens its own inbox.
    public mutating func reserveRing(_ alert: WeatherAlert) -> Bool {
        let first = !rung.contains { $0.id == alert.id }
        rung = Array((rung.filter { $0.id != alert.id } + [Ring(id: alert.id, endsAt: alert.endsAt)]).suffix(100))
        return first
    }

    /// The end of an alert that already rang may move. An alert that never rang is not added here.
    public mutating func follow(_ alerts: [WeatherAlert]) {
        for alert in alerts where rung.contains(where: { $0.id == alert.id }) { _ = reserveRing(alert) }
    }

    /// The alerts that rang and are over now: their notices leave the notification centre.
    public mutating func takeEnded(now: Int64) -> [String] {
        let ended = rung.filter { $0.endsAt <= now }.map(\.id)
        rung.removeAll { $0.endsAt <= now }
        return ended
    }
}

public struct WeatherAlertChoiceStore {
    private let defaults: UserDefaults
    private let key = "weather.alerts.v1"

    public init(defaults: UserDefaults = .standard) { self.defaults = defaults }

    public func load() -> WeatherAlertChoice {
        defaults.data(forKey: key).flatMap { try? JSONDecoder().decode(WeatherAlertChoice.self, from: $0) } ?? WeatherAlertChoice()
    }

    public func save(_ choice: WeatherAlertChoice) {
        guard let data = try? JSONEncoder().encode(choice) else { return }
        defaults.set(data, forKey: key)
    }
}
