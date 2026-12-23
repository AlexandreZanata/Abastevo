import AnpFuelCore
import Foundation

/// Words of Abastevo Coins for the values that the core knows.
enum CoinsText {
    /// A name, the same in every language.
    static let program = "Abastevo Coins"
    /// The complete terms on the site.
    static let termsAddress = URL(string: "https://abastevo.com.br/regulamento-abastevo-coins/")

    // MARK: Amounts

    static func balance(_ coins: Int) -> String { String(localized: "android.coins_balance", defaultValue: "\(coins) coins") }
    static func worth(_ coins: Int) -> String { String(localized: "android.coins_worth", defaultValue: "worth \(coins) coins") }
    static func pending(_ coins: Int) -> String { String(localized: "android.coins_a11y_pending", defaultValue: "\(coins) coins on the way") }
    static func gained(_ coins: Int) -> String { String(localized: "android.coins_a11y_gained", defaultValue: "\(coins) coins received") }
    static func spent(_ coins: Int) -> String { String(localized: "android.coins_a11y_spent", defaultValue: "minus \(coins) coins") }

    // MARK: Missions

    static func station(_ mission: CommunityMission) -> String { StationText.display(mission.stationName) }

    /// "sem preço há 9 dias" or "nunca teve preço".
    static func age(_ mission: CommunityMission, _ today: CoinDay) -> String {
        guard let days = mission.daysWithoutPrice(on: today) else { return String(localized: "android.coins_never_priced") }
        return String(localized: "android.coins_days_without_price", defaultValue: "no price for \(days) days")
    }

    /// Nil too when nobody can see on the map where the station is.
    static func distance(_ mission: CommunityMission) -> String? {
        mission.hasPin ? mission.distanceMeters.map(EvText.distance) : nil
    }

    static func line(_ mission: CommunityMission, _ today: CoinDay) -> String {
        sentence([distance(mission), age(mission, today)].compactMap { $0 }.joined(separator: " · "))
    }

    static func room(_ room: EarningRoom) -> String {
        switch room {
        case .open(let stations): return String(localized: "android.coins_room_open", defaultValue: "\(stations) more stations today.")
        case .dayFull: return String(localized: "android.coins_room_day_full")
        case .weekFull: return String(localized: "android.coins_room_week_full")
        case .suspended: return String(localized: "android.coins_room_suspended")
        }
    }

    // MARK: Community

    static func place(_ place: Int) -> String { String(format: String(localized: "android.coins_place"), place) }
    static func visits(_ count: Int) -> String { String(localized: "android.coins_visits", defaultValue: "\(count) visits") }

    static func visits(_ count: Int, in month: CoinMonth) -> String {
        String(format: String(localized: "coins.visits_in_month"), visits(count), name(of: month))
    }

    static func guardianDays(_ days: Int) -> String {
        String(localized: "android.coins_guardian_days", defaultValue: "\(days) days with a visit in 30 days")
    }

    static func rankingTitle(_ month: CoinMonth) -> String {
        sentence(String(format: String(localized: "android.coins_month_ranking"), name(of: month)))
    }

    // MARK: Days

    /// The month alone, as in "junho".
    static func name(of month: CoinMonth) -> String {
        let names = DateFormatter().standaloneMonthSymbols ?? []
        return names.indices.contains(month.month - 1) ? names[month.month - 1] : ""
    }

    /// Hoje, Ontem, the weekday of the last days, or the date.
    static func day(_ at: Date, _ today: CoinDay) -> String {
        switch CoinDay(at).days(until: today) {
        case 0: return String(localized: "android.coins_today")
        case 1: return String(localized: "android.coins_yesterday")
        case 2...6: return sentence(at.formatted(inBrasilia.weekday(.wide)))
        default: return at.formatted(inBrasilia.day().month(.abbreviated))
        }
    }

    static func date(_ at: Date) -> String { at.formatted(inBrasilia.day().month(.wide)) }

    /// When the shown numbers were read, on the phone's own clock.
    static func readTime(_ at: Date) -> String { at.formatted(date: .numeric, time: .shortened) }

    private static let inBrasilia: Date.FormatStyle = {
        var style = Date.FormatStyle()
        style.timeZone = CoinDay.zone
        return style
    }()

    /// The first letter as a sentence starts.
    static func sentence(_ text: String) -> String { text.prefix(1).uppercased(with: .current) + text.dropFirst() }
}

// MARK: - Exchange

extension CoinsText {
    static func premiumDays(_ days: Int) -> String {
        String(localized: "android.coins_premium_days", defaultValue: "\(days) days of Premium")
    }

    static func offer(_ card: ExchangeCard) -> String {
        let price = card.offer.coins
        if card.missingCoins > 0 {
            let missing = card.missingCoins
            return String(
                format: String(localized: "coins.offer_missing"), String(format: String(localized: "android.coins_offer_price"), price),
                String(localized: "coins.missing", defaultValue: "\(missing) to go")
            )
        }
        return String(
            format: card.isPossible ? String(localized: "android.coins_offer_ready") : String(localized: "android.coins_offer_price"), price
        )
    }

    /// What is missing besides coins; the missing coins are already in the line above the bar.
    static func steps(_ card: ExchangeCard) -> [String] {
        card.steps.flatMap { step -> [String] in
            switch step {
            case .missingCoins: return []
            case .accountAge(let readyAt, _): return [String(format: String(localized: "android.coins_step_account"), date(readyAt))]
            case .visits(let done, let needed, let days, let daysNeeded):
                // More than needed is simply done.
                return [
                    String(format: String(localized: "android.coins_step_visits"), min(done, needed), needed),
                    String(format: String(localized: "android.coins_step_days"), min(days, daysNeeded), daysNeeded),
                ]
            case .premiumActive: return [String(localized: "android.coins_step_premium_active")]
            case .premiumBankFull: return [String(localized: "android.coins_step_bank_full")]
            case .suspended(let until):
                return [until.map { String(format: String(localized: "android.coins_step_suspended_until"), date($0)) }
                    ?? String(localized: "android.coins_step_suspended")]
            case .programOff: return [String(localized: "android.coins_step_off")]
            case .unknown: return [String(localized: "android.coins_step_unknown")]
            }
        }
    }

    static func exchangeQuestion(_ card: ExchangeCard) -> String {
        String(format: String(localized: "coins.exchange_body"), premiumDays(card.offer.premiumDays), (card.balance - card.offer.coins).formatted())
    }

    static func message(_ message: CoinsWalletModel.Message) -> String {
        switch message {
        case .exchanged(let until): return String(format: String(localized: "android.coins_exchange_done"), date(until))
        case .exchangeUncertain: return String(localized: "android.coins_exchange_uncertain")
        case .failed(let failure): return self.failure(failure)
        }
    }

    static func failure(_ failure: CoinsFailure) -> String {
        switch failure {
        case .deviceInUse: return String(localized: "android.coins_error_device")
        case .termsOutdated: return String(localized: "android.coins_error_terms")
        case .off: return String(localized: "android.coins_error_off")
        case .offline: return String(localized: "android.coins_error_offline")
        case .sessionRequired: return String(localized: "android.coins_error_session")
        case .suspended: return String(localized: "android.coins_step_suspended")
        case .insufficientBalance: return String(localized: "android.coins_error_balance")
        case .firstExchange: return String(localized: "android.coins_error_first")
        case .premiumActive: return String(localized: "android.coins_step_premium_active")
        case .premiumBankFull: return String(localized: "android.coins_step_bank_full")
        case .notJoined, .unavailable: return String(localized: "android.coins_error_generic")
        }
    }
}

// MARK: - Visits

extension CoinsText {
    static func story(_ story: CoinVisitStory) -> String {
        switch story {
        case .checking: return String(localized: "android.coins_reason_checking")
        case .earned(_, _, let inReview, let line, let held):
            if inReview { return String(localized: "android.coins_reason_in_review") }
            if held { return String(localized: "android.coins_reason_held") }
            switch line {
            case .staleStation: return String(localized: "android.coins_reason_stale")
            case .updatedPrice: return String(localized: "android.coins_reason_updated")
            case .confirmation: return String(localized: "android.coins_reason_confirmed")
            case nil: return String(localized: "android.coins_reason_partial")
            }
        case .noCoins(let reason): return self.reason(reason)
        case .unknown: return String(localized: "android.coins_reason_open_unknown")
        }
    }

    static func reason(_ reason: CoinVisitReason) -> String {
        switch reason {
        case .priceRemoved: return String(localized: "android.coins_reason_price_removed")
        case .suspended: return String(localized: "android.coins_reason_suspended")
        case .blocked: return String(localized: "android.coins_reason_blocked")
        case .ownStation: return String(localized: "android.coins_reason_own_station")
        case .tooFar: return String(localized: "android.coins_reason_too_far")
        case .noLocation: return String(localized: "android.coins_reason_no_location")
        case .recentPrice: return String(localized: "android.coins_reason_recent_price")
        case .dailyLimit: return String(localized: "android.coins_reason_daily_limit")
        case .stationLimit: return String(localized: "android.coins_reason_station_limit")
        case .weeklyLimit: return String(localized: "android.coins_reason_weekly_limit")
        case .reviewExpired: return String(localized: "android.coins_reason_review_expired")
        case .rejected: return String(localized: "android.coins_reason_rejected")
        case .fraud: return String(localized: "android.coins_reason_fraud")
        case .expired: return String(localized: "android.coins_reason_expired")
        case .unknown: return String(localized: "android.coins_reason_unknown")
        }
    }
}

// MARK: - Price sent

extension CoinsText {
    /// Says that a mark was reached only when the core could prove it.
    static func heading(_ goal: SentGoal?) -> String {
        // A goal that was already over is neither news nor progress; the ring still shows it.
        guard let goal, !(goal.step == .progress && goal.goal.isReached) else { return String(localized: "android.coins_sent_thanks") }
        let city = StationText.display(goal.goal.city.name)
        switch goal.step {
        case .halfReached: return String(format: String(localized: "android.coins_goal_half"), city)
        case .completed: return String(format: String(localized: "android.coins_goal_complete"), city)
        case .progress:
            return String(format: String(localized: "android.coins_goal_progress"), city, goal.goal.stationsWithPrice, goal.goal.goal)
        }
    }

    static func ring(_ goal: CityGoal) -> String {
        let stations = goal.goal
        return goal.stationsWithPrice > goal.goal
            ? String(localized: "android.coins_ring_over", defaultValue: "stations, goal of \(stations) reached")
            : String(localized: "android.coins_ring_of", defaultValue: "of \(stations) stations")
    }

    static func stationLine(_ sent: PriceSent) -> String? {
        guard sent.summary.mission != nil, let name = sent.stationName.map({ StationText.display($0) }) else { return nil }
        guard let days = sent.summary.daysWithoutPrice else { return String(format: String(localized: "android.coins_sent_was_new"), name) }
        return String(format: String(localized: "coins.sent_was_stale"), name, String(localized: "coins.days", defaultValue: "\(days) days"))
    }

    /// What may still happen to the coins of this visit, never more than the phone can know.
    static func sent(_ coins: SentCoins, isLong: Bool = false) -> (title: String, detail: String) {
        switch coins {
        case .pending(let amount):
            // The plus stands at the number, wherever the language puts it.
            let title = pending(amount)
            let number = amount.formatted()
            let signed = title.range(of: number).map { title.replacingCharacters(in: $0, with: "+" + number) } ?? title
            return (signed, isLong ? String(localized: "android.coins_sent_release_long") : String(localized: "android.coins_sent_release"))
        case .checking:
            return (String(localized: "android.coins_sent_checking"), String(localized: "android.coins_sent_checking_hint"))
        case .none(let why):
            return (String(localized: "android.coins_sent_none"), sentence(noCoins(why)))
        }
    }

    private static func noCoins(_ why: NoCoinsYet) -> String {
        switch why {
        case .notJoined: return String(localized: "android.coins_room_join")
        case .noLocation: return String(localized: "android.coins_sent_no_location")
        case .ownStation: return String(localized: "android.coins_reason_own_station")
        case .dayFull: return String(localized: "android.coins_room_day_full")
        case .weekFull: return String(localized: "android.coins_room_week_full")
        case .suspended: return String(localized: "android.coins_room_suspended")
        }
    }

    static func detail(_ visits: SentVisits) -> String? {
        if let missing = visits.missing, let next = visits.nextPlace {
            return String(
                format: String(localized: "coins.sent_missing"), String(localized: "coins.sent_missing_visits", defaultValue: "\(missing) more"), next
            )
        }
        return visits.place.map(place)
    }
}
