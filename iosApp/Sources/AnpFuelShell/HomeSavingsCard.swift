import SwiftUI
import AnpFuelCore
#if canImport(UIKit)
import UIKit
#endif

/// Built from the public survey alone. Edited prices and the garage never enter a share payload.
struct PublicSurvey {
    let city: Municipality
    let saving: CitySaving
    let week: String

    private func price(_ milli: Int64) -> String {
        AnpPriceRounding.formatBrl(milli: milli, locale: .current)
    }

    var volume: String {
        String(format: String(localized: "android.home_savings_overline"), saving.product.localizedName, saving.litres)
    }
    /// The amount alone, which the card draws larger inside `amount`.
    var saved: String { price(saving.amountMilli) }
    var amount: String { String(format: String(localized: "android.home_savings_amount"), saved) }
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

/// First answer of Explore: what choosing the station changes, before any account or vehicle.
struct HomeSavingsCard: View {
    @Environment(\.dynamicTypeSize) private var size
    @State private var detour: DetourOpening?
    /// The stations page opens once the sheet is gone, because the system drops a page asked for under a leaving sheet.
    @State private var stationsNext = false
    @State private var sharing = false
    let saving: CitySaving
    let averages: [AnpMunicipalityAverage]
    let week: String
    let city: Municipality
    let garage: [VehicleRecord]
    let viewStations: () -> Void

    private var survey: PublicSurvey { PublicSurvey(city: city, saving: saving, week: week) }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .top, spacing: 8) {
                headline
                share
            }
            Text(String(format: String(localized: "android.detour_basis"), week))
                .font(.bodySmall)
                .foregroundStyle(HeroText.muted)
            actions.padding(.top, 10)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .heroSurface(.savings)
        .sheet(item: $detour, onDismiss: openStationsIfAsked) { _ in
            DetourSheet(survey: survey, averages: averages, garage: garage) { stationsNext = true }
                .id([city.id, week, saving.product.rawValue, String(saving.averageMilli), String(saving.lowestMilli)])
        }
    }

    private var headline: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 6) {
                AbIcon("local_gas_station_outlined", size: 18).foregroundStyle(HeroLook.savings.accent)
                Text(survey.volume).font(.titleSmall).foregroundStyle(Color(hex: 0xF2F6F4))
            }
            HeroAmount(
                line: AmountHeadline(survey.amount, amount: survey.saved), accent: HeroLook.savings.accent,
                textSize: 21, currencySize: 21, digitsSize: 28
            )
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }

    @ViewBuilder
    private var share: some View {
        let label = String(localized: "android.home_savings_share")
        #if canImport(UIKit)
        HeroIconButton(icon: "share", label: label) { sharing = true }
            .sheet(isPresented: $sharing) { SurveyShareSheet(survey: survey) }
        #else
        ShareLink(item: survey.message) { AbIcon("share", size: 20) }.accessibilityLabel(label)
        #endif
    }

    private var actions: some View {
        let layout = size.isAccessibilitySize ? AnyLayout(VStackLayout(spacing: 8)) : AnyLayout(HStackLayout(spacing: 10))
        return layout {
            Button(action: viewStations) {
                actionLabel(String(localized: "android.detour_stations"), "location_on_outlined")
            }
            .buttonStyle(.abastevoAccentOnHero)
            .accessibilityHint(String(localized: "android.home_savings_action"))
            Button { detour = DetourOpening() } label: {
                actionLabel(String(localized: "android.detour_short"), "calculate_outlined")
            }
            .buttonStyle(.abastevoOutlinedOnHero)
        }
        // Both take the height of the taller one.
        .fixedSize(horizontal: false, vertical: true)
    }

    private func actionLabel(_ title: String, _ icon: String) -> some View {
        IconLabel(title: title, icon: icon, size: 18, spacing: 6).frame(maxHeight: .infinity)
    }

    private func openStationsIfAsked() {
        guard stationsNext else { return }
        stationsNext = false
        viewStations()
    }
}

/// Sentence of a hero card whose amount is larger and takes the accent color.
struct HeroAmount: View {
    let line: AmountHeadline
    let accent: Color
    let textSize: CGFloat
    let currencySize: CGFloat
    let digitsSize: CGFloat

    var body: some View {
        (Text(line.before).font(.display(textSize, .bold))
            + Text(line.currency).font(.display(currencySize, .bold)).foregroundStyle(accent)
            + Text(line.digits).font(.display(digitsSize)).foregroundStyle(accent)
            + Text(line.after).font(.display(textSize, .bold)))
            .foregroundStyle(HeroText.main)
    }
}

#if canImport(UIKit)
/// The picture of the public survey, with the colors and the places of Android's, 1080 px wide.
private struct SurveyPicture: View {
    let survey: PublicSurvey
    private let ink = Color(hex: 0x0C2F31)
    private let lime = Color(hex: 0xC9F657)

    var body: some View {
        ZStack(alignment: .topLeading) {
            ink
            RoundedRectangle(cornerRadius: 12).fill(lime).frame(width: 332, height: 62).offset(x: 14, y: 148.7)
            line("abastevo", size: 17.3, bold: true, color: lime, y: 20, height: 25)
            line(survey.city.displayTitle, size: 22, bold: true, color: .white, y: 56.7, height: 50)
            line(survey.volume, size: 15.3, color: .white, y: 114, height: 25)
            line(survey.amount, size: 30.7, bold: true, color: ink, y: 161, height: 39)
            line(survey.detail, size: 13.7, color: .white, y: 225.7, height: 48)
            line(survey.source, size: 11, color: .white, y: 281.7, height: 37)
            line("abastevo.com.br", size: 11.7, bold: true, color: lime, y: 324.3, height: 20)
        }
        .frame(width: 360, height: 360)
        .environment(\.dynamicTypeSize, .large)
    }

    private func line(
        _ text: String, size: CGFloat, bold: Bool = false, color: Color, y: CGFloat, height: CGFloat
    ) -> some View {
        Text(verbatim: text)
            .font(.system(size: size, weight: bold ? .bold : .regular))
            .minimumScaleFactor(0.4)
            .foregroundStyle(color)
            .frame(width: 312, height: height, alignment: .topLeading)
            .offset(x: 24, y: y)
    }
}

private struct SurveyShareSheet: UIViewControllerRepresentable {
    let survey: PublicSurvey

    func makeUIViewController(context: Context) -> UIActivityViewController {
        let renderer = ImageRenderer(content: SurveyPicture(survey: survey))
        renderer.scale = 3
        var items: [Any] = [survey.message]
        if let image = renderer.uiImage { items.append(image) }
        return UIActivityViewController(activityItems: items, applicationActivities: nil)
    }

    func updateUIViewController(_ uiViewController: UIActivityViewController, context: Context) {}
}
#endif
