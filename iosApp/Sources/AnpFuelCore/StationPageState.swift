import Foundation

/// What the station page shows while its reads repeat. An answer replaces what is there or removes it;
/// a refusal of a busy server keeps the last answer and only marks it as old.
public struct StationPageState: Sendable {
    public enum Directory: Equatable, Sendable {
        case loading, confirmed, refused, notFound
    }

    public private(set) var directory = Directory.loading
    public private(set) var dossier: StationDossier?
    /// Nil until the server answered once with the prices of this station.
    public private(set) var official: [OfficialStationPrice]?
    public private(set) var community: [FuelProduct: StationDossierCommunityPrice] = [:]
    public private(set) var isLoading = true
    public private(set) var isPriceRefused = false

    public init() {}

    /// Contributions stay closed until the server confirms the station again.
    public var canParticipate: Bool { dossier != nil && directory == .confirmed && !isLoading }
    public var isIdentityOld: Bool { dossier != nil && directory == .refused }
    public var isOfficialOld: Bool { isPriceRefused && official != nil }

    public func isCommunityOld(_ fuel: FuelProduct) -> Bool { isPriceRefused && community[fuel] != nil }

    public mutating func reload(at now: Date) {
        removeExpired(at: now)
        isLoading = true
        isPriceRefused = false
        if dossier == nil { directory = .loading }
    }

    public mutating func confirm(_ dossier: StationDossier) {
        self.dossier = dossier
        directory = .confirmed
    }

    public mutating func fill(_ prices: StationDossierPrices) {
        official = prices.official
        community = prices.community
        isPriceRefused = false
        isLoading = false
    }

    public mutating func refusePrices(at now: Date) {
        removeExpired(at: now)
        isPriceRefused = true
        isLoading = false
    }

    public mutating func refuseDirectory(at now: Date) {
        directory = .refused
        refusePrices(at: now)
    }

    /// The directory answered that the station is not there: nothing of it stays.
    public mutating func forget() {
        self = StationPageState()
        directory = .notFound
        isLoading = false
        isPriceRefused = true
    }

    private mutating func removeExpired(at now: Date) {
        community = community.filter { $0.value.expiryDate.map { $0 > now } ?? true }
    }
}
