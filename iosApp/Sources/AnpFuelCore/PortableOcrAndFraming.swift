import CryptoKit
#if canImport(Security)
import Security
#endif
import Foundation

/// Portable OCR price parsing, spatial board association, framing and live zoom
/// (P10-T04 / P21-T02 / B-BR-PC02).
///
/// Mirrors `PortablePriceOcr.kt`, `FuelBoardFraming.kt`, and `LiveBoardZoom.kt`; `FuelBoardOcr.swift` holds the board reader.
/// Zero postfix unwrap operators anywhere in this file.
public enum PortablePriceOcr {
    public static let lowConfidenceThreshold: Double = 0.60
    public static let maxCandidates = 10

    public struct OcrCandidate: Equatable, Identifiable {
        public var id: String { "\(raw)-\(priceMilli)" }
        public let priceMilli: Int64
        public let raw: String
        public let confidence: Double
        public let hasCurrencyMarker: Bool
        public let manualEntry: Bool

        public init(
            priceMilli: Int64,
            raw: String,
            confidence: Double,
            hasCurrencyMarker: Bool,
            manualEntry: Bool = false
        ) {
            self.priceMilli = priceMilli
            self.raw = raw
            self.confidence = confidence
            self.hasCurrencyMarker = hasCurrencyMarker
            self.manualEntry = manualEntry
        }
    }

    public static func isLowConfidence(_ candidate: OcrCandidate) -> Bool {
        return !candidate.manualEntry && candidate.confidence < lowConfidenceThreshold
    }

    public static func parseCandidates(_ ocrText: String) -> [OcrCandidate] {
        if ocrText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return [] }
        var out: [OcrCandidate] = []
        let lines = splitLines(ocrText)
        for line in lines {
            if out.count >= maxCandidates { break }
            let marked = lineHasCurrencyMarker(line)
            let raws = scanPriceRaws(line)
            for raw in raws {
                if out.count >= maxCandidates { break }
                guard let milli = toMilliOrNull(raw) else { continue }
                let confidence = marked ? 0.90 : 0.50
                out.append(
                    OcrCandidate(
                        priceMilli: milli,
                        raw: raw,
                        confidence: confidence,
                        hasCurrencyMarker: marked
                    )
                )
            }
        }
        return out
    }

    private static func splitLines(_ text: String) -> [String] {
        return text
            .replacingOccurrences(of: "\r\n", with: "\n")
            .replacingOccurrences(of: "\r", with: "\n")
            .split(separator: "\n", omittingEmptySubsequences: true)
            .map { String($0) }
    }

    private static func lineHasCurrencyMarker(_ line: String) -> Bool {
        let lower = line.lowercased()
        if lower.contains("r$") || lower.contains("brl") || lower.contains("$") || lower.contains("rs") {
            return true
        }
        return false
    }

    private static func scanPriceRaws(_ line: String) -> [String] {
        let chars = Array(line)
        var raws: [String] = []
        var i = 0
        while i < chars.count {
            if !isDigit(chars[i]) {
                i += 1
                continue
            }
            var j = i
            while j < chars.count && isDigit(chars[j]) { j += 1 }
            let intLen = j - i
            if intLen >= 1 && intLen <= 4 && j < chars.count && (chars[j] == "." || chars[j] == ",") {
                var k = j + 1
                while k < chars.count && isDigit(chars[k]) { k += 1 }
                let fracLen = k - (j + 1)
                if fracLen >= 2 && fracLen <= 3 {
                    raws.append(String(chars[i..<k]))
                    i = k
                    continue
                }
            }
            i = j
        }
        return raws
    }

    private static func toMilliOrNull(_ raw: String) -> Int64? {
        let normalized = raw.replacingOccurrences(of: ".", with: ",")
        return try? PortableMoney.parse(normalized)
    }

    private static func isDigit(_ c: Character) -> Bool {
        return c >= "0" && c <= "9"
    }
}

public enum OcrFuelProduct: String, CaseIterable, Codable, Equatable, Hashable, Sendable {
    case ethanol = "ETHANOL"
    case gasolineRegular = "GASOLINE_REGULAR"
    case gasolinePremium = "GASOLINE_PREMIUM"
    case gasolinePremiumGrade = "GASOLINE_PREMIUM_GRADE"
    case dieselS500 = "DIESEL_S500"
    case dieselS10 = "DIESEL_S10"
    case cng = "CNG"
    case lpgP13 = "LPG_P13"
}

/// Finds the price board in a photo from spatial OCR tokens (B-BR-PC02 framing): where to crop, how far to zoom and how much
/// to straighten before reading again. It only chooses pixels to look at; it never reads, repairs or assigns a price.
public enum FuelBoardFraming {
    /// Board rectangle in the token coordinate space, with the digit height and text tilt found there.
    public struct Frame: Equatable {
        public let left: Int
        public let top: Int
        public let right: Int
        public let bottom: Int
        public let priceHeight: Int
        public let angleDegrees: Double
        public let labeled: Bool

        public var width: Int { right - left }
        public var height: Int { bottom - top }
        // Bounding box after straightening. Keeping the original size can cut off the leftmost fuel name.
        public var uprightWidth: Double { upright(width, height) }
        public var uprightHeight: Double { upright(height, width) }

        public init(left: Int, top: Int, right: Int, bottom: Int, priceHeight: Int, angleDegrees: Double, labeled: Bool) {
            self.left = left
            self.top = top
            self.right = right
            self.bottom = bottom
            self.priceHeight = priceHeight
            self.angleDegrees = angleDegrees
            self.labeled = labeled
        }

        private func upright(_ side: Int, _ other: Int) -> Double {
            let radians = angleDegrees * .pi / 180
            return Double(side) * abs(cos(radians)) + Double(other) * abs(sin(radians))
        }
    }

    /// Digit height the framed reading aims for; small digits are the main cause of missed rows.
    public static let targetPriceHeight = 64
    /// Digit height of the compact framed reading; it may shrink a board whose digits are larger.
    public static let compactPriceHeight = 40
    public static let maxZoom = 6.0
    public static let minZoom = 0.4
    /// Below this tilt the axis-aligned association is unaffected.
    public static let minSkewDegrees = 2.5
    /// Beyond this the reported angle is not trusted as a board tilt.
    public static let maxSkewDegrees = 35.0

    private static let separatedPrice = BoardPattern.whole(#"(?:R\$ ?)?[0-9]{1,2}[.,] ?[0-9]{2,3}"#)
    private static let barePrice = BoardPattern.whole("[0-9]{3}")
    private static let zeroPrice = BoardPattern.whole(#"(?:R\$ ?)?0?0[.,] ?0{2,3}"#)
    private static let digits = BoardPattern.whole("[0-9]{1,3}[.,]?")

    private struct Box {
        var left: Int
        var top: Int
        var right: Int
        var bottom: Int

        init(_ tokens: [FuelBoardOcr.Token]) {
            left = tokens.map(\.left).min() ?? 0
            top = tokens.map(\.top).min() ?? 0
            right = tokens.map(\.right).max() ?? 0
            bottom = tokens.map(\.bottom).max() ?? 0
        }
    }

    public static func locate(tokens: [FuelBoardOcr.Token], width: Int, height: Int) -> Frame? {
        guard width > 0, height > 0 else { return nil }
        let usable = FuelBoardOcr.priceBoardTokens(tokens)
        let labels = usable.filter { FuelBoardOcr.isFuelLabel($0.text) && !isPrice($0) }
        let candidates = priceTokens(usable, labels: labels)
        guard let tallest = candidates.map(textHeight).max() else { return nil }
        // Board digits are the largest prices in the scene; small ones are ads or watermarks.
        let prices = candidates.filter { Double(textHeight($0)) >= Double(tallest) * 0.5 }
        let near = labels.filter { label in
            prices.contains { value in
                let h = Double(max(textHeight(label), textHeight(value)))
                return abs(value.cy - label.cy) <= h * 3 && abs(value.cx - label.cx) <= Double(width) * 0.65
            }
        }
        // A line and its own amount element count as one observation.
        if near.isEmpty, !prices.contains(where: { a in prices.contains { a.right <= $0.left || a.bottom <= $0.top } }) { return nil }
        let priceHeight = median(prices.map(textHeight))
        let board = stacked(prices + near, usable: usable, labels: labels, priceHeight: priceHeight)
        var box = Box(board)
        if near.isEmpty {
            // Names were too small to read: boards print them left of or above the digits.
            let priceWidth = median(prices.map(\.width))
            box.left -= priceWidth * 4
            box.right += priceWidth
            box.top -= priceHeight * 2
            box.bottom += priceHeight * 2
        } else {
            let horizontal = max(24, priceHeight)
            let vertical = max(24, priceHeight * 3 / 2)
            box.left -= horizontal
            box.right += horizontal
            box.top -= vertical
            box.bottom += vertical
        }
        let left = max(0, box.left)
        let top = max(0, box.top)
        let right = min(width, box.right)
        let bottom = min(height, box.bottom)
        if right - left < 8 || bottom - top < 8 { return nil }
        let angles = board.map(\.angle).filter { abs($0) <= maxSkewDegrees }.sorted()
        let angle = angles.isEmpty ? 0 : angles[angles.count / 2]
        return Frame(left: left, top: top, right: right, bottom: bottom, priceHeight: priceHeight,
                     angleDegrees: abs(angle) >= minSkewDegrees ? angle : 0, labeled: !near.isEmpty)
    }

    /// Everything that can be a board price: separated numbers, LED digits beside a fuel name and complete lines.
    private static func priceTokens(_ usable: [FuelBoardOcr.Token], labels: [FuelBoardOcr.Token]) -> [FuelBoardOcr.Token] {
        let separated = usable.filter(isPrice)
        let bare = usable.filter { value in
            barePrice.found(in: value.text.trimmingCharacters(in: .whitespacesAndNewlines)) && labels.contains { label in
                let h = Double(max(textHeight(label), textHeight(value)))
                return abs(label.cy - value.cy) <= h * 1.5 && value.left >= label.left
            }
        }
        let inline = labels.filter { label in
            FuelBoardOcr.isPricedFuelLine(label.text) && !separated.contains { amount in
                amount.cx >= Double(label.left) && amount.cx <= Double(label.right) &&
                    amount.cy >= Double(label.top) && amount.cy <= Double(label.bottom)
            }
        }
        var seen = Set<FuelBoardOcr.Token>()
        return (separated + bare + inline).filter { seen.insert($0).inserted }
    }

    /// Rows whose price was read in pieces ("6." + "45") or not at all still belong to the board: take in names and
    /// board-sized digit groups stacked with what was found.
    private static func stacked(
        _ found: [FuelBoardOcr.Token], usable: [FuelBoardOcr.Token], labels: [FuelBoardOcr.Token], priceHeight: Int
    ) -> [FuelBoardOcr.Token] {
        let groups = usable.filter {
            digits.found(in: $0.text.trimmingCharacters(in: .whitespacesAndNewlines)) &&
                Double(textHeight($0)) >= Double(priceHeight) * 0.5
        }
        let reach = priceHeight * 4
        var board = found
        for _ in 1...6 {
            let box = Box(board)
            let spread = (box.right - box.left) / 2
            let added = (labels + groups).filter { token in
                !board.contains(token) && token.right >= box.left - spread && token.left <= box.right + spread &&
                    token.bottom >= box.top - reach && token.top <= box.bottom + reach
            }
            if added.isEmpty { break }
            board += added
        }
        return board
    }

    /// Scale that brings the digits to `digitHeight` without exceeding `maxSide` pixels. The target reading only enlarges;
    /// the compact reading may also shrink oversized digits.
    public static func zoomFor(frame: Frame, maxSide: Int = 2048, digitHeight: Int = targetPriceHeight) -> Double {
        let floorVal = digitHeight >= targetPriceHeight ? 1.0 : minZoom
        let wanted = min(maxZoom, max(floorVal, Double(digitHeight) / Double(max(1, frame.priceHeight))))
        let fit = Double(maxSide) / max(1, frame.uprightWidth, frame.uprightHeight)
        return min(wanted, fit)
    }

    /// Height of the text itself: a tilted token's axis-aligned box is taller than its glyphs.
    static func textHeight(_ token: FuelBoardOcr.Token) -> Int {
        let radians = min(abs(token.angle), maxSkewDegrees) * .pi / 180
        let c = cos(radians)
        let s = sin(radians)
        let boxHeight = Double(token.height)
        let denominator = c * c - s * s
        guard s >= 0.02, denominator >= 0.2 else { return token.height }
        let straight = (boxHeight * c - Double(token.width) * s) / denominator
        return straight >= 1 && straight <= boxHeight ? Int(straight.rounded()) : token.height
    }

    private static func isPrice(_ token: FuelBoardOcr.Token) -> Bool {
        let text = token.text.trimmingCharacters(in: .whitespacesAndNewlines)
        return separatedPrice.found(in: text) && !zeroPrice.found(in: text)
    }

    private static func median(_ values: [Int]) -> Int { values.sorted()[values.count / 2] }
}

public enum LiveBoardZoom {
    public static let targetFill = 0.8
    public static let edgeLimit = 0.95
    public static let maxRatio = 5.0
    public static let wideRatio = 1.0
    public static let hysteresis = 0.15
    public static let confirmAnalyses = 2
    public static let releaseAnalyses = 6

    public struct Board: Equatable, Sendable {
        public let left: Double
        public let top: Double
        public let right: Double
        public let bottom: Double

        public init?(left: Double, top: Double, right: Double, bottom: Double) {
            guard left >= 0, top >= 0, right <= 1, bottom <= 1, left < right, top < bottom else {
                return nil
            }
            self.left = left
            self.top = top
            self.right = right
            self.bottom = bottom
        }

        /// Where the board appears after the center of the picture grows; nil once it leaves the frame.
        public func zoomed(by factor: Double) -> Board? {
            func scale(_ value: Double) -> Double { min(max(0.5 + (value - 0.5) * factor, 0), 1) }
            return Board(left: scale(left), top: scale(top), right: scale(right), bottom: scale(bottom))
        }
    }

    public struct State: Equatable {
        public let ratio: Double
        public let seen: Int
        public let missed: Int
        public let previous: Board?

        public init(ratio: Double, seen: Int = 0, missed: Int = 0, previous: Board? = nil) {
            self.ratio = ratio
            self.seen = seen
            self.missed = missed
            self.previous = previous
        }
    }

    public static func next(state: State, board: Board?, minRatio: Double, maxRatio: Double) -> State {
        let wide = min(max(wideRatio, minRatio), maxRatio)
        let ceiling = max(wide, min(maxRatio, Self.maxRatio))
        guard let board = board else {
            let missed = min(state.missed + 1, releaseAnalyses)
            return State(ratio: missed >= releaseAnalyses ? wide : state.ratio, seen: 0, missed: missed)
        }
        let first = State(ratio: state.ratio, seen: 1, previous: board)
        guard let previous = state.previous, previous.left < board.right, previous.right > board.left,
              previous.top < board.bottom, previous.bottom > board.top else { return first }

        // Compare only overlapping sightings at this zoom. A missed edge must not crop away another price.
        let held = State(ratio: state.ratio, seen: min(state.seen + 1, confirmAnalyses), previous: board)
        guard held.seen >= confirmAnalyses else { return held }
        let left = min(previous.left, board.left)
        let right = max(previous.right, board.right)
        let top = min(previous.top, board.top)
        let bottom = max(previous.bottom, board.bottom)
        let fill = max(right - left, bottom - top)
        let extent = 2.0 * max(abs(left - 0.5), abs(right - 0.5), abs(top - 0.5), abs(bottom - 0.5))
        let rawTarget = state.ratio * min(targetFill / max(0.01, fill), edgeLimit / max(0.01, extent))
        let target = min(ceiling, max(wide, rawTarget))
        let atBound = target == wide || target == ceiling
        let restoresMargin = extent > edgeLimit && target < state.ratio
        let moves = abs(target - state.ratio) / max(0.01, state.ratio) > hysteresis || atBound || restoresMargin
        return moves && target != state.ratio ? State(ratio: target) : held
    }
}

/// Editable, station-bound fields. Recognition can propose a value but cannot edit the review.
public struct CapturePriceReview: Equatable, Sendable {
    public private(set) var products: [FuelProduct]
    public private(set) var conditional = false
    public private(set) var ordinaryConfirmed = false
    private var fields: [FuelProduct: String] = [:]
    private var removed: [FuelProduct: String] = [:]
    private var consumed: Set<Int64> = []
    /// Rows the driver wrote, chose or crossed out: another reading never replaces them.
    private var touched: Set<FuelProduct> = []
    /// Prices read without a fuel name. None of them is sent before the driver chooses its fuel.
    public private(set) var unnamed: [Int64] = []
    /// Rows without a usable price at the last attempt to send.
    public private(set) var marked: Set<FuelProduct> = []

    /// A photo review starts empty: its rows come from the board.
    public init() { products = [] }

    public init(initial: FuelProduct) { products = [initial] }

    /// The rows in the order most boards use.
    public var rows: [FuelProduct] { FuelProduct.allCases.filter { products.contains($0) } }

    /// The rows with something typed; a blank row is never sent.
    public var filled: Int { products.filter { !text($0).trimmingCharacters(in: .whitespaces).isEmpty }.count }

    public func amount(_ product: FuelProduct) -> Int64? {
        try? PortableMoney.parse(PortableMoney.canonicalUserInput(text(product)))
    }

    /// Rows the driver did not touch follow the newest reading, so no guess of an older cut remains.
    public mutating func read(_ result: FuelBoardOcr.Result) {
        for product in products where !touched.contains(product) {
            fields[product] = nil
            products.removeAll { $0 == product }
        }
        for row in result.rows {
            let product = FuelProduct.fromOcr(row.product)
            guard !touched.contains(product), !products.contains(product), removed[product] == nil else { continue }
            products.append(product)
            fields[product] = Self.typed(row.amountMilli)
        }
        let known = Set(products.compactMap { amount($0) })
        var fresh: [Int64] = []
        for value in result.orphans where !known.contains(value) && !fresh.contains(value) { fresh.append(value) }
        unnamed = fresh
        consumed = []
        marked = []
        recordReading(conditional: result.conditional)
    }

    @discardableResult
    public mutating func name(_ milli: Int64, as product: FuelProduct) -> Bool {
        guard unnamed.contains(milli), !products.contains(product) else { return false }
        add(product)
        edit(product, text: Self.typed(milli))
        unnamed.removeAll { $0 == milli }
        return true
    }

    public mutating func ignoreUnnamed(_ milli: Int64) { unnamed.removeAll { $0 == milli } }

    /// Marks each written row that is not a price. True when nothing is wrong.
    @discardableResult
    public mutating func check() -> Bool {
        marked = Set(products.filter { product in
            guard !text(product).trimmingCharacters(in: .whitespaces).isEmpty else { return false }
            guard let amount = amount(product) else { return true }
            return !(1...CommunityWire.maxAmountMilli).contains(amount)
        })
        return marked.isEmpty
    }

    /// How a read price is written into its field: "6,19", or three decimals when the last one matters.
    public static func typed(_ milli: Int64) -> String {
        ContributionPrices.shown((Decimal(milli) / 1_000).formatted(.number.precision(.fractionLength(3)).grouping(.never)))
    }

    public var canRestore: Bool { !removed.isEmpty }
    public var hasEdits: Bool { !fields.isEmpty || canRestore || !consumed.isEmpty }
    public var additional: [FuelProduct] { FuelProduct.allCases.filter { !products.contains($0) } }

    public func text(_ product: FuelProduct) -> String { fields[product] ?? "" }

    public func available(_ milli: Int64) -> Bool { !consumed.contains(milli) }

    public mutating func dismiss(_ milli: Int64) {
        consumed.insert(milli)
    }

    public mutating func recordReading(conditional: Bool) {
        self.conditional = self.conditional || conditional
        ordinaryConfirmed = false
    }

    public mutating func confirmOrdinary(_ confirmed: Bool) {
        ordinaryConfirmed = confirmed
    }

    public mutating func edit(_ product: FuelProduct, text: String) {
        guard products.contains(product) else { return }
        fields[product] = text
        touched.insert(product)
        marked.remove(product)
        ordinaryConfirmed = false
    }

    public mutating func add(_ product: FuelProduct) {
        guard !products.contains(product) else { return }
        products.append(product)
        fields[product] = removed.removeValue(forKey: product) ?? ""
        touched.insert(product)
        ordinaryConfirmed = false
    }

    public mutating func remove(_ product: FuelProduct) {
        guard products.contains(product) else { return }
        removed[product] = fields.removeValue(forKey: product) ?? ""
        products.removeAll { $0 == product }
        touched.insert(product)
        marked.remove(product)
        ordinaryConfirmed = false
    }

    public mutating func restore() {
        for product in FuelProduct.allCases where removed[product] != nil { add(product) }
    }

    @discardableResult
    public mutating func reassign(_ product: FuelProduct, to new: FuelProduct) -> Bool {
        guard let index = products.firstIndex(of: product), !products.contains(new) else { return false }
        removed.removeValue(forKey: new)
        products[index] = new
        touched.insert(new)
        marked.remove(product)
        fields[new] = fields.removeValue(forKey: product) ?? ""
        ordinaryConfirmed = false
        return true
    }

    @discardableResult
    public mutating func assign(_ milli: Int64, to product: FuelProduct) -> Bool {
        guard (PortableMoney.minMilli...PortableMoney.maxMilli).contains(milli),
              available(milli), text(product).isEmpty else { return false }
        add(product)
        edit(product, text: (Decimal(milli) / 1_000).formatted(.number.precision(.fractionLength(3)).grouping(.never)))
        consumed.insert(milli)
        return true
    }

    /// The request includes only the chosen subset. One malformed row blocks the complete review.
    public func prices(condition: PriceConditionKind) -> [FuelProduct: Int64]? {
        guard CommunityWire.conditionWire(condition) != nil,
              !conditional || condition != .standard || ordinaryConfirmed else { return nil }
        var result: [FuelProduct: Int64] = [:]
        for product in products {
            let value = text(product).trimmingCharacters(in: .whitespacesAndNewlines)
            if value.isEmpty { continue }
            guard let amount = try? PortableMoney.parse(PortableMoney.canonicalUserInput(value)),
                  (1...CommunityWire.maxAmountMilli).contains(amount) else { return nil }
            result[product] = amount
        }
        return result.isEmpty ? nil : result
    }
}

/// A station and bounded monetary fields only. Recovery grants no evidence or submission authority.
public struct CaptureRecovery: Codable, Identifiable, Sendable {
    fileprivate struct Entry: Codable, Sendable {
        let product: FuelProduct
        let text: String
        let removed: Bool
    }

    public let id: UUID
    public let stationId: String
    public let city: String
    public let captured: Int64
    public let expires: Int64
    public let condition: PriceConditionKind
    private let entries: [Entry]
    private let conditional: Bool

    public init?(
        id: UUID, stationId: String, city: String, captured: Int64, expires: Int64,
        review: CapturePriceReview, condition: PriceConditionKind
    ) {
        guard captured > 0, captured <= Int64.max - PortablePhoto.transientTTLMillis else { return nil }
        self.id = id
        self.stationId = stationId.lowercased()
        self.city = city
        self.captured = captured
        self.expires = min(expires, captured + PortablePhoto.transientTTLMillis)
        self.condition = condition
        conditional = review.conditional
        entries = review.recoverableEntries
        guard valid(at: captured) else { return nil }
    }

    public var review: CapturePriceReview? {
        guard let first = entries.first else { return nil }
        var restored = CapturePriceReview(initial: first.product)
        for entry in entries {
            restored.add(entry.product)
            restored.edit(entry.product, text: entry.text)
            if entry.removed { restored.remove(entry.product) }
        }
        restored.recordReading(conditional: conditional)
        return restored
    }

    public func matches(entry: String?, city: String?) -> Bool {
        self.city == city && (entry == nil || entry?.lowercased() == stationId)
    }

    public func valid(at now: Int64) -> Bool {
        guard CommunityWire.isUuid(stationId), city.utf8.count == 7,
              city.utf8.allSatisfy({ (48...57).contains($0) }), captured > 0, captured <= now, now < expires,
              expires - captured <= PortablePhoto.transientTTLMillis,
              (1...FuelProduct.allCases.count).contains(entries.count),
              Set(entries.map(\.product)).count == entries.count,
              entries.contains(where: { !$0.text.isEmpty }) else { return false }
        return entries.allSatisfy { row in
            row.text.isEmpty || (row.text.utf8.count <= 8 && row.text.range(
                of: #"\A[0-9]{1,4}(,[0-9]{0,3})?\z"#, options: .regularExpression
            ) != nil)
        }
    }
}

extension CapturePriceReview {
    fileprivate var recoverableEntries: [CaptureRecovery.Entry] {
        let active = products.map { product in
            CaptureRecovery.Entry(product: product, text: PortableMoney.canonicalUserInput(text(product)), removed: false)
        }
        return active + FuelProduct.allCases.compactMap { product -> CaptureRecovery.Entry? in
            guard let text = removed[product] else { return nil }
            return CaptureRecovery.Entry(product: product, text: PortableMoney.canonicalUserInput(text), removed: true)
        }
    }
}

/// The device-only encryption key never grants API access. App credentials and owner identifiers are never serialized.
public final class CaptureRecoveryStore: @unchecked Sendable {
    private enum Failure: Error { case unavailable }
    private let directory: URL
    private let testKey: SymmetricKey?
    private let lock = NSLock()
    private var file: URL { directory.appendingPathComponent("review-v1.bin") }
    private static let limit = 4096

    public init(directory: URL = IosLocalStore.defaultDirectory(), testKey: SymmetricKey? = nil) {
        self.directory = directory.appendingPathComponent("capture-review", isDirectory: true)
        self.testKey = testKey
    }

    public var exists: Bool { FileManager.default.fileExists(atPath: file.path) }

    public func write(_ item: CaptureRecovery, scope: String, now: Int64) throws {
        try lock.withLock {
            guard !scope.isEmpty, item.valid(at: now), let key = try key(create: true),
                  let encrypted = try AES.GCM.seal(
                    JSONEncoder().encode(item), using: key, authenticating: Data(scope.utf8)
                  ).combined, encrypted.count <= Self.limit else { throw Failure.unavailable }
            var folder = directory
            var target = file
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            var settings = URLResourceValues()
            settings.isExcludedFromBackup = true
            try folder.setResourceValues(settings)
            #if os(iOS)
            try encrypted.write(to: target, options: [.atomic, .completeFileProtection])
            #else
            try encrypted.write(to: target, options: .atomic)
            #endif
            try target.setResourceValues(settings)
        }
    }

    public func read(scope: String, now: Int64) throws -> CaptureRecovery? {
        try lock.withLock {
            guard exists else { return nil }
            guard !scope.isEmpty, let key = try key(create: false),
                  let size = try file.resourceValues(forKeys: [.fileSizeKey]).fileSize,
                  (1...Self.limit).contains(size) else {
                try erase()
                return nil
            }
            let bytes = try Data(contentsOf: file)
            guard let box = try? AES.GCM.SealedBox(combined: bytes),
                  let raw = try? AES.GCM.open(box, using: key, authenticating: Data(scope.utf8)),
                  let value = try? JSONDecoder().decode(CaptureRecovery.self, from: raw), value.valid(at: now) else {
                try erase()
                return nil
            }
            return value
        }
    }

    public func purge() throws { try lock.withLock { try erase() } }

    private func erase() throws {
        #if canImport(Security)
        if testKey == nil {
            let status = SecItemDelete(keyQuery as CFDictionary)
            if status != errSecSuccess && status != errSecItemNotFound {
                if exists { try FileManager.default.removeItem(at: file) }
                throw Failure.unavailable
            }
        }
        #endif
        if exists { try FileManager.default.removeItem(at: file) }
    }

    #if canImport(Security)
    private var keyQuery: [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: "com.anpfuel.private-capture-review",
            kSecAttrAccount as String: "recovery-v1",
            kSecAttrSynchronizable as String: false,
        ]
    }
    #endif

    private func key(create: Bool) throws -> SymmetricKey? {
        if let testKey { return testKey }
        #if canImport(Security)
        var read = keyQuery
        read[kSecMatchLimit as String] = kSecMatchLimitOne
        read[kSecReturnData as String] = true
        var result: CFTypeRef?
        let status = SecItemCopyMatching(read as CFDictionary, &result)
        if status == errSecSuccess, let data = result as? Data, data.count == 32 {
            return SymmetricKey(data: data)
        }
        guard status == errSecItemNotFound else { throw Failure.unavailable }
        guard create else { return nil }
        let key = SymmetricKey(size: .bits256)
        var add = keyQuery
        add[kSecAttrAccessible as String] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
        add[kSecValueData as String] = key.withUnsafeBytes { Data($0) }
        let saved = SecItemAdd(add as CFDictionary, nil)
        if saved == errSecDuplicateItem { return try self.key(create: false) }
        guard saved == errSecSuccess else { throw Failure.unavailable }
        return key
        #else
        throw Failure.unavailable
        #endif
    }
}
