import SwiftUI
import AnpFuelCore

/// What a weekly ANP notice says, without leaving the notifications (Android `WeeklyNoticeSheet`, B-BR-IOS-INBOX).
struct WeeklyNoticeSheet: View {
    private enum Survey {
        case loading
        case missingCity
        case unavailable
        case prices(Municipality, AnpCityAvailability, [AnpMunicipalityAverage])
    }

    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    let host: AppStateViewModel
    let notice: PersonalNotice
    @State private var survey = Survey.loading

    var body: some View {
        VStack(spacing: 16) {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    switch notice.content {
                    case .city(let city, let drops):
                        heading("trending_down", String(localized: "android.notice_drop_heading"))
                        period(city, current: notice.weeks?.current, previous: notice.weeks?.previous)
                        prices(drops, id: \.fuel) { drop in
                            row(drop.fuel, price: drop.price, decrease: drop.difference)
                        }
                    case .week(let week):
                        heading("calendar_month_outlined", String(localized: "android.notice_city_heading"))
                        surveyPrices(week)
                    case .weather(let alert, let city):
                        heading(
                            WeatherAlertText.icon(alert.severity), String(localized: "android.weather_heading"),
                            tint: AbastevoTheme.primary(scheme)
                        )
                        WeatherAlertDetail(alert: alert, city: city)
                    case .reply, .decision, .vehicle:
                        EmptyView()
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.top, 24)
            }
            Button(String(localized: "android.feed_close")) { dismiss() }
                .buttonStyle(.abastevoWideOutlined)
        }
        .padding([.horizontal, .bottom], 20)
        .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
        .task { await load() }
    }

    private func load() async {
        guard case .week(let week) = notice.content else { return }
        guard let city = host.selectedMunicipality else {
            survey = .missingCity
            return
        }
        guard let found = await host.anpSurvey.noticePrices(week: week, city: city) else {
            survey = .unavailable
            return
        }
        survey = .prices(city, found.0, found.1)
    }

    @ViewBuilder
    private func surveyPrices(_ week: AnpSurveyWeekRef) -> some View {
        switch survey {
        case .loading:
            ProgressView().frame(maxWidth: .infinity)
        case .missingCity:
            Text(String(localized: "android.notice_pick_city"))
        case .unavailable:
            Text(String(localized: "android.notice_unavailable"))
        case .prices(let city, let availability, let averages):
            period(city, current: week, previous: nil)
            if averages.isEmpty {
                Text(availability == .neverInAnp
                     ? String(localized: "android.prices_empty_never_in_anp")
                     : String(localized: "android.prices_empty_no_data_this_week"))
            } else {
                prices(averages, id: \.product) { row($0.product, price: $0.averageMilli, decrease: nil) }
            }
            if let note = host.anpSurvey.manifests.first(where: { $0.week == week })?.operationalNote, !note.isEmpty {
                Text(note).font(.bodyMedium)
            }
        }
    }

    private func heading(_ icon: String, _ title: String, tint: Color? = nil) -> some View {
        HStack(spacing: 8) {
            AbIcon(icon, size: 22).foregroundStyle(tint ?? AbastevoTheme.accent(scheme))
            Text(title).font(.titleSmall).accessibilityAddTraits(.isHeader)
        }
    }

    private func period(_ city: Municipality, current: AnpSurveyWeekRef?, previous: AnpSurveyWeekRef?) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(city.displayTitle).font(.headlineSmall).accessibilityAddTraits(.isHeader)
            Text(current.map(AnpWeekText.compact) ?? String(localized: "android.notice_undated")).font(.bodyLarge)
            if let previous {
                Text(String(format: String(localized: "android.notice_compared"), AnpWeekText.compact(previous)))
                    .font(.bodyMedium)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
    }

    @ViewBuilder
    private func prices<Item, ID: Hashable, Row: View>(
        _ items: [Item], id: KeyPath<Item, ID>, @ViewBuilder row: @escaping (Item) -> Row
    ) -> some View {
        RowsCard {
            ForEach(items, id: id) { item in
                if item[keyPath: id] != items.first?[keyPath: id] { RowDivider() }
                row(item)
            }
        }
        Text(String(localized: "android.notice_explanation"))
            .font(.bodySmall)
            .foregroundStyle(AbastevoTheme.muted(scheme))
    }

    /// The ANP may list a fuel without an average; the fuel then stays without a price.
    private func row(_ product: FuelProduct, price: Int64?, decrease: Int64?) -> some View {
        HStack(spacing: 10) {
            FuelIcon(product, size: 32)
            VStack(alignment: .leading, spacing: 3) {
                Text(product.localizedName).font(.bodyMedium)
                if let decrease {
                    Text(String(format: String(localized: "android.notice_decrease"), money(decrease)))
                        .font(.labelLarge)
                        .foregroundStyle(AbastevoTheme.accent(scheme))
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if let price {
                Text(String(format: unit(product), money(price))).font(.titleMediumBold)
            }
        }
        .padding(14)
        .accessibilityElement(children: .combine)
    }

    private func money(_ milli: Int64) -> String { AnpPriceRounding.formatBrl(milli: milli, locale: .current) }

    private func unit(_ product: FuelProduct) -> String {
        switch product.unitWire {
        case "M3": return String(localized: "android.notice_cubic")
        case "KG_13": return String(localized: "android.notice_cylinder")
        default: return String(localized: "android.notice_litre")
        }
    }
}
