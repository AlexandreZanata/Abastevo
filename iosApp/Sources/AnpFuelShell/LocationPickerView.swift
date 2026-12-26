import SwiftUI
import AnpFuelCore

/// The city of one form. Choosing it leaves the city of the app as it is and needs no survey week.
struct FormCityChoice {
    let current: Municipality?
    let choose: (Municipality) -> Void
}

/// Android's two steps: the state, then its municipalities. The first field also finds a city directly.
public struct LocationPickerSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    var linkedCity: Municipality?
    var form: FormCityChoice?

    public var body: some View {
        LocationPicker(viewModel: viewModel, anp: viewModel.anpSurvey, linkedCity: linkedCity, form: form) { dismiss() }
    }
}

private struct LocationPicker: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var anp: AnpSurveyModel
    let linkedCity: Municipality?
    let form: FormCityChoice?
    let close: () -> Void
    @State private var appliedLink = false
    @State private var query = ""
    @State private var state: BrazilianState?
    @State private var resolving = false
    @State private var failure: String?
    /// The city that could not be saved, for another try.
    @State private var unsaved: Municipality?
    @State private var lookup: Task<Void, Never>?
    /// B-BR-FIRST-01: chosen before its survey was ready. It is saved without another tap.
    @State private var awaiting: Municipality?
    /// Chosen without any survey on its way: the driver picks a week first.
    @State private var needsWeek: Municipality?
    @State private var showWeeks = false
    @State private var withoutPrices: Set<String> = []
    @State private var emptyPriceState: BrazilianState?

    var body: some View {
        NavigationStack {
            Group {
                if awaiting != nil {
                    FirstSurveyStatus(survey: anp.firstSurvey, retry: { anp.firstRun.retry() }, chooseWeek: chooseWeek)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    list
                }
            }
            .sheet(isPresented: $showWeeks, onDismiss: saveWithNewWeek) {
                WeekPickerSheetView(viewModel: viewModel, inSheet: true).abastevoDefaults()
            }
            .rootPageTitle(String(localized: "android.location_picker_title"))
            .lightsTab(viewModel.selectedTab == .map ? .map : nil)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { PageBackButton(action: back) }
            }
        }
        .onAppear(perform: openLink)
        .onDisappear { lookup?.cancel() }
        .onChange(of: anp.firstSurvey.phase) { _, _ in surveyChanged() }
        .task(id: "\(state?.rawValue ?? "")|\(anp.displayWeek?.id ?? "")") {
            withoutPrices = []
            emptyPriceState = nil
            guard let state, form == nil else { return }
            let coverage = await anp.citiesWithoutPrices(in: state)
            guard !Task.isCancelled else { return }
            withoutPrices = coverage.missing
            emptyPriceState = coverage.emptyState ? state : nil
        }
    }

    private var list: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                VStack(alignment: .leading, spacing: 12) {
                    if state == nil { deviceCity }
                    SearchField(
                        placeholder: state == nil ? String(localized: "android.location_search_state_hint")
                            : String(localized: "android.location_search_municipality_hint"),
                        text: $query, showsIcon: false
                    )
                    if let failure { failed(failure) }
                    if state != nil || !states.isEmpty {
                        Text(state.map { String(format: String(localized: "android.location_municipality_label"), $0.fullName) }
                             ?? String(localized: "android.location_state_label"))
                            .font(.titleSmall)
                            .foregroundStyle(AbastevoTheme.muted(scheme))
                            .accessibilityAddTraits(.isHeader)
                    }
                    if state == nil, let city = current {
                        Text(String(format: String(localized: "android.location_current_selection"), city.name, city.state.rawValue))
                            .font(.bodyMedium)
                            .foregroundStyle(AbastevoTheme.primary(scheme))
                    }
                }
                .padding(.horizontal, 16)
                .padding(.top, 8)
                .padding(.bottom, 12)
                LongRows(spacing: 0) { results }
            }
            .frame(maxWidth: 820, alignment: .leading)
            .frame(maxWidth: .infinity)
        }
        .scrollDismissesKeyboard(.interactively)
        .onChange(of: state) { _, _ in clearFailure() }
        .onChange(of: query) { _, _ in clearFailure() }
    }

    @ViewBuilder
    private func failed(_ message: String) -> some View {
        Text(message).font(.bodySmall).foregroundStyle(AbastevoTheme.error(scheme))
        if let unsaved {
            Button(String(localized: "android.action_retry")) { choose(unsaved) }.buttonStyle(.abastevoText)
        }
    }

    private func clearFailure() {
        failure = nil
        unsaved = nil
    }

    @ViewBuilder
    private var deviceCity: some View {
        Button(action: useDeviceCity) {
            HStack(spacing: 8) {
                if resolving { ProgressView() } else { AbIcon("my_location", size: 20) }
                Text(resolving ? String(localized: "android.location_resolving_current") : String(localized: "android.location_use_current"))
            }
        }
        .buttonStyle(.abastevoWideOutlined)
        .disabled(resolving)
    }

    // MARK: Rows

    private var term: String { query.trimmingCharacters(in: .whitespacesAndNewlines) }

    private var states: [BrazilianState] {
        BrazilianState.allCases.filter {
            term.isEmpty || $0.fullName.localizedStandardContains(term) || $0.rawValue.localizedCaseInsensitiveContains(term)
        }.sorted { $0.rawValue < $1.rawValue }
    }

    @ViewBuilder
    private var results: some View {
        if viewModel.municipalityCatalog.count == 0 {
            EmptyStateCard(message: String(localized: "city.search.unavailable")).padding(16)
        } else if let state {
            cities(of: state)
        } else {
            let matches = states
            // BR-007: a city needs two letters.
            let found = term.count < 2 ? [] : viewModel.municipalityCatalog.search(query: query, state: nil)
            if matches.isEmpty, found.isEmpty {
                EmptyStateCard(message: String(localized: "android.location_search_no_matches")).padding(16)
            }
            ForEach(matches) { state in
                PlaceRow(title: state.fullName, detail: state.rawValue) {
                    self.state = state
                    query = ""
                }
            }
            ForEach(found) { city in
                PlaceRow(
                    title: city.name, detail: city.state.fullName + " · " + city.state.rawValue, selected: isSelected(city)
                ) { choose(city) }
            }
        }
    }

    @ViewBuilder
    private func cities(of state: BrazilianState) -> some View {
        let sections = CityListSection.group(viewModel.municipalityCatalog.search(query: query, state: state))
        let unfiltered = query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        if form == nil, unfiltered, emptyPriceState == state || sections.isEmpty {
            EmptyStateCard(message: String(localized: "android.location_empty_state")).padding(16)
        } else if sections.isEmpty {
            EmptyStateCard(message: String(localized: "android.location_search_no_matches")).padding(16)
        }
        ForEach(sections, id: \.letter) { section in
            Text(section.letter)
                .font(.titleSmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .padding(.horizontal, 16)
                .padding(.vertical, 4)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(scheme == .dark ? Color(hex: 0x26272A) : AbastevoTheme.paper)
                .accessibilityAddTraits(.isHeader)
            ForEach(section.cities) { city in
                let missing = withoutPrices.contains(AnpTextNormalizer.municipality(city.name))
                PlaceRow(
                    title: city.name, detail: missing ? String(localized: "android.location_no_data_this_week") : nil,
                    selected: isSelected(city)
                ) { choose(city) }
            }
        }
    }

    private var current: Municipality? { form == nil ? viewModel.selectedMunicipality : form?.current }
    private func isSelected(_ city: Municipality) -> Bool { city.ibgeCode == current?.ibgeCode }

    // MARK: Choice

    private func back() {
        if awaiting != nil {
            awaiting = nil
        } else if state != nil {
            state = nil
            query = ""
        } else {
            close()
        }
    }

    private func openLink() {
        guard !appliedLink, let linkedCity else { return }
        appliedLink = true
        state = linkedCity.state
        query = linkedCity.name
    }

    /// BR-006: a city is only saved against an imported survey, never against another than the one on its way.
    private func choose(_ city: Municipality) {
        lookup?.cancel()
        resolving = false
        clearFailure()
        if let form {
            form.choose(city)
            close()
        } else if anp.firstSurvey.holdsCityChoice {
            awaiting = city
        } else if viewModel.selectMunicipality(city) {
            close()
        } else if anp.displayWeek == nil {
            needsWeek = city
            showWeeks = true
        } else {
            failure = String(localized: "anp.error.save")
            unsaved = city
        }
    }

    private func surveyChanged() {
        guard let city = awaiting, !anp.firstSurvey.holdsCityChoice else { return }
        awaiting = nil
        choose(city)
    }

    private func chooseWeek() {
        needsWeek = awaiting
        showWeeks = true
    }

    private func saveWithNewWeek() {
        guard let city = needsWeek else { return }
        needsWeek = nil
        // Closed without a week: the list, or the failed download, is still there.
        guard anp.displayWeek != nil, !anp.firstSurvey.holdsCityChoice else { return }
        awaiting = nil
        choose(city)
    }

    private func useDeviceCity() {
        guard !resolving else { return }
        clearFailure()
        resolving = true
        lookup = Task {
            let city = await viewModel.deviceCity()
            guard !Task.isCancelled else { return }
            resolving = false
            if let city { choose(city) } else { failure = String(localized: "android.location_current_failed") }
        }
    }
}

/// Municipalities under their first letter, accents aside.
struct CityListSection {
    let letter: String
    let cities: [Municipality]

    static func group(_ cities: [Municipality]) -> [CityListSection] {
        Dictionary(grouping: cities) { city -> String in
            let first = city.name.folding(options: .diacriticInsensitive, locale: Locale(identifier: "pt_BR")).prefix(1).uppercased()
            return first >= "A" && first <= "Z" ? first : "#"
        }
        .sorted { $0.key < $1.key }
        .map { CityListSection(letter: $0.key, cities: $0.value) }
    }
}

private struct PlaceRow: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    let detail: String?
    var selected = false
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            VStack(spacing: 0) {
                HStack {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(title).font(.bodyLarge).foregroundStyle(AbastevoTheme.primary(scheme))
                        if let detail { Text(detail).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme)) }
                    }
                    .multilineTextAlignment(.leading)
                    Spacer()
                    if selected { AbIcon("check").foregroundStyle(AbastevoTheme.primary(scheme)) }
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 8)
                .frame(minHeight: 56)
                RowDivider()
            }
            .background(AbastevoTheme.cardBackground(scheme))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}
