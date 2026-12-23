import AnpFuelCore
import StoreKit
import SwiftUI
import UserNotifications

@MainActor
final class DriverEngagementModel: ObservableObject {
    private let key = "driver.engagement.v1"
    @Published private(set) var state: DriverEngagement
    @Published private(set) var returnedFromPrices = false

    init() {
        state = UserDefaults.standard.data(forKey: key).flatMap { try? JSONDecoder().decode(DriverEngagement.self, from: $0) }
            ?? DriverEngagement()
    }

    func sawPrices() {
        update { $0.visit(AnpCalendar.localTodayIso()) }
        returnedFromPrices = true
    }

    func consumeVisit() -> Bool {
        guard returnedFromPrices else { return false }
        returnedFromPrices = false
        return true
    }

    func update(_ edit: (inout DriverEngagement) -> Void) {
        var copy = state
        edit(&copy)
        guard copy != state, let data = try? JSONEncoder().encode(copy) else { return }
        UserDefaults.standard.set(data, forKey: key)
        state = copy
    }
}

/// The price line of the plan offered first, and whether it starts with a free month.
struct PlanTeaser: Equatable {
    let line: String
    let freeMonth: Bool
}

@MainActor
enum PlanPreview {
    static func teaser(_ host: AppStateViewModel) async -> PlanTeaser? {
        let plan = preferred(await load(host))
        return plan.map { PlanTeaser(line: terms($0), freeMonth: $0.trial) }
    }

    static func load(_ host: AppStateViewModel) async -> [PremiumPlan] {
        guard !host.isOfflineSimulation, !host.isAuthWorking, AppStore.canMakePayments else { return [] }
        if host.currentAccountIdOrNil != nil {
            guard let owner = host.accountDataExportScope else { return [] }
            let store = host.premiumStore
            await store.refresh()
            guard !Task.isCancelled, host.accountDataExportScope == owner,
                  let status = store.status, !status.isPremiumActive,
                  case .available(let ids, _) = store.availability else { return [] }
            return store.plans.filter { ids.contains($0.id) }
        }
        let environment = host.snapshot.apiEnvironment
        guard environment != .preview,
              let ids = try? await AbastevoHttpClient(environment: environment).publicApplePlanIds(),
              !ids.isEmpty, !Task.isCancelled, let products = try? await Product.products(for: ids) else { return [] }
        var plans: [PremiumPlan] = []
        for id in ids {
            guard !Task.isCancelled, host.currentAccountIdOrNil == nil, host.snapshot.apiEnvironment == environment,
                  !host.isOfflineSimulation else { return [] }
            if let product = products.first(where: { $0.id == id }), let plan = await PremiumPlan.load(product) {
                plans.append(plan)
            }
        }
        return plans
    }

    static func preferred(_ plans: [PremiumPlan]) -> PremiumPlan? {
        plans.first { plan in
            guard let period = plan.product.subscription?.subscriptionPeriod else { return false }
            return period.unit == .month && period.value == 1
        } ?? plans.first
    }

    static func terms(_ plan: PremiumPlan) -> String {
        let line = PremiumStoreSheetView.priceLine(plan.product)
        return plan.trial ? String(format: String(localized: "android.premium_store_trial_then"), line) : line
    }
}

@MainActor
struct StorePricePreview: View {
    @ObservedObject var host: AppStateViewModel
    let all: Bool
    @Environment(\.scenePhase) private var phase
    @State private var plans: [PremiumPlan] = []

    private struct Request: Equatable {
        let origin: String
        let owner: AccountDataExportScope?
        let active: Bool
    }

    var body: some View {
        let request = Request(origin: host.snapshot.apiEnvironment.origin, owner: host.accountDataExportScope,
                              active: phase == .active && !host.isOfflineSimulation && !host.isAuthWorking)
        VStack(alignment: .leading, spacing: 8) {
            if request.active {
                ForEach(plans) { plan in
                    Text(PlanPreview.terms(plan)).font(.titleSmall)
                }
            }
        }
        .task(id: request) {
            plans = []
            guard request.active else { return }
            let loaded = await PlanPreview.load(host)
            guard !Task.isCancelled else { return }
            plans = all ? loaded : PlanPreview.preferred(loaded).map { [$0] } ?? []
        }
    }
}

@MainActor
struct ExploreDriverPrompt: View {
    @ObservedObject var host: AppStateViewModel
    @ObservedObject var engagement: DriverEngagementModel
    @Environment(\.scenePhase) private var phase
    @Environment(\.requestReview) private var requestReview
    @State private var offerAlert = false
    @State private var plan: PremiumPlan?
    @State private var checked: Request?

    private struct Request: Equatable {
        let owner: AccountDataExportScope?
        let city: Municipality?
        let vehicles: [VehicleRecord]
        let day: String
    }

    private var request: Request? {
        guard phase == .active, host.hasAcceptedTerms, host.selectedTab == .explore, host.activeSheet == nil,
              host.selectedStation == nil, host.navigationDestination == nil, host.explorePath.isEmpty,
              !host.isAuthWorking, host.snapshot.apiEnvironment != .preview, !host.isOfflineSimulation else { return nil }
        return Request(owner: host.accountDataExportScope, city: host.selectedMunicipality,
                       vehicles: host.snapshot.vehicles, day: AnpCalendar.localTodayIso())
    }

    var body: some View {
        VStack(spacing: 0) {
            if let request, offerAlert, let city = request.city, engagement.state.offerAlert {
                RowsCard {
                    VStack(alignment: .leading, spacing: 10) {
                        Label(String(format: String(localized: "android.home_alert_offer_title"), city.name),
                              systemImage: "bell").font(.titleMedium)
                        Text(String(localized: "android.weekly_alert_intro")).font(.bodyMedium)
                        Button(String(localized: "android.weekly_alert_allow")) {
                            engagement.update { $0.closedAlert = true }
                            offerAlert = false
                            Task { _ = await host.anpSurvey.requestPriceDropAuthorization() }
                        }.buttonStyle(.abastevoWideFilled)
                        Button(String(localized: "android.home_alert_offer_later")) {
                            engagement.update { $0.closedAlert = true }
                            offerAlert = false
                        }.buttonStyle(.abastevoText)
                    }.padding(16)
                }
            } else if let request, checked == request, let plan, engagement.state.mayOffer(request.day),
                      host.ledger.admissionForNewVehicle() == .premiumRequired {
                RowsCard {
                    VStack(alignment: .leading, spacing: 10) {
                        Label(String(localized: "android.home_premium_offer_title"), systemImage: "crown.fill").font(.titleMedium)
                        Text(String(localized: "android.home_premium_offer_body")).font(.bodyMedium)
                        Text(PlanPreview.terms(plan)).font(.titleSmall)
                        Button(plan.trial ? String(localized: "android.premium_offer_try_free") : String(localized: "android.vehicle_view_premium")) {
                            dismissPlan(request.day)
                            host.activeSheet = .premium
                        }.buttonStyle(.abastevoWideFilled)
                        Button(String(localized: "android.home_premium_offer_close")) {
                            dismissPlan(request.day)
                        }.buttonStyle(.abastevoText)
                    }.padding(16)
                }
                .onAppear { engagement.update { $0.shown(request.day) } }
            }
        }
        .task(id: request) { if let request { await select(request) } }
    }

    private func dismissPlan(_ day: String) {
        engagement.update { $0.dismissed = day }
        plan = nil
    }

    private func select(_ input: Request) async {
        let visit = engagement.consumeVisit()
        offerAlert = false
        if engagement.state.offerAlert, input.city != nil {
            let status = await UNUserNotificationCenter.current().notificationSettings().authorizationStatus
            guard !Task.isCancelled, input == request else { return }
            if status == .notDetermined { offerAlert = true; return }
        }
        if input.vehicles.count == 1, host.ledger.admissionForNewVehicle() == .premiumRequired,
           engagement.state.mayOffer(input.day) {
            if checked != input {
                plan = nil
                let loaded = await PlanPreview.load(host)
                guard !Task.isCancelled, input == request else { return }
                checked = input
                plan = PlanPreview.preferred(loaded)
            }
            if plan != nil { return }
        }
        guard visit, !Task.isCancelled, input == request, engagement.state.mayReview(input.day),
              host.currentAccountIdOrNil == nil || input.owner != nil else { return }
        engagement.update { $0.reviewDay = input.day }
        requestReview()
    }
}
