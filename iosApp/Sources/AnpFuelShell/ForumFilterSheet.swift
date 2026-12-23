import SwiftUI
import AnpFuelCore

/// Android `ForumFilterDialog`: optional state, IBGE municipality, fuel and station. iOS also narrows by publication
/// type and by words in the posts already loaded.
@MainActor
struct ForumFeedFilterSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    let city: Municipality?
    let onApply: (ForumFeedFilters, String) -> Void
    @State private var search: String
    @State private var kind: ForumPublicPost.Kind?
    @State private var uf: String?
    @State private var municipality: String
    @State private var fuel: ForumFuelProduct?
    @State private var station: String
    @State private var issue: ForumFilterIssue?

    init(current: ForumFeedFilters, search: String, city: Municipality?, onApply: @escaping (ForumFeedFilters, String) -> Void) {
        self.city = city
        self.onApply = onApply
        _search = State(initialValue: search)
        _kind = State(initialValue: current.kind)
        _uf = State(initialValue: current.uf)
        _municipality = State(initialValue: current.municipalityIbge.map { String($0) } ?? "")
        _fuel = State(initialValue: current.fuelProduct)
        _station = State(initialValue: current.stationId ?? "")
    }

    var body: some View {
        NavigationStack {
            CardPage {
                region
                product
                FormField(String(localized: "forum.search.loaded_posts"), text: $search)
                if let issue {
                    Text(ForumFilterLabels.issue(issue)).font(.bodySmall).foregroundStyle(AbastevoTheme.error(scheme))
                }
                Button(String(localized: "android.forum_filter_apply")) { apply() }
                    .buttonStyle(.abastevoWideFilled)
                Button(String(localized: "android.forum_filter_clear")) {
                    onApply(ForumFeedFilters(), "")
                    dismiss()
                }
                .buttonStyle(.abastevoWideText)
            }
            .rootPageTitle(String(localized: "android.forum_filters_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(String(localized: "android.forum_filter_cancel")) { dismiss() }
                }
            }
        }
    }

    @ViewBuilder
    private var region: some View {
        ForumMenuButton(title: uf ?? String(localized: "android.forum_filter_all_ufs")) {
            Picker(String(localized: "android.forum_topic_region_label"), selection: $uf) {
                Text(String(localized: "android.forum_filter_all_ufs")).tag(Optional<String>.none)
                ForEach(ForumRegionRules.states, id: \.self) { state in
                    Text(verbatim: state).tag(Optional(state))
                }
            }
        }
        FormField(String(localized: "android.forum_filter_ibge"), text: $municipality)
            .keyboardType(.numberPad)
            .onChange(of: municipality) { _, value in
                municipality = ForumRegionFields.digits(value)
                issue = nil
            }
        if let city, ForumRegionRules.statePrefixes[city.state.rawValue] != nil {
            Button(String(localized: "forum.filter.use_city", defaultValue: "Use the selected city")) {
                uf = city.state.rawValue
                municipality = city.ibgeCode
                issue = nil
            }
            .buttonStyle(.abastevoWideText)
        }
    }

    @ViewBuilder
    private var product: some View {
        ForumMenuButton(title: fuel?.fuel.localizedName ?? String(localized: "android.forum_filter_all_fuels")) {
            Picker(String(localized: "android.forum_topic_fuel_label"), selection: $fuel) {
                Text(String(localized: "android.forum_filter_all_fuels")).tag(Optional<ForumFuelProduct>.none)
                ForEach(ForumFuelProduct.allCases) { option in
                    Text(option.fuel.localizedName).tag(Optional(option))
                }
            }
        }
        FormField(String(localized: "android.forum_filter_station"), text: $station)
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
            .onChange(of: station) { _, value in
                if value.count > 36 { station = String(value.prefix(36)) }
                issue = nil
            }
        ForumMenuButton(title: kind?.label ?? String(localized: "forum.filter.all_kinds", defaultValue: "All publication types")) {
            Picker(String(localized: "forum.filter.kind", defaultValue: "Publication type"), selection: $kind) {
                Text(String(localized: "forum.filter.all_kinds", defaultValue: "All publication types"))
                    .tag(Optional<ForumPublicPost.Kind>.none)
                ForEach(ForumPublicPost.Kind.allCases, id: \.self) { option in
                    Text(option.label).tag(Optional(option))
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
            onApply(filters, search.trimmingCharacters(in: .whitespacesAndNewlines))
            dismiss()
        case .failure(let failure):
            issue = failure
        }
    }
}

/// The current choice on an outlined button that opens the native menu.
private struct ForumMenuButton<Options: View>: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    @ViewBuilder let options: () -> Options

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 12, style: .continuous)
        Menu(content: options) {
            Text(title)
                .font(.labelLarge)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .padding(.horizontal, 16)
                .padding(.vertical, 8)
                .frame(maxWidth: .infinity, minHeight: 48)
                .overlay { shape.strokeBorder(AbastevoTheme.primary(scheme), lineWidth: 1.5) }
                .contentShape(shape)
        }
        .buttonStyle(.plain)
    }
}

/// State and city code of a topic, side by side while the text fits.
struct ForumRegionFields: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dynamicTypeSize) private var typeSize
    @Binding var uf: String?
    @Binding var municipality: String

    var body: some View {
        let label = String(localized: "android.forum_topic_municipality_label")
        let layout = typeSize.isAccessibilitySize
            ? AnyLayout(VStackLayout(spacing: 16)) : AnyLayout(HStackLayout(alignment: .bottom, spacing: 12))
        layout {
            CardPicker(String(localized: "android.forum_topic_region_label"), selection: $uf) {
                Text(verbatim: "—").tag(Optional<String>.none)
                ForEach(ForumRegionRules.states, id: \.self) { state in
                    Text(verbatim: state).tag(Optional(state))
                }
            }
            // The label stays above: it is longer than half a page and would be cut inside the field.
            VStack(alignment: .leading, spacing: 6) {
                Text(label).font(.labelLarge).foregroundStyle(AbastevoTheme.muted(scheme)).accessibilityHidden(true)
                TextField(label, text: $municipality, prompt: Text(verbatim: "3550308").foregroundStyle(AbastevoTheme.muted(scheme)))
                    .keyboardType(.numberPad)
                    .onChange(of: municipality) { _, value in municipality = Self.digits(value) }
            }
        }
    }

    /// At most the seven digits of an IBGE code.
    static func digits(_ text: String) -> String {
        String(text.filter(\.isASCII).filter(\.isNumber).prefix(7))
    }
}

enum ForumFilterLabels {
    static func issue(_ issue: ForumFilterIssue) -> String {
        switch issue {
        case .state, .municipality: return String(localized: "android.forum_filter_invalid_ibge")
        case .station: return String(localized: "android.forum_filter_invalid_station")
        }
    }
}
