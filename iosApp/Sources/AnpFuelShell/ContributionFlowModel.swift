import CoreGraphics
import Foundation
import AnpFuelCore
#if canImport(CoreLocation)
import CoreLocation
#endif
#if canImport(AVFoundation)
import AVFoundation
#endif

/// One visit to "Report price": the station, its photo and the prices under review.
///
/// Evidence is a photo taken in this app with a grant bound to the station, the account and the service origin. A
/// gallery photo or typed prices never become evidence. The photo never outlives the grant or 24 hours.
@MainActor
final class ContributionFlowModel: ObservableObject {
    struct Evidence {
        let bytes: Data
        let capturedAt: Int64
        let grant: PhotoCaptureGrant
        let owner: String
        let origin: String

        var deadline: Int64 { min(grant.expiresAtMillis, capturedAt + PortablePhoto.transientTTLMillis) }
    }

    private static let refreshSeconds = 15.0
    private static let readingSeconds = 15.0

    let host: AppStateViewModel
    /// What Abastevo Coins has to say about the sent price. Silent while the program is off.
    let celebration: PriceSentModel
    private var sentPrice: SentPrice?
    private var identity: IdentityCoordinator { host.identity }

    // MARK: Station

    @Published private(set) var target: StationRecord?
    /// Opened from a station or the map: that station only, until the driver changes it.
    @Published private(set) var isBound: Bool
    @Published private(set) var assist = StationLocationAssist.idle
    @Published private(set) var choices: [NearbyStationMatch] = []
    @Published private(set) var around: [NearbyStationMatch] = []
    @Published var query = "" {
        didSet { if query != oldValue, !query.trimmingCharacters(in: .whitespaces).isEmpty { browse() } }
    }
    /// What the station step says above the list, in the color of an error.
    @Published var stationProblem: String?

    // MARK: Review

    @Published var review = CapturePriceReview() { didSet { if review != oldValue { checkpoint() } } }
    @Published private(set) var condition = PriceConditionKind.standard
    @Published private(set) var isManual = false
    @Published private(set) var photo: CGImage?
    @Published private(set) var board: LiveBoardZoom.Board?
    @Published private(set) var evidence: Evidence?
    @Published private(set) var evidenceExpired = false
    @Published private(set) var isReading = false
    @Published private(set) var readingFailed = false
    @Published private(set) var problem: String?
    @Published private(set) var submitted: [String] = []
    @Published private(set) var recovery: CaptureRecovery?
    @Published private(set) var recoveredDraft: CaptureRecovery?

    private let startFuel: FuelProduct?
    private var recoveryOwner: String?
    private var checkpointID = UUID()
    /// Changes with the station and with every photo; a late answer for an older one is dropped.
    private(set) var generation = UUID()
    private var lookup: Task<Void, Never>?
    private var hasLookedForRecovery = false
    private var hasStarted = false

    init(host: AppStateViewModel, station: StationRecord?, fuel: FuelProduct? = nil) {
        self.host = host
        celebration = PriceSentModel(host.coins.services, late: host.coins.late)
        startFuel = fuel
        let known = station.flatMap { CommunityWire.isUuid($0.id) ? $0 : nil }
        isBound = known != nil
        target = known
        if station != nil && known == nil { stationProblem = String(localized: "android.capture_target_invalid") }
    }

    // MARK: State of the visit

    var isReviewing: Bool { target != nil && (photo != nil || isReading || isManual || evidenceExpired || recoveredDraft != nil) }
    var isEditable: Bool { !isReading && submitted.isEmpty }
    var hasDraft: Bool { submitted.isEmpty && isReviewing && (photo != nil || review.hasEdits || condition != .standard) }
    /// The price for everybody still has to be confirmed.
    var needsConfirmation: Bool { review.conditional && condition == .standard }

    var canSend: Bool {
        guard let target, CommunityWire.isUuid(target.id), isEditable, !host.isAuthWorking, !evidenceExpired,
              recoveredDraft == nil, review.filled > 0, CommunityWire.conditionWire(condition) != nil else { return false }
        return (!needsConfirmation || review.ordinaryConfirmed) && (evidence == nil || condition == .standard)
    }

    var distances: [String: Double] {
        var result: [String: Double] = [:]
        for match in around + choices where result[match.stationId] == nil { result[match.stationId] = match.distanceMeters }
        return result
    }

    var suggestedStationId: String? {
        if case .suggested(let id) = assist { return id }
        return nil
    }

    // MARK: Start and leave

    func appear() {
        lookForRecovery()
        guard !hasStarted, recovery == nil else { return }
        hasStarted = true
        if target == nil { locate() }
    }

    func leave() {
        lookup?.cancel()
        lookup = nil
        if assist == .locating { assist = .dismissed }
        celebration.leave()
    }

    /// Reads the program and the goal of the city while the prices are under review.
    func prepareCelebration() {
        guard isReviewing, let target else { return }
        celebration.prepare(stationId: target.id, city: host.municipalityCatalog.municipality(code: target.municipalityCode))
    }

    func celebrate(_ outcome: ContributionOutcome) {
        if let sentPrice { celebration.follow(sentPrice, outcome) }
    }

    /// Keeps the distances and the suggestion current while the driver chooses, without a stored position.
    func watchStations() async {
        while !Task.isCancelled {
            do { try await Task.sleep(for: .seconds(Self.refreshSeconds)) } catch { return }
            guard !isReviewing, !isBound, lookup == nil, assist != .dismissed, assist != .idle, locationAccess == .allowed,
                  target == nil || suggestedStationId != nil else { continue }
            locate(refresh: true)
        }
    }

    // MARK: Location help

    private enum LocationAccess { case allowed, canAsk, refused }

    private var locationAccess: LocationAccess {
        #if canImport(CoreLocation)
        switch CLLocationManager().authorizationStatus {
        case .notDetermined: return .canAsk
        case .denied, .restricted: return .refused
        default: return .allowed
        }
        #else
        return .refused
        #endif
    }

    /// The button of the location card. True when only the system settings can help.
    func useMyLocation() -> Bool {
        if locationAccess == .refused { return true }
        query = ""
        if target != nil && suggestedStationId == nil { return false }
        assist = .idle
        locate()
        return false
    }

    private func locate(refresh: Bool = false) {
        guard !host.isOfflineSimulation else { assist = .unavailable; return }
        guard locationAccess != .refused else {
            withdrawSuggestion()
            assist = .permissionDenied(canAskAgain: false)
            return
        }
        lookup?.cancel()
        let token = generation
        if !refresh { assist = .locating }
        lookup = Task { [weak self] in
            guard let self else { return }
            let found = await self.host.captureStationChoices(followDeviceCity: !refresh)
            guard !Task.isCancelled else { return }
            self.lookup = nil
            guard token == self.generation, !self.isReviewing, !self.isBound else { return }
            self.show(found, refresh: refresh)
        }
    }

    private func show(_ found: PhotoStationChoices?, refresh: Bool) {
        guard target == nil || suggestedStationId != nil else { return }
        guard let found else {
            // One missed refresh keeps what the driver is reading.
            if refresh && locationAccess == .allowed { return }
            withdrawSuggestion()
            choices = []
            around = []
            assist = locationAccess == .allowed ? .unavailable : .permissionDenied(canAskAgain: locationAccess == .canAsk)
            return
        }
        around = found.around
        if let match = found.suggestion {
            choices = []
            target = match.station
            assist = .suggested(stationId: match.stationId)
            return
        }
        withdrawSuggestion()
        choices = found.candidates
        assist = found.candidates.isEmpty ? .noneNearby : .choices
    }

    private func withdrawSuggestion() {
        guard suggestedStationId != nil else { return }
        target = nil
        assist = .idle
    }

    /// Typing withdraws a suggestion: the driver is looking for another station.
    private func browse() {
        lookup?.cancel()
        lookup = nil
        withdrawSuggestion()
        choices = []
        assist = .dismissed
    }

    // MARK: Station choice

    func isOffered(_ station: StationRecord) -> Bool {
        station.municipalityCode == host.selectedMunicipality?.ibgeCode
            || (choices + around).contains { $0.stationId == station.id }
    }

    func select(_ station: StationRecord) {
        guard !isReviewing, CommunityWire.isUuid(station.id), isOffered(station) else { return }
        lookup?.cancel()
        lookup = nil
        assist = .dismissed
        stationProblem = nil
        target = station
        query = ""
    }

    /// Another station: the photo, the prices and the draft on this device belong to the old one.
    func changeStation() {
        if let recovery { _ = identity.discardCapture(recovery.id) }
        recovery = nil
        lookup?.cancel()
        lookup = nil
        clearReview()
        submitted = []
        sentPrice = nil
        celebration.reset()
        target = nil
        isBound = false
        choices = []
        stationProblem = nil
        assist = .dismissed
    }

    func cityChanged(to code: String?) {
        if target?.municipalityCode == code || (target == nil && lookup != nil) || !submitted.isEmpty { return }
        // The city that follows the phone arrives together with the stations around it.
        if target == nil, let nearest = around.first, nearest.municipalityCode == code { return }
        let places = around
        changeStation()
        around = places
    }

    func accountOrOriginChanged() {
        guard submitted.isEmpty else { return }
        changeStation()
        around = []
    }

    // MARK: Photo

    func cameraRefused(_ reason: PhotoCaptureRefusal) -> String {
        let message: String
        switch reason {
        case .disabled: message = String(localized: "android.capture_disabled")
        case .policyUnavailable: message = String(localized: "android.capture_policy_unavailable")
        case .authorizationRequired: message = String(localized: "android.capture_authorization_required")
        }
        stationProblem = message
        return message
    }

    func requestStation() {
        guard target == nil else { return }
        stationProblem = String(localized: "android.capture_pick_station")
    }

    func typePrices() {
        guard target != nil, !isReviewing else { return }
        clearReview()
        isManual = true
        review = CapturePriceReview(initial: startFuel ?? host.snapshot.selectedFuel)
    }

    /// Back to the station step without a photo; nothing was typed.
    func leaveReview() { clearReview() }

    #if os(iOS) && canImport(AVFoundation) && canImport(Vision)
    func accept(_ shot: BoardShot, for station: StationRecord) {
        guard shot.origin == host.snapshot.apiEnvironment.origin, shot.owner == identity.signedTransport.ownerScope() else { return }
        guard target?.id == station.id else { return requestStation() }
        stationProblem = nil
        var replacement: Evidence?
        if let grant = shot.grant {
            guard let owner = shot.owner, grant.admits(stationId: station.id, capturedAtMillis: shot.takenAt) else { return }
            replacement = Evidence(bytes: shot.bytes, capturedAt: shot.takenAt, grant: grant, owner: owner, origin: shot.origin)
        }
        let bytes = shot.bytes
        let proof = replacement
        let token = beginReading()
        Task {
            let image = await Task.detached(priority: .userInitiated) { BoardVision.decode(bytes) }.value
            guard token == generation else { return }
            guard proof == nil || AVCaptureDevice.authorizationStatus(for: .video) == .authorized else {
                fail(String(localized: "android.capture_permission_required"))
                return
            }
            show(image, evidence: proof)
        }
    }
    #endif

    #if canImport(Vision) && canImport(ImageIO)

    /// A gallery photo is read on this device only.
    func openLocal(_ load: @escaping () async -> CGImage?) {
        guard target != nil else { return requestStation() }
        guard recoveredDraft == nil else { return }
        let token = beginReading()
        Task {
            let image = await load()
            guard token == generation else { return }
            show(image, evidence: nil)
        }
    }

    private func beginReading() -> UUID {
        lookup?.cancel()
        lookup = nil
        generation = UUID()
        isReading = true
        readingFailed = false
        problem = nil
        stationProblem = nil
        return generation
    }

    private func fail(_ message: String) {
        isReading = false
        if isReviewing { problem = message } else { stationProblem = message }
    }

    /// The previous draft remains valid until a replacement photo has decoded.
    private func show(_ image: CGImage?, evidence replacement: Evidence?) {
        guard let image else {
            fail(String(localized: "android.capture_recognition_unavailable"))
            return
        }
        var kept: CapturePriceReview?
        if let recoveredDraft {
            guard let replacement, replacement.owner == recoveryOwner,
                  recoveredDraft.valid(at: IdentityCoordinator.nowMillis()) else {
                fail(String(localized: "capture.recover_body"))
                return
            }
            kept = review
        }
        clearReview()
        evidence = replacement
        photo = image
        if let kept { review = kept }
        read(image, movesBoard: true)
    }

    func readAgain() {
        guard let photo, isEditable else { return }
        read(photo, movesBoard: true)
    }

    /// A cut only changes the reading: the photo and its board stay as they are, and evidence is sent whole.
    func read(cut image: CGImage) {
        guard isEditable else { return }
        read(image, movesBoard: false)
    }

    private func read(_ image: CGImage, movesBoard: Bool) {
        generation = UUID()
        let token = generation
        isReading = true
        readingFailed = false
        problem = nil
        Task {
            let reading = await Task.detached(priority: .userInitiated) { BoardVision.recognize(image) }.value
            guard token == generation else { return }
            isReading = false
            if movesBoard { board = reading.board }
            review.read(reading.result)
            checkpoint()
        }
        Task {
            // The driver can type the prices when a reading takes too long; its late answer is dropped.
            try? await Task.sleep(for: .seconds(Self.readingSeconds))
            guard token == generation, isReading else { return }
            generation = UUID()
            isReading = false
            readingFailed = true
        }
    }
    #endif

    /// The typed prices stay; without its photo they are a report without evidence.
    func removePhoto() {
        guard isEditable, photo != nil else { return }
        let kept = review
        clearReview()
        isManual = true
        review = kept
    }

    func choose(_ kind: PriceConditionKind) {
        guard evidence == nil, kind != condition else { return }
        condition = kind
        review.confirmOrdinary(false)
        checkpoint()
    }

    private func clearReview() {
        if evidence != nil || recoveredDraft != nil { discardCheckpoint() }
        checkpointID = UUID()
        generation = UUID()
        recoveredDraft = nil
        recoveryOwner = nil
        evidence = nil
        evidenceExpired = false
        photo = nil
        board = nil
        isManual = false
        isReading = false
        readingFailed = false
        problem = nil
        condition = .standard
        review = CapturePriceReview()
    }

    // MARK: Expiry

    func expire() {
        let now = IdentityCoordinator.nowMillis()
        if let draft = recovery ?? recoveredDraft, !draft.valid(at: now) {
            changeStation()
            stationProblem = String(localized: "community.photo.grantInvalid")
        }
        guard let evidence, submitted.isEmpty, now >= evidence.deadline else { return }
        let kept = review
        clearReview()
        review = kept
        review.confirmOrdinary(false)
        evidenceExpired = true
    }

    /// The next moment `expire` has work, if any.
    var nextExpiry: Int64? { evidence?.deadline ?? (recovery ?? recoveredDraft)?.expires }

    // MARK: Send

    func send() {
        guard let target else { return requestStation() }
        guard canSend else { return }
        guard review.check(), let amounts = review.prices(condition: condition) else {
            problem = String(localized: "android.capture_fix_marked_price")
            IosHaptics.warning()
            return
        }
        if let evidence {
            guard evidence.origin == host.snapshot.apiEnvironment.origin, evidence.owner == identity.signedTransport.ownerScope(),
                  evidence.grant.admits(stationId: target.id, capturedAtMillis: evidence.capturedAt),
                  IdentityCoordinator.nowMillis() < evidence.grant.expiresAtMillis else {
                problem = String(localized: "community.photo.grantInvalid")
                return
            }
            guard identity.discardCapture(checkpointID) else {
                problem = String(localized: "capture.recover_unavailable")
                return
            }
        }
        switch host.submitPriceReview(
            station: target, amounts: amounts, condition: condition, evidencePhoto: evidence?.bytes,
            photoMime: PortablePhoto.wireMime, photoCapturedAtMillis: evidence?.capturedAt, photoGrant: evidence?.grant
        ) {
        case .success(let items):
            IosHaptics.success()
            problem = nil
            let ids = items.map(\.id)
            sentPrice = SentPrice(ids: ids, stationId: target.id, stationName: target.name, locationSent: evidence?.grant.locationSent == true)
            // Before the usual feedback could show.
            celebrate(ContributionOutcome.resolve(ids, in: identity.outboxItems))
            submitted = ids
            // The outbox keeps the only copy of the photo from here on.
            evidence = nil
        case .failure(let error):
            IosHaptics.warning()
            checkpoint()
            problem = error.localizedDescription
        }
    }

    // MARK: Recovery of an interrupted review

    private func lookForRecovery() {
        guard !hasLookedForRecovery else { return }
        hasLookedForRecovery = true
        guard let draft = identity.recoverCapture(),
              draft.matches(entry: target?.id, city: host.snapshot.selectedMunicipalityCode) else { return }
        recovery = draft
    }

    func discardRecovery() {
        if let recovery {
            stationProblem = identity.discardCapture(recovery.id)
                ? String(localized: "android.capture_cancelled") : String(localized: "capture.recover_unavailable")
        }
        recovery = nil
        appear()
    }

    func resume(_ station: StationRecord, from draft: CaptureRecovery) {
        guard identity.recoverCapture()?.id == draft.id,
              draft.matches(entry: station.id, city: host.snapshot.selectedMunicipalityCode),
              station.municipalityCode == draft.city, let recovered = draft.review else {
            recovery = nil
            stationProblem = String(localized: "community.photo.grantInvalid")
            return
        }
        hasStarted = true
        assist = .dismissed
        target = station
        checkpointID = draft.id
        recoveryOwner = identity.signedTransport.ownerScope()
        recoveredDraft = draft
        condition = draft.condition
        review = recovered
        recovery = nil
    }

    /// Only the station and the price fields are kept, for the life of the grant. A station across the city border has
    /// no recovery, because a draft is found again by the selected city.
    func checkpoint() {
        guard !isReading, submitted.isEmpty, let target, !host.isAuthWorking, host.hasAcceptedTerms,
              target.municipalityCode == host.snapshot.selectedMunicipalityCode else { return }
        let owner = identity.signedTransport.ownerScope()
        let captured: Int64
        let deadline: Int64
        if let evidence, evidence.owner == owner, evidence.origin == host.snapshot.apiEnvironment.origin {
            captured = evidence.capturedAt
            deadline = evidence.grant.expiresAtMillis
        } else if let recoveredDraft, let recoveryOwner, recoveryOwner == owner {
            captured = recoveredDraft.captured
            deadline = recoveredDraft.expires
        } else { return }
        guard let item = CaptureRecovery(
            id: checkpointID, stationId: target.id, city: target.municipalityCode, captured: captured,
            expires: deadline, review: review, condition: condition
        ) else {
            discardCheckpoint()
            return
        }
        let unavailable = String(localized: "capture.recover_unavailable")
        if !identity.saveCapture(item) {
            problem = unavailable
        } else if problem == unavailable {
            problem = nil
        }
    }

    private func discardCheckpoint() {
        if !identity.discardCapture(checkpointID) { problem = String(localized: "capture.recover_unavailable") }
    }
}
