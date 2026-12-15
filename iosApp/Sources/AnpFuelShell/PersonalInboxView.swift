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
    private var generation = UUID()
    private var loadFailed = false
    private var state = PersonalInboxState()
    private var remote: [PersonalNotice] = []
    private var usedCursors: Set<String> = []
    private var unread = 0
    private var now: Int64 { Int64(Date().timeIntervalSince1970 * 1_000) }

    @Published private(set) var context: Context?
    @Published private(set) var rows: [PersonalNotice] = []
    @Published private(set) var busy = false
    @Published private(set) var stale = false
    @Published private(set) var storageError = false
    @Published private(set) var markFailed = false
    @Published private(set) var next: String?

    var hasUnread: Bool { unread > 0 || rows.contains { !$0.read } }

    func purge() {
        reset()
        store.purgePrivate()
        #if os(iOS)
        cleanDelivery()
        #endif
    }

    private func reset() {
        generation = UUID()
        context = nil
        state = PersonalInboxState()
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

    func record(on host: AppStateViewModel, update: (inout PersonalInboxState, Int64) -> Void) {
        guard let input = Context(host) else { return }
        prepare(input)
        let timestamp = now
        let known = Set(state.local.map(\.id))
        update(&state, timestamp)
        persist()
        #if os(iOS)
        guard !storageError else { return }
        let token = generation
        for item in state.local where !known.contains(item.id) {
            Task { [weak self, weak host] in
                guard let self, let host else { return }
                await self.postLocal(item, host: host, token: token)
            }
        }
        #endif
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
        defer { if token == generation { busy = false } }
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
        guard host.hasAcceptedTerms, !host.isOfflineSimulation, host.currentAccountIdOrNil != nil else { return }
        enqueueRefresh()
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
        guard host.currentAccountIdOrNil != nil else { return }
        enqueueRefresh()
        guard !busy, !ProcessInfo.processInfo.isLowPowerModeEnabled, batteryAllowsRefresh(),
              let input = Context(host), input.owner != nil else { return }
        prepare(input)
        guard !loadFailed, state.reserveRefresh(now: now) else { return }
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
            message = drops.map { $0.fuel.localizedName }.joined(separator: " · ")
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
        let identifier = "personal-inbox." + IosDeviceProofSigner.sha256Hex(Data(id.utf8))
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

    private func cleanDelivery() {
        BGTaskScheduler.shared.cancel(taskRequestWithIdentifier: Self.refreshIdentifier)
        let center = UNUserNotificationCenter.current()
        center.getPendingNotificationRequests { requests in
            center.removePendingNotificationRequests(withIdentifiers: requests.map(\.identifier).filter { $0.hasPrefix("personal-inbox.") })
        }
        center.getDeliveredNotifications { notices in
            center.removeDeliveredNotifications(withIdentifiers: notices.map { $0.request.identifier }.filter { $0.hasPrefix("personal-inbox.") })
        }
    }
}
#endif

@MainActor
struct PersonalInboxView: View {
    @ObservedObject var host: AppStateViewModel
    @ObservedObject var model: PersonalInboxModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @State private var topic: ForumPublicPost?
    @State private var weekly: PersonalNotice?
    @State private var targetFailed = false
    @State private var opening = false
    @State private var openTask: Task<Void, Never>?

    private var input: PersonalInboxModel.Context? { PersonalInboxModel.Context(host) }

    var body: some View {
        NavigationStack {
            CardPage {
                if let input, input == model.context {
                    if model.stale && !model.busy {
                        NoticeRow(
                            text: String(localized: "android.notifications_not_refreshed"),
                            actionLabel: String(localized: "android.action_retry")
                        ) { Task { await model.refresh(on: host) } }
                    }
                    if model.storageError {
                        Text(String(localized: "inbox.storage_error"))
                        if !model.stale {
                            Button(String(localized: "android.action_retry")) { Task { await model.refresh(on: host) } }
                        }
                    }
                    if model.markFailed {
                        Text(String(localized: "android.notifications_mark_failed"))
                            .font(.bodySmall)
                            .foregroundStyle(AbastevoTheme.errorRed)
                    }
                    if targetFailed { Text(String(localized: "android.forum_unavailable_hint")) }
                    if model.busy || opening { ProgressView().frame(maxWidth: .infinity) }
                    if model.rows.isEmpty && !model.busy && !model.stale {
                        EmptyStateCard(
                            icon: "notifications_active_outlined", message: String(localized: "android.notifications_empty_title"),
                            hint: String(localized: "android.notifications_empty_hint"),
                            actionLabel: String(localized: "android.notifications_settings"), action: openSystemSettings
                        )
                    }
                    ForEach(model.rows) { row in
                        Button {
                            openTask = Task { await open(row, scope: input) }
                        } label: {
                            PersonalInboxRow(item: row)
                        }
                        .buttonStyle(.plain)
                        .disabled(model.busy || opening)
                    }
                    if model.next != nil {
                        Button(String(localized: "android.feed_load_more")) {
                            Task { await model.refresh(on: host, more: true) }
                        }.disabled(model.busy || opening)
                    }
                    if input.owner == nil {
                        NoticeRow(
                            text: String(localized: "android.notifications_sign_in_hint"),
                            actionLabel: String(localized: "android.notifications_sign_in_action")
                        ) { host.activeSheet = .auth }
                    }
                } else if input == nil && !host.isAuthWorking {
                    Button(String(localized: "android.notifications_sign_in_action")) { host.activeSheet = .auth }
                } else {
                    ProgressView().frame(maxWidth: .infinity)
                }
            }
            .privacySensitive()
            .rootPageTitle(String(localized: "android.notifications_screen_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
                ToolbarItemGroup(placement: .primaryAction) {
                    if model.hasUnread, input != nil, input == model.context {
                        Button { Task { await model.mark(nil, on: host) } } label: { AbIcon("check") }
                            .disabled(model.busy || opening)
                            .accessibilityLabel(String(localized: "android.notifications_mark_all_read"))
                    }
                    Button { host.activeSheet = .settings } label: { AbIcon("settings_outlined") }
                        .accessibilityLabel(String(localized: "android.nav_settings"))
                }
            }
            .refreshable { await model.refresh(on: host) }
            .sheet(item: $weekly) { WeeklyNoticeSheet(host: host, notice: $0) }
            .task(id: input) {
                openTask?.cancel()
                topic = nil
                weekly = nil
                targetFailed = false
                await model.refresh(on: host)
            }
            .navigationDestination(isPresented: Binding(
                get: { topic != nil && input != nil && input == model.context },
                set: { if !$0 { topic = nil } }
            )) {
                if let topic, input != nil, input == model.context {
                    ForumPostDetailView(viewModel: host, post: topic)
                }
            }
        }
        .onDisappear { openTask?.cancel() }
    }

    private func openSystemSettings() {
        #if os(iOS)
        if let url = URL(string: UIApplication.openNotificationSettingsURLString) { openURL(url) }
        #endif
    }

    private func open(_ row: PersonalNotice, scope: PersonalInboxModel.Context) async {
        guard !opening, input == scope, model.context == scope else { return }
        opening = true
        targetFailed = false
        defer { opening = false }
        await model.mark(row, on: host)
        guard !Task.isCancelled, input == scope, model.context == scope,
              model.rows.contains(where: { $0.id == row.id }) else { return }
        switch row.content {
        case .reply(let id, _, _):
            do {
                let post = try await host.socialReadClient().personalReplyTopic(id: id)
                guard !Task.isCancelled, input == scope, model.context == scope else { return }
                guard !host.communitySafety.isLocallyHidden(ForumDiscussionModel.postReference(id)) else {
                    targetFailed = true
                    return
                }
                topic = post
            } catch {
                if !Task.isCancelled && input == scope { targetFailed = true }
            }
        case .decision:
            host.activeSheet = .myContributions
        case .city, .week:
            weekly = row
        case .vehicle:
            host.selectTab(.explore)
            host.activeSheet = nil
        }
    }
}

private struct PersonalInboxRow: View {
    let item: PersonalNotice
    @Environment(\.colorScheme) private var colorScheme

    private func money(_ amount: Int64) -> String {
        AnpPriceRounding.formatBrl(milli: amount, locale: .current)
    }

    private var text: (icon: String, title: String, detail: String) {
        switch item.content {
        case .reply(_, let title, let author):
            let detail = author.isEmpty
                ? String(localized: "android.notifications_forum_reply_body_anonymous", defaultValue: "Someone replied to “\(title)”")
                : String(localized: "android.notifications_forum_reply_body", defaultValue: "\(author) replied to “\(title)”")
            return ("forum_outlined", String(localized: "android.notifications_forum_reply_title"), detail)
        case .decision(let station, let fuel, let accepted):
            let name = [fuel?.localizedName, station].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
            if accepted {
                return ("check_circle", String(localized: "android.notifications_contribution_validated_title"),
                        String(localized: "android.notifications_contribution_validated_body", defaultValue: "\(name) is now confirmed by the community."))
            }
            return ("error_outline", String(localized: "android.notifications_contribution_rejected_title"),
                    String(localized: "android.notifications_contribution_rejected_body", defaultValue: "\(name). Check My contributions for the reason."))
        case .city(let city, let drops):
            let detail = drops.map { drop in
                String(localized: "android.notifications_city_drop_fuel", defaultValue: "\(drop.fuel.localizedName) \(money(drop.price)) (−\(money(drop.difference)))")
            }.joined(separator: " · ")
            return ("trending_down",
                    String(localized: "android.notifications_city_drop_title", defaultValue: "Fuel got cheaper in \(city.name), \(city.state.rawValue)"),
                    detail)
        case .week(let week):
            return ("calendar_month_outlined", String(localized: "android.notifications_new_week_title"),
                    String(localized: "android.notifications_new_week_body", defaultValue: "Prices for \(AnpWeekText.range(week)) are available."))
        case .vehicle(let name, let price):
            return ("trending_down", String(localized: "android.notifications_vehicle_drop_title"),
                    String(localized: "android.notifications_vehicle_drop_body", defaultValue: "\(name) is now \(money(price))"))
        }
    }

    var body: some View {
        let label = text
        RowsCard {
            HStack(alignment: .top, spacing: 12) {
                AbIcon(label.icon, size: 20)
                    .foregroundStyle(item.read ? AbastevoTheme.primary(colorScheme) : AbastevoTheme.onPrimary(colorScheme))
                    .padding(10)
                    .background(item.read ? .clear : AbastevoTheme.primary(colorScheme), in: Circle())
                    .overlay { if item.read { Circle().strokeBorder(AbastevoTheme.divider(colorScheme)) } }
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 8) {
                        Text(label.title).font(.titleSmall).fontWeight(item.read ? .semibold : .bold).lineLimit(2)
                        if !item.read {
                            Circle().fill(AbastevoTheme.accent(colorScheme)).frame(width: 8, height: 8)
                                .accessibilityLabel(String(localized: "android.notifications_unread"))
                        }
                    }
                    Text(label.detail).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(colorScheme)).lineLimit(3)
                    Text(Date(timeIntervalSince1970: Double(item.created) / 1_000), style: .relative)
                        .font(.labelMedium)
                        .foregroundStyle(AbastevoTheme.muted(colorScheme))
                }
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(16)
        }
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}
