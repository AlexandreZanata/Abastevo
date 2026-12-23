import SwiftUI
import AnpFuelCore

/// Terms precede both first-run entry points.
public struct TermsGateView: View {
    @ObservedObject var viewModel: AppStateViewModel
    @Environment(\.colorScheme) private var scheme
    @State private var hasReadSummary = false

    @State private var declined = false
    @State private var saveFailed = false

    public var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                if declined {
                    Text(String(localized: "terms.declined"))
                        .font(.titleMedium)
                        .accessibilityAddTraits(.isHeader)
                    Button { declined = false } label: {
                        Text(String(localized: "terms.review_again")).frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.abastevoFilled)
                } else {
                    termsContent
                }
            }
            .frame(maxWidth: 640, alignment: .leading)
            .padding(.horizontal, 16)
            .padding(.vertical, 24)
        }
        .frame(maxWidth: .infinity)
        .background(AbastevoTheme.screenBackground(scheme).ignoresSafeArea())
    }

    @ViewBuilder
    private var termsContent: some View {
        Text(String(localized: "android.terms_gate_title"))
            .font(.headlineMedium)
            .accessibilityAddTraits(.isHeader)
        Text(String(localized: "android.terms_gate_intro")).foregroundStyle(AbastevoTheme.muted(scheme))
        if viewModel.termsDocumentsChanged {
            Text(String(localized: "android.terms_gate_changed")).font(.titleSmall)
        }
        EnergiaCard {
            Text(String(localized: "android.terms_gate_point_purpose"))
            Text(String(localized: "android.terms_gate_point_community"))
            Text(String(localized: "android.terms_gate_point_privacy"))
            TermsDocumentLinks(includeDeletion: false)
            Text(TermsDocumentLinks.versions(TermsAcceptance.currentTerms, TermsAcceptance.currentPrivacy))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
        .font(.bodyMedium)

        Button {
            hasReadSummary.toggle()
            if hasReadSummary { saveFailed = false }
        } label: {
            HStack(alignment: .top, spacing: 12) {
                AbIcon(hasReadSummary ? "check_box" : "check_box_outline_blank")
                    .foregroundStyle(hasReadSummary ? AbastevoTheme.primary(scheme) : AbastevoTheme.muted(scheme))
                Text(String(localized: "android.terms_gate_check"))
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityRepresentation {
            Toggle(String(localized: "android.terms_gate_check"), isOn: $hasReadSummary)
        }
        Text(String(localized: "android.terms_gate_optional_note"))
            .font(.bodySmall)
            .foregroundStyle(AbastevoTheme.muted(scheme))
        if saveFailed {
            TermsFailureText(message: String(localized: "android.terms_gate_failed"))
        }
        Button {
            let ticked = hasReadSummary
            hasReadSummary = false
            if viewModel.acceptTerms(ticked: ticked) {
                IosHaptics.success()
            } else {
                saveFailed = true
            }
        } label: {
            Text(String(localized: "android.terms_gate_accept")).frame(maxWidth: .infinity)
        }
        .buttonStyle(.abastevoFilled)
        .disabled(!hasReadSummary)
        Button {
            hasReadSummary = false
            saveFailed = false
            declined = true
        } label: {
            Text(String(localized: "terms.decline"))
                .font(.labelLarge)
                .foregroundStyle(AbastevoTheme.accent(scheme))
                .frame(maxWidth: .infinity, minHeight: 48)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

private struct TermsFailureText: View {
    let message: String
    @AccessibilityFocusState private var focused: Bool

    var body: some View {
        Text(message).foregroundStyle(AbastevoTheme.errorRed)
            .textSelection(.enabled)
            .accessibilityFocused($focused)
            .onAppear { focused = true }
    }
}

private struct TermsDocumentLinks: View {
    @Environment(\.openURL) private var openURL
    @Environment(\.colorScheme) private var scheme
    @State private var failedAddress: String?
    @State private var selected: PublishedDocuments.Article?
    let includeDeletion: Bool

    static func versions(_ terms: String, _ privacy: String) -> String {
        String(format: String(localized: "android.terms_gate_versions"), terms, privacy)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            document(String(localized: "android.terms_gate_read_terms"), "https://abastevo.com.br/termos/",
                     edition: PublishedDocuments.current?.terms)
            document(String(localized: "android.terms_gate_read_privacy"), "https://abastevo.com.br/privacidade/",
                     edition: PublishedDocuments.current?.privacy)
            if includeDeletion {
                document(String(localized: "android.privacy_external_deletion"), "https://abastevo.com.br/excluir-conta/")
            }
            if let failedAddress {
                TermsFailureText(message: String(format: String(localized: "android.terms_gate_open_failed"), failedAddress))
            }
        }
        .sheet(item: $selected) { article in
            DocumentReader(article: article)
        }
    }

    private func document(_ title: String, _ address: String, edition: PublishedDocuments.Article? = nil) -> some View {
        Button {
            failedAddress = nil
            if let edition {
                selected = edition
                return
            }
            guard let url = URL(string: address) else {
                failedAddress = address
                return
            }
            openURL(url) { accepted in
                if !accepted { failedAddress = address }
            }
        } label: {
            HStack(spacing: 8) {
                Text(title)
                    .font(.labelLarge)
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if edition == nil {
                    AbIcon("open_in_new", size: 22)
                } else {
                    Image(systemName: "doc.text").accessibilityHidden(true)
                }
            }
            .foregroundStyle(AbastevoTheme.accent(scheme))
            .padding(.horizontal, 12)
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(edition == nil ? .isLink : [])
    }
}

public struct OnboardingFlowView: View {
    @ObservedObject var viewModel: AppStateViewModel

    public var body: some View {
        FirstSurveyFlow(viewModel: viewModel, anp: viewModel.anpSurvey)
    }
}

private struct FirstSurveyFlow: View {
    private enum Step: Equatable {
        case tour, week, importing(AnpSurveyCatalogEntry), city(AnpSurveyWeekRef)
    }

    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var anp: AnpSurveyModel
    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.dynamicTypeSize) private var typeSize
    @State private var step = Step.tour
    @State private var page = 0
    @State private var expanded = false
    @State private var confirmation: AnpSurveyCatalogEntry?
    @State private var retry: AnpSurveyCatalogEntry?
    @State private var resolvingCity = false
    @State private var saveFailed = false
    @AccessibilityFocusState private var headingFocused: Bool

    var body: some View {
        VStack(spacing: 0) {
            chrome
            Group {
                switch step {
                case .tour:
                    tour
                case .week:
                    setup(city: false) { weeks }
                case .importing(let entry):
                    setup(city: false) {
                        Text(String(localized: "android.onboarding_setup_import", defaultValue: "Preparing prices for \(AnpWeekText.range(entry.week))…"))
                            .font(.titleMedium)
                        AnpSyncStatusView(anp: anp)
                    }
                case .city(let week):
                    setup(city: true) {
                        weekCard(week, confirmed: true)
                        if resolvingCity {
                            ProgressView(String(localized: "android.onboarding_location_resolving"))
                        } else {
                            action(String(localized: "android.onboarding_setup_manual"), icon: "arrow_forward", style: .abastevoFilled) {
                                finish(openPicker: true)
                            }
                            action(String(localized: "android.onboarding_location_use_device"), icon: "my_location") {
                                guard !resolvingCity else { return }
                                resolvingCity = true
                                Task {
                                    let city = await viewModel.deviceCity()
                                    resolvingCity = false
                                    finish(openPicker: city == nil, city: city)
                                }
                            }
                            Text(String(localized: "android.onboarding_location_permission_rationale"))
                                .font(.bodySmall).foregroundStyle(.secondary)
                        }
                    }
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(AbastevoTheme.screenBackground(scheme))
            .onAppear {
                if step == .tour, let week = anp.displayWeek, anp.activeWeekId == week.id,
                   anp.service.store.averages(weekId: week.id)?.isEmpty == false {
                    step = .city(week)
                }
            }
            .onChange(of: step) { _, _ in headingFocused = true }
            .onChange(of: page) { _, _ in headingFocused = true }
            .historicalWeekConfirmation($confirmation, confirm: startImport)
            .alert(String(localized: "anp.error.save"), isPresented: $saveFailed) {
                Button(String(localized: "android.feed_close"), role: .cancel) {}
            }
            AbastevoBottomTabBar(selectedTab: nil) { tab in
                viewModel.skipSetup()
                viewModel.selectTab(tab)
            }
        }
    }

    /// Brand on the tour; the step's name, with a way back, while choosing week and city.
    private var chrome: some View {
        HStack(spacing: 8) {
            switch step {
            case .tour:
                AbastevoMark(size: 32)
                Text(String(localized: "brand.name").capitalized).font(.brandTitle)
            case .week, .importing:
                if step == .week {
                    Button { step = .tour } label: {
                        Image(systemName: "chevron.backward")
                            .fontWeight(.semibold)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(String(localized: "android.action_back"))
                    .padding(.leading, -12)
                }
                Text(String(localized: "android.week_picker_title")).font(.titleLarge)
            case .city:
                Text(String(localized: "android.onboarding_location_top_title")).font(.titleLarge)
            }
            Spacer(minLength: 0)
        }
        .foregroundStyle(.white)
        .padding(.horizontal, 16)
        .frame(minHeight: 60)
        .background(AbastevoTheme.ink.ignoresSafeArea(edges: .top))
    }

    private var tour: some View {
        let pages = [
            ("", String(localized: "android.onboarding_compare_title"), String(localized: "android.onboarding_compare_body")),
            ("cloud_off_outlined", String(localized: "android.onboarding_title_offline"), String(localized: "android.onboarding_body_offline")),
            ("camera_alt_outlined", String(localized: "android.onboarding_title_contribute"), String(localized: "android.onboarding_community_body")),
            ("directions_car_outlined", String(localized: "android.onboarding_premium_title"), String(localized: "android.onboarding_premium_body")),
            ("calendar_month_outlined", String(localized: "android.onboarding_title_ready"), String(localized: "android.onboarding_week_body")),
        ]
        let alignment: Alignment = page == 0 ? .leading : .center
        return VStack(spacing: 0) {
            tourProgress(count: pages.count)
            ScrollView {
                VStack(spacing: 16) {
                    if page == 0 {
                        Color.clear
                            .frame(height: typeSize.isAccessibilitySize ? 100 : 180)
                            .overlay { Image("CommunityHero").resizable().scaledToFill() }
                            .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
                            .accessibilityHidden(true)
                            .padding(.bottom, 8)
                    } else if !typeSize.isAccessibilitySize {
                        AbIcon(pages[page].0, size: 48)
                            .foregroundStyle(AbastevoTheme.accentDark)
                            .frame(width: 100, height: 100)
                            .background(AbastevoTheme.ink, in: Circle())
                            .frame(width: 160, height: 160)
                            .background(AbastevoTheme.cardBackground(scheme), in: Circle())
                            .overlay { Circle().strokeBorder(AbastevoTheme.cardBorder(scheme)) }
                            .padding(.top, 40)
                            .padding(.bottom, 12)
                    }
                    Text(pages[page].1)
                        .font(.headlineMedium)
                        .accessibilityAddTraits(.isHeader)
                        .accessibilityFocused($headingFocused)
                        .frame(maxWidth: .infinity, alignment: alignment)
                    Text(pages[page].2)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                        .frame(maxWidth: .infinity, alignment: alignment)
                }
                .multilineTextAlignment(page == 0 ? .leading : .center)
                .frame(maxWidth: 560)
                .padding(16)
                .frame(maxWidth: .infinity)
            }
            .id(page)
            tourActions(last: pages.count - 1)
                .frame(maxWidth: 560)
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
        }
    }

    private func tourProgress(count: Int) -> some View {
        HStack {
            VStack(alignment: .leading, spacing: 6) {
                Text(String(format: String(localized: "android.onboarding_step_counter"), page + 1, count))
                    .font(.labelMedium)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                HStack(spacing: 8) {
                    ForEach(0..<count, id: \.self) { index in
                        Capsule()
                            .fill(index == page ? AbastevoTheme.accent(scheme) : AbastevoTheme.outline(scheme))
                            .frame(width: index == page ? 24 : 8, height: 8)
                    }
                }
                .accessibilityHidden(true)
            }
            Spacer()
            if page < count - 1 {
                Button(String(localized: "android.onboarding_action_skip_intro")) { move(to: count - 1) }
                    .buttonStyle(.abastevoText)
            }
        }
        .padding(.horizontal, 16)
        .padding(.top, 12)
        .frame(minHeight: 60)
    }

    @ViewBuilder
    private func tourActions(last: Int) -> some View {
        if page == 0 {
            VStack(spacing: 8) {
                action(String(localized: "android.onboarding_view_prices"), icon: "arrow_forward", style: .abastevoFilled, perform: openWeeks)
                action(String(localized: "android.onboarding_take_tour")) { move(to: 1) }
            }
        } else {
            VStack(spacing: 8) {
                HStack(spacing: 12) {
                    action(String(localized: "android.action_back")) { move(to: page - 1) }
                    if page == last {
                        action(String(localized: "android.onboarding_action_get_started"), style: .abastevoFilled, perform: openWeeks)
                    } else {
                        action(String(localized: "android.action_next"), style: .abastevoFilled) { move(to: page + 1) }
                    }
                }
                if page == last { skipButton }
            }
        }
    }

    private var skipButton: some View {
        Button(String(localized: "android.onboarding_action_skip")) { viewModel.skipSetup() }
            .buttonStyle(.abastevoText)
            .frame(maxWidth: .infinity)
    }

    private func move(to index: Int) {
        withAnimation(reduceMotion ? nil : .easeInOut(duration: 0.18)) { page = min(4, max(0, index)) }
    }

    private func openWeeks() {
        guard step == .tour else { return }
        expanded = false
        retry = nil
        step = .week
        anp.clearMessages()
        anp.loadCatalog()
    }

    private func setup<Content: View>(city: Bool, @ViewBuilder content: () -> Content) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                HStack(spacing: 12) {
                    stage(String(localized: "android.onboarding_setup_step_week"), icon: city ? "check" : "calendar_month_outlined", active: !city, complete: city)
                    stage(String(localized: "android.onboarding_setup_step_city"), icon: "location_on_outlined", active: city)
                }
                .padding(.bottom, 8)
                Text(city ? String(localized: "android.onboarding_setup_city") : String(localized: "android.onboarding_setup_week"))
                    .font(.headlineMedium)
                    .accessibilityAddTraits(.isHeader)
                    .accessibilityFocused($headingFocused)
                Text(city ? String(localized: "android.onboarding_setup_city_hint") : String(localized: "android.onboarding_setup_week_hint"))
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                content()
            }
            .frame(maxWidth: 560)
            .padding(16)
            .frame(maxWidth: .infinity)
        }
        .id(city)
    }

    private func stage(_ title: String, icon: String, active: Bool, complete: Bool = false) -> some View {
        let reached = active || complete
        return VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                AbIcon(icon, size: 18)
                Text(title).font(.titleSmall)
            }
            .foregroundStyle(reached ? AbastevoTheme.accent(scheme) : AbastevoTheme.muted(scheme))
            Capsule().fill(reached ? AbastevoTheme.accent(scheme) : AbastevoTheme.divider(scheme)).frame(height: 4)
        }
        .frame(maxWidth: .infinity)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(active ? .isSelected : [])
    }

    @ViewBuilder private var weeks: some View {
        if anp.isLoadingCatalog {
            ProgressView(String(localized: "anp.week.loading"))
        } else if let latest = anp.catalog.first, anp.catalogError == nil {
            if let error = anp.syncError, let retry {
                EnergiaCard {
                    Text(error)
                    action(String(localized: "android.action_retry") + " · " + AnpWeekText.compact(retry.week), icon: "refresh") {
                        startImport(retry)
                    }
                }
            }
            weekCard(latest.week, confirmed: false)
            if let note = latest.operationalNote { Text(note).font(.bodySmall) }
            if anp.catalog.count > 1 {
                action(expanded ? String(localized: "android.onboarding_setup_close") : String(localized: "android.onboarding_setup_older"),
                       icon: expanded ? "expand_less" : "expand_more") { expanded.toggle() }
                if expanded {
                    ForEach(anp.catalog.dropFirst()) { entry in
                        action(AnpWeekText.compact(entry.week), icon: "arrow_forward") { confirmation = entry }
                        if let note = entry.operationalNote { Text(note).font(.bodySmall) }
                    }
                }
            }
        } else {
            Text(anp.catalogError ?? String(localized: "android.onboarding_setup_empty"))
            action(String(localized: "android.action_retry"), icon: "refresh") { anp.loadCatalog() }
        }
        skipButton
    }

    private func weekCard(_ week: AnpSurveyWeekRef, confirmed: Bool) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 8) {
                AbIcon(confirmed ? "check" : "calendar_month_outlined", size: 20)
                Text(confirmed ? String(localized: "android.onboarding_setup_week_done") : String(localized: "android.onboarding_setup_latest"))
                    .font(.titleMedium)
            }
            .foregroundStyle(AbastevoTheme.accentDark)
            Text(AnpWeekText.compact(week))
                .font(.headlineSmall)
                .foregroundStyle(.white)
                .accessibilityLabel(AnpWeekText.range(week))
            if !confirmed, let latest = anp.catalog.first {
                action(String(localized: "android.onboarding_setup_use_week"), icon: "arrow_forward", style: .abastevoOnHero) {
                    startImport(latest)
                }
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(LinearGradient(colors: [AbastevoTheme.accentDark.opacity(0.14), .clear], startPoint: .topLeading, endPoint: .bottomTrailing))
        .background(AbastevoTheme.hero(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(.dark))
    }

    private func action(_ title: String, icon: String? = nil, style: AbastevoButtonStyle = .abastevoOutlined,
                        perform: @escaping () -> Void) -> some View {
        Button(action: perform) {
            HStack(spacing: 8) {
                Text(title)
                if let icon { AbIcon(icon, size: 20) }
            }
            .frame(maxWidth: .infinity)
        }
        .buttonStyle(style)
    }

    private func startImport(_ entry: AnpSurveyCatalogEntry) {
        guard step == .week, !anp.isSyncing, anp.catalog.contains(entry) else { return }
        step = .importing(entry)
        retry = entry
        Task {
            if await anp.importForSetup(entry) {
                if let city = viewModel.selectedMunicipality {
                    finish(city: city)
                    if saveFailed { step = .city(entry.week) }
                } else {
                    step = .city(entry.week)
                }
            } else {
                step = .week
            }
        }
    }

    private func finish(openPicker: Bool = false, city: Municipality? = nil) {
        if viewModel.finishSetup(openPicker: openPicker, city: city) {
            IosHaptics.success()
        } else {
            saveFailed = true
        }
    }
}

extension View {
    func historicalWeekConfirmation(_ pending: Binding<AnpSurveyCatalogEntry?>,
                                    confirm: @escaping (AnpSurveyCatalogEntry) -> Void) -> some View {
        alert(String(localized: "android.week_picker_confirm_title"), isPresented: Binding(
            get: { pending.wrappedValue != nil },
            set: { if !$0 { pending.wrappedValue = nil } }
        ), presenting: pending.wrappedValue) { entry in
            Button(String(localized: "android.week_picker_download_week")) { confirm(entry) }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        } message: { entry in
            let question = String(localized: "android.week_picker_confirm_message", defaultValue: "Download and import ANP data for \(AnpWeekText.range(entry.week))? This may take a few minutes.")
            let note = entry.operationalNote.map { String(localized: "android.week_picker_operational_note", defaultValue: "Note: \($0)") }
            Text([question, note].compactMap { $0 }.joined(separator: "\n\n"))
        }
    }
}

public struct PrivacyDocumentSheet: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @State private var confirming = false
    @State private var removalFailed = false

    public var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Text(String(localized: "privacy.controller")).font(.titleSmall)
                    Text(String(localized: "privacy.policy_summary"))
                    if let record = viewModel.acceptedTerms {
                        acceptanceCard(record)
                    }
                    EnergiaCard {
                        Text(String(localized: "android.privacy_rights_heading"))
                            .font(.titleMedium).accessibilityAddTraits(.isHeader)
                        Text(String(localized: "android.privacy_rights_body")).textSelection(.enabled)
                        Button(String(localized: "privacy.ocr_consent")) {
                            viewModel.activeSheet = .trainingConsent
                        }
                    }
                }
                .frame(maxWidth: 640, alignment: .leading)
                .padding(20)
            }
            .rootPageTitle(String(localized: "privacy.policy_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
            .alert(String(localized: "android.terms_revoke_title"), isPresented: $confirming) {
                Button(String(localized: "android.terms_revoke_confirm"), role: .destructive) {
                    removalFailed = !viewModel.revokeTerms()
                }
                Button(String(localized: "android.action_cancel"), role: .cancel) {}
            } message: {
                Text(String(localized: "android.terms_revoke_body"))
            }
        }
    }

    private func acceptanceCard(_ record: TermsAcceptance) -> some View {
        let local = Date(timeIntervalSince1970: TimeInterval(record.acceptedAtMillis) / 1_000)
            .formatted(date: .abbreviated, time: .shortened)
        return EnergiaCard {
            Text(String(localized: "android.terms_record_heading"))
                .font(.titleMedium).accessibilityAddTraits(.isHeader)
            Text(String(format: String(localized: "android.terms_record_accepted"), local))
            Text(TermsDocumentLinks.versions(record.termsVersion, record.privacyVersion))
                .font(.bodySmall).foregroundStyle(.secondary)
            TermsDocumentLinks(includeDeletion: true)
            Button(String(localized: "android.terms_revoke"), role: .destructive) {
                removalFailed = false
                confirming = true
            }
            .buttonStyle(.abastevoOutlined)
            if removalFailed {
                TermsFailureText(message: String(localized: "android.terms_revoke_failed"))
            }
        }
    }
}
