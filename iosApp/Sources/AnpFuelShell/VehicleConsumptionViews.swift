import AnpFuelCore
import SwiftUI

enum ConsumptionText {
    static func value(_ tenths: Int, _ locale: Locale = .current) -> String {
        ConsumptionForm.format(tenths: tenths, locale: locale)
    }

    static func invalid(_ range: ClosedRange<Int>, _ locale: Locale = .current) -> String {
        String(
            format: String(localized: "android.consumption_invalid"),
            value(range.lowerBound, locale), value(range.upperBound, locale)
        )
    }

    static func fuel(_ fuel: ConsumptionField.Fuel) -> String {
        switch fuel {
        case .ethanol: return String(localized: "android.consumption_ethanol")
        case .gasoline: return String(localized: "android.consumption_gasoline")
        case .diesel: return String(localized: "android.consumption_diesel")
        }
    }

    static func label(_ field: ConsumptionField) -> String {
        switch field.road {
        case .city: return String(localized: "android.consumption_city")
        case .highway: return String(localized: "android.consumption_highway")
        case nil: return String(localized: "android.consumption_kwh")
        }
    }

    /// One line per fuel of a version of the table, then the electric energy.
    static func lines(_ consumption: VehicleConsumption, _ locale: Locale) -> [String] {
        func line(_ name: ConsumptionField.Fuel, _ value: RoadEfficiency?) -> String? {
            guard let value else { return nil }
            return String(
                format: String(localized: "android.consumption_row_fuel"), fuel(name),
                value.cityTenths.map { Self.value($0, locale) } ?? "–",
                value.highwayTenths.map { Self.value($0, locale) } ?? "–"
            )
        }
        let energy = consumption.kwhPer100KmTenths.map {
            String(format: String(localized: "android.consumption_row_kwh"), value($0, locale))
        }
        return [
            line(.ethanol, consumption.ethanol), line(.gasoline, consumption.gasoline),
            line(.diesel, consumption.diesel), energy,
        ].compactMap { $0 }
    }
}

/// A labeled field with the reason it was refused under it, as Android's supporting text.
struct CheckedField: View {
    @Environment(\.colorScheme) private var scheme
    let label: String
    @Binding var text: String
    var error: String?
    var prefix: String?
    var suffix: String?
    var spokenLabel: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            FormField(label, text: $text, prefix: prefix, suffix: suffix, spokenLabel: spokenLabel)
            if let error {
                Text(error)
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.error(scheme))
                    .padding(.horizontal, 16)
            }
        }
    }
}

/// Optional consumption, from the exact Inmetro version or typed by hand (B-BR-ROAD-07).
struct ConsumptionSection: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.locale) private var locale
    @Binding var form: ConsumptionForm
    let groups: [[ConsumptionField]]
    let isElectric: Bool
    let showsInvalid: Bool
    let openSearch: () -> Void

    var body: some View {
        FormCard {
            Text(String(localized: "android.consumption_title"))
                .font(.titleMediumBold)
                .accessibilityAddTraits(.isHeader)
            Text(isElectric ? String(localized: "android.consumption_hint_electric") : String(localized: "android.consumption_hint"))
                .font(.bodyMedium)
                .foregroundStyle(AbastevoTheme.muted(scheme))
            if let origin { Text(origin).font(.bodyMedium).fontWeight(.semibold) }
            Button(String(localized: "android.consumption_find"), action: openSearch)
                .buttonStyle(.abastevoWideFilled)
            ForEach(groups, id: \.self) { fields in
                ConsumptionFieldGroup(form: $form, fields: fields, invalid: showsInvalid ? form.invalid : [])
            }
            if !form.isEmpty {
                Button(String(localized: "android.consumption_clear")) { form = ConsumptionForm() }
                    .buttonStyle(.abastevoWideOutlined)
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("vehicle_consumption")
    }

    private var origin: String? {
        if let official = form.official {
            return String(format: String(localized: "android.consumption_official"), official.label, official.edition)
        }
        return form.isEmpty ? nil : String(localized: "android.consumption_typed")
    }
}

/// City and highway of one fuel side by side, or one under the other when the text is large.
private struct ConsumptionFieldGroup: View {
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.locale) private var locale
    @Binding var form: ConsumptionForm
    let fields: [ConsumptionField]
    let invalid: Set<ConsumptionField>

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let fuelName { Text(fuelName).font(.titleSmall) }
            if fields.count == 1 || typeSize > .xLarge {
                VStack(spacing: 12) { inputs }
            } else {
                HStack(alignment: .top, spacing: 12) { inputs }
            }
        }
    }

    private var fuelName: String? { fields.first?.fuel.map(ConsumptionText.fuel) }

    private var inputs: some View {
        ForEach(fields) { field in
            CheckedField(
                label: ConsumptionText.label(field),
                text: Binding(get: { form.inputs[field] ?? "" }, set: { form.type(field, $0) }),
                error: invalid.contains(field) ? ConsumptionText.invalid(field.tenths, locale) : nil,
                // Two fuels share the same labels: the reader hears which one it is.
                spokenLabel: [fuelName, ConsumptionText.label(field)].compactMap { $0 }.joined(separator: ". ")
            )
            .decimalKeyboard()
            .frame(maxWidth: .infinity)
        }
    }
}

/// Search for the exact version in the Inmetro table kept on the device.
struct ModelSearchSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @Environment(\.colorScheme) private var scheme
    let client: VehicleReferenceClient<FuelEconomyCatalog>
    let isOffline: Bool
    let propulsion: Propulsion
    let fuel: FuelProduct
    let pick: (_ model: FuelEconomyModel, _ edition: String) -> Void

    @State private var search = ModelSearchState()
    @State private var index: FuelEconomySearch?

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(String(localized: "android.consumption_search_title"))
                .font(.titleLarge)
                .fontWeight(.bold)
                .accessibilityAddTraits(.isHeader)
            FormField(String(localized: "android.consumption_search_hint"), text: $search.query)
                .autocorrectionDisabled()
                .accessibilityIdentifier("consumption_search")
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 8) { results }
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollDismissesKeyboard(.interactively)
            footer
        }
        .padding(.horizontal, 20)
        .padding(.top, 24)
        .padding(.bottom, 16)
        .background(AbastevoTheme.screenBackground(scheme).ignoresSafeArea())
        .abastevoDefaults()
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
        .presentationCornerRadius(28)
        .task { await load() }
        .onChange(of: search.query) { _, _ in find() }
    }

    @ViewBuilder
    private var results: some View {
        if search.loading {
            SkeletonGroup { SkeletonBlock() }
        } else if let edition = search.edition {
            if search.query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                note(String(localized: "android.consumption_search_start"))
            } else if search.results.isEmpty {
                note(String(localized: "android.consumption_search_empty"))
            } else {
                ForEach(search.results) { model in
                    ModelRow(model: model, edition: edition) {
                        pick(model, edition)
                        dismiss()
                    }
                }
                if search.matches > search.results.count {
                    note(String(
                        format: String(localized: "android.consumption_search_more"),
                        Int64(search.results.count), Int64(search.matches)
                    ))
                }
            }
        } else {
            note(String(localized: "android.consumption_search_unavailable"))
        }
    }

    @ViewBuilder
    private var footer: some View {
        if let edition = search.edition {
            Text(String(format: String(localized: "android.consumption_source"), edition))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
        if let source = search.sourceUrl {
            Button(String(localized: "android.consumption_source_open")) { openURL(source) }
                .buttonStyle(.abastevoWideOutlined)
        }
        Button(String(localized: "android.feed_close")) { dismiss() }
            .buttonStyle(.abastevoWideOutlined)
    }

    private func note(_ text: String) -> some View {
        Text(text).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
    }

    /// The copy on the device answers first; a newer table replaces it while the sheet is open.
    private func load() async {
        let local = await client.local()
        if let local { await show(local.value) }
        if !isOffline, let newer = await client.refresh() { await show(newer.value) }
        if !Task.isCancelled { search.loading = false }
    }

    private func show(_ catalog: FuelEconomyCatalog) async {
        let built = await Task.detached(priority: .userInitiated) { FuelEconomySearch(catalog) }.value
        guard !Task.isCancelled else { return }
        index = built
        search.show(catalog)
        find()
    }

    private func find() {
        guard let index else { return }
        search.show(index.find(search.query, propulsion: propulsion, fuel: fuel))
    }
}

private struct ModelRow: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.locale) private var locale
    let model: FuelEconomyModel
    let edition: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            VStack(alignment: .leading, spacing: 2) {
                Text(model.name).font(.titleSmall).fontWeight(.bold)
                if !detail.isEmpty {
                    Text(detail).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
                }
                ForEach(lines, id: \.self) { Text($0).font(.bodyMedium) }
            }
            .multilineTextAlignment(.leading)
            .frame(maxWidth: .infinity, minHeight: 48, alignment: .leading)
            .padding(14)
            .background(AbastevoTheme.cardBackground(scheme))
            .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private var detail: String {
        [model.namedByEngine ? "" : model.engine, model.transmission, model.category]
            .filter { $0.contains(where: { $0.isLetter || $0.isNumber }) }
            .joined(separator: " · ")
    }

    private var lines: [String] {
        guard let consumption = try? model.consumption(edition: edition) else { return [] }
        return ConsumptionText.lines(consumption, locale)
    }
}
