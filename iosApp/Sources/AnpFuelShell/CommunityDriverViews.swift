import SwiftUI
import AnpFuelCore
import CoreTransferable
import PhotosUI
import UniformTypeIdentifiers

/// The contributor ranking over the tabs. It closes with an X, as on Android, because it covers the page behind it.
struct DriverRankingPage: View {
    @Environment(\.dismiss) private var dismiss
    let host: AppStateViewModel

    var body: some View {
        NavigationStack {
            CommunityDriverRankingView(host: host)
                .environment(\.isRootPage, true)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button { dismiss() } label: {
                            AbIcon("close").frame(minWidth: 32, minHeight: 44).contentShape(Rectangle())
                        }
                        .tint(.white)
                        .accessibilityLabel(String(localized: "android.feed_close"))
                    }
                }
        }
    }
}

@MainActor
struct CommunityDriverRankingView: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var host: AppStateViewModel
    @State private var area: CommunityDriverArea
    @State private var pendingArea: CommunityDriverArea?
    @State private var loaded: Query?
    @State private var rows: [CommunityDriver] = []
    /// The month of the ranking by visits while the coins program runs; nil shows `rows`.
    @State private var month: CoinMonth?
    @State private var board: RankingBoard?
    @State private var showsNote = false
    @State private var failed = false
    @State private var retry = UUID()
    @State private var generation = UUID()

    private struct Query: Equatable {
        let area: CommunityDriverArea
        let city: Municipality?
        let environment: ApiEnvironment
        let offline: Bool
        let retry: UUID
    }

    init(host: AppStateViewModel) {
        self.host = host
        _area = State(initialValue: host.selectedMunicipality == nil ? .brazil : .city)
        _month = State(initialValue: host.coins.community.tab == nil ? nil : CoinMonth(Date()))
    }

    private var query: Query {
        Query(area: area, city: host.selectedMunicipality, environment: host.snapshot.apiEnvironment,
              offline: host.isOfflineSimulation, retry: retry)
    }

    var body: some View {
        CardPage {
            if month == nil {
                areaSelector
                NavigationLink {
                    CommunityDriverProfileView(host: host, selected: nil)
                } label: {
                    IconLabel(title: String(localized: "android.drivers_mine"), icon: "person")
                }
                .buttonStyle(.abastevoWideFilled)
                results
            } else {
                FlowRow { filters }
                if query.city == nil { Button(String(localized: "android.feed_choose_city")) { chooseCity(for: .city) } }
                MonthlyRankingContent(host: host, board: failed ? nil : board, isLoading: loaded != query) { retry = UUID() }
            }
        }
        .background((month == nil ? AbastevoTheme.cardBackground(scheme) : AbastevoTheme.screenBackground(scheme)).ignoresSafeArea())
        .pageTitle(title)
        .toolbar {
            if month != nil { ToolbarItem(placement: .primaryAction) { CoinsInfoButton { showsNote = true } } }
        }
        .alert(title, isPresented: $showsNote) {
            Button(String(localized: "android.coins_rules_close"), role: .cancel) {}
        } message: {
            Text(String(localized: "android.coins_ranking_note"))
        }
        .onChange(of: host.selectedMunicipality) { _, city in
            area = city == nil ? .brazil : (pendingArea ?? .city)
            pendingArea = nil
        }
        .task(id: query) { await refresh(query) }
        .refreshable { await refresh(query) }
    }

    private var title: String { month.map(CoinsText.rankingTitle) ?? String(localized: "android.drivers_ranking") }

    private var areaSelector: some View {
        VStack(alignment: .leading, spacing: 8) {
            FlowRow { filters }
            if let city = query.city {
                Text(area == .city ? city.displayTitle : area == .state ? city.state.fullName : String(localized: "android.drivers_brazil"))
                    .font(.titleMedium)
                    .accessibilityAddTraits(.isHeader)
            } else {
                Button(String(localized: "android.feed_choose_city")) { chooseCity(for: .city) }
            }
            Text(String(localized: "android.drivers_rules"))
                .font(.bodyMedium)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
    }

    @ViewBuilder
    private var results: some View {
        if loaded != query {
            ProgressView().frame(maxWidth: .infinity)
        } else if failed {
            DriverFailureView { retry = UUID() }
        } else if rows.isEmpty {
            Text(String(localized: "android.drivers_empty")).multilineTextAlignment(.center).frame(maxWidth: .infinity)
        } else {
            ForEach(Array(rows.enumerated()), id: \.element.id) { index, driver in
                NavigationLink {
                    CommunityDriverProfileView(host: host, selected: driver)
                } label: {
                    row(index + 1, driver)
                }
                .buttonStyle(.plain)
                .accessibilityElement(children: .combine)
            }
        }
    }

    private func row(_ position: Int, _ driver: CommunityDriver) -> some View {
        HStack(spacing: 10) {
            Text(position.formatted()).font(.titleMedium.monospacedDigit())
            DriverPortrait(driver: driver, environment: query.environment, small: true)
            VStack(alignment: .leading, spacing: 0) {
                Text(driver.shownName).font(.titleSmall)
                Text(String(localized: "android.drivers_count", defaultValue: "Verified prices · \(driver.contributions.formatted())"))
                    .font(.bodyMedium)
            }
            .multilineTextAlignment(.leading)
            .frame(maxWidth: .infinity, alignment: .leading)
            AbIcon("chevron_right")
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(12)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
        .contentShape(Rectangle())
    }

    private var filters: some View {
        ForEach(CommunityDriverArea.allCases, id: \.self) { choice in
            PillButton(title: title(choice), selected: area == choice) {
                if choice != .brazil && query.city == nil {
                    chooseCity(for: choice)
                } else {
                    pendingArea = nil
                    area = choice
                }
            }
        }
    }

    private func title(_ choice: CommunityDriverArea) -> String {
        switch choice {
        case .city: return String(localized: "android.drivers_city")
        case .state: return String(localized: "android.drivers_state")
        case .brazil: return String(localized: "android.drivers_brazil")
        }
    }

    private func chooseCity(for choice: CommunityDriverArea) {
        pendingArea = choice
        host.activeSheet = .locationPicker
    }

    /// Nil when the program is off or the server has no monthly ranking to give now.
    private func monthly(_ input: Query) async -> RankingBoard? {
        guard host.coins.community.tab != nil, !input.offline else { return nil }
        let missions = host.coins.services.missions
        guard let ranking = await missions.monthlyRanking(input.area, city: input.city).value else { return nil }
        var standing: OwnStanding?
        if let city = input.city { standing = await missions.standing(city).value }
        return RankingBoard(ranking, area: input.area, standing: standing)
    }

    private func refresh(_ input: Query) async {
        let token = UUID()
        generation = token
        loaded = nil
        rows = []
        board = nil
        failed = false
        if let monthly = await monthly(input) {
            guard !Task.isCancelled, token == generation, query == input else { return }
            board = monthly
            month = monthly.month
            loaded = input
            return
        }
        guard !Task.isCancelled, token == generation, query == input else { return }
        do {
            guard !input.offline else { throw HttpClientError.unavailable }
            let directory = CommunityDriverDirectory(environment: input.environment)
            let result = try await directory.ranking(area: input.area, city: input.city)
            guard !Task.isCancelled, token == generation, query == input else { return }
            rows = result
            // Without the month the ranking of all contributions shows.
            month = nil
        } catch {
            guard !Task.isCancelled, token == generation, query == input else { return }
            failed = true
        }
        loaded = input
    }
}

struct DriverFailureView: View {
    let retry: () -> Void

    var body: some View {
        Text(String(localized: "android.drivers_error"))
        Button(String(localized: "android.feed_retry"), action: retry)
    }
}

struct DriverPortrait: View {
    @Environment(\.colorScheme) private var scheme
    let driver: CommunityDriver
    let environment: ApiEnvironment
    let side: CGFloat
    /// The podium says who it is with letters while there is no photo.
    var showsInitials = false
    @State private var photo: CGImage?

    init(driver: CommunityDriver, environment: ApiEnvironment, side: CGFloat, showsInitials: Bool = false) {
        self.driver = driver
        self.environment = environment
        self.side = side
        self.showsInitials = showsInitials
    }

    init(driver: CommunityDriver, environment: ApiEnvironment, small: Bool) {
        self.init(driver: driver, environment: environment, side: small ? 44 : 132)
    }

    var body: some View {
        Group {
            if let photo {
                Image(decorative: photo, scale: 1).resizable().scaledToFill()
            } else if showsInitials, let initials = driver.initials {
                Text(initials).font(.system(size: side * 0.36, weight: .bold)).foregroundStyle(AbastevoTheme.onAccentContainer(scheme))
            } else {
                AbIcon("person", size: side / 2).foregroundStyle(AbastevoTheme.onAccentContainer(scheme))
            }
        }
        .frame(width: side, height: side)
        .background(AbastevoTheme.accentContainer(scheme))
        .clipShape(Circle())
        .accessibilityHidden(true)
        .task(id: driver) {
            photo = nil
            guard driver.hasPhoto else { return }
            let directory = CommunityDriverDirectory(environment: environment)
            guard let data = try? await directory.photo(driver), !Task.isCancelled else { return }
            let result = try? CommunityAvatar.display(data, thumbnail: side < 100)
            if !Task.isCancelled { photo = result }
        }
    }
}

private struct SelectedDriverPhoto: Transferable {
    let source: CommunityAvatar.Source

    static var transferRepresentation: some TransferRepresentation {
        FileRepresentation<Self>(importedContentType: .image) { selected in
            Self(source: try CommunityAvatar.load(file: selected.file))
        }
    }
}

@MainActor
struct CommunityDriverProfileView: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var host: AppStateViewModel
    let selected: CommunityDriver?
    @State private var loaded: Context?
    @State private var driver: CommunityDriver?
    @State private var owner: OwnedCommunityDriver?
    @State private var issue: Issue?
    @State private var retry = UUID()
    @State private var generation = UUID()
    @State private var picking = false
    @State private var pickedFor: UUID?
    @State private var selection: PhotosPickerItem?
    /// The picked photo with its frame, on the crop or in the preview.
    @State private var edit: DriverPhotoEdit<CommunityAvatar.Source, Preview>?
    @State private var confirmingRemoval = false
    @State private var preparing = false
    @State private var writing = false

    @State private var reporting: ReportTarget?
    @State private var asksSignIn = false

    private enum Issue { case signIn, network, photo, removed }
    private struct ReportTarget: Identifiable {
        let driver: CommunityDriver
        let scope: AccountDataExportScope
        var id: String { driver.alias }
    }
    private struct Preview {
        let photo: CommunityAvatar
        let image: CGImage
    }
    private struct Context: Equatable {
        let environment: ApiEnvironment
        let owner: AccountDataExportScope?
        let alias: String?
        let offline: Bool
        let retry: UUID
    }

    private var context: Context {
        Context(environment: host.snapshot.apiEnvironment, owner: selected == nil ? host.accountDataExportScope : nil,
                alias: selected?.alias, offline: host.isOfflineSimulation, retry: retry)
    }

    /// Steps that take the place of the profile and go back to it.
    private var isInStep: Bool { edit != nil || confirmingRemoval }

    var body: some View {
        CardPage {
            if loaded != context || preparing || writing {
                ProgressView().frame(maxWidth: .infinity)
            } else if issue == .signIn {
                Button(String(localized: "android.profile_action_sign_in")) { host.activeSheet = .auth }
                    .buttonStyle(.abastevoWideFilled)
            } else if issue == .network {
                DriverFailureView { retry = UUID() }
            } else if let edit {
                if let preview = edit.picture {
                    publishStep(preview)
                } else {
                    DriverPhotoEditor(
                        source: edit.source, frame: edit.frame, failed: edit.failed, use: finishCrop, cancel: stepBack
                    )
                }
            } else if confirmingRemoval {
                removalStep
            } else if let driver {
                profile(driver)
            }
        }
        .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
        .privacySensitive()
        .pageTitle(pageTitle)
        #if os(iOS)
        .navigationBarBackButtonHidden(writing || preparing || isInStep)
        #endif
        .toolbar {
            if isInStep && !writing && !preparing {
                ToolbarItem(placement: .cancellationAction) { PageBackButton { stepBack() } }
            }
        }
        .sheet(item: $reporting, onDismiss: signIn) { target in
            DriverPhotoReportSheet(
                host: host, driver: target.driver, scope: target.scope, onSignIn: { asksSignIn = true }, onGone: { retry = UUID() }
            )
        }
        .photosPicker(isPresented: $picking, selection: $selection, matching: .images, preferredItemEncoding: .current)
        .task(id: context) {
            if loaded != context || (!picking && pickedFor == nil && !writing) { await read(context) }
        }
        .task(id: selection) {
            if let selection { await prepare(selection) }
        }
        .onDisappear {
            guard !picking, pickedFor == nil, !writing else { return }
            generation = UUID()
            discardEdit()
        }
    }

    // MARK: - Pages

    private func publishStep(_ preview: Preview) -> some View {
        VStack(spacing: 12) {
            Image(preview.image, scale: 1, label: Text(String(localized: "android.drivers_preview")))
                .resizable()
                .scaledToFit()
                .frame(height: 232)
                .frame(maxWidth: .infinity)
            Text(String(localized: "android.drivers_notice")).frame(maxWidth: .infinity, alignment: .leading)
            Button(String(localized: "android.drivers_publish")) { confirm(.publish(preview.photo)) }
                .buttonStyle(.abastevoWideFilled)
            Button(String(localized: "android.action_cancel")) { stepBack() }
        }
    }

    private var removalStep: some View {
        VStack(spacing: 12) {
            Text(String(localized: "android.drivers_remove_confirm")).frame(maxWidth: .infinity, alignment: .leading)
            Button(String(localized: "android.drivers_remove")) { confirm(.remove) }
                .buttonStyle(.abastevoWideFilled)
            Button(String(localized: "android.action_cancel")) { discardEdit() }
        }
    }

    @ViewBuilder
    private func profile(_ driver: CommunityDriver) -> some View {
        VStack(spacing: 12) {
            DriverPortrait(driver: driver, environment: context.environment, small: false)
                .id(generation)
            Text(driver.shownName).font(.titleMedium)
            Text(driver.contributions.formatted()).font(.displaySmall.monospacedDigit())
            Text(String(localized: "android.drivers_total"))
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity)
        .padding(20)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
        .accessibilityElement(children: .combine)
        if let owner, owner.scope == context.owner {
            if issue == .photo {
                Text(String(localized: "android.drivers_photo_error")).foregroundStyle(AbastevoTheme.error(scheme))
            } else if issue == .removed {
                Text(String(localized: "android.drivers_photo_removed")).foregroundStyle(AbastevoTheme.error(scheme))
            }
            Button(String(localized: "android.drivers_pick")) {
                pickedFor = generation
                picking = true
            }
            .buttonStyle(.abastevoWideFilled)
            if driver.hasPhoto {
                Button(String(localized: "android.drivers_remove")) { confirmingRemoval = true }
            }
        } else if selected != nil && driver.hasPhoto {
            Button { report(driver) } label: { IconLabel(title: String(localized: "android.drivers_report"), icon: "flag") }
        }
    }

    /// The page opens once the report sheet is gone.
    private func signIn() {
        guard asksSignIn else { return }
        asksSignIn = false
        host.activeSheet = .auth
    }

    private func report(_ driver: CommunityDriver) {
        if let scope = host.accountDataExportScope {
            reporting = ReportTarget(driver: driver, scope: scope)
        } else {
            host.activeSheet = .auth
        }
    }

    private var pageTitle: String {
        if confirmingRemoval { return String(localized: "android.drivers_remove") }
        if let edit {
            return edit.picture == nil ? String(localized: "android.drivers_crop") : String(localized: "android.drivers_preview")
        }
        return selected == nil ? String(localized: "android.drivers_mine") : String(localized: "android.drivers_public")
    }

    /// The preview leads back to its crop, and every other step to the profile.
    private func stepBack() {
        if edit?.back() != true { discardEdit() }
    }

    private func discardEdit() {
        edit = nil
        preparing = false
        picking = false
        pickedFor = nil
        selection = nil
        confirmingRemoval = false
    }

    private func read(_ input: Context) async {
        let token = UUID()
        generation = token
        discardEdit()
        loaded = nil
        driver = nil
        owner = nil
        issue = nil
        writing = false
        do {
            guard !input.offline else { throw HttpClientError.unavailable }
            if let selected {
                let directory = CommunityDriverDirectory(environment: input.environment)
                let profile = try await directory.profile(selected)
                guard !Task.isCancelled, token == generation, context == input else { return }
                driver = profile
            } else {
                guard let scope = input.owner else { throw CommunityWriteError.signInRequired }
                let result = try await host.communityGateway.ownPublicDriver(scope: scope)
                guard !Task.isCancelled, token == generation, context == input else { return }
                owner = result
                driver = result.driver
                let header = host.profileHeader
                header.record(result.driver, photo: header.knownPhoto(of: result.driver), scope: scope)
            }
        } catch {
            guard !Task.isCancelled, token == generation, context == input else { return }
            issue = (error as? CommunityWriteError) == .signInRequired ? .signIn : .network
        }
        loaded = input
    }

    private func prepare(_ item: PhotosPickerItem) async {
        guard let owner, owner.scope == context.owner, loaded == context,
              pickedFor == generation, !writing, !preparing else { return }
        let token = generation
        pickedFor = nil
        preparing = true
        issue = nil
        defer {
            if token == generation {
                preparing = false
                selection = nil
            }
        }
        do {
            guard let file = try await item.loadTransferable(type: SelectedDriverPhoto.self) else {
                throw CommunityWriteError.photoRejected
            }
            guard !Task.isCancelled, token == generation, owner.scope == context.owner, loaded == context else { return }
            edit = DriverPhotoEdit(source: file.source, frame: file.source.initialFrame)
        } catch {
            if !Task.isCancelled, token == generation, loaded == context { issue = .photo }
        }
    }

    private func finishCrop(_ source: CommunityAvatar.Source, _ frame: DriverPhotoCrop) {
        guard var chosen = edit, !writing, !preparing, let owner, owner.scope == context.owner, loaded == context else { return }
        let token = generation
        chosen.use(source, frame)
        edit = chosen
        preparing = true
        Task {
            let result = await Task.detached(priority: .userInitiated) { try source.encode(frame) }.result
            guard token == generation, loaded == context, owner.scope == context.owner else { return }
            preparing = false
            do {
                let photo = try result.get()
                let image = try CommunityAvatar.display(photo.jpeg, thumbnail: false)
                edit?.show(Preview(photo: photo, image: image))
            } catch { edit?.fail() }
        }
    }

    private func confirm(_ change: DriverPhotoChange) {
        guard !writing, !preparing, let owner, owner.scope == context.owner, loaded == context else { return }
        switch change {
        case .publish(let image): guard edit?.picture?.photo.jpeg == image.jpeg else { return }
        case .remove: guard edit == nil && owner.driver.hasPhoto else { return }
        }
        writing = true
        let token = generation
        let client = host.communityGateway
        Task {
            guard generation == token, owner.scope == context.owner, loaded == context else { return }
            do {
                let result = try await client.changeDriverPhoto(owner: owner, change: change, confirmed: true)
                guard generation == token, owner.scope == context.owner, loaded == context else { return }
                self.owner = result
                driver = result.driver
                issue = nil
                var published: Data?
                if case .publish(let image) = change { published = image.jpeg }
                host.profileHeader.record(result.driver, photo: published, scope: result.scope)
            } catch {
                guard generation == token, owner.scope == context.owner, loaded == context else { return }
                if error is DriverPhotoRemoved {
                    // A definite refusal. The owner can pick another image right away.
                    issue = .removed
                } else {
                    // A failed response can follow a committed write. Retry only reads /me.
                    self.owner = nil
                    driver = nil
                    issue = (error as? CommunityWriteError) == .signInRequired ? .signIn : .network
                }
            }
            generation = UUID()
            discardEdit()
            writing = false
        }
    }
}

/// B-BR-DRIVER-PHOTO-02: one reason and no text. The result stays on this sheet.
@MainActor
private struct DriverPhotoReportSheet: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var host: AppStateViewModel
    let driver: CommunityDriver
    let scope: AccountDataExportScope
    let onSignIn: () -> Void
    let onGone: () -> Void

    @State private var reason: DriverPhotoReportReason?
    @State private var outcome: DriverPhotoReportOutcome?
    @State private var failed = false
    @State private var sending = false

    var body: some View {
        NavigationStack {
            CardPage {
                if let outcome {
                    Text(message(outcome))
                    Button(String(localized: "android.action_back")) { close() }
                        .buttonStyle(.abastevoWideFilled)
                } else {
                    form
                }
            }
            .disabled(sending)
            .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
            .rootPageTitle(String(localized: "android.drivers_report"))
        }
        .interactiveDismissDisabled(sending || outcome == .gone)
    }

    @ViewBuilder
    private var form: some View {
        Text(String(localized: "android.drivers_report_prompt"))
        VStack(spacing: 0) {
            ForEach(DriverPhotoReportReason.allCases, id: \.self) { choice in
                ChoiceRow(title: label(choice), selected: reason == choice) { reason = choice }
            }
        }
        if failed { Text(String(localized: "android.drivers_error")).foregroundStyle(AbastevoTheme.error(scheme)) }
        Button(action: send) {
            if sending { ProgressView() } else { Text(String(localized: "android.safety_report_send")) }
        }
        .buttonStyle(.abastevoWideFilled)
        .disabled(sending || reason == nil)
        Button(String(localized: "android.action_cancel")) { close() }
    }

    private func close() {
        dismiss()
        if outcome == .gone { onGone() }
    }

    private func label(_ reason: DriverPhotoReportReason) -> String {
        switch reason {
        case .sexual: return String(localized: "android.drivers_reason_sexual")
        case .violence: return String(localized: "android.drivers_reason_violence")
        case .hate: return String(localized: "android.safety_reason_hate")
        case .harassment: return String(localized: "android.safety_reason_harassment")
        case .impersonation: return String(localized: "android.safety_reason_impersonation")
        case .illegal: return String(localized: "android.safety_reason_illegal")
        case .spam: return String(localized: "android.safety_reason_spam")
        case .other: return String(localized: "android.safety_reason_other")
        }
    }

    private func message(_ outcome: DriverPhotoReportOutcome) -> String {
        switch outcome {
        case .received: return String(localized: "android.drivers_report_received")
        case .repeated: return String(localized: "android.drivers_report_repeated")
        case .own: return String(localized: "android.drivers_report_own")
        case .gone: return String(localized: "android.drivers_report_gone")
        case .limit: return String(localized: "android.drivers_report_limit")
        }
    }

    private func send() {
        guard !sending, outcome == nil, let reason else { return }
        sending = true
        failed = false
        let client = host.communityGateway
        Task {
            defer { sending = false }
            do {
                let result = try await client.reportDriverPhoto(driver, reason: reason, scope: scope)
                guard host.accountDataExportScope == scope else { dismiss(); return }
                outcome = result
            } catch {
                if (error as? CommunityWriteError) == .signInRequired || host.accountDataExportScope != scope {
                    onSignIn()
                    dismiss()
                } else {
                    failed = true
                }
            }
        }
    }
}
