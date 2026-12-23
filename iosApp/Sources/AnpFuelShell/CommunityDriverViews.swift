import SwiftUI
import AnpFuelCore
import CoreTransferable
import PhotosUI
import UniformTypeIdentifiers

struct DriverRankingPage: View {
    @Environment(\.dismiss) private var dismiss
    let host: AppStateViewModel

    var body: some View {
        NavigationStack {
            CommunityDriverRankingView(host: host)
                .environment(\.isRootPage, true)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) { PageBackButton { dismiss() } }
                }
        }
    }
}

@MainActor
struct CommunityDriverRankingView: View {
    @ObservedObject var host: AppStateViewModel
    @State private var area: CommunityDriverArea
    @State private var pendingArea: CommunityDriverArea?
    @State private var loaded: Query?
    @State private var rows: [CommunityDriver] = []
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
    }

    private var query: Query {
        Query(area: area, city: host.selectedMunicipality, environment: host.snapshot.apiEnvironment,
              offline: host.isOfflineSimulation, retry: retry)
    }

    var body: some View {
        CardPage {
            NavigationLink {
                CommunityDriverProfileView(host: host, selected: nil)
            } label: {
                HStack(spacing: 8) {
                    AbIcon("account_circle_outlined", size: 20)
                    VStack(alignment: .leading, spacing: 3) {
                        Text(String(localized: "android.drivers_mine"))
                        Text(String(localized: "android.drivers_photo_entry_hint")).font(.bodySmall).foregroundStyle(.secondary)
                    }
                }
            }
            FlowRow { filters }
            VStack(alignment: .leading, spacing: 8) {
                if let city = query.city {
                    Text(area == .city ? city.displayTitle : area == .state ? city.state.fullName : String(localized: "android.drivers_brazil"))
                        .font(.titleMedium).accessibilityAddTraits(.isHeader)
                } else {
                    Button(String(localized: "android.feed_choose_city")) { chooseCity(for: .city) }
                }
                Text(String(localized: "android.drivers_rules")).font(.bodyMedium).foregroundStyle(.secondary)
            }
            Group {
                if loaded != query {
                    ProgressView()
                } else if failed {
                    DriverFailureView { retry = UUID() }
                } else if rows.isEmpty {
                    EmptyStateCard(icon: "emoji_events_outlined", message: String(localized: "android.drivers_empty"))
                } else {
                    ForEach(Array(rows.enumerated()), id: \.element.id) { index, driver in
                        LinkCard {
                            CommunityDriverProfileView(host: host, selected: driver)
                        } label: {
                            HStack(spacing: 12) {
                                Text((index + 1).formatted()).font(.titleMedium.monospacedDigit())
                                DriverPortrait(driver: driver, environment: query.environment, small: true)
                                VStack(alignment: .leading, spacing: 4) {
                                    Text(driver.shownName).font(.titleMedium)
                                    Text(String(localized: "android.drivers_count", defaultValue: "Verified prices · \(driver.contributions.formatted())"))
                                        .font(.bodyMedium).foregroundStyle(.secondary)
                                }
                            }
                            .accessibilityElement(children: .combine)
                        }
                    }
                }
            }
        }
        .pageTitle(String(localized: "android.drivers_ranking"))
        .onChange(of: host.selectedMunicipality) { _, city in
            area = city == nil ? .brazil : (pendingArea ?? .city)
            pendingArea = nil
        }
        .task(id: query) { await refresh(query) }
        .refreshable { await refresh(query) }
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

    private func refresh(_ input: Query) async {
        let token = UUID()
        generation = token
        loaded = nil
        rows = []
        failed = false
        do {
            guard !input.offline else { throw HttpClientError.unavailable }
            let directory = CommunityDriverDirectory(environment: input.environment)
            let result = try await directory.ranking(area: input.area, city: input.city)
            guard !Task.isCancelled, token == generation, query == input else { return }
            rows = result
        } catch {
            guard !Task.isCancelled, token == generation, query == input else { return }
            failed = true
        }
        loaded = input
    }
}

private struct DriverFailureView: View {
    let retry: () -> Void

    var body: some View {
        Text(String(localized: "android.drivers_error"))
        Button(String(localized: "android.feed_retry"), action: retry).buttonStyle(.abastevoWideOutlined)
    }
}

private struct DriverPortrait: View {
    let driver: CommunityDriver
    let environment: ApiEnvironment
    let small: Bool
    @State private var photo: CGImage?

    var body: some View {
        let side: CGFloat = small ? 44 : 132
        Group {
            if let photo {
                Image(decorative: photo, scale: 1).resizable().scaledToFill()
            } else {
                Image(systemName: "person.fill").font(.system(size: side / 2))
                    .foregroundStyle(.secondary)
            }
        }
        .frame(width: side, height: side)
        .background(.secondary.opacity(0.12))
        .clipShape(Circle())
        .accessibilityHidden(true)
        .task(id: driver) {
            photo = nil
            guard driver.hasPhoto else { return }
            let directory = CommunityDriverDirectory(environment: environment)
            guard let data = try? await directory.photo(driver), !Task.isCancelled else { return }
            let result = try? CommunityAvatar.display(data, thumbnail: small)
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
    @State private var editing: CommunityAvatar.Source?
    @State private var preview: Preview?
    @State private var confirmingRemoval = false
    @State private var preparing = false
    @State private var writing = false

    @State private var reporting: ReportTarget?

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

    var body: some View {
        CardPage {
            if loaded != context || preparing || writing {
                ProgressView()
            } else if issue == .signIn {
                Button(String(localized: "android.profile_action_sign_in")) { host.activeSheet = .auth }
                    .buttonStyle(.abastevoWideFilled)
            } else if issue == .network {
                DriverFailureView { retry = UUID() }
            } else if let editing {
                DriverPhotoEditor(source: editing, use: finishCrop, cancel: discardEdit)
            } else if let preview {
                Image(preview.image, scale: 1, label: Text(String(localized: "android.drivers_preview")))
                    .resizable().scaledToFit().frame(maxWidth: .infinity).frame(height: 232)
                Text(String(localized: "android.drivers_notice"))
                Button(String(localized: "android.drivers_publish")) { confirm(.publish(preview.photo)) }
                    .buttonStyle(.abastevoWideFilled)
                Button(String(localized: "android.action_cancel"), role: .cancel) { self.preview = nil }
                    .buttonStyle(.abastevoWideOutlined)
            } else if let driver {
                RowsCard {
                    VStack(spacing: 12) {
                        DriverPortrait(driver: driver, environment: context.environment, small: false)
                            .id(generation)
                        Text(driver.shownName).font(.titleMedium)
                        Text(driver.contributions.formatted()).font(.displaySmall)
                        Text(String(localized: "android.drivers_total"))
                    }
                    .multilineTextAlignment(.center)
                    .frame(maxWidth: .infinity)
                    .padding(20)
                }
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
                            .buttonStyle(.abastevoWideOutlined)
                    }
                } else if selected != nil && driver.hasPhoto {
                    Button {
                        if let scope = host.accountDataExportScope {
                            reporting = ReportTarget(driver: driver, scope: scope)
                        } else {
                            host.activeSheet = .auth
                        }
                    } label: {
                        IconLabel(title: String(localized: "android.drivers_report"), icon: "flag")
                    }
                    .buttonStyle(.abastevoWideOutlined)
                }
            }
        }
        .privacySensitive()
        .pageTitle(pageTitle)
        #if os(iOS)
        .navigationBarBackButtonHidden(writing || preparing || preview != nil || editing != nil)
        #endif
        .toolbar {
            if (editing != nil || preview != nil) && !writing && !preparing {
                ToolbarItem(placement: .cancellationAction) {
                    Button(String(localized: "android.action_cancel")) { discardEdit() }
                }
            }
        }
        .confirmationDialog(String(localized: "android.drivers_remove_confirm"), isPresented: $confirmingRemoval, titleVisibility: .visible) {
            Button(String(localized: "android.drivers_remove"), role: .destructive) { confirm(.remove) }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        }
        .sheet(item: $reporting) { target in
            DriverPhotoReportSheet(host: host, driver: target.driver, scope: target.scope) { retry = UUID() }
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

    private var pageTitle: String {
        if editing != nil { return String(localized: "android.drivers_crop") }
        if preview != nil { return String(localized: "android.drivers_preview") }
        return selected == nil ? String(localized: "android.drivers_mine") : String(localized: "android.drivers_public")
    }

    private func discardEdit() {
        editing = nil
        preview = nil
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
            editing = file.source
        } catch {
            if !Task.isCancelled, token == generation, loaded == context { issue = .photo }
        }
    }

    private func finishCrop(_ source: CommunityAvatar.Source, _ frame: DriverPhotoCrop) {
        guard editing != nil, !writing, !preparing, let owner, owner.scope == context.owner, loaded == context else { return }
        let token = generation
        preparing = true
        editing = nil
        Task {
            let result = await Task.detached(priority: .userInitiated) { try source.encode(frame) }.result
            guard token == generation, loaded == context, owner.scope == context.owner else { return }
            preparing = false
            do {
                let photo = try result.get()
                preview = Preview(photo: photo, image: try CommunityAvatar.display(photo.jpeg, thumbnail: false))
            } catch { issue = .photo }
        }
    }

    private func confirm(_ change: DriverPhotoChange) {
        guard !writing, !preparing, let owner, owner.scope == context.owner, loaded == context else { return }
        switch change {
        case .publish(let image): guard preview?.photo.jpeg == image.jpeg else { return }
        case .remove: guard preview == nil && owner.driver.hasPhoto else { return }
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
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var host: AppStateViewModel
    let driver: CommunityDriver
    let scope: AccountDataExportScope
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
                } else {
                    Text(String(localized: "android.drivers_report_prompt"))
                    FlowRow {
                        ForEach(DriverPhotoReportReason.allCases, id: \.self) { choice in
                            PillButton(title: label(choice), selected: reason == choice) { reason = choice }
                        }
                    }
                    if failed {
                        Text(String(localized: "android.drivers_error")).foregroundStyle(AbastevoTheme.errorRed)
                    }
                    if sending { ProgressView() }
                }
            }
            .disabled(sending)
            .rootPageTitle(String(localized: "android.drivers_report"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(outcome == nil ? String(localized: "android.action_cancel") : String(localized: "android.feed_close")) {
                        dismiss()
                        if outcome == .gone { onGone() }
                    }
                    .disabled(sending)
                }
                if outcome == nil {
                    ToolbarItem(placement: .confirmationAction) {
                        Button(String(localized: "android.safety_report_send"), action: send)
                            .disabled(sending || reason == nil)
                    }
                }
            }
        }
        .interactiveDismissDisabled(sending || outcome == .gone)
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
                    dismiss()
                    host.activeSheet = .auth
                } else {
                    failed = true
                }
            }
        }
    }
}
