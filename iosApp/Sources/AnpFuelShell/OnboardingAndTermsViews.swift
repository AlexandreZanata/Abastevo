import SwiftUI
import AnpFuelCore

/// Terms precede both first-run entry points.
public struct TermsGateView: View {
    @ObservedObject var viewModel: AppStateViewModel
    @State private var hasReadSummary = false

    @State private var declined = false
    @State private var saveFailed = false

    public var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    if declined {
                        Text(String(localized: "terms.declined"))
                            .font(.headline)
                            .accessibilityAddTraits(.isHeader)
                        Button(String(localized: "terms.review_again")) { declined = false }
                            .buttonStyle(.borderedProminent)
                            .tint(AbastevoTheme.ink)
                    } else {
                        termsContent
                    }
                }
                .frame(maxWidth: 640, alignment: .leading)
                .padding(20)
            }
            .navigationTitle(String(localized: "onboarding.terms_navigation"))
        }
    }

    @ViewBuilder
    private var termsContent: some View {
        HStack(spacing: 12) {
            Text(String(localized: "onboarding.brand_initial"))
                .font(.system(size: 28, weight: .black, design: .rounded))
                .foregroundStyle(AbastevoTheme.accentDark)
                .frame(width: 48, height: 48)
                .background(AbastevoTheme.ink)
                .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
            VStack(alignment: .leading, spacing: 2) {
                Text(String(localized: "brand.name"))
                    .font(.title2.bold())
                Text(String(localized: "onboarding.tagline"))
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
        }

        EnergiaCard {
            Text(String(localized: "android.terms_gate_title"))
                .font(.headline)
                .accessibilityAddTraits(.isHeader)
            Text(String(localized: "android.terms_gate_intro"))
            if viewModel.termsDocumentsChanged {
                Text(String(localized: "android.terms_gate_changed")).bold()
            }
            Label(String(localized: "android.terms_gate_point_purpose"), systemImage: "fuelpump")
            Label(String(localized: "android.terms_gate_point_community"), systemImage: "person.2")
            Label(String(localized: "android.terms_gate_point_privacy"), systemImage: "lock.shield")
        }
        EnergiaCard {
            Text(String(localized: "onboarding.terms_title")).font(.headline)
            Text(String(localized: "onboarding.operator_summary")).font(.footnote).foregroundStyle(.secondary)
            TermsDocumentLinks(includeDeletion: false)
            Text(TermsDocumentLinks.versions(TermsAcceptance.currentTerms, TermsAcceptance.currentPrivacy))
                .font(.footnote).foregroundStyle(.secondary)
        }

        Toggle(String(localized: "android.terms_gate_check"), isOn: $hasReadSummary)
            .onChange(of: hasReadSummary) { _, checked in if checked { saveFailed = false } }
        Text(String(localized: "android.terms_gate_optional_note"))
            .font(.footnote)
            .foregroundStyle(.secondary)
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
            Text(String(localized: "android.terms_gate_accept"))
                .font(.headline)
                .frame(maxWidth: .infinity)
                .padding(.vertical, 14)
        }
        .buttonStyle(.borderedProminent)
        .tint(AbastevoTheme.ink)
        .disabled(!hasReadSummary)
        Button {
            hasReadSummary = false
            saveFailed = false
            declined = true
        } label: {
            Text(String(localized: "terms.decline")).frame(maxWidth: .infinity, minHeight: 44)
        }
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
    @State private var failedAddress: String?
    let includeDeletion: Bool

    static func versions(_ terms: String, _ privacy: String) -> String {
        String(format: String(localized: "android.terms_gate_versions"), terms, privacy)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            document(String(localized: "android.terms_gate_read_terms"), "https://abastevo.com.br/termos/")
            document(String(localized: "android.terms_gate_read_privacy"), "https://abastevo.com.br/privacidade/")
            if includeDeletion {
                document(String(localized: "android.privacy_external_deletion"), "https://abastevo.com.br/excluir-conta/")
            }
            if let failedAddress {
                TermsFailureText(message: String(format: String(localized: "android.terms_gate_open_failed"), failedAddress))
            }
        }
    }

    private func document(_ title: String, _ address: String) -> some View {
        Button {
            failedAddress = nil
            guard let url = URL(string: address) else {
                failedAddress = address
                return
            }
            openURL(url) { accepted in
                if !accepted { failedAddress = address }
            }
        } label: {
            Label(title, systemImage: "arrow.up.right.square")
                .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
        }
        .accessibilityAddTraits(.isLink)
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
        NavigationStack {
            Group {
                switch step {
                case .tour:
                    tour
                case .week:
                    setup(city: false) { weeks }
                case .importing(let entry):
                    setup(city: false) {
                        Text(String(localized: "android.onboarding_setup_import", defaultValue: "Preparing prices for \(AnpWeekText.range(entry.week))…"))
                            .font(.headline)
                        AnpSyncStatusView(anp: anp)
                    }
                case .city(let week):
                    setup(city: true) {
                        weekCard(week, confirmed: true)
                        if resolvingCity {
                            ProgressView(String(localized: "android.onboarding_location_resolving"))
                        } else {
                            action(String(localized: "android.onboarding_setup_manual"), symbol: "arrow.right", primary: true) {
                                finish(openPicker: true)
                            }
                            action(String(localized: "android.onboarding_location_use_device"), symbol: "location") {
                                guard !resolvingCity else { return }
                                resolvingCity = true
                                Task {
                                    let city = await viewModel.deviceCity()
                                    resolvingCity = false
                                    finish(openPicker: city == nil, city: city)
                                }
                            }
                            Text(String(localized: "android.onboarding_location_permission_rationale"))
                                .font(.footnote).foregroundStyle(.secondary)
                        }
                    }
                }
            }
            .background(AbastevoTheme.screenBackground(scheme).ignoresSafeArea())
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
        }
    }

    private var tour: some View {
        let pages = [
            ("", String(localized: "android.onboarding_compare_title"), String(localized: "android.onboarding_compare_body")),
            ("icloud.slash", String(localized: "android.onboarding_title_offline"), String(localized: "android.onboarding_body_offline")),
            ("camera", String(localized: "android.onboarding_title_contribute"), String(localized: "android.onboarding_community_body")),
            ("car.2", String(localized: "android.onboarding_premium_title"), String(localized: "android.onboarding_premium_body")),
            ("calendar", String(localized: "android.onboarding_title_ready"), String(localized: "android.onboarding_week_body")),
        ]
        return ScrollView {
            VStack(spacing: 20) {
                HStack {
                    Text(String(localized: "brand.name")).font(.title3.bold())
                    Spacer()
                    if page < pages.count - 1 {
                        Button(String(localized: "android.onboarding_action_skip_intro")) { move(to: 4) }
                            .buttonStyle(.bordered)
                    }
                }
                ProgressView(value: Double(page + 1), total: Double(pages.count))
                    .tint(AbastevoTheme.accent(scheme))
                    .accessibilityLabel(String(localized: "onboarding.step_count", defaultValue: "Step \((page + 1).formatted()) of 5"))
                if page == 0 {
                    Color.clear
                        .frame(height: typeSize.isAccessibilitySize ? 100 : 200)
                        .overlay { Image("CommunityHero").resizable().scaledToFill() }
                        .clipShape(RoundedRectangle(cornerRadius: 16))
                        .accessibilityHidden(true)
                } else if !typeSize.isAccessibilitySize {
                    Image(systemName: pages[page].0)
                        .font(.system(size: 54, weight: .medium))
                        .foregroundStyle(AbastevoTheme.accentDark)
                        .frame(width: 132, height: 132)
                        .background(AbastevoTheme.ink, in: Circle())
                        .accessibilityHidden(true)
                }
                Text(pages[page].1)
                    .font(.title.bold())
                    .accessibilityAddTraits(.isHeader)
                    .accessibilityFocused($headingFocused)
                    .frame(maxWidth: .infinity, alignment: page == 0 ? .leading : .center)
                Text(pages[page].2)
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, alignment: page == 0 ? .leading : .center)
                VStack(spacing: 12) {
                    if page == 0 {
                        action(String(localized: "android.onboarding_view_prices"), symbol: "arrow.right", primary: true, perform: openWeeks)
                        action(String(localized: "android.onboarding_take_tour"), symbol: "safari") { move(to: 1) }
                    } else if page == pages.count - 1 {
                        action(String(localized: "android.onboarding_action_get_started"), symbol: "calendar", primary: true, perform: openWeeks)
                        action(String(localized: "android.onboarding_action_skip"), symbol: "forward") { viewModel.skipSetup() }
                    } else {
                        action(String(localized: "android.action_next"), symbol: "arrow.right", primary: true) { move(to: page + 1) }
                    }
                    if page > 0 {
                        action(String(localized: "android.action_back"), symbol: "arrow.left") { move(to: page - 1) }
                    }
                }
            }
            .multilineTextAlignment(page == 0 ? .leading : .center)
            .frame(maxWidth: 560)
            .padding(20)
            .frame(maxWidth: .infinity)
        }
        .id(page)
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
            VStack(alignment: .leading, spacing: 18) {
                HStack(spacing: 14) {
                    stage(String(localized: "android.onboarding_setup_step_week"), icon: city ? "checkmark" : "calendar", active: !city, complete: city)
                    stage(String(localized: "android.onboarding_setup_step_city"), icon: "mappin", active: city)
                }
                Text(city ? String(localized: "android.onboarding_setup_city") : String(localized: "android.onboarding_setup_week"))
                    .font(.title.bold())
                    .accessibilityAddTraits(.isHeader)
                    .accessibilityFocused($headingFocused)
                Text(city ? String(localized: "android.onboarding_setup_city_hint") : String(localized: "android.onboarding_setup_week_hint"))
                    .foregroundStyle(.secondary)
                content()
            }
            .frame(maxWidth: 560)
            .padding(20)
            .frame(maxWidth: .infinity)
        }
        .id(city)
    }

    private func stage(_ title: String, icon: String, active: Bool, complete: Bool = false) -> some View {
        VStack(alignment: .leading) {
            Label(title, systemImage: icon).font(.subheadline.bold())
            Capsule().frame(height: 4)
        }
        .foregroundStyle(active || complete ? AbastevoTheme.accent(scheme) : Color.secondary)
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
                    action(String(localized: "android.action_retry") + " · " + AnpWeekText.compact(retry.week), symbol: "arrow.clockwise") {
                        startImport(retry)
                    }
                }
            }
            weekCard(latest.week, confirmed: false)
            if let note = latest.operationalNote { Text(note).font(.footnote) }
            if anp.catalog.count > 1 {
                action(expanded ? String(localized: "android.onboarding_setup_close") : String(localized: "android.onboarding_setup_older"),
                       symbol: expanded ? "chevron.up" : "chevron.down") { expanded.toggle() }
                if expanded {
                    ForEach(anp.catalog.dropFirst()) { entry in
                        action(AnpWeekText.range(entry.week), symbol: "arrow.right") { confirmation = entry }
                        if let note = entry.operationalNote { Text(note).font(.footnote) }
                    }
                }
            }
        } else {
            Text(anp.catalogError ?? String(localized: "android.onboarding_setup_empty"))
            action(String(localized: "android.action_retry"), symbol: "arrow.clockwise") { anp.loadCatalog() }
        }
        action(String(localized: "android.onboarding_action_skip"), symbol: "forward") { viewModel.skipSetup() }
        action(String(localized: "android.action_back"), symbol: "arrow.left") { step = .tour }
    }

    private func weekCard(_ week: AnpSurveyWeekRef, confirmed: Bool) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            Label(confirmed ? String(localized: "android.onboarding_setup_week_done") : String(localized: "android.onboarding_setup_latest"),
                  systemImage: confirmed ? "checkmark.circle" : "calendar")
                .font(.headline).foregroundStyle(AbastevoTheme.accentDark)
            Text(AnpWeekText.range(week)).font(.title2.bold()).foregroundStyle(.white)
            if !confirmed, let latest = anp.catalog.first {
                action(String(localized: "android.onboarding_setup_use_week"), symbol: "arrow.right", primary: true, inverted: true) {
                    startImport(latest)
                }
            }
        }
        .padding(20)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(LinearGradient(colors: [AbastevoTheme.accentDark.opacity(0.14), .clear], startPoint: .topLeading, endPoint: .bottomTrailing))
        .background(scheme == .dark ? AbastevoTheme.darkElevated : AbastevoTheme.ink)
        .clipShape(RoundedRectangle(cornerRadius: 16))
    }

    private func action(_ title: String, symbol: String, primary: Bool = false, inverted: Bool = false,
                        perform: @escaping () -> Void) -> some View {
        let light = inverted || scheme == .dark
        let fill = light ? AbastevoTheme.mist : AbastevoTheme.ink
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        return Button(action: perform) {
            Label(title, systemImage: symbol)
                .font(.headline).multilineTextAlignment(.center)
                .foregroundStyle(primary ? (light ? Color.black : Color.white) : Color.primary)
                .padding(.horizontal, 14).padding(.vertical, 10)
                .frame(maxWidth: .infinity, minHeight: 48)
                .background(primary ? fill : .clear, in: shape)
                .overlay(shape.stroke(primary ? Color.clear : Color.secondary, lineWidth: 1))
                .contentShape(shape)
        }
        .buttonStyle(.plain)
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
            Button(String(localized: "android.onboarding_action_sync_now")) { confirm(entry) }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        } message: { entry in
            Text(String(localized: "android.week_picker_confirm_message", defaultValue: "Download and import ANP data for \(AnpWeekText.range(entry.week))? This may take a few minutes."))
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
                    Text(String(localized: "privacy.controller")).font(.subheadline.bold())
                    Text(String(localized: "privacy.policy_summary"))
                    if let record = viewModel.acceptedTerms {
                        acceptanceCard(record)
                    }
                    EnergiaCard {
                        Text(String(localized: "android.privacy_rights_heading"))
                            .font(.headline).accessibilityAddTraits(.isHeader)
                        Text(String(localized: "android.privacy_rights_body")).textSelection(.enabled)
                        Button(String(localized: "privacy.ocr_consent")) {
                            viewModel.activeSheet = .trainingConsent
                        }
                    }
                }
                .frame(maxWidth: 640, alignment: .leading)
                .padding(20)
            }
            .navigationTitle(String(localized: "privacy.policy_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(String(localized: "android.feed_close")) { dismiss() }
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
                .font(.headline).accessibilityAddTraits(.isHeader)
            Text(String(format: String(localized: "android.terms_record_accepted"), local))
            Text(TermsDocumentLinks.versions(record.termsVersion, record.privacyVersion))
                .font(.footnote).foregroundStyle(.secondary)
            TermsDocumentLinks(includeDeletion: true)
            Button(String(localized: "android.terms_revoke"), role: .destructive) {
                removalFailed = false
                confirming = true
            }
            .buttonStyle(.bordered)
            if removalFailed {
                TermsFailureText(message: String(localized: "android.terms_revoke_failed"))
            }
        }
    }
}
