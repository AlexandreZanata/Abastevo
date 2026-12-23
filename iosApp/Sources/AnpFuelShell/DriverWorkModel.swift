import AnpFuelCore
import Combine
import Foundation

/// The driver's shift and private numbers of the current owner. It lives with the app, so the shift
/// keeps its checkpoints while the driver uses other pages.
@MainActor
final class DriverWorkModel: ObservableObject {
    @Published private(set) var log = DriverWorkLog()
    @Published private(set) var isLoaded = false
    /// The saved numbers of this owner could not be read. `open()` tries again.
    @Published private(set) var loadFailed = false
    @Published private(set) var message: String?

    private weak var host: AppStateViewModel?
    private let store: DriverWorkStore
    private var scope: DriverGpsScope?
    private var checkpoints: Task<Void, Never>?

    init(host: AppStateViewModel, store: DriverWorkStore = DriverWorkStore()) {
        self.host = host
        self.store = store
    }

    var activeShift: DriverShiftRecord? { host?.driverVisibleShifts.first { $0.isActive } }

    func clock(of shift: DriverShiftRecord) -> DriverShiftClock? { log.clocks[shift.id] }

    // MARK: Loading

    /// Reads the owner's numbers. A shift found running after a restart of the app needs a review.
    func open() {
        guard let host else { return }
        let current = host.driverGpsScope
        if scope == current, isLoaded {
            if let shift = activeShift, clock(of: shift) == nil { recoverShift() } else { checkpoint() }
            return
        }
        stopCheckpoints()
        scope = current
        do {
            log = try store.load(scope: current)
            isLoaded = true
            loadFailed = false
        } catch {
            log = DriverWorkLog()
            isLoaded = false
            loadFailed = true
            message = DriverWorkText.message(.storage)
            return
        }
        recoverShift()
    }

    func clearMessage() { message = nil }

    /// Sign out, account deletion or a change of server: nothing of the previous owner stays in memory.
    func purge(previousOrigin: String?) {
        stopCheckpoints()
        do {
            if let previousOrigin {
                try store.purge(origin: previousOrigin)
            } else if let host {
                try store.purge(scope: host.driverGpsScope)
            }
        } catch {
            host?.bannerMessage = DriverWorkText.message(.storage)
        }
        log = DriverWorkLog()
        scope = nil
        isLoaded = false
        loadFailed = false
        message = nil
    }

    // MARK: Shift

    func start(vehicleId: String, odometer: String) -> Bool {
        guard let host, isCurrent else { return false }
        guard let km = Self.wholeKilometres(odometer) else { return refuse(.startOdometer) }
        guard activeShift == nil else { return refuse(.shiftActive) }
        if case .failure(let error) = host.startDriverShift(vehicleId: vehicleId, startOdometerKm: km) {
            message = error.message
            return false
        }
        guard let shift = activeShift else { return refuse(.storage) }
        let saved = change { $0.setClock(DriverShiftClock(startedAt: .now()), shiftId: shift.id) }
        if saved { startCheckpoints() }
        return saved
    }

    func pause() {
        apply(.pause)
        stopCheckpoints()
    }

    func resume() {
        apply(.resume)
        startCheckpoints()
    }

    /// Called every 30 s and when the app comes back to the front.
    func checkpoint() {
        guard isCurrent, let shift = activeShift, clock(of: shift)?.state == .running else { return }
        apply(.checkpoint)
        startCheckpoints()
    }

    func review(gap: DriverShiftClock.Gap, minutes: String) -> Bool {
        guard isCurrent, let shift = activeShift, let clock = clock(of: shift) else { return refuse(.gapMissing) }
        guard let worked = LedgerUnits.parseScaled(minutes, fractionDigits: 0, maximum: 1_000_000, allowZero: true) else {
            return refuse(.gapMinutes)
        }
        return change { log in
            let next = try clock.reviewing(gapId: gap.id, workedMinutes: worked, at: .now())
            log.setClock(next, shiftId: shift.id)
        }
    }

    func end(odometer: String, basis: DriverShiftDistanceBasis) -> Bool {
        guard let host, isCurrent, let shift = activeShift, let clock = clock(of: shift) else { return refuse(.shiftChanged) }
        var km: Int64?
        if basis == .odometer {
            guard let typed = Self.wholeKilometres(odometer) else { return refuse(.endOdometer) }
            guard typed >= shift.startOdometerKm else { return refuse(.endBeforeStart) }
            km = typed
        }
        let closed: DriverShiftClock
        do {
            closed = try clock.applying(.end, at: .now(), gapId: LedgerIds.newId())
        } catch {
            return refuse(error as? DriverWorkError ?? .shiftChanged)
        }
        guard closed.state == .closed else {
            _ = change { $0.setClock(closed, shiftId: shift.id) }
            return refuse(.gapsPending)
        }
        // The earnings are records of their own, so the shift keeps only its time and distance.
        let result = host.finishActiveDriverShift(
            shiftId: shift.id, endOdometerKm: km, grossCentavos: 0, fuelCentavos: 0,
            minutes: closed.activeMinutes, distanceBasis: basis
        )
        if case .failure(let error) = result {
            message = error.message
            return false
        }
        stopCheckpoints()
        return change { $0.setClock(nil, shiftId: shift.id) }
    }

    // MARK: Numbers

    /// Saves one change, or shows why it was refused and changes nothing.
    @discardableResult
    func change(keepsMessage: Bool = false, _ edit: (inout DriverWorkLog) throws -> Void) -> Bool {
        guard isCurrent, let scope else { return refuse(.storage) }
        var next = log
        do {
            try edit(&next)
            try store.save(next, scope: scope)
        } catch {
            return refuse(error as? DriverWorkError ?? .storage)
        }
        log = next
        if !keepsMessage { message = nil }
        return true
    }

    // MARK: Private

    private var isCurrent: Bool {
        guard let host, let scope else { return false }
        return isLoaded && !host.isAuthWorking && host.driverGpsScope == scope
    }

    private func refuse(_ error: DriverWorkError) -> Bool {
        message = DriverWorkText.message(error)
        return false
    }

    private func apply(_ action: DriverShiftClock.Action) {
        guard isCurrent, let shift = activeShift, let clock = clock(of: shift) else { return }
        change(keepsMessage: action == .checkpoint) { log in
            log.setClock(try clock.applying(action, at: .now(), gapId: LedgerIds.newId()), shiftId: shift.id)
        }
        // Distance is only measured while the shift runs.
        if !isRunning, let gps = host?.driverGPS, gps.isRunning { gps.stop() }
    }

    private func recoverShift() {
        guard let shift = activeShift else { return }
        if let clock = clock(of: shift) {
            if clock.state == .running { apply(.recover) }
        } else {
            let now = DriverClock.now()
            let started = LedgerTime.parse(shift.startedAtLabel) ?? now.utcMillis
            change { log in
                let clock = DriverShiftClock.recovering(startedAtMillis: started, now: now, gapId: LedgerIds.newId())
                log.setClock(clock, shiftId: shift.id)
            }
        }
    }

    private func startCheckpoints() {
        guard checkpoints == nil, let shift = activeShift, clock(of: shift)?.state == .running else { return }
        checkpoints = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(DriverShiftClock.checkpointSeconds))
                guard !Task.isCancelled, let self, self.isRunning else { break }
                self.apply(.checkpoint)
            }
            if !Task.isCancelled { self?.checkpoints = nil }
        }
    }

    private var isRunning: Bool { activeShift.flatMap { clock(of: $0) }?.state == .running }

    private func stopCheckpoints() {
        checkpoints?.cancel()
        checkpoints = nil
    }

    /// The panel shows whole kilometres, and the shift keeps them as they are.
    private static func wholeKilometres(_ text: String) -> Int64? {
        guard let metres = DriverWorkInput.metres(text), metres % 1_000 == 0 else { return nil }
        return metres / 1_000
    }
}
