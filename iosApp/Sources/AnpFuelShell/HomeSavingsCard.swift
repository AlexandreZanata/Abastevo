import SwiftUI
import AnpFuelCore
#if canImport(UIKit)
import UIKit
#endif

/// Built from the public survey alone. Edited prices and the garage never enter a share payload.
private struct PublicSurvey {
    let city: Municipality
    let saving: CitySaving
    let week: String

    private func price(_ milli: Int64) -> String {
        AnpPriceRounding.formatBrl(milli: milli, locale: .current)
    }

    var volume: String {
        String(format: String(localized: "android.home_savings_overline"), saving.product.localizedName, saving.litres)
    }
    var amount: String {
        String(format: String(localized: "android.home_savings_amount"), price(saving.amountMilli))
    }
    var detail: String {
        String(format: String(localized: "android.home_savings_detail"), price(saving.lowestMilli), price(saving.averageMilli))
    }
    var source: String { String(format: String(localized: "android.home_savings_source"), week) }
    var message: String {
        let link = PublicWebLinks.city(state: city.state.rawValue, name: city.name)?.absoluteString ?? ForumPublicPost.publicHome
        return String(
            format: String(localized: "android.home_savings_share_text"), saving.product.localizedName,
            city.displayTitle, price(saving.lowestMilli), price(saving.averageMilli), price(saving.amountMilli),
            saving.litres, week, link
        )
    }
}

/// One opening of the detour sheet. A Boolean stays `true` when the system drops a presentation, and then no later
/// tap changes anything; a new identity for each tap always asks again.
private struct DetourOpening: Identifiable {
    let id = UUID()
}

struct HomeSavingsCard: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dynamicTypeSize) private var size
    @State private var detour: DetourOpening?
    @State private var sharing = false
    let saving: CitySaving
    let parity: EthanolParity?
    let week: String
    let city: Municipality
    let vehicles: [VehicleRecord]
    let viewStations: () -> Void

    private var survey: PublicSurvey { PublicSurvey(city: city, saving: saving, week: week) }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(survey.volume).font(.subheadline).foregroundStyle(AbastevoTheme.chromeMuted)
                    Text(survey.amount).font(.title2.bold()).monospacedDigit()
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityElement(children: .combine)
                #if canImport(UIKit)
                Button { sharing = true } label: { shareIcon }
                    .buttonStyle(.plain)
                    .accessibilityLabel(String(localized: "android.home_savings_share"))
                    .sheet(isPresented: $sharing) { SurveyShareSheet(survey: survey) }
                #else
                ShareLink(item: survey.message) { shareIcon }
                    .accessibilityLabel(String(localized: "android.home_savings_share"))
                #endif
            }
            Text(String(format: String(localized: "android.detour_basis"), week))
                .font(.footnote).foregroundStyle(AbastevoTheme.chromeMuted)
            let layout = size.isAccessibilitySize ? AnyLayout(VStackLayout(spacing: 8)) : AnyLayout(HStackLayout(spacing: 8))
            layout {
                Button(action: viewStations) {
                    Text(String(localized: "android.detour_stations")).frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoOnHero)
                .accessibilityHint(String(localized: "android.home_savings_action"))
                Button { detour = DetourOpening() } label: {
                    Text(String(localized: "android.detour_short"))
                }
                .buttonStyle(.abastevoOutlinedOnHero)
            }
        }
        .foregroundStyle(.white)
        .padding(12)
        .background(AbastevoTheme.hero(scheme), in: RoundedRectangle(cornerRadius: 20, style: .continuous))
        .sheet(item: $detour) { _ in
            DetourSheet(survey: survey, parity: parity, vehicles: vehicles)
                .id([city.id, week, saving.product.rawValue, String(saving.averageMilli), String(saving.lowestMilli)])
        }
    }

    private var shareIcon: some View {
        Image(systemName: "square.and.arrow.up")
            .font(.title3).frame(width: 48, height: 48)
            .background(AbastevoTheme.chromeControl, in: Circle())
    }
}

#if canImport(UIKit)
private struct SurveyShareSheet: UIViewControllerRepresentable {
    let survey: PublicSurvey

    func makeUIViewController(context: Context) -> UIActivityViewController {
        let graphic = VStack(alignment: .leading, spacing: 12) {
            HStack {
                AbastevoMark(size: 42)
                Text(survey.city.displayTitle).font(.system(size: 23, weight: .bold))
            }
            Text(survey.volume).font(.system(size: 17, weight: .medium))
            Text(survey.amount).font(.system(size: 33, weight: .bold)).foregroundStyle(AbastevoTheme.heroMint)
            Text(survey.detail).font(.system(size: 17))
            Spacer(minLength: 0)
            Text(survey.source).font(.system(size: 15))
        }
        .minimumScaleFactor(0.7)
        .foregroundStyle(.white).padding(24)
        .frame(width: 360, height: 360, alignment: .leading)
        .background(AbastevoTheme.heroNavy)
        .environment(\.dynamicTypeSize, .large)
        let renderer = ImageRenderer(content: graphic)
        renderer.scale = 3
        var items: [Any] = [survey.message]
        if let image = renderer.uiImage { items.append(image) }
        return UIActivityViewController(activityItems: items, applicationActivities: nil)
    }

    func updateUIViewController(_ uiViewController: UIActivityViewController, context: Context) {}
}
#endif

private struct DetourSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.dynamicTypeSize) private var typeSize
    private let survey: PublicSurvey
    private let parity: EthanolParity?
    private let vehicles: [VehicleRecord]
    @State private var near: String
    @State private var other: String
    @State private var volume: String
    @State private var efficiency = ""
    @State private var distance = ""

    init(survey: PublicSurvey, parity: EthanolParity?, vehicles: [VehicleRecord]) {
        self.survey = survey
        self.parity = parity
        self.vehicles = vehicles.filter {
            $0.propulsion.supportsFuel && $0.primaryFuel == survey.saving.product && $0.tankCapacityMilliLiters > 0
        }
        _near = State(initialValue: Self.input(survey.saving.averageMilli))
        _other = State(initialValue: Self.input(survey.saving.lowestMilli))
        _volume = State(initialValue: String(survey.saving.litres))
    }

    private static func input(_ milli: Int64) -> String {
        let number = NSDecimalNumber(decimal: Decimal(milli) / 1_000).stringValue
        return Locale.current.decimalSeparator == "," ? number.replacingOccurrences(of: ".", with: ",") : number
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Text(survey.city.displayTitle).font(.headline)
                    Text(survey.saving.product.localizedName)
                    if !typeSize.isAccessibilitySize { Text(survey.detail) }
                    Text(survey.source).font(.footnote).foregroundStyle(.secondary)
                }
                Section {
                    if !typeSize.isAccessibilitySize {
                        Text(String(localized: "android.detour_hint")).font(.subheadline)
                    }
                    field(String(localized: "android.detour_near"), $near, "near")
                    field(String(localized: "android.detour_other"), $other, "other")
                    if typeSize.isAccessibilitySize {
                        Text(survey.detail)
                        Text(String(localized: "android.detour_hint")).font(.subheadline)
                    }
                    ForEach(vehicles) { vehicle in
                        Button { volume = Self.input(vehicle.tankCapacityMilliLiters) } label: {
                            Label {
                                Text(String(format: String(localized: "detour.tank"), vehicle.name, Self.input(vehicle.tankCapacityMilliLiters)))
                            } icon: { Image(systemName: "car.fill") }
                        }
                        .buttonStyle(.bordered)
                    }
                    field(String(localized: "android.detour_volume"), $volume, "volume")
                    field(String(localized: "android.detour_consumption"), $efficiency, "efficiency")
                    field(String(localized: "android.detour_distance"), $distance, "distance")
                    if let result = DetourSavings.compare(near, other, volume, efficiency, distance) {
                        VStack(alignment: .leading, spacing: 6) {
                            Text(verdict(result.net)).font(.headline)
                            Text(String(format: String(localized: "android.detour_cost"), money(result.fuel))).font(.subheadline)
                        }
                        .accessibilityElement(children: .combine)
                        .accessibilityIdentifier("detour.result")
                    } else {
                        Text(String(localized: "android.detour_missing")).foregroundStyle(.secondary)
                    }
                }
                if let parity {
                    Section {
                        Text(String(format: String(localized: "android.home_savings_ethanol_ratio"), parity.wholePercent))
                            .font(.headline)
                        Text(String(format: comparison(parity.position))).font(.subheadline)
                    }
                }
            }
            .scrollDismissesKeyboard(.interactively)
            .navigationTitle(String(localized: "android.detour_title"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button { dismiss() } label: {
                        Label(String(localized: "android.feed_close"), systemImage: "xmark")
                    }
                    .tint(.white)
                    .accessibilityIdentifier("detour.close")
                }
            }
        }
        .presentationDragIndicator(.visible)
    }

    private func field(_ label: String, _ value: Binding<String>, _ id: String) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(label).font(.subheadline).accessibilityHidden(true)
            TextField(label, text: value)
                .keyboardType(.decimalPad)
                .textFieldStyle(.roundedBorder)
                .accessibilityLabel(Text(label))
                .accessibilityIdentifier("detour." + id)
        }
    }

    private func money(_ cents: Int64) -> String {
        (Decimal(cents) / 100).formatted(.currency(code: "BRL").precision(.fractionLength(2)))
    }

    private func verdict(_ net: Int64) -> String {
        if net == 0 { return String(localized: "android.detour_tie") }
        let format = net > 0 ? String(localized: "android.detour_save") : String(localized: "android.detour_loss")
        return String(format: format, money(abs(net)))
    }

    private func comparison(_ position: EthanolParityPosition) -> String {
        switch position {
        case .below: return String(localized: "android.home_savings_ethanol_below")
        case .even: return String(localized: "android.home_savings_ethanol_even")
        case .above: return String(localized: "android.home_savings_ethanol_above")
        }
    }
}
