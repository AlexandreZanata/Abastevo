import SwiftUI
import AnpFuelCore

public struct OnboardingFlowView: View {
    @ObservedObject var viewModel: AppStateViewModel

    public var body: some View {
        FirstRunFlow(viewModel: viewModel, anp: viewModel.anpSurvey)
    }
}

/// B-BR-FIRST-01: an introduction that can be skipped, then one question, the city.
private struct FirstRunFlow: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var anp: AnpSurveyModel
    @State private var asksCity = false
    @State private var page = 0
    @State private var started = false

    var body: some View {
        VStack(spacing: 0) {
            chrome
            Group {
                if asksCity {
                    FirstSetupStep(viewModel: viewModel, anp: anp)
                } else {
                    IntroTour(page: $page, start: ask) { viewModel.skipSetup() }
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(AbastevoTheme.screenBackground(scheme))
            AbastevoBottomTabBar(selectedTab: nil) { tab in
                viewModel.skipSetup(keepingDownload: true)
                viewModel.selectTab(tab)
            }
        }
        .onAppear(perform: resume)
    }

    /// Brand over the introduction; the name of the step, with a way back, over the question.
    private var chrome: some View {
        HStack(spacing: 8) {
            if asksCity {
                // The week and its download stay as they are.
                Button { asksCity = false } label: {
                    AbIcon("arrow_back").frame(minWidth: 44, minHeight: 44).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(String(localized: "android.action_back"))
                .padding(.leading, -12)
                Text(String(localized: "android.onboarding_location_top_title")).font(.titleLarge)
            } else {
                AbastevoMark(size: 32)
                Text(String(localized: "brand.name").capitalized).font(.brandTitle)
            }
            Spacer(minLength: 0)
        }
        .foregroundStyle(.white)
        .padding(.horizontal, 16)
        .frame(minHeight: 60)
        .background(AbastevoTheme.ink.ignoresSafeArea(edges: .top))
    }

    private func ask() {
        if !started {
            started = true
            if anp.firstSurvey.phase == .idle { anp.firstRun.start() }
        }
        asksCity = true
    }

    /// An app closed between the download and the answer comes back to the question.
    private func resume() {
        guard !started, let week = anp.displayWeek, anp.activeWeekId == week.id,
              anp.service.store.averages(weekId: week.id)?.isEmpty == false else { return }
        started = true
        anp.firstRun.resume(week)
        asksCity = true
    }
}

// MARK: - Introduction

private struct IntroTour: View {
    private struct Page {
        /// The first page shows the community picture instead.
        var icon: String?
        let title: String
        let text: String
    }

    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @ScaledMetric(relativeTo: .body) private var textScale: CGFloat = 1
    @AccessibilityFocusState private var focused: Int?
    @Binding var page: Int
    let start: () -> Void
    let skip: () -> Void

    private let pages = [
        Page(title: String(localized: "android.onboarding_compare_title"), text: String(localized: "android.onboarding_compare_body")),
        Page(icon: "cloud_off_outlined", title: String(localized: "android.onboarding_title_offline"),
             text: String(localized: "android.onboarding_body_offline")),
        Page(icon: "photo_camera_outlined", title: String(localized: "android.onboarding_title_contribute"),
             text: String(localized: "android.onboarding_community_body")),
        Page(icon: "directions_car_outlined", title: String(localized: "android.onboarding_premium_title"),
             text: String(localized: "android.onboarding_premium_body")),
        Page(icon: "location_on_outlined", title: String(localized: "android.onboarding_title_ready"),
             text: String(localized: "android.onboarding_city_body")),
    ]

    var body: some View {
        GeometryReader { box in
            // On a short display everything scrolls, actions included. Otherwise they stay in reach.
            if box.size.height < 360 * textScale {
                ScrollView { content.frame(minHeight: box.size.height + 240 * textScale) }
            } else {
                content
            }
        }
    }

    private var content: some View {
        VStack(spacing: 12) {
            header
            TabView(selection: $page) {
                ForEach(pages.indices, id: \.self) { index in
                    pageView(pages[index], index: index).tag(index)
                }
            }
            .tabViewStyle(.page(indexDisplayMode: .never))
            actions
        }
        .frame(maxWidth: 560)
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
        .frame(maxWidth: .infinity)
        .onChange(of: page) { _, index in focused = index }
    }

    private var header: some View {
        HStack {
            VStack(alignment: .leading, spacing: 8) {
                Text(String(format: String(localized: "android.onboarding_step_counter"), page + 1, pages.count))
                    .font(.labelMedium)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                HStack(spacing: 8) {
                    ForEach(pages.indices, id: \.self) { index in
                        Capsule()
                            .fill(index == page ? AbastevoTheme.accent(scheme) : AbastevoTheme.outline(scheme))
                            .frame(width: index == page ? 24 : 8, height: 8)
                    }
                }
                .animation(reduceMotion ? nil : .default, value: page)
                .accessibilityHidden(true)
            }
            Spacer()
            if page < pages.count - 1 {
                Button(String(localized: "android.onboarding_action_skip_intro")) { move(to: pages.count - 1) }
                    .buttonStyle(.abastevoText)
            }
        }
        .frame(minHeight: 48)
    }

    /// The text always fits first: the picture shrinks into the room left, then goes away.
    private func pageView(_ content: Page, index: Int) -> some View {
        ViewThatFits(in: .vertical) {
            illustrated(content, index: index, size: 168)
            illustrated(content, index: index, size: 132)
            illustrated(content, index: index, size: 96)
            ScrollView { copy(content, index: index) }
        }
        .frame(maxHeight: .infinity)
    }

    private func illustrated(_ content: Page, index: Int, size: CGFloat) -> some View {
        VStack(spacing: 16) {
            picture(content.icon, size: size)
            copy(content, index: index)
        }
    }

    @ViewBuilder
    private func picture(_ icon: String?, size: CGFloat) -> some View {
        if let icon {
            AbIcon(icon, size: 48 * size / 168)
                .foregroundStyle(AbastevoTheme.accentDark)
                .frame(width: 104 * size / 168, height: 104 * size / 168)
                .background(AbastevoTheme.hero(scheme), in: Circle())
                .frame(width: size, height: size)
                .background(AbastevoTheme.cardBackground(scheme), in: Circle())
                .overlay { Circle().strokeBorder(AbastevoTheme.cardBorder(scheme)) }
                .accessibilityHidden(true)
        } else {
            Color.clear
                .frame(height: size)
                .overlay(alignment: .trailing) { Image(decorative: "CommunityHero").resizable().scaledToFill() }
                .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
        }
    }

    private func copy(_ content: Page, index: Int) -> some View {
        let alignment: Alignment = content.icon == nil ? .leading : .center
        return VStack(spacing: 16) {
            Text(content.title)
                .font(.headlineMedium)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .padding(.top, 8)
                .frame(maxWidth: .infinity, alignment: alignment)
                .accessibilityAddTraits(.isHeader)
                .accessibilityFocused($focused, equals: index)
            Text(content.text)
                .font(.bodyLarge)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .frame(maxWidth: .infinity, alignment: alignment)
        }
        .multilineTextAlignment(content.icon == nil ? .leading : .center)
        .fixedSize(horizontal: false, vertical: true)
    }

    @ViewBuilder
    private var actions: some View {
        if page == 0 {
            VStack(spacing: 8) {
                SetupButton(title: String(localized: "android.onboarding_view_prices"), icon: "arrow_forward", style: .abastevoWideFilled, action: start)
                SetupButton(title: String(localized: "android.onboarding_take_tour")) { move(to: 1) }
            }
        } else if page == pages.count - 1 {
            VStack(spacing: 8) {
                SetupButton(title: String(localized: "android.onboarding_action_get_started"), style: .abastevoWideFilled, action: start)
                SetupButton(title: String(localized: "android.onboarding_action_skip"), action: skip)
            }
        } else {
            HStack(spacing: 12) {
                SetupButton(title: String(localized: "android.action_back")) { move(to: page - 1) }
                SetupButton(title: String(localized: "android.action_next"), style: .abastevoWideFilled) { move(to: page + 1) }
            }
        }
    }

    private func move(to index: Int) {
        withAnimation(reduceMotion ? nil : .default) { page = min(pages.count - 1, max(0, index)) }
    }
}

private struct SetupButton: View {
    let title: String
    var icon: String?
    var style = AbastevoButtonStyle.abastevoWideOutlined
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 8) {
                Text(title).multilineTextAlignment(.center)
                if let icon { AbIcon(icon, size: 20) }
            }
        }
        .buttonStyle(style)
    }
}

// MARK: - City question

/// One question. The survey downloads beside it and can be changed.
private struct FirstSetupStep: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var anp: AnpSurveyModel
    @State private var expanded = false
    @State private var confirmation: AnpSurveyCatalogEntry?
    @State private var saveFailed = false
    /// The device answers. Kept while a failed survey is repeated, so the driver never answers twice.
    @State private var lookup: Task<Void, Never>?
    @State private var resolving = false
    @State private var waiting = false
    @State private var heldCity: Municipality?
    @AccessibilityFocusState private var headingFocused: Bool

    private static let surveyCard = "survey"
    private var survey: FirstSurveyState { anp.firstSurvey }

    var body: some View {
        ScrollViewReader { list in
            ScrollView {
                VStack(spacing: 16) {
                    header
                    question
                    FirstSurveyWeekCard(survey: survey, retry: retry).id(Self.surveyCard)
                    weeks
                }
                .frame(maxWidth: 560)
                .padding(16)
                .frame(maxWidth: .infinity)
            }
            .onChange(of: expanded) { _, open in
                if open { withAnimation { list.scrollTo(Self.surveyCard, anchor: .top) } }
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            GeocodingAttribution().padding(.vertical, 12).background(AbastevoTheme.screenBackground(scheme))
        }
        .onAppear {
            headingFocused = true
            leaveWhenTheCityIsKnown()
        }
        .onChange(of: survey.phase) { _, _ in leaveWhenTheCityIsKnown() }
        .onDisappear { lookup?.cancel() }
        .historicalWeekConfirmation($confirmation, confirm: use)
        .alert(String(localized: "anp.error.save"), isPresented: $saveFailed) {
            Button(String(localized: "android.feed_close"), role: .cancel) {}
        }
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(String(localized: "android.onboarding_setup_city"))
                .font(.headlineMedium)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .accessibilityAddTraits(.isHeader)
                .accessibilityFocused($headingFocused)
            Text(String(localized: "android.onboarding_setup_city_hint"))
                .font(.bodyLarge)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder
    private var question: some View {
        if resolving {
            LoadingStateView(message: waiting ? FirstSurveyStatus.progressText(survey) : String(localized: "android.onboarding_location_resolving"))
        } else {
            VStack(spacing: 12) {
                SetupButton(title: String(localized: "android.onboarding_setup_manual"), icon: "arrow_forward", style: .abastevoWideFilled) {
                    viewModel.chooseSetupCity()
                }
                SetupButton(title: String(localized: "android.onboarding_location_use_device"), icon: "my_location", action: locate)
            }
        }
    }

    @ViewBuilder
    private var weeks: some View {
        let needsChoice = survey.phase == .needsChoice
        let others = survey.otherWeeks
        if !others.isEmpty, !needsChoice {
            SetupButton(
                title: expanded ? String(localized: "android.onboarding_survey_keep") : String(localized: "android.onboarding_survey_change"),
                icon: expanded ? "expand_less" : "expand_more"
            ) { withAnimation { expanded.toggle() } }
        }
        if !others.isEmpty, expanded || needsChoice {
            ForEach(others) { entry in
                SetupButton(title: label(entry), icon: "arrow_forward") {
                    if survey.needsConfirmation(entry) { confirmation = entry } else { use(entry) }
                }
            }
        } else {
            Button(String(localized: "android.onboarding_action_skip")) { viewModel.skipSetup() }.buttonStyle(.abastevoText)
        }
    }

    private func label(_ entry: AnpSurveyCatalogEntry) -> String {
        let range = AnpWeekText.compact(entry.week)
        guard entry == survey.catalog.first else { return range }
        return range + " · " + String(localized: "android.onboarding_setup_latest")
    }

    private func use(_ entry: AnpSurveyCatalogEntry) {
        expanded = false
        anp.firstRun.select(entry)
        continueWithHeldCity()
    }

    private func retry() {
        anp.firstRun.retry()
        continueWithHeldCity()
    }

    private func locate() {
        guard !resolving else { return }
        resolving = true
        lookup = Task {
            let city = await viewModel.deviceCity()
            guard !Task.isCancelled else { return }
            if let city { await finish(with: city) } else {
                resolving = false
                viewModel.chooseSetupCity()
            }
        }
    }

    private func continueWithHeldCity() {
        guard let city = heldCity, !resolving else { return }
        resolving = true
        lookup = Task { await finish(with: city) }
    }

    /// BR-006: a city is only saved against an imported survey.
    private func finish(with city: Municipality) async {
        heldCity = nil
        waiting = anp.firstSurvey.isRunning
        let settled = await anp.firstRun.settled()
        guard !Task.isCancelled else { return }
        waiting = false
        resolving = false
        guard settled.phase == .ready else { heldCity = city; return }
        save(city)
    }

    /// A city restored before the first survey needs no question; the one being looked up wins.
    private func leaveWhenTheCityIsKnown() {
        guard survey.phase == .ready, !resolving, let city = viewModel.selectedMunicipality else { return }
        save(city)
    }

    private func save(_ city: Municipality) {
        if viewModel.finishSetup(city: city) { IosHaptics.success() } else { saveFailed = true }
    }
}

/// Black card with the survey that comes by itself: its dates, what it is doing and, after a failure, a retry.
private struct FirstSurveyWeekCard: View {
    @Environment(\.colorScheme) private var scheme
    let survey: FirstSurveyState
    let retry: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(name).font(.titleMedium).foregroundStyle(AbastevoTheme.accentDark)
            if let week = survey.week {
                Text(AnpWeekText.compact(week)).font(.headlineSmall).accessibilityLabel(AnpWeekText.range(week))
            } else if survey.phase == .needsChoice {
                Text(String(localized: "android.onboarding_setup_week")).font(.headlineSmall)
            }
            HStack(spacing: 8) {
                if survey.isRunning { ProgressView().controlSize(.small).tint(AbastevoTheme.accentDark) }
                Text(status).font(.bodyMedium)
            }
            .accessibilityElement(children: .combine)
            if survey.phase == .failed {
                Button(action: retry) { Text(String(localized: "android.action_retry")).frame(maxWidth: .infinity) }
                    .buttonStyle(.abastevoOnHero)
                    .padding(.top, 8)
            }
        }
        .foregroundStyle(AbastevoTheme.paper)
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(16)
        .background(LinearGradient(colors: [AbastevoTheme.accentDark.opacity(0.14), .clear], startPoint: .topLeading, endPoint: .bottomTrailing))
        .background(AbastevoTheme.hero(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(.dark))
        .onChange(of: survey.phase) { _, _ in UIAccessibility.post(notification: .announcement, argument: status) }
    }

    private var name: String {
        let title = String(localized: "android.onboarding_setup_week_done")
        return survey.isLatest ? title + " · " + String(localized: "android.onboarding_setup_latest") : title
    }

    private var status: String {
        switch survey.phase {
        case .idle, .discovering: return String(localized: "android.onboarding_survey_finding")
        case .needsChoice: return String(localized: "android.onboarding_setup_week_hint")
        case .importing: return String(localized: "android.onboarding_survey_downloading")
        case .ready: return String(localized: "android.onboarding_survey_ready")
        case .failed: return survey.error ?? String(localized: "anp.error.download")
        }
    }
}

/// The first download as seen by a screen that waits for it, with its week and a retry.
struct FirstSurveyStatus: View {
    let survey: FirstSurveyState
    let retry: () -> Void
    /// Opens the week list, where the screen can use another week.
    var chooseWeek: (() -> Void)?

    static func progressText(_ survey: FirstSurveyState) -> String {
        guard let week = survey.week else { return String(localized: "android.onboarding_survey_finding") }
        return String(format: String(localized: "android.onboarding_setup_import"), AnpWeekText.compact(week))
    }

    var body: some View {
        if survey.phase == .failed {
            VStack(spacing: 0) {
                ErrorStateView(message: reason, retry: retry)
                // Without a known week there is nothing to change; the retry finds the list again.
                if let chooseWeek, survey.week != nil {
                    Button(String(localized: "android.onboarding_survey_change"), action: chooseWeek)
                        .buttonStyle(.abastevoOutlined)
                        .padding(.bottom, 16)
                }
            }
            .frame(maxWidth: .infinity)
            .onAppear { UIAccessibility.post(notification: .announcement, argument: reason) }
        } else {
            LoadingStateView(message: Self.progressText(survey))
        }
    }

    private var reason: String {
        let week = survey.week.map { String(format: String(localized: "android.prices_survey_week_label"), AnpWeekText.compact($0)) }
        return [week, survey.error ?? String(localized: "anp.error.download")].compactMap { $0 }.joined(separator: "\n")
    }
}

/// Whose data finds the city of the device.
struct GeocodingAttribution: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        Text(String(localized: "android.geocoding_osm_attribution"))
            .font(.labelSmall)
            .foregroundStyle(AbastevoTheme.muted(scheme))
            .multilineTextAlignment(.center)
            .frame(maxWidth: .infinity)
            .padding(.horizontal, 16)
    }
}
