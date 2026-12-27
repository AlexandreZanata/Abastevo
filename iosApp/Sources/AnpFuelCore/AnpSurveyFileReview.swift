import Foundation

/// B-BR-APP-SURVEY-03 — Decides from its rows whether a file of the weekly survey may be stored. Swift port of Android
/// `SurveyFileReviewRule`.
///
/// A row that is not certain is left out. A few of them are mistakes of the file; more than that means that the file is
/// not what it seems to be, and none of it is stored. The limits and the codes are the ones of
/// contracts/testdata/anp-source, shared with the server and the Android app.
/// Zero postfix unwrap operators anywhere in this file.
enum AnpSurveyFileReview {
    /// Why a row cannot be used.
    enum Doubt: String {
        case newFuel = "new-fuel"
        case outsideWeek = "outside-window"
        case dateOrder = "date-order"
        case unitMismatch = "unit-mismatch"
        case ambiguousFuel = "ambiguous-product"
        case implausiblePrice = "implausible-price"
        case priceOrder = "price-order"
        case missingFuel = "unknown-fuel-label"
        case missingPrice = "missing-price"
        case missingDate = "missing-date"
        case missingCity = "unknown-city"
        case unknownState = "unknown-state"
        case unprovenCnpj = "cnpj-checksum-invalid"
    }

    /// Shares of the rows, in percent. A limit that is met exactly passes.
    private static let mostLeftOut = 1
    private static let mostOutsideWeek = 50
    private static let usualSize = 80
    /// With fewer rows than this, an ordinary week looks like a change.
    private static let minComparableRows = 100

    /// Doubts that hold a file under a code of their own.
    private static let ownCodes: [(refusal: AnpSurveyRefusal, doubt: Doubt, percent: Int)] = [
        (.otherWeek, .outsideWeek, mostOutsideWeek), (.dateOrder, .dateOrder, mostLeftOut),
        (.unitMismatch, .unitMismatch, mostLeftOut), (.ambiguousProduct, .ambiguousFuel, mostLeftOut),
        (.priceRange, .implausiblePrice, mostLeftOut), (.priceOrder, .priceOrder, mostLeftOut),
    ]

    /// The code that refuses the file, or nil when its rows may be stored.
    static func refusal(kept: Int, setAside: [Doubt: Int], fuelsKeepTheirSize: Bool) -> AnpSurveyRefusal? {
        let counted = fuelsKeepTheirSize ? setAside.filter { $0.key != .newFuel } : setAside
        let leftOut = counted.values.reduce(0, +)
        let total = kept + leftOut
        func over(_ rows: Int, _ percent: Int) -> Bool { rows * 100 > total * percent }
        if let own = ownCodes.first(where: { over(counted[$0.doubt] ?? 0, $0.percent) }) { return own.refusal }
        if over(leftOut, mostLeftOut) { return .tooManyLeftOut }
        return kept == 0 ? .empty : nil
    }

    /// Tells whether an unknown label can only be a new fuel, and not another name of a `known` one: each fuel of the
    /// last `stored` week has its usual number of rows in the `file`. Without such a week, every known fuel must be there.
    static func fuelsKeepTheirSize(known: Set<FuelProduct>, stored: [FuelProduct: Int], file: [FuelProduct: Int]) -> Bool {
        let usual = stored.filter { $0.value >= minComparableRows }
        if usual.isEmpty { return known.allSatisfy { (file[$0] ?? 0) > 0 } }
        return usual.allSatisfy { (file[$0.key] ?? 0) * 100 >= $0.value * usualSize }
    }
}

/// The rows of a file that can be used, and how many were left out for each doubt.
struct AnpJudgedRows<Row> {
    private(set) var rowsByFuel: [FuelProduct: Int] = [:]
    private var leftOut: [AnpSurveyFileReview.Doubt: Int] = [:]
    private var byKey: [String: Row] = [:]
    private var order: [String] = []

    var kept: Int { rowsByFuel.values.reduce(0, +) }
    var leftOutCount: Int { leftOut.values.reduce(0, +) }
    /// The last row of a key counts.
    var rows: [Row] { order.compactMap { byKey[$0] } }

    mutating func leaveOut(_ doubt: AnpSurveyFileReview.Doubt) { leftOut[doubt, default: 0] += 1 }

    mutating func count(_ fuel: FuelProduct) { rowsByFuel[fuel, default: 0] += 1 }

    mutating func keep(_ row: Row, key: String) {
        if byKey.updateValue(row, forKey: key) == nil { order.append(key) }
    }

    /// A file that cannot be trusted gives none of its rows.
    func review(stored: [FuelProduct: Int]) throws {
        let keepsSize = AnpSurveyFileReview.fuelsKeepTheirSize(known: AnpSurveyNames.fuels, stored: stored, file: rowsByFuel)
        if let refusal = AnpSurveyFileReview.refusal(kept: kept, setAside: leftOut, fuelsKeepTheirSize: keepsSize) { throw refusal }
    }
}
