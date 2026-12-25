import SwiftUI
import AnpFuelCore
#if os(iOS)
import UIKit
import BackgroundTasks
import UserNotifications
#endif

@MainActor
final class PersonalInboxModel: ObservableObject {
    struct Context: Equatable {
        let origin: String
        let owner: AccountDataExportScope?
        let offline: Bool

        @MainActor init?(_ host: AppStateViewModel) {
            guard !host.isAuthWorking else { return nil }
            origin = host.snapshot.apiEnvironment.origin
            owner = host.privateAccountScope
            guard owner != nil || host.currentAccountIdOrNil == nil else { return nil }
            offline = host.isOfflineSimulation
        }
    }

    private let store = PersonalInboxStore()
    private let radarStore = PriceRadarStore()
    private var generation = UUID()
    private var evaluating = false
    private var checkingRadars = false
    private var loadFailed = false
    private var state = PersonalInboxState()
    private var remote: [PersonalNotice] = []
    private var usedCursors: Set<String> = []
    private var unread = 0
    private var now: Int64 { Int64(Date().timeIntervalSince1970 * 1_000) }

    @Published private(set) var context: Context?
    @Published private(set) var rows: [PersonalNotice] = []
    @Published private(set) var busy = false
    /// The server is only being told what was read, so the list can go on being used.
    @Published private(set) var isMarking = false
    private var marking: Task<Void, Never>?
    @Published private(set) var stale = false
    @Published private(set) var storageError = false
    @Published private(set) var markFailed = false
    @Published private(set) var next: String?
    @Published private(set) var radars = PriceRadars()

    var hasUnread: Bool { unread > 0 || rows.contains { !$0.read } }

    func purge() {
        reset()
        store.purgePrivate()
        #if os(iOS)
        cleanDelivery()
        #endif
    }

    /// Signing out keeps the radars hidden on the device. Only erasing the account removes them.
    func eraseRadars(origin: String, account: String) {
        radarStore.erase(origin: origin, account: account)
    }

    private func reset() {
        generation = UUID()
        context = nil
        state = PersonalInboxState()
        radars = PriceRadars()
        remote = []
        next = nil
        usedCursors = []
        unread = 0
        rows = []
        busy = false
        stale = false
        storageError = false
        loadFailed = false
        markFailed = false
    }

    private func prepare(_ input: Context) {
        guard input != context || (loadFailed && !busy) else { return }
        reset()
        context = input
        do {
            state = try store.load(origin: input.origin, scope: input.owner, now: now)
            remote = state.cached
            unread = remote.filter { !$0.read }.count
            if let owner = input.owner {
                radars = try radarStore.load(origin: owner.origin, account: owner.accountId)
            }
        } catch {
            loadFailed = true
            storageError = true
        }
        stale = input.owner != nil
        display()
    }

    private func display() {
        rows = PersonalInboxState.merge(state.local + remote, now: now)
    }

    private func persist() {
        guard let context else { return }
        display()
        // A protected file may be inaccessible while locked. Do not replace it with an empty state.
        guard !loadFailed else { return }
        do {
            try store.save(state, origin: context.origin, scope: context.owner, now: now)
            storageError = false
        } catch {
            storageError = true
        }
    }

    /// Returns the deliveries it started, for a caller that must stay awake until they end.
    @discardableResult
    func record(
        on host: AppStateViewModel, update: (inout PersonalInboxState, Int64) -> Void
    ) -> [Task<Void, Never>] {
        guard let input = Context(host) else { return [] }
        prepare(input)
        let timestamp = now
        let known = Set(state.local.map(\.id))
        update(&state, timestamp)
        persist()
        var deliveries: [Task<Void, Never>] = []
        #if os(iOS)
        guard !storageError else { return [] }
        let token = generation
        for item in state.local where !known.contains(item.id) {
            deliveries.append(Task { [weak self, weak host] in
                guard let self, let host else { return }
                await self.postLocal(item, host: host, token: token)
            })
        }
        #endif
        return deliveries
    }

    private func current(_ host: AppStateViewModel, _ token: UUID) -> Bool {
        generation == token && context != nil && Context(host) == context && !Task.isCancelled
    }

    private func clearAccountPage() {
        state.cached = []
        remote = []
        next = nil
        unread = 0
        usedCursors = []
        stale = true
        persist()
    }

    func refresh(on host: AppStateViewModel, more: Bool = false) async {
        guard let input = Context(host) else { reset(); return }
        prepare(input)
        guard !busy else { return }
        display()
        if storageError && !loadFailed { persist() }
        guard let owner = input.owner, !input.offline, !more || next != nil else { return }
        let token = generation
        busy = true
        defer { if token == generation { busy = false } }
        do {
            var cursor = more ? next : nil
            let page: PersonalInboxPage
            do {
                page = try await host.communityGateway.personalInbox(scope: owner, before: cursor)
            } catch PersonalInboxError.expiredCursor {
                guard current(host, token) else { return }
                cursor = nil
                page = try await host.communityGateway.personalInbox(scope: owner, before: nil)
            }
            guard current(host, token) else { return }
            if let cursor {
                usedCursors.insert(cursor)
                remote = PersonalInboxState.merge(remote + page.items, now: now)
            } else {
                usedCursors = []
                remote = page.items
                state.cached = page.items
            }
            unread = page.unread
            next = page.next.flatMap { usedCursors.contains($0) ? nil : $0 }
            stale = page.next != nil && next == nil
            persist()
        } catch PersonalInboxError.authRequired {
            if current(host, token) { clearAccountPage() }
        } catch {
            if current(host, token) { stale = true }
        }
    }

    /// One request at a time, in the order of the taps. The model outlives the page that was left.
    func markInBackground(_ row: PersonalNotice, on host: AppStateViewModel) {
        let previous = marking
        marking = Task { [weak self] in
            await previous?.value
            await self?.mark(row, on: host)
        }
    }

    /// Nil covers every local and account item. Commit local reads independently of network failures.
    func mark(_ row: PersonalNotice?, on host: AppStateViewModel) async {
        guard !busy, let context, Context(host) == context, row?.read != true else { return }
        markFailed = false
        if row == nil || row?.local == true {
            let before = state
            state.markLocal(id: row?.id)
            persist()
            if storageError {
                state = before
                display()
                markFailed = true
            }
            if row != nil { return }
        }
        guard let owner = context.owner, row != nil || unread > 0 || remote.contains(where: { !$0.read }) else { return }
        guard !context.offline else { markFailed = true; return }
        let token = generation
        busy = true
        isMarking = true
        defer {
            isMarking = false
            if token == generation { busy = false }
        }
        do {
            try await host.communityGateway.markPersonalInbox(
                scope: owner, id: row?.id, operation: UUID().uuidString.lowercased()
            )
            guard current(host, token) else { return }
            for index in remote.indices where row == nil || remote[index].id == row?.id { remote[index].read = true }
            for index in state.cached.indices where row == nil || state.cached[index].id == row?.id {
                state.cached[index].read = true
            }
            unread = row == nil ? 0 : max(0, unread - 1)
            persist()
        } catch PersonalInboxError.authRequired {
            guard current(host, token) else { return }
            clearAccountPage()
            markFailed = true
        } catch {
            if current(host, token) { markFailed = true }
        }
    }
}

#if os(iOS)
extension PersonalInboxModel {
    nonisolated static let refreshIdentifier = "com.anpfuel.app.personal-inbox"

    func schedule(on host: AppStateViewModel) {
        guard host.hasAcceptedTerms, !host.isOfflineSimulation, let input = Context(host) else { return }
        prepare(input)
        guard needsRefresh(host, input) else { return }
        enqueueRefresh()
    }

    private func needsRefresh(_ host: AppStateViewModel, _ input: Context) -> Bool {
        input.owner != nil || settings.enabled || host.anpSurvey.automaticRefreshEnabled || host.weatherAlerts.isOn
    }

    private func enqueueRefresh() {
        let request = BGAppRefreshTaskRequest(identifier: Self.refreshIdentifier)
        request.earliestBeginDate = Date(timeIntervalSinceNow: 3 * 60 * 60)
        // The OS can decline the request. The foreground inbox remains available.
        try? BGTaskScheduler.shared.submit(request)
    }

    func runScheduledRefresh(on host: AppStateViewModel) async {
        guard host.hasAcceptedTerms, !host.isOfflineSimulation else { return }
        guard UIApplication.shared.isProtectedDataAvailable else { enqueueRefresh(); return }
        guard let input = Context(host) else { return }
        prepare(input)
        guard needsRefresh(host, input) else { return }
        enqueueRefresh()
        guard !busy, !ProcessInfo.processInfo.isLowPowerModeEnabled, batteryAllowsRefresh() else { return }
        // The system may end this run early, and a storm cannot wait for the survey.
        await host.weatherAlerts.check(on: host)
        await host.anpSurvey.checkAutomaticSurvey()
        guard !Task.isCancelled, context == input, Context(host) == input else { return }
        await remindIfWanted(on: host)
        await tellAccountNotices(on: host, input: input)
        // Several lookups for each city, so the radars come last: a run that ends early goes on in the next one.
        await checkRadars(on: host)
    }

    private func tellAccountNotices(on host: AppStateViewModel, input: Context) async {
        guard input.owner != nil, Context(host) == input, context == input,
              !busy, !loadFailed, state.reserveRefresh(now: now) else { return }
        persist()
        guard !storageError else { return }
        let token = generation
        await refresh(on: host)
        guard current(host, token), !stale, !storageError else { return }
        let groups = state.pendingBanners(state.cached, now: now)
        for group in groups {
            guard current(host, token), let item = group.first else { return }
            let unread = group.filter { pending in
                remote.contains { $0.id == pending.id && !$0.read }
            }
            guard !unread.isEmpty else { continue }
            let title: String
            if group.count > 1 {
                title = String(localized: "android.notifications_account_channel_name")
            } else {
                switch item.content {
                case .reply:
                    title = String(localized: "android.notifications_forum_reply_title")
                case .decision(_, _, let accepted):
                    title = accepted ? String(localized: "android.notifications_contribution_validated_title")
                                     : String(localized: "android.notifications_contribution_rejected_title")
                default:
                    continue
                }
            }
            let message = String(localized: "android.notifications_account_channel_description")
            guard await present(id: item.id, title: title, body: message, host: host, token: token),
                  current(host, token) else { return }
            state.covered(unread)
            persist()
        }
    }

    private func batteryAllowsRefresh() -> Bool {
        let device = UIDevice.current
        let previous = device.isBatteryMonitoringEnabled
        device.isBatteryMonitoringEnabled = true
        defer { device.isBatteryMonitoringEnabled = previous }
        return device.batteryState == .charging || device.batteryState == .full || device.batteryLevel > 0.2
    }

    private func postLocal(_ item: PersonalNotice, host: AppStateViewModel, token: UUID) async {
        guard !item.read, current(host, token), state.local.contains(where: { $0.id == item.id && !$0.read }) else { return }
        let title: String
        let message: String
        switch item.content {
        case .week(let week):
            title = String(localized: "android.notifications_new_week_title")
            message = String(localized: "android.notifications_new_week_body", defaultValue: "Prices for \(AnpWeekText.range(week)) are available.")
        case .city(let city, let drops):
            guard city == host.selectedMunicipality else { return }
            title = String(localized: "android.notifications_city_drop_title", defaultValue: "Fuel got cheaper in \(city.name), \(city.state.rawValue)")
            message = PersonalNoticeText.cityDrops(drops)
        case .weather(let alert, let city):
            guard host.weatherAlerts.reserveRing(alert) else { return }
            title = WeatherAlertText.title(alert)
            message = WeatherAlertText.body(alert, city: city)
        case .radar(let notice, let survey):
            title = PriceRadarText.title(notice)
            message = PriceRadarText.body(notice, survey)
        case .communityRadar(let notice):
            title = PriceRadarText.communityTitle(notice)
            message = PriceRadarText.communityBody(notice)
        default: return // Vehicles use the existing per-vehicle alert path.
        }
        _ = await present(id: item.id, title: title, body: message, host: host, token: token)
    }

    private func present(id: String, title: String, body: String, host: AppStateViewModel, token: UUID) async -> Bool {
        let center = UNUserNotificationCenter.current()
        let status = await center.notificationSettings().authorizationStatus
        guard status == .authorized || status == .provisional, current(host, token),
              rows.contains(where: { $0.id == id && !$0.read }) else { return false }
        AdvancedAlertNotificationPresenter.install(on: center)
        let content = UNMutableNotificationContent()
        content.title = title
        content.body = body
        let identifier = Self.deliveryIdentifier(id)
        let request = UNNotificationRequest(identifier: identifier, content: content, trigger: nil)
        do {
            try await center.add(request)
            guard current(host, token) else {
                center.removePendingNotificationRequests(withIdentifiers: [identifier])
                center.removeDeliveredNotifications(withIdentifiers: [identifier])
                return false
            }
            return true
        } catch { return false }
    }

    static func deliveryIdentifier(_ id: String) -> String {
        "personal-inbox." + IosDeviceProofSigner.sha256Hex(Data(id.utf8))
    }

    private func cleanDelivery() {
        BGTaskScheduler.shared.cancel(taskRequestWithIdentifier: Self.refreshIdentifier)
        let center = UNUserNotificationCenter.current()
        center.getPendingNotificationRequests { requests in
            UNUserNotificationCenter.current().removePendingNotificationRequests(withIdentifiers: requests.map(\.identifier).filter { $0.hasPrefix("personal-inbox.") })
        }
        center.getDeliveredNotifications { notices in
            UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: notices.map { $0.request.identifier }.filter { $0.hasPrefix("personal-inbox.") })
        }
    }
}
#endif

#if os(iOS)
extension PersonalInboxModel {
    typealias Settings = DriverReminders
    static let entitlement: Set<String> = ["alerts.advanced"]
    var settings: Settings { state.reminders ?? Settings() }

    func loadSettings(on host: AppStateViewModel) {
        if let input = Context(host) { prepare(input) }
    }

    private func change(_ edit: (inout Settings) -> Void) -> Bool {
        guard !loadFailed, context != nil else { return false }
        let prior = state.reminders
        var changed = settings
        edit(&changed)
        state.reminders = changed
        persist()
        if storageError { state.reminders = prior; return false }
        return true
    }

    private func authorized(request: Bool = false) async -> Bool {
        let center = UNUserNotificationCenter.current()
        var status = await center.notificationSettings().authorizationStatus
        if request && status == .notDetermined {
            guard (try? await center.requestAuthorization(options: [.alert])) == true else { return false }
            status = await center.notificationSettings().authorizationStatus
        }
        return status == .authorized || status == .provisional
    }

    private func identifier(_ key: String) -> String {
        let values = [context?.origin ?? "", context?.owner?.ownerScope ?? "guest", context?.owner?.sessionFamilyId ?? "", key]
        return "personal-inbox.driver." + IosDeviceProofSigner.sha256Hex(Data(values.joined(separator: "\u{0}").utf8))
    }

    private func retract(_ id: String) {
        let center = UNUserNotificationCenter.current()
        center.removePendingNotificationRequests(withIdentifiers: [id])
        center.removeDeliveredNotifications(withIdentifiers: [id])
    }

    func save(on host: AppStateViewModel, input: Context, monthly: Bool, mileage: Settings.Mileage?) async -> Bool {
        guard context == input, Context(host) == input, !loadFailed else { return false }
        let token = generation
        let before = settings
        if (monthly && !before.monthly) || (mileage != nil && mileage != before.mileage) {
            guard await authorized(request: true) else { return false }
        }
        guard current(host, token), before.monthly == settings.monthly, before.mileage == settings.mileage,
              change({ $0.monthly = monthly; $0.mileage = mileage }) else { return false }
        if !monthly { retract(identifier("month")) }
        if mileage == nil { retract(identifier("week")) }
        schedule(on: host)
        return true
    }

    private func saved(_ key: String, _ watch: Settings.Watch, on host: AppStateViewModel) -> Bool {
        host.visibleSavedMap.places.contains { $0.id == key && $0.stationId == watch.station }
    }

    func forgetMissing(on host: AppStateViewModel) {
        guard let input = Context(host), input.owner != nil else { return }
        prepare(input)
        let removed = settings.watches.filter { !saved($0.key, $0.value, on: host) }.keys
        guard !removed.isEmpty else { return }
        _ = change { options in
            for key in removed { options.watches.removeValue(forKey: key) }
        }
        for key in removed { retract(identifier(key)) }
    }

    func setWatch(on host: AppStateViewModel, input: Context, key: String, watch: Settings.Watch?) async -> Bool {
        guard context == input, Context(host) == input, let owner = input.owner, !loadFailed else { return false }
        let token = generation
        let before = settings.watches[key]
        guard var watch else {
            guard change({ $0.watches.removeValue(forKey: key) }) else { return false }
            retract(identifier(key))
            return true
        }
        guard CommunityWire.isUuid(watch.station), host.accountDataExportScope == owner, saved(key, watch, on: host),
              await authorized(request: true), current(host, token),
              let proof = await host.premiumStore.verifiedAccess(Self.entitlement, for: owner),
              await authorized(), current(host, token), host.accountDataExportScope == owner,
              host.premiumStore.status == proof, proof.permits(Self.entitlement, at: now),
              saved(key, watch, on: host), settings.watches[key] == before else { return false }
        watch.seen = before?.seen
        guard change({ $0.watches[key] = watch; $0.lastLookupMillis = nil }) else { return false }
        retract(identifier(key))
        schedule(on: host)
        return true
    }

    func openReminder(_ id: String, on host: AppStateViewModel) -> PublicWebLinks.Destination? {
        guard let input = Context(host) else { return nil }
        prepare(input)
        if !id.hasPrefix("personal-inbox.driver.") {
            host.activeSheet = .personalInbox
        } else if id == identifier("month"), settings.monthly {
            host.activeSheet = .vehiclesLedger
        } else if id == identifier("week"), settings.mileage != nil {
            host.activeSheet = .personalInbox
        } else if input.owner != nil, let pair = settings.watches.first(where: { identifier($0.key) == id }),
                  saved(pair.key, pair.value, on: host), CommunityWire.isUuid(pair.value.station) {
            return .station(pair.value.station)
        }
        return nil
    }

    private func deliver(_ key: String, title: String, message: String, host: AppStateViewModel, token: UUID,
                         check: () -> Bool, sent: (inout Settings) -> Void) async {
        guard await authorized(), current(host, token), !storageError, check() else { return }
        let id = identifier(key)
        let center = UNUserNotificationCenter.current()
        AdvancedAlertNotificationPresenter.install(on: center)
        let content = UNMutableNotificationContent()
        content.title = title
        content.body = message
        do {
            try await center.add(UNNotificationRequest(identifier: id, content: content, trigger: nil))
            guard current(host, token), check(), change(sent) else { retract(id); return }
        } catch { return }
    }

    func evaluateReminders(on host: AppStateViewModel) async {
        await remindIfWanted(on: host)
        // The inbox needs no permission, so the radars do not wait for one.
        await checkRadars(on: host)
    }

    private func remindIfWanted(on host: AppStateViewModel) async {
        guard host.hasAcceptedTerms, UIApplication.shared.isProtectedDataAvailable, let input = Context(host) else { return }
        prepare(input)
        guard !loadFailed, settings.enabled, !evaluating else { return }
        await remind(on: host, input: input)
    }

    private func remind(on host: AppStateViewModel, input: Context) async {
        evaluating = true
        defer { evaluating = false }
        let token = generation
        guard await authorized(), current(host, token) else { return }
        let title = String(localized: "android.reminder_title")
        let zone = TimeZone.current
        if let month = settings.dueMonth(at: Date(), zone: zone) {
            let cars = host.snapshot.vehicles
            let records = host.snapshot.ledgerEntries
            let purchases = await Task.detached(priority: .utility) {
                cars.contains {
                    let report = try? LedgerIndicators.monthly(vehicle: $0, records: records, year: month.year,
                                                               month: month.month, timezone: zone.identifier)
                    return (report?.purchaseCentavos ?? 0) > 0
                }
            }.value
            guard current(host, token) else { return }
            if purchases {
                await deliver("month", title: title, message: String(localized: "android.reminder_expense"),
                              host: host, token: token, check: {
                    TimeZone.current == zone && host.snapshot.vehicles == cars && host.snapshot.ledgerEntries == records &&
                    settings.dueMonth(at: Date(), zone: zone)?.id == month.id
                }, sent: { $0.monthSent = month.id })
            }
        }
        guard current(host, token) else { return }
        if settings.mileage != nil, let city = host.selectedMunicipality,
           let week = host.anpSurvey.latestDownloadedWeek {
            let store = host.anpSurvey.service.store
            let samples = await Task.detached(priority: .utility) {
                AnpOfficialRules.cityAverages(store.averages(weekId: week.id) ?? [], city: city)
                    .map { Settings.Sample($0.product, $0.stationCount, $0.averageMilli) }
            }.value
            guard current(host, token) else { return }
            await deliver("week", title: title, message: String(localized: "android.reminder_winner"),
                          host: host, token: token, check: {
                guard host.selectedMunicipality == city, host.anpSurvey.latestDownloadedWeek == week,
                      let age = AnpCalendar.daysBetween(week.endIso, AnpCalendar.localTodayIso()) else { return false }
                return settings.shouldCompare(end: week.endIso, daysAgo: age, samples: samples)
            }, sent: { $0.weekSent = week.endIso })
        }
        guard current(host, token), let owner = input.owner, !input.offline, !settings.watches.isEmpty,
              !ProcessInfo.processInfo.isLowPowerModeEnabled else { return }
        if let last = settings.lastLookupMillis, last <= now, last > now - 10_800_000 { return }
        let watches = settings.watches.filter { saved($0.key, $0.value, on: host) }
        guard !watches.isEmpty, let client = try? host.socialReadClient(),
              let access = await host.premiumStore.verifiedAccess(Self.entitlement, for: owner),
              current(host, token), change({ $0.lastLookupMillis = now }) else { return }
        for (key, watch) in watches {
            guard current(host, token), host.accountDataExportScope == owner, access.permits(Self.entitlement, at: now) else { return }
            guard settings.watches[key] == watch, saved(key, watch, on: host),
                  let prices = try? await client.fetchStationDossierPrices(stationId: watch.station),
                  let row = prices.community[watch.product], let observation = row.representativeObservationId else { continue }
            func valid() -> Bool {
                current(host, token) && host.accountDataExportScope == owner &&
                    settings.watches[key] == watch && saved(key, watch, on: host) &&
                    watch.matches(amount: row.amountMilliBrl, isFresh: row.freshness == "FRESH" && row.availability == .available,
                                  received: row.receivedDate, expiry: row.expiryDate, observation: observation, at: Date())
            }
            guard valid(), let proof = await host.premiumStore.verifiedAccess(Self.entitlement, for: owner),
                  current(host, token) else { continue }
            let heading = String(format: String(localized: "android.watch_found"), watch.product.localizedName)
            await deliver(key, title: heading, message: String(localized: "android.watch_check"),
                          host: host, token: token, check: {
                valid() && host.premiumStore.status == proof && proof.permits(Self.entitlement, at: now)
            }, sent: { $0.watches[key]?.seen = observation })
        }
    }
}
#endif

#if os(iOS)
/// The city price radar (B-BR-NOTIF-11).
extension PersonalInboxModel {
    private typealias RadarRun = (owner: AccountDataExportScope, token: UUID, client: AbastevoHttpClient)

    func saveRadar(on host: AppStateViewModel, input: Context, radar: PriceRadar, replacing edited: String?) async -> Bool {
        guard context == input, Context(host) == input, let owner = input.owner, !loadFailed else { return false }
        let before = radars.list
        guard await holdsPremium(host, owner, generation), radars.list == before else { return false }
        var saved = false
        guard changeRadars({ saved = $0.save(radar, replacing: edited) }), saved else { return false }
        schedule(on: host)
        return true
    }

    /// Never asks for Premium, a connection or a permission.
    func removeRadar(on host: AppStateViewModel, input: Context, id: String) -> Bool {
        guard context == input, Context(host) == input else { return false }
        return changeRadars { $0.remove(id: id) }
    }

    private func changeRadars(_ edit: (inout PriceRadars) -> Void) -> Bool {
        guard !loadFailed, let owner = context?.owner else { return false }
        var changed = radars
        edit(&changed)
        do {
            try radarStore.save(changed, origin: owner.origin, account: owner.accountId)
            radars = changed
            storageError = false
            return true
        } catch {
            storageError = true
            return false
        }
    }

    /// Each city every 3 hours, and as soon as one of its radars is saved.
    func checkRadars(on host: AppStateViewModel) async {
        guard !checkingRadars else { return }
        checkingRadars = true
        defer { checkingRadars = false }
        // A radar saved during a check is due again when it ends.
        while await checkDueRadars(on: host) {}
    }

    /// False when nothing was due or the check stopped.
    private func checkDueRadars(on host: AppStateViewModel) async -> Bool {
        guard host.hasAcceptedTerms, UIApplication.shared.isProtectedDataAvailable, let input = Context(host),
              let owner = input.owner, !input.offline, !ProcessInfo.processInfo.isLowPowerModeEnabled else { return false }
        prepare(input)
        let cities = loadFailed ? [] : radars.due(now: now)
        guard !cities.isEmpty, let client = try? host.socialReadClient() else { return false }
        let run = (owner: owner, token: generation, client: client)
        guard await holdsPremium(host, run.owner, run.token) else { return false }
        for city in cities {
            let asked = radars.of(city)
            let survey = await tellSurvey(of: city, on: host, run)
            let community = await tellCommunityPrices(of: city, on: host, run)
            guard current(host, run.token) else { return false }
            // A radar saved in the meantime is still to be checked.
            guard radars.of(city) == asked else { continue }
            guard changeRadars({ $0.checked(city, complete: survey && community, now: now) }) else { return false }
        }
        return true
    }

    /// Asks the server again each time: the subscription or the account may have changed.
    private func holdsPremium(_ host: AppStateViewModel, _ owner: AccountDataExportScope, _ token: UUID) async -> Bool {
        guard current(host, token), host.accountDataExportScope == owner,
              let proof = await host.premiumStore.verifiedAccess(Self.entitlement, for: owner),
              current(host, token), host.accountDataExportScope == owner, host.premiumStore.status == proof else { return false }
        return proof.permits(Self.entitlement, at: now)
    }

    /// The two sources answer false when a reading failed.
    private func tellSurvey(of city: Municipality, on host: AppStateViewModel, _ run: RadarRun) async -> Bool {
        let asked = radars.of(city)
        var surveys: [FuelProduct: RadarSurvey] = [:]
        for radar in asked {
            // One notice speaks for every fuel of the city, so a fuel that did not load leaves all of them for the next check.
            guard current(host, run.token),
                  let survey = try? await run.client.latestSurvey(of: radar.fuel, in: city) else { return false }
            surveys[radar.fuel] = survey
        }
        // A new survey may be published between two answers.
        guard Set(surveys.values.map(\.week.endIso)).count <= 1 else { return false }
        guard current(host, run.token),
              let found = radars.official(in: city, surveys: surveys, today: AnpCalendar.localTodayIso()) else { return true }
        guard await holdsPremium(host, run.owner, run.token) else { return false }
        guard radars.of(city) == asked else { return true }
        await tell(host, { state, now in state.recordRadar(found.notice, survey: found.week, now: now) }) { radars, _ in
            radars.told(found.week, in: city)
        }
        return !storageError
    }

    private func tellCommunityPrices(of city: Municipality, on host: AppStateViewModel, _ run: RadarRun) async -> Bool {
        let asked = radars.of(city)
        var prices: [FuelProduct: [CachedCommunityItem]] = [:]
        for radar in asked {
            guard current(host, run.token) else { return false }
            // Each report stands alone, so a fuel that did not load does not hold the others.
            prices[radar.fuel] = try? await run.client.fetchCommunityFeedItems(
                state: city.state, municipalityCode: city.ibgeCode, fuel: radar.fuel, sort: .cheapest
            )
        }
        let complete = prices.count == asked.count
        guard current(host, run.token), let found = radars.community(in: city, prices: prices, now: now) else { return complete }
        guard await holdsPremium(host, run.owner, run.token) else { return false }
        guard radars.of(city) == asked else { return complete }
        await tell(host, { state, now in state.recordCommunityRadar(found.notice, now: now) }) { radars, now in
            radars.told(found.told, now: now)
        }
        return complete && !storageError
    }

    /// Keeps the notice, then remembers it, and only then lets it ring: a check that stops here never rings again for a survey.
    private func tell(
        _ host: AppStateViewModel, _ add: (inout PersonalInboxState, Int64) -> Void, remember: (inout PriceRadars, Int64) -> Void
    ) async {
        let before = state
        let deliveries = record(on: host, update: add)
        // Not kept, so the next check adds it again and it still rings.
        guard !storageError else {
            state = before
            display()
            return
        }
        let time = now
        _ = changeRadars { remember(&$0, time) }
        for delivery in deliveries { await delivery.value }
    }
}
#endif
