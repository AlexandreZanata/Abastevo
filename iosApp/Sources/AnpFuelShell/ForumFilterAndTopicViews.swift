import SwiftUI
import AnpFuelCore

/// Android `ForumFilterDialog`: optional state, IBGE municipality, fuel and station, plus the publication kind.
/// The category stays on the feed picker; local text search keeps covering loaded entries.
@MainActor
struct ForumFeedFilterSheet: View {
    @Environment(\.dismiss) private var dismiss
    let city: Municipality?
    let onApply: (ForumFeedFilters) -> Void
    @State private var kind: ForumPublicPost.Kind?
    @State private var uf: String?
    @State private var municipality: String
    @State private var fuel: ForumFuelProduct?
    @State private var station: String
    @State private var issue: ForumFilterIssue?

    init(current: ForumFeedFilters, city: Municipality?, onApply: @escaping (ForumFeedFilters) -> Void) {
        self.city = city
        self.onApply = onApply
        _kind = State(initialValue: current.kind)
        _uf = State(initialValue: current.uf)
        _municipality = State(initialValue: current.municipalityIbge.map { String($0) } ?? "")
        _fuel = State(initialValue: current.fuelProduct)
        _station = State(initialValue: current.stationId ?? "")
    }

    var body: some View {
        NavigationStack {
            CardPage {
                ChipPicker(
                    title: String(localized: "forum.filter.kind", defaultValue: "Publication type"),
                    values: [nil] + ForumPublicPost.Kind.allCases.map(Optional.some), selection: $kind
                ) { option in
                    option.map(ForumFilterLabels.kind) ?? String(localized: "forum.filter.all_kinds", defaultValue: "All publication types")
                }
                CardPicker(String(localized: "android.forum_topic_region_label", defaultValue: "State (UF) (optional)"), selection: $uf) {
                    Text(String(localized: "android.forum_filter_all_ufs", defaultValue: "All states")).tag(Optional<String>.none)
                    ForEach(ForumRegionRules.states, id: \.self) { state in
                        Text(verbatim: state).tag(Optional(state))
                    }
                }
                FormField(String(localized: "android.forum_filter_ibge", defaultValue: "Municipality IBGE code (optional)"), text: $municipality)
                    .keyboardType(.numberPad)
                    .onChange(of: municipality) { _, value in
                        let digits = String(value.filter(\.isASCII).filter(\.isNumber).prefix(7))
                        if digits != value { municipality = digits }
                        issue = nil
                    }
                if let city, ForumRegionRules.statePrefixes[city.state.rawValue] != nil {
                    Button(String(localized: "forum.filter.use_city", defaultValue: "Use the selected city")) {
                        uf = city.state.rawValue
                        municipality = city.ibgeCode
                        issue = nil
                    }
                }
                ForumFuelChips(fuel: $fuel)
                FormField(String(localized: "android.forum_filter_station", defaultValue: "Station ID (optional)"), text: $station)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .onChange(of: station) { _, value in
                        if value.count > 36 { station = String(value.prefix(36)) }
                        issue = nil
                    }
                if let issue {
                    Text(ForumFilterLabels.issue(issue)).foregroundStyle(AbastevoTheme.errorRed)
                }
                Button(String(localized: "android.occurrence_apply")) { apply() }
                    .buttonStyle(.abastevoWideFilled)
                Button(String(localized: "android.occurrence_clear"), role: .destructive) {
                    onApply(ForumFeedFilters())
                    dismiss()
                }
            }
            .rootPageTitle(String(localized: "android.forum_filters_title", defaultValue: "Filter publications"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(String(localized: "android.action_cancel")) { dismiss() }
                }
            }
        }
    }

    private func apply() {
        let parsed = ForumFeedFilters.parse(
            category: nil, kind: kind, uf: uf, municipality: municipality, fuelProduct: fuel, station: station
        )
        switch parsed {
        case .success(let filters):
            onApply(filters)
            dismiss()
        case .failure(let failure):
            issue = failure
        }
    }
}

/// State and city code of a topic.
struct ForumRegionFields: View {
    @Binding var uf: String?
    @Binding var municipality: String

    var body: some View {
        VStack(spacing: 16) {
            CardPicker(String(localized: "android.forum_topic_region_label", defaultValue: "State (UF) (optional)"), selection: $uf) {
                Text(String(localized: "android.forum_filter_all_ufs", defaultValue: "All states")).tag(Optional<String>.none)
                ForEach(ForumRegionRules.states, id: \.self) { state in
                    Text(verbatim: state).tag(Optional(state))
                }
            }
            FormField(String(localized: "android.forum_topic_municipality_label", defaultValue: "City IBGE code (optional)"), text: $municipality)
                .keyboardType(.numberPad)
                .onChange(of: municipality) { _, value in
                    let digits = String(value.filter(\.isASCII).filter(\.isNumber).prefix(7))
                    if digits != value { municipality = digits }
                }
        }
    }
}

struct ForumFuelChips: View {
    @Binding var fuel: ForumFuelProduct?

    var body: some View {
        ChipPicker(
            title: String(localized: "android.forum_topic_fuel_label", defaultValue: "Fuel product (optional)"),
            values: [nil] + ForumFuelProduct.allCases.map(Optional.some), selection: $fuel
        ) { $0?.fuel.localizedName ?? String(localized: "android.forum_filter_all_fuels", defaultValue: "All fuels") }
    }
}

enum ForumFilterLabels {
    static func kind(_ kind: ForumPublicPost.Kind) -> String {
        switch kind {
        case .editorial: return String(localized: "android.forum_kind_editorial")
        case .news: return String(localized: "android.forum_kind_news")
        case .topic: return String(localized: "android.forum_kind_topic", defaultValue: "Topic")
        case .bulletin: return String(localized: "android.forum_kind_bulletin")
        }
    }

    static func issue(_ issue: ForumFilterIssue) -> String {
        switch issue {
        case .state, .municipality:
            return String(localized: "android.forum_filter_invalid_ibge", defaultValue: "Invalid IBGE municipality code")
        case .station:
            return String(localized: "android.forum_filter_invalid_station", defaultValue: "Invalid station ID")
        }
    }
}

/// Android `ForumTopicFormViewModel` in edit mode: the owner changes category, title, text, region and fuel
/// at the revision it last read. The public alias is fixed at creation and the station link is kept.
@MainActor
struct ForumTopicEditSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var discussion: ForumDiscussionModel
    let topic: ForumOwnerTopic
    @State private var categories: [ForumPublicCategory] = []
    @State private var category: String
    @State private var title: String
    @State private var bodyText: String
    @State private var uf: String?
    @State private var municipality: String
    @State private var fuel: ForumFuelProduct?
    @State private var regionInvalid = false
    @State private var confirmsDiscard = false

    init(viewModel: AppStateViewModel, discussion: ForumDiscussionModel, topic: ForumOwnerTopic) {
        self.viewModel = viewModel
        self.discussion = discussion
        self.topic = topic
        _category = State(initialValue: topic.draft.category)
        _title = State(initialValue: topic.draft.title)
        _bodyText = State(initialValue: topic.draft.bodyText)
        _uf = State(initialValue: topic.draft.regionUf)
        _municipality = State(initialValue: topic.draft.regionMunicipalityIbge.map { String($0) } ?? "")
        _fuel = State(initialValue: topic.draft.fuelProduct)
    }

    private var draft: ForumTopicDraft? {
        let code: Int?
        do {
            code = try ForumRegionRules.municipality(municipality)
        } catch {
            return nil
        }
        let next = ForumTopicDraft(
            category: category, title: title, bodyText: bodyText, regionUf: uf, regionMunicipalityIbge: code,
            fuelProduct: fuel, stationId: topic.draft.stationId
        )
        return next.isValid ? next : nil
    }

    private var isChanged: Bool {
        let saved = topic.draft
        let savedMunicipality = saved.regionMunicipalityIbge.map { String($0) } ?? ""
        if category != saved.category || title != saved.title || bodyText != saved.bodyText { return true }
        return uf != saved.regionUf || municipality != savedMunicipality || fuel != saved.fuelProduct
    }

    var body: some View {
        NavigationStack {
            CardPage(spacing: 16) {
                VStack(spacing: 4) {
                    FormField(
                        String(localized: "android.forum_topic_title_label"), text: $title,
                        prompt: String(localized: "android.forum_topic_title_hint")
                    )
                    TextCounter(text: title, limit: CommunityWire.maxTopicTitleScalars)
                }
                ChipPicker(
                    title: String(localized: "android.forum_topic_category_label"),
                    values: (categories.contains { $0.code == topic.draft.category } ? [] : [topic.draft.category]) + categories.map(\.code),
                    selection: $category
                ) { code in categories.first { $0.code == code }?.name ?? code }
                VStack(spacing: 4) {
                    FormField(
                        String(localized: "android.forum_topic_body_label"), text: $bodyText,
                        prompt: String(localized: "android.forum_topic_body_hint"), axis: .vertical
                    )
                    .lineLimit(5...15)
                    TextCounter(text: bodyText, limit: CommunityWire.maxTopicBodyScalars)
                }
                ForumRegionFields(uf: $uf, municipality: $municipality)
                    .onChange(of: municipality) { _, _ in regionInvalid = false }
                ForumFuelChips(fuel: $fuel)
                if regionInvalid {
                    Text(ForumFilterLabels.issue(.municipality)).foregroundStyle(AbastevoTheme.errorRed)
                }
                Text(String(localized: "forum.moderation_notice"))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                if let notice = discussion.actionNotice {
                    Text(notice).foregroundStyle(AbastevoTheme.muted(scheme))
                }
                if discussion.pendingNeedsReview {
                    Button(String(localized: "android.forum_retry")) {
                        Task { await discussion.refreshAfterConflict(viewModel) }
                    }
                    .disabled(discussion.isLoadingDetail)
                }
                Button(String(localized: "android.forum_edit_save")) { save() }
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(discussion.isWriting || discussion.pendingNeedsReview
                              || !CommunityWire.isValidTopic(title: title, body: bodyText))
            }
            .rootPageTitle(String(localized: "android.forum_edit_topic", defaultValue: "Edit topic"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(String(localized: "android.action_cancel")) { if isChanged { confirmsDiscard = true } else { dismiss() } }
                }
            }
            .interactiveDismissDisabled(isChanged)
            .discardDraftAlert(isPresented: $confirmsDiscard) { dismiss() }
            .task {
                guard categories.isEmpty, let client = try? viewModel.socialReadClient(),
                      let loaded = try? await client.fetchForumCategories(), !Task.isCancelled else { return }
                categories = loaded
            }
        }
    }

    private func save() {
        let code: Int?
        do {
            code = try ForumRegionRules.municipality(municipality)
        } catch {
            regionInvalid = true
            return
        }
        regionInvalid = ForumRegionRules.issue(uf: uf, municipalityIbge: code) != nil
        guard !regionInvalid, let draft else { return }
        Task {
            if await discussion.editTopic(draft, host: viewModel) { dismiss() }
        }
    }
}

extension View {
    /// Asks before a topic with unsaved text is closed.
    func discardDraftAlert(isPresented: Binding<Bool>, discard: @escaping () -> Void) -> some View {
        alert(String(localized: "android.forum_topic_discard_dialog_title"), isPresented: isPresented) {
            Button(String(localized: "android.forum_topic_discard_confirm"), role: .destructive, action: discard)
            Button(String(localized: "android.forum_topic_discard_cancel"), role: .cancel) {}
        } message: {
            Text(String(localized: "android.forum_topic_discard_dialog_message"))
        }
    }
}
