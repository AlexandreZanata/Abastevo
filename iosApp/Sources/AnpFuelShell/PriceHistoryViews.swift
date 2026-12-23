import SwiftUI
import AnpFuelCore

public struct PriceHistorySheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @State private var showWeeks = false

    public var body: some View {
        NavigationStack {
            AnpHistoryContent(app: viewModel, anp: viewModel.anpSurvey) { showWeeks = true }
                .rootPageTitle(String(localized: "android.history_title"))
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        PageBackButton { dismiss() }
                    }
                    ToolbarItem(placement: .primaryAction) {
                        PageWeekChip(anp: viewModel.anpSurvey) { showWeeks = true }
                    }
                }
        }
        .sheet(isPresented: $showWeeks) { WeekPickerSheetView(viewModel: viewModel, inSheet: true).abastevoDefaults() }
    }
}

/// UC-006: one fuel in the chosen city, week by week.
struct AnpHistoryContent: View {
    @ObservedObject var app: AppStateViewModel
    @ObservedObject var anp: AnpSurveyModel
    let chooseWeek: () -> Void
    @Environment(\.colorScheme) private var scheme
    @StateObject private var connection = ConnectionWatch()
    @State private var fuel: FuelProduct = .gasolineRegular
    @State private var history: AnpCityHistory?
    @State private var isLoading = true
    @State private var attempt = 0

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 12) {
                if app.isOfflineSimulation || !connection.isOnline {
                    StatusBanner(text: String(localized: "android.banner_offline"), tone: .warning)
                }
                Text(String(localized: "android.history_fuel_product_label"))
                    .font(.titleSmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                FuelSelectorMenu(selected: fuel) { fuel = $0 }
                content
            }
            .frame(maxWidth: 760)
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
            .frame(maxWidth: .infinity)
        }
        .onAppear {
            fuel = app.snapshot.selectedFuel
            connection.start()
        }
        .onDisappear { connection.stop() }
        .task(id: "\(fuel.rawValue)|\(app.snapshot.selectedMunicipalityCode)|\(anp.manifests.count)|\(attempt)") {
            isLoading = true
            let loaded = await anp.cityHistory(product: fuel)
            guard !Task.isCancelled else { return }
            history = loaded
            isLoading = false
        }
    }

    @ViewBuilder
    private var content: some View {
        if !app.snapshot.surveyPreferences.showHistory {
            EmptyStateCard(message: String(localized: "android.history_disabled"))
        } else if let city = app.selectedMunicipality {
            if isLoading { skeleton } else { weeks(of: city) }
        } else {
            EmptyStateCard(
                icon: "location_on_outlined",
                message: String(localized: "android.home_no_location_message"),
                hint: String(localized: "android.home_no_location_hint"),
                actionLabel: String(localized: "android.onboarding_setup_manual")
            ) { app.activeSheet = .locationPicker }
        }
    }

    private var skeleton: some View {
        SkeletonGroup {
            SkeletonBlock(width: 220, height: 28)
            SkeletonCard(height: 180)
            ForEach(0..<4, id: \.self) { _ in SkeletonBlock(height: 16) }
        }
    }

    @ViewBuilder
    private func weeks(of city: Municipality) -> some View {
        switch history {
        case .available(let entries):
            Text(city.displayTitle)
                .font(.headlineSmall)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .accessibilityAddTraits(.isHeader)
            HStack(spacing: 8) {
                FuelIcon(fuel, size: 20)
                Text(fuel.localizedName).font(.bodyLarge)
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .accessibilityElement(children: .combine)
            AnpSourceLink()
            AnpTrendChart(entries: entries)
            ForEach(entries) { HistoryWeekRow(entry: $0) }
        case .insufficient:
            EmptyStateCard(
                icon: "history",
                message: String(localized: "android.history_insufficient_data"),
                hint: String(localized: "android.history_insufficient_data_hint"),
                actionLabel: String(localized: "anp.history.more_weeks"), action: chooseWeek
            )
        case nil:
            ErrorStateView(message: String(localized: "anp.history.unavailable")) { attempt += 1 }
        }
    }
}

private struct HistoryWeekRow: View {
    @Environment(\.colorScheme) private var scheme
    let entry: AnpCityHistoryEntry

    var body: some View {
        HStack(spacing: 8) {
            Text(AnpWeekText.compact(entry.week)).font(.bodyLarge).frame(maxWidth: .infinity, alignment: .leading)
            Text(entry.averageText).font(.titleMedium).fixedSize()
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(16)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
        .accessibilityElement(children: .combine)
    }
}

/// Android `PriceHistoryTrendChart`: oldest to newest, tap a bar to read its week. One price draws no trend.
struct AnpTrendChart: View {
    @Environment(\.colorScheme) private var scheme
    let entries: [AnpCityHistoryEntry]
    @State private var selected: String?

    var body: some View {
        let ordered = entries.filter { $0.averageMilli != nil }.sorted { $0.week.startIso < $1.week.startIso }
        if ordered.count > 1 {
            VStack(spacing: 8) {
                bars(ordered, fractions: AnpOfficialRules.trendBarFractions(ordered.compactMap(\.averageMilli)))
                if let entry = ordered.first(where: { $0.id == selected }) {
                    Text(String(format: String(localized: "android.history_chart_bar_legend"), AnpWeekText.compact(entry.week), entry.averageText))
                        .font(.labelLarge)
                        .foregroundStyle(AbastevoTheme.primary(scheme))
                        .multilineTextAlignment(.center)
                        .frame(maxWidth: .infinity)
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 16)
            .background(AbastevoTheme.cardBackground(scheme))
            .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
            .accessibilityElement(children: .contain)
            .accessibilityLabel(String(localized: "android.a11y_price_trend_chart"))
        }
    }

    private func bars(_ ordered: [AnpCityHistoryEntry], fractions: [Double]) -> some View {
        HStack(alignment: .bottom, spacing: 8) {
            ForEach(Array(zip(ordered, fractions)), id: \.0.id) { entry, fraction in
                Button { selected = selected == entry.id ? nil : entry.id } label: {
                    UnevenRoundedRectangle(topLeadingRadius: 4, topTrailingRadius: 4)
                        .fill(AbastevoTheme.primary(scheme).opacity(selected == nil || selected == entry.id ? 1 : 0.45))
                        .frame(height: 120 * fraction)
                        .padding(.horizontal, 2)
                        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottom)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(AnpWeekText.compact(entry.week))
                .accessibilityValue(entry.averageText)
                .accessibilityAddTraits(selected == entry.id ? .isSelected : [])
            }
        }
        .frame(height: 120)
    }
}

private extension AnpCityHistoryEntry {
    var averageText: String {
        averageMilli.map { AnpPriceRounding.formatBrl(milli: $0, locale: .current) } ?? String(localized: "android.prices_not_available")
    }
}
