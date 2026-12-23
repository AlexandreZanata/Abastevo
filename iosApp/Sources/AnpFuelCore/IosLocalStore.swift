import Foundation
import CoreFoundation

/// Offline-first local persistence (backup-excluded per SEC05-D) and complete
/// Brazilian seed catalog synchronized with `main`.
/// Zero postfix unwrap operators anywhere in this file.
public struct PersistedAppSnapshot: Codable, Equatable, Sendable {
    public var termsAccepted: Bool
    public var onboardingCompleted: Bool
    public var selectedMunicipalityCode: String
    public var selectedWeekId: String
    /// Absent on legacy snapshots. Keep the existing selection until its mode is known.
    public var followsLatestSurvey: Bool?
    public var anpPreferences: AnpPreferences?
    public var surveyPreferences: AnpPreferences { anpPreferences ?? AnpPreferences() }
    public var selectedFuel: FuelProduct
    public var localeCode: String
    public var darkThemeEnabled: Bool?
    public var apiEnvironment: ApiEnvironment
    public var vehicles: [VehicleRecord]
    public var ledgerEntries: [LedgerEntryRecord]
    /// Both fields are optional on older snapshots. Neither belongs to the account export.
    public var ledgerParticipation: LedgerParticipation?
    var ledgerCommitID: UUID?
    public var driverShifts: [DriverShiftRecord]
    public var priceDropAlerts: [String]
    public var outboxCommands: [OutboxCommand]
    public var myContributions: [MyContributionEntry]
    public var stationComments: [StationCommentItem]
    public var forumTopics: [ForumTopicItem]
    public var blockedUsers: [BlockedUserEntry]
    public var savedPlaces: [SavedPlaceRecord]
    public var savedTrips: [SavedTripRecord]
    public var downloadedWeekIds: [String]
    public var trainingConsentByOwner: [String: TrainingConsentRecord]
    public var stationSuggestions: [StationSuggestionDraft]
    public var qualityOccurrences: [QualityOccurrenceRecord]
    /// Absent until the first game or switch. Records of the former iOS games used other rules and are not read.
    public var games: ArcadeRecords?

    public init(
        termsAccepted: Bool = false,
        onboardingCompleted: Bool = false,
        selectedMunicipalityCode: String = "",
        selectedWeekId: String = "",
        selectedFuel: FuelProduct = .gasolineRegular,
        localeCode: String = "pt-BR",
        darkThemeEnabled: Bool? = nil,
        apiEnvironment: ApiEnvironment = .staging,
        vehicles: [VehicleRecord] = [],
        ledgerEntries: [LedgerEntryRecord] = [],
        driverShifts: [DriverShiftRecord] = [],
        priceDropAlerts: [String] = [],
        outboxCommands: [OutboxCommand] = [],
        myContributions: [MyContributionEntry] = [],
        stationComments: [StationCommentItem] = [],
        forumTopics: [ForumTopicItem] = [],
        blockedUsers: [BlockedUserEntry] = [],
        savedPlaces: [SavedPlaceRecord] = [],
        savedTrips: [SavedTripRecord] = [],
        downloadedWeekIds: [String] = [],
        trainingConsentByOwner: [String: TrainingConsentRecord] = [:],
        stationSuggestions: [StationSuggestionDraft] = [],
        qualityOccurrences: [QualityOccurrenceRecord] = [],
        games: ArcadeRecords? = nil
    ) {
        self.termsAccepted = termsAccepted
        self.onboardingCompleted = onboardingCompleted
        self.selectedMunicipalityCode = selectedMunicipalityCode
        self.selectedWeekId = selectedWeekId
        self.selectedFuel = selectedFuel
        self.localeCode = localeCode
        self.darkThemeEnabled = darkThemeEnabled
        self.apiEnvironment = apiEnvironment
        self.vehicles = vehicles
        self.ledgerEntries = ledgerEntries
        self.driverShifts = driverShifts
        self.priceDropAlerts = priceDropAlerts
        self.outboxCommands = outboxCommands
        self.myContributions = myContributions
        self.stationComments = stationComments
        self.forumTopics = forumTopics
        self.blockedUsers = blockedUsers
        self.savedPlaces = savedPlaces
        self.savedTrips = savedTrips
        self.downloadedWeekIds = downloadedWeekIds
        self.trainingConsentByOwner = trainingConsentByOwner
        self.stationSuggestions = stationSuggestions
        self.qualityOccurrences = qualityOccurrences
        self.games = games
    }

    /// The vehicle is shared on this device, so a shift of any account, guest or origin keeps it (Android `VehicleDao.deleteIfUnused`).
    public func hasOpenShift(vehicleId: String) -> Bool {
        driverShifts.contains { $0.isActive && $0.vehicleId == vehicleId }
    }
}

public final class IosLocalStore {
    private let fileUrl: URL
    private let keepsChosenServer: Bool
    private let lock = NSLock()
    private static let oldForumSampleIDs: Set<String> = [
        "11111111-1111-4111-8111-111111111111",
        "22222222-2222-4222-8222-222222222222",
        "33333333-3333-4333-8333-333333333333",
    ]

    public init(directory: URL? = nil, keepsChosenServer: Bool = ApiEnvironment.canBeChosen) {
        self.keepsChosenServer = keepsChosenServer
        let baseDir = directory ?? Self.defaultDirectory()
        try? FileManager.default.createDirectory(at: baseDir, withIntermediateDirectories: true)
        Self.excludeFromBackup(baseDir)
        self.fileUrl = baseDir.appendingPathComponent("abastevo-state-v3.json")
    }

    var ledgerSyncURL: URL {
        fileUrl.deletingLastPathComponent().appendingPathComponent("ledger-sync-v1.json")
    }

    /// Missing files predate any commit. An unreadable file cannot decide a pending restore.
    func committedLedgerID() throws -> UUID? {
        lock.lock()
        defer { lock.unlock() }
        do {
            return try JSONDecoder().decode(PersistedAppSnapshot.self, from: Data(contentsOf: fileUrl)).ledgerCommitID
        } catch let error as CocoaError where error.code == .fileReadNoSuchFile || error.code == .fileNoSuchFile {
            return nil
        }
    }

    public var savedMapDirectory: URL {
        fileUrl.deletingLastPathComponent().appendingPathComponent("saved-map", isDirectory: true)
    }

    public static func defaultDirectory() -> URL {
        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
            ?? FileManager.default.temporaryDirectory
        return appSupport.appendingPathComponent("anpfuel-store", isDirectory: true)
    }

    public func load() -> PersistedAppSnapshot {
        lock.lock()
        defer { lock.unlock() }
        var decoded: PersistedAppSnapshot
        do {
            decoded = try JSONDecoder().decode(PersistedAppSnapshot.self, from: Data(contentsOf: fileUrl))
        } catch let error as CocoaError where error.code == .fileReadNoSuchFile || error.code == .fileNoSuchFile {
            return PersistedAppSnapshot()
        } catch {
            // A damaged device preference must not silently re-enable queued private uploads.
            var fallback = PersistedAppSnapshot()
            var paused = LedgerParticipation()
            paused.deviceEnabled = false
            fallback.ledgerParticipation = paused
            return fallback
        }
        // Older released versions could save a test server, and nothing in the app leads back from it.
        if !keepsChosenServer { decoded.apiEnvironment = .staging }
        decoded.savedPlaces.removeAll { $0.id == "sp-1" && $0.stationId == "st-3550308-001" }
        decoded.savedTrips.removeAll { $0.id == "trip-1" }
        decoded.stationComments.removeAll { !$0.isOwn }
        decoded.forumTopics = decoded.forumTopics.compactMap { topic in
            guard Self.oldForumSampleIDs.contains(topic.id) else { return topic }
            let authoredDrafts = topic.comments.filter(\.isOwn)
            guard !authoredDrafts.isEmpty else { return nil }
            return ForumTopicItem(
                id: topic.id,
                categorySlug: "",
                kind: .community,
                title: "",
                summary: "",
                body: "",
                authorId: "",
                authorName: "",
                regionLabel: "",
                createdAtLabel: "",
                comments: authoredDrafts
            )
        }
        return decoded
    }

    public func save(_ snapshot: PersistedAppSnapshot) {
        try? saveChecked(snapshot)
    }

    public func saveChecked(_ snapshot: PersistedAppSnapshot) throws {
        lock.lock()
        defer { lock.unlock() }
        let data = try JSONEncoder().encode(snapshot)
        try data.write(to: fileUrl, options: .atomic)
        Self.excludeFromBackup(fileUrl)
    }

    /// SEC04-D: wipes owner-scoped private data on logout/deletion while preserving public catalog selections.
    public func purgeOwnedData(snapshot: inout PersistedAppSnapshot, ownerAccountId: String?) {
        snapshot.outboxCommands.removeAll()
        snapshot.myContributions.removeAll()
        snapshot.driverShifts.removeAll()
        snapshot.ledgerEntries.removeAll()
        snapshot.ledgerCommitID = nil
        if let accountId = ownerAccountId {
            snapshot.trainingConsentByOwner = snapshot.trainingConsentByOwner.filter { key, _ in
                !key.hasPrefix("account:\(accountId):")
            }
        } else {
            snapshot.trainingConsentByOwner.removeAll()
        }
        save(snapshot)
    }

    public func estimatedStorageBytes() -> Int64 {
        let attrs = try? FileManager.default.attributesOfItem(atPath: fileUrl.path)
        return (attrs?[.size] as? NSNumber)?.int64Value ?? 0
    }

    public func clearCacheKeepingAccount(_ snapshot: inout PersistedAppSnapshot) {
        snapshot.downloadedWeekIds.removeAll()
        save(snapshot)
    }

    private static func excludeFromBackup(_ url: URL) {
        var mutableUrl = url
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? mutableUrl.setResourceValues(values)
    }
}

/// B-BR-TA01..06. Change both identifiers with the published documents and Android PublishedLegalDocuments.
public struct TermsAcceptance: Equatable, Sendable {
    public static let currentTerms = "2026-12"
    public static let currentPrivacy = "1.4"
    public let termsVersion: String
    public let privacyVersion: String
    public let acceptedAtMillis: Int64

    public var documentsChanged: Bool {
        termsVersion != Self.currentTerms || privacyVersion != Self.currentPrivacy
    }

    public func isCurrent(nowMillis: Int64) -> Bool {
        guard nowMillis > 0, acceptedAtMillis > 0, !documentsChanged else { return false }
        return acceptedAtMillis <= nowMillis || acceptedAtMillis - nowMillis <= 600_000
    }

    static func record(ticked: Bool, nowMillis: Int64) -> TermsAcceptance? {
        guard ticked, nowMillis > 0 else { return nil }
        return Self(termsVersion: currentTerms, privacyVersion: currentPrivacy, acceptedAtMillis: nowMillis)
    }

    static func decode(_ data: Data) -> TermsAcceptance? {
        func valid(_ version: String) -> Bool {
            (1...32).contains(version.utf8.count) && version.utf8.allSatisfy { (33...126).contains($0) }
        }
        guard data.count <= 512,
              let body = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              Set(body.keys) == ["terms_version", "privacy_version", "accepted_at"],
              let terms = body["terms_version"] as? String, valid(terms),
              let privacy = body["privacy_version"] as? String, valid(privacy),
              let instant = body["accepted_at"] as? NSNumber, CFGetTypeID(instant) != CFBooleanGetTypeID(),
              !["d", "f"].contains(String(cString: instant.objCType)), instant.int64Value > 0,
              NSNumber(value: instant.int64Value) == instant else { return nil }
        return Self(termsVersion: terms, privacyVersion: privacy, acceptedAtMillis: instant.int64Value)
    }
}

public extension IosLocalStore {
    /// Separate from the v3 snapshot. Its legacy Boolean proves neither a date nor a document version.
    private var termsURL: URL { fileUrl.deletingLastPathComponent().appendingPathComponent("terms-acceptance-v1.json") }

    private func readTermsLocked() -> TermsAcceptance? {
        guard let attributes = try? FileManager.default.attributesOfItem(atPath: termsURL.path),
              attributes[.type] as? FileAttributeType == .typeRegular,
              let handle = try? FileHandle(forReadingFrom: termsURL) else { return nil }
        defer { try? handle.close() }
        guard let data = try? handle.read(upToCount: 513) else { return nil }
        return TermsAcceptance.decode(data)
    }

    func readTerms() -> TermsAcceptance? {
        lock.lock()
        defer { lock.unlock() }
        return readTermsLocked()
    }

    func acceptTerms(ticked: Bool, nowMillis: Int64) -> TermsAcceptance? {
        guard let record = TermsAcceptance.record(ticked: ticked, nowMillis: nowMillis) else { return nil }
        lock.lock()
        defer { lock.unlock() }
        do {
            let data = try JSONSerialization.data(withJSONObject: [
                "terms_version": record.termsVersion, "privacy_version": record.privacyVersion,
                "accepted_at": record.acceptedAtMillis
            ] as [String: Any], options: [.sortedKeys])
            try data.write(to: termsURL, options: .atomic)
            Self.excludeFromBackup(termsURL)
            guard readTermsLocked() == record else { return nil }
            return record
        } catch {
            return nil
        }
    }

    func revokeTerms() -> Bool {
        lock.lock()
        defer { lock.unlock() }
        do {
            let attributes = try FileManager.default.attributesOfItem(atPath: termsURL.path)
            guard attributes[.type] as? FileAttributeType == .typeRegular else { return false }
            try FileManager.default.removeItem(at: termsURL)
            return !FileManager.default.fileExists(atPath: termsURL.path)
        } catch let failure as CocoaError where failure.code == .fileReadNoSuchFile || failure.code == .fileNoSuchFile {
            return true
        } catch {
            return false
        }
    }
}

/// Absent on pre-preferences snapshots. Keys added later must also decode on their own.
public struct AnpPreferences: Codable, Equatable, Sendable {
    public var autoDownloadLatest = true
    public var syncStations = true
    public var wifiOnly = true
    public var showHistory = true
    public var retentionWeeks: Int?
    var offlineDirectory: Bool?

    /// Off until the person opts in, as on Android.
    public var keepsOfflineDirectory: Bool {
        get { offlineDirectory ?? false }
        set { offlineDirectory = newValue }
    }

    /// Same choices and default as Android's station detail retention (BR-013).
    public static let retentionOptions = [4, 8, 12, 24]
    public var stationRetention: Int { max(1, retentionWeeks ?? 12) }

    public init() {}

    public func scope(_ cityState: BrazilianState?, explicitDetail: Bool) -> BrazilianState? {
        syncStations || explicitDetail ? cityState : nil
    }
}
