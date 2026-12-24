import AnpFuelCore
import SwiftUI

/// Account notices and local alerts in one list, newest first (Android `NotificationsScreen`, B-BR-NOTIF-01).
@MainActor
struct PersonalInboxView: View {
    @ObservedObject var host: AppStateViewModel
    @ObservedObject var model: PersonalInboxModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var phase
    @Environment(\.openURL) private var openURL
    @State private var topic: ForumPublicPost?
    @State private var weekly: PersonalNotice?
    @State private var chosenStation: NoticeStation?
    @State private var station: NoticeStation?
    /// What was typed in the editor of a radar, while Premium is open over this page.
    @State private var radarDraft: RadarDraft?
    @State private var targetFailed = false
    @State private var opening = false
    @State private var openTask: Task<Void, Never>?
    @State private var access: NotificationAccess?

    private var input: PersonalInboxModel.Context? { PersonalInboxModel.Context(host) }
    private var isLoading: Bool { model.rows.isEmpty && model.busy }

    var body: some View {
        NavigationStack {
            CardPage(spacing: 10) {
                if let input, input == model.context {
                    notes
                    if !isLoading { alerts(input) }
                    list(input)
                    footer(input)
                } else if input == nil && !host.isAuthWorking {
                    signIn
                } else {
                    NoticeRowSkeletons()
                }
            }
            .privacySensitive()
            .rootPageTitle(String(localized: "android.notifications_screen_title"))
            .toolbar { actions }
            .refreshable { await model.refresh(on: host) }
            // The reply needs its topic first. The bar stays in sight wherever the list was tapped.
            .overlay(alignment: .top) { if opening { DownloadBar(fraction: nil) } }
            .sheet(item: $weekly, onDismiss: showStation) { notice in
                WeeklyNoticeSheet(host: host, notice: notice) { station in
                    chosenStation = station
                    weekly = nil
                }
            }
            .pageCover(item: $station) { StationDetailSheetView(viewModel: host, station: $0.station, fuel: $0.fuel) }
            .onChange(of: host.currentAccountIdOrNil) { old, new in
                if !AccountChange.keepsWork(from: old, to: new) { radarDraft = nil }
            }
            .task(id: input) {
                openTask?.cancel()
                topic = nil
                weekly = nil
                chosenStation = nil
                targetFailed = false
                await model.refresh(on: host)
            }
            .task(id: phase) {
                if phase == .active { access = await NotificationAccess.current() }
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

    @ToolbarContentBuilder
    private var actions: some ToolbarContent {
        ToolbarItem(placement: .cancellationAction) {
            PageBackButton { dismiss() }
        }
        ToolbarItemGroup(placement: .primaryAction) {
            if model.hasUnread, input != nil, input == model.context {
                Button { Task { await model.mark(nil, on: host) } } label: { AbIcon("done_all") }
                    .disabled(model.busy || opening)
                    .accessibilityLabel(String(localized: "android.notifications_mark_all_read"))
            }
            Button { host.activeSheet = .settings } label: { AbIcon("settings_outlined") }
                .accessibilityLabel(String(localized: "android.settings_title"))
        }
    }

    @ViewBuilder
    private var notes: some View {
        if model.stale && !model.busy {
            NoticeRow(
                text: String(localized: "android.notifications_not_refreshed"),
                actionLabel: String(localized: "android.action_retry")
            ) { Task { await model.refresh(on: host) } }
        }
        if model.storageError {
            NoticeRow(
                text: String(localized: "inbox.storage_error"), actionLabel: String(localized: "android.action_retry")
            ) { Task { await model.refresh(on: host) } }
        }
        if model.markFailed { failure(String(localized: "android.notifications_mark_failed")) }
        if targetFailed { failure(String(localized: "android.forum_unavailable_hint")) }
    }

    private func failure(_ text: String) -> some View {
        Text(text).font(.bodySmall).foregroundStyle(AbastevoTheme.errorRed)
    }

    @ViewBuilder
    private func alerts(_ input: PersonalInboxModel.Context) -> some View {
        #if os(iOS)
        PriceRadarCard(host: host, model: model, input: input, draft: $radarDraft)
            .id(input.owner?.sessionFamilyId ?? "guest")
        #endif
        WeatherAlertCard(host: host)
        #if os(iOS)
        ReminderControls(host: host, model: model, input: input)
            .id(input.owner?.sessionFamilyId ?? "guest")
        #endif
    }

    @ViewBuilder
    private func list(_ input: PersonalInboxModel.Context) -> some View {
        if isLoading {
            NoticeRowSkeletons()
        } else if model.rows.isEmpty && access == .ready && !model.stale {
            EmptyStateCard(
                icon: "notifications_active_outlined", message: String(localized: "android.weekly_alert_ready"),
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
            .disabled((model.busy && !model.isMarking) || opening)
        }
        if model.next != nil {
            Button(String(localized: "android.feed_load_more")) {
                Task { await model.refresh(on: host, more: true) }
            }
            .disabled(model.busy || opening)
        }
    }

    @ViewBuilder
    private func footer(_ input: PersonalInboxModel.Context) -> some View {
        if !isLoading, let access, access != .ready {
            WeeklyAlertCard(access: Binding(get: { access }, set: { self.access = $0 }))
        }
        if !isLoading && input.owner == nil { signIn }
    }

    private var signIn: some View {
        NoticeRow(
            text: String(localized: "android.notifications_sign_in_hint"),
            actionLabel: String(localized: "android.notifications_sign_in_action")
        ) { host.activeSheet = .auth }
    }

    /// The page of the station waits for the notice to leave.
    private func showStation() {
        station = chosenStation
        chosenStation = nil
    }

    private func openSystemSettings() { openURL.notificationSettings() }

    /// Opens at once; the server hears that it was read in the background, even after this page closes.
    private func open(_ row: PersonalNotice, scope: PersonalInboxModel.Context) async {
        guard !opening, input == scope, model.context == scope, model.rows.contains(where: { $0.id == row.id }) else { return }
        targetFailed = false
        model.markInBackground(row, on: host)
        switch row.content {
        case .reply(let id, _, _):
            opening = true
            defer { opening = false }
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
        case .city, .week, .weather, .radar, .communityRadar:
            weekly = row
        case .vehicle:
            host.selectTab(.explore)
            host.openPages.closeAll()
        }
    }
}

/// Asks for the notices on the phone. The list itself needs no permission (Android `WeeklyAlertCard`).
private struct WeeklyAlertCard: View {
    @Environment(\.colorScheme) private var scheme
    @Binding var access: NotificationAccess

    var body: some View {
        RowsCard {
            VStack(alignment: .leading, spacing: 14) {
                HStack(spacing: 12) {
                    IconBadge(icon: access == .request ? "trending_down" : "notifications_none_outlined")
                    Text(String(localized: "android.weekly_alert_title"))
                        .font(.titleMediumBold)
                        .accessibilityAddTraits(.isHeader)
                }
                Text(access == .request ? String(localized: "android.weekly_alert_intro") : String(localized: "notifications.blocked"))
                    .font(.bodyMedium)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                NotificationAccessButton(access: $access)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(20)
        }
    }
}

/// One wording for the list and for the system notification (Android `NotificationTextFormatter`).
enum PersonalNoticeText {
    static func money(_ amount: Int64) -> String {
        AnpPriceRounding.formatBrl(milli: amount, locale: .current)
    }

    /// The price of a litre, a cubic metre or a cylinder.
    static func unitPrice(_ amount: Int64, _ fuel: FuelProduct) -> String { unitPrice(money(amount), fuel) }

    static func unitPrice(_ money: String, _ fuel: FuelProduct) -> String {
        switch fuel.unitWire {
        case "M3": return String(format: String(localized: "android.notice_cubic"), money)
        case "KG_13": return String(format: String(localized: "android.notice_cylinder"), money)
        default: return String(format: String(localized: "android.notice_litre"), money)
        }
    }

    static func cityDrops(_ drops: [PersonalNotice.Drop]) -> String {
        PersonalNotice.shortList(drops) { drop in
            String(localized: "android.notifications_city_drop_fuel", defaultValue: "\(drop.fuel.localizedName) \(money(drop.price)) (−\(money(drop.difference)))")
        }
    }
}

private struct PersonalInboxRow: View {
    let item: PersonalNotice
    @Environment(\.colorScheme) private var colorScheme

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
                return ("check_circle_outlined", String(localized: "android.notifications_contribution_validated_title"),
                        String(localized: "android.notifications_contribution_validated_body", defaultValue: "\(name) is now confirmed by the community."))
            }
            return ("highlight_off_outlined", String(localized: "android.notifications_contribution_rejected_title"),
                    String(localized: "android.notifications_contribution_rejected_body", defaultValue: "\(name). Check My contributions for the reason."))
        case .city(let city, let drops):
            return ("trending_down",
                    String(localized: "android.notifications_city_drop_title", defaultValue: "Fuel got cheaper in \(city.name), \(city.state.rawValue)"),
                    PersonalNoticeText.cityDrops(drops))
        case .week(let week):
            return ("calendar_month_outlined", String(localized: "android.notifications_new_week_title"),
                    String(localized: "android.notifications_new_week_body", defaultValue: "Prices for \(AnpWeekText.range(week)) are available."))
        case .vehicle(let name, let price):
            return ("trending_down", String(localized: "android.notifications_vehicle_drop_title"),
                    String(localized: "android.notifications_vehicle_drop_body", defaultValue: "\(name) is now \(PersonalNoticeText.money(price))"))
        case .weather(let alert, let city):
            return (WeatherAlertText.icon(alert.severity), WeatherAlertText.title(alert), WeatherAlertText.body(alert, city: city))
        case .radar(let notice, let survey):
            return ("trending_down", PriceRadarText.title(notice), PriceRadarText.body(notice, survey))
        case .communityRadar(let notice):
            return ("trending_down", PriceRadarText.communityTitle(notice), PriceRadarText.communityBody(notice))
        }
    }

    /// "Now" for the first minute, then the time that passed, and the date after a week.
    private func age(_ now: Date) -> String {
        let created = Date(timeIntervalSince1970: Double(item.created) / 1_000)
        let passed = now.timeIntervalSince(created)
        if passed < 60 { return String(localized: "android.notifications_just_now") }
        if passed >= 7 * 86_400 { return created.formatted(date: .abbreviated, time: .omitted) }
        return created.formatted(.relative(presentation: .numeric))
    }

    /// The source and the dates of a radar notice come last, and without them its prices would read as today's.
    private var detailLines: Int? {
        switch item.content {
        case .radar, .communityRadar: return nil
        default: return 3
        }
    }

    var body: some View {
        TimelineView(.everyMinute) { timeline in
            let label = text
            let time = age(timeline.date)
            RowsCard {
                HStack(alignment: .top, spacing: 12) {
                    badge(label.icon)
                    VStack(alignment: .leading, spacing: 2) {
                        title(label.title)
                        Text(label.detail).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(colorScheme))
                            .lineLimit(detailLines)
                        Text(time).font(.labelMedium).foregroundStyle(AbastevoTheme.muted(colorScheme))
                    }
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .padding(16)
            }
            .contentShape(Rectangle())
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(spoken(label.title, label.detail, time))
        }
    }

    private func spoken(_ title: String, _ detail: String, _ time: String) -> String {
        let parts = item.read ? [title, detail, time] : [String(localized: "android.notifications_unread"), title, detail, time]
        return parts.joined(separator: ". ")
    }

    private func badge(_ icon: String) -> some View {
        AbIcon(icon, size: 20)
            .foregroundStyle(item.read ? AbastevoTheme.primary(colorScheme) : AbastevoTheme.onPrimary(colorScheme))
            .padding(10)
            .background(item.read ? Color.clear : AbastevoTheme.primary(colorScheme), in: Circle())
            .overlay { if item.read { Circle().strokeBorder(AbastevoTheme.divider(colorScheme)) } }
    }

    private func title(_ text: String) -> some View {
        HStack(spacing: 8) {
            Text(text).font(.titleSmall).fontWeight(item.read ? .semibold : .bold).lineLimit(2)
            if !item.read { Circle().fill(AbastevoTheme.accent(colorScheme)).frame(width: 8, height: 8) }
        }
    }
}

/// The shape of four rows while the first page is read.
private struct NoticeRowSkeletons: View {
    var body: some View {
        SkeletonGroup {
            ForEach(0..<4, id: \.self) { _ in
                RowsCard {
                    HStack(alignment: .top, spacing: 12) {
                        SkeletonBlock(width: 40, height: 40, radius: 20)
                        VStack(alignment: .leading, spacing: 6) {
                            SkeletonBlock(width: 180, height: 16)
                            SkeletonBlock(width: 240, height: 16)
                            SkeletonBlock(width: 72, height: 12)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .padding(16)
                }
            }
        }
    }
}
