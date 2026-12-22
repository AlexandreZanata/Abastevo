import Foundation

/// The device retains dates and counts only. No station identity, query or trip history.
public struct DriverEngagement: Codable, Equatable, Sendable {
    private var days = 0
    private var lastVisit: String?
    private var offerDays = 0
    private var lastOffer: String?
    public var dismissed: String?
    public var reviewDay: String?
    public var closedAlert = false

    public init() {}

    public mutating func visit(_ day: String) {
        guard day > (lastVisit ?? ""), AnpCalendar.parseIsoDay(day) != nil else { return }
        days = min(4, days + 1)
        lastVisit = day
    }

    public var offerAlert: Bool { (1...3).contains(days) && !closedAlert }

    public func mayReview(_ day: String) -> Bool {
        guard days >= 2 else { return false }
        guard let reviewDay else { return true }
        return (AnpCalendar.daysBetween(reviewDay, day) ?? -1) >= 120
    }

    public func mayOffer(_ day: String) -> Bool {
        guard days >= 4, dismissed != day else { return false }
        guard let lastOffer else { return true }
        return lastOffer == day || (offerDays < 3 && (AnpCalendar.daysBetween(lastOffer, day) ?? -1) >= 30)
    }

    public mutating func shown(_ day: String) {
        guard mayOffer(day), lastOffer != day else { return }
        lastOffer = day
        offerDays += 1
    }
}

/// The anonymous endpoint contains product identifiers only. It grants neither access nor a purchase token.
public enum PublicApplePlans {
    private struct Page: Decodable {
        struct Offer: Decodable {
            let provider: String
            let accountBinding: String?
            let managementUrl: String?
            let products: [PremiumStoreProductWire]
        }
        let storeOffers: [Offer]
    }

    public static func identifiers(_ data: Data) throws -> [String] {
        let page = try PremiumStoreBilling.decoder().decode(Page.self, from: data)
        let apple = page.storeOffers.filter { $0.provider == PremiumStoreBilling.appStoreProvider }
        guard apple.count == 1, let offer = apple.first, offer.accountBinding == nil, offer.managementUrl == nil,
              !offer.products.isEmpty, Set(offer.products.map(\.productId)).count == offer.products.count,
              offer.products.allSatisfy({ item in
                  item.planIds.isEmpty && item.productId.range(
                      of: #"\A[A-Za-z0-9._-]{1,150}\z"#, options: .regularExpression
                  ) != nil
              }) else { return [] }
        return offer.products.map(\.productId)
    }
}
