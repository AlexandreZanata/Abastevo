import SwiftUI
import AnpFuelCore

struct StationComparisonButton: View {
    @ObservedObject var viewModel: AppStateViewModel
    let stationId: String
    let fuel: FuelProduct
    @State private var open = false

    var body: some View {
        Button(String(localized: "android.anp_comparison_compare")) { open = true }
            .buttonStyle(.abastevoWideOutlined)
            .sheet(isPresented: $open) {
                StationComparisonSheet(viewModel: viewModel, stationId: stationId, fuel: fuel)
                    .presentationDetents([.medium, .large])
            }
    }
}

@MainActor
private struct StationComparisonSheet: View {
    @ObservedObject var viewModel: AppStateViewModel
    let stationId: String
    let fuel: FuelProduct
    @State private var state = StationComparisonState.loading
    @State private var attempt = 0
    @Environment(\.colorScheme) private var scheme

    private var week: String { String(localized: "android.anp_comparison_week") }
    private var few: String { String(localized: "android.anp_comparison_few") }
    private var unit: String { fuel == .cng ? "m³" : fuel == .lpgP13 ? "13 kg" : "L" }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 10) {
                Text(fuel.localizedName + " · R$ / " + unit).font(.titleLarge)
                Text(String(localized: "android.anp_comparison_source"))
                switch state {
                case .loading:
                    ProgressView().accessibilityLabel(String(localized: "android.a11y_loading"))
                case .unavailable:
                    Text(String(localized: "android.anp_comparison_offline"))
                    Button(String(localized: "android.action_retry")) { attempt += 1 }.buttonStyle(.abastevoWideOutlined)
                case .unsurveyed:
                    Text(String(localized: "android.anp_comparison_missing"))
                case .premium(let day):
                    Text(week + " " + AnpWeekText.day(day))
                    Text(String(localized: "android.anp_comparison_locked"))
                case .insufficient(let day):
                    Text(week + " " + AnpWeekText.day(day))
                    Text(few)
                case .available(let report):
                    figures(report)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(20)
        }
        .task(id: attempt) { await refresh() }
    }

    private func refresh() async {
        state = .loading
        let scope = viewModel.privateAccountScope
        do {
            let client = try viewModel.socialReadClient()
            let next = try await viewModel.communityGateway.stationComparison(
                stationId: stationId, fuel: fuel, scope: scope, client: client, catalog: viewModel.municipalityCatalog
            )
            guard !Task.isCancelled, scope == viewModel.privateAccountScope else { return }
            state = next
        } catch {
            if !Task.isCancelled { state = .unavailable }
        }
    }

    private func amount(_ value: Int64?) -> String {
        guard let value else { return few }
        return "R$ " + String(format: "%.3f", locale: Locale.current, Double(value) / 1000)
    }

    @ViewBuilder
    private func figures(_ report: StationComparison) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(week + " " + AnpWeekText.day(report.week.startIso))
            Text(String(localized: "android.anp_comparison_sample") + " · " + String(report.observations))
            if let range = report.range, let mean = report.mean, let x = report.offset(of: mean) {
                GeometryReader { geo in
                    ZStack(alignment: .leading) {
                        Rectangle().fill(Color.secondary).frame(height: 3)
                        Rectangle().frame(width: 3, height: 32).offset(x: geo.size.width * CGFloat(x) - 1.5)
                        if report.day == report.week.startIso, let y = report.offset(of: report.station) {
                            Circle().fill(AbastevoTheme.primary(scheme)).frame(width: 16, height: 16)
                                .offset(x: geo.size.width * CGFloat(y) - 8)
                        }
                    }
                }
                .frame(height: 32)
                .padding(.horizontal, 10)
                .accessibilityHidden(true)
                Text(String(localized: "android.anp_comparison_low") + " · " + amount(range.lowerBound))
            }
            Text(String(localized: "android.anp_comparison_mean") + " · " + amount(report.mean))
            if let range = report.range {
                Text(String(localized: "android.anp_comparison_high") + " · " + amount(range.upperBound))
            }
            if report.day != report.week.startIso { Text(week + " " + AnpWeekText.day(report.day)) }
            Text(String(localized: "android.anp_comparison_station") + " · " + amount(report.station))
                .font(.titleLarge).foregroundStyle(AbastevoTheme.primary(scheme))
        }
        .accessibilityElement(children: .combine)
        ForEach(report.periods, id: \.weeks) { period in
            VStack(alignment: .leading, spacing: 4) {
                Text(String(period.weeks) + " " + String(localized: "android.anp_comparison_weeks")).font(.titleMedium)
                Text(String(localized: "android.anp_comparison_difference") + " · " + amount(period.deviation))
                Text(String(localized: "android.anp_comparison_trend") + " · " + amount(period.change))
            }
            .accessibilityElement(children: .combine)
        }
    }
}
