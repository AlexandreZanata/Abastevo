import CryptoKit
#if canImport(Security)
import Security
#endif
import Foundation

/// Portable OCR price parsing, spatial board association, framing and live zoom
/// (P10-T04 / P21-T02 / B-BR-PC02).
///
/// Mirrors `PortablePriceOcr.kt`, `FuelBoardOcr.kt`, `FuelBoardFraming.kt`, and `LiveBoardZoom.kt`.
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

public enum FuelBoardOcr {
    public struct Token: Equatable, Hashable, Sendable {
        public let text: String
        public let left: Int
        public let top: Int
        public let right: Int
        public let bottom: Int
        public let angle: Double

        public var height: Int { max(1, bottom - top) }
        public var cx: Double { Double(left + right) / 2.0 }
        public var cy: Double { Double(top + bottom) / 2.0 }

        public init(text: String, left: Int, top: Int, right: Int, bottom: Int, angle: Double = 0) {
            self.text = text
            self.left = left
            self.top = top
            self.right = right
            self.bottom = bottom
            self.angle = angle
        }
    }

    public struct Row: Equatable, Hashable, Sendable {
        public let product: OcrFuelProduct
        public let amountMilli: Int64

        public init(product: OcrFuelProduct, amountMilli: Int64) {
            self.product = product
            self.amountMilli = amountMilli
        }
    }

    public struct Result: Equatable, Sendable {
        public let rows: [Row]
        public let conditional: Bool
        public let unresolved: Bool
        public let orphans: [Int64]
        public let conflictingProducts: Set<OcrFuelProduct>
        public let competingAmounts: [OcrFuelProduct: Set<Int64>]

        public init(
            rows: [Row],
            conditional: Bool,
            unresolved: Bool,
            orphans: [Int64] = [],
            conflictingProducts: Set<OcrFuelProduct> = [],
            competingAmounts: [OcrFuelProduct: Set<Int64>] = [:]
        ) {
            self.rows = rows
            self.conditional = conditional
            self.unresolved = unresolved
            self.orphans = orphans
            self.conflictingProducts = conflictingProducts
            self.competingAmounts = competingAmounts
        }
    }

    public static let maxOrphans = 5
    public static let maxViews = 4
    private static let maxSuggestedUnitPriceMilli: Int64 = 15_000

    private static let paymentHint = #"\b(VISTA|AVISTA|DINHEIRO|CARTAO|CARTOES|CREDITO|DEBITO|PIX|APP|CLUBE|FIDELIDADE|PROMOCAO|DESCONTOS?|CASHBACK)\b"#
    private static let nonPrice = #"\b(TOTAL|VOLUME|LITROS|TEL|TELEFONE|FONE|WHATSAPP|CONTATO|DATA|VALIDADE|DESCONTOS?|ECONOMIZE|ECONOMIA|CASHBACK)\b|\d\s*(?:%|L(?:ITROS?)?\b)|\b\d{1,2}[./-]\d{1,2}[./-]\d{2,4}\b"#

    private static func aligned(_ a: Token, _ b: Token) -> Bool {
        abs(a.cy - b.cy) <= Double(max(a.height, b.height)) * 0.5
    }

    private static func normalizedPriceText(_ text: String) -> String {
        var value = text.trimmingCharacters(in: .whitespacesAndNewlines)
            .replacingOccurrences(of: #"(?<=\d)\s*([.,])\s*(?=\d)"#, with: "$1", options: .regularExpression)
        let raised: [Character] = Array("⁰¹²³⁴⁵⁶⁷⁸⁹")
        if let digit = value.last, let number = raised.firstIndex(of: digit),
           value.dropLast().range(of: #"\d[.,]\d\d$"#, options: .regularExpression) != nil {
            value = String(value.dropLast()) + String(number)
        }
        return value.replacingOccurrences(of: #"(?i)(?<=\d)\s*/\s*L(?:ITRO)?\b"#, with: "", options: .regularExpression)
    }

    /// Apply context before matching or framing so a crop cannot turn a discount into a price.
    fileprivate static func boardTokens(_ input: [Token]) -> [Token] {
        var seen = Set<Token>()
        let tokens = input.prefix(512).compactMap { token -> Token? in
            guard token.text.count <= 256, token.right > token.left, token.bottom > token.top else { return nil }
            let normalized = Token(text: normalizedPriceText(token.text), left: token.left, top: token.top,
                                   right: token.right, bottom: token.bottom, angle: token.angle)
            return seen.insert(normalized).inserted ? normalized : nil
        }
        let excluded = tokens.filter { normalizeFuelText($0.text).range(of: nonPrice, options: .regularExpression) != nil }
        let headings = excluded.filter { !$0.text.contains(where: \.isNumber) }
        let suffixes = tokens.filter { ["%", "L", "LITRO", "LITROS"].contains(normalizeFuelText($0.text)) }
        let fuels = tokens.filter { isFuelLabel($0.text) }
        let clean = tokens.filter { value in
            guard value.text.contains(where: \.isNumber) else { return true }
            if excluded.contains(where: {
                $0.left <= value.left + 2 && $0.top <= value.top + 2 &&
                    $0.right >= value.right - 2 && $0.bottom >= value.bottom - 2
            }) { return false }
            if suffixes.contains(where: { (0...value.height).contains($0.left - value.right) && aligned(value, $0) }) { return false }
            guard let heading = headings.filter({ $0.right <= value.left && aligned($0, value) })
                .max(by: { $0.right < $1.right }) else { return true }
            return fuels.contains { $0.left >= heading.right && $0.right <= value.left && aligned($0, value) }
        }

        // Rejoin a detached diesel grade before considering separator-less LED prices.
        let prefixes = clean.filter { normalizeFuelText($0.text).range(of: #"^(?:DIESEL\s*)?S\s*-?$"#, options: .regularExpression) != nil }
        let digits = clean.filter { $0.text.count == 1 && $0.text.first?.isNumber == true }
        return clean.compactMap { value in
            if value.text.range(of: #"^[0-9]{1,3}$"#, options: .regularExpression) != nil,
               let prefix = prefixes.filter({ (0...value.height).contains(value.left - $0.right) && aligned($0, value) })
                .max(by: { $0.right < $1.right }) {
                return Token(text: "S" + value.text, left: prefix.left, top: value.top, right: value.right,
                             bottom: value.bottom, angle: value.angle)
            }
            if value.text.count == 3, value.text.allSatisfy(\.isNumber), clean.contains(where: { parent in
                parent != value && parent.left <= value.left + 2 && parent.right >= value.right - 2 &&
                    parent.top <= value.top + 2 && parent.bottom >= value.bottom - 2 &&
                    PortablePriceOcr.parseCandidates(parent.text).contains { $0.raw.hasSuffix(value.text) }
            }) { return nil }
            guard value.text.range(of: #"^(?:R\$\s*)?\d{1,2}[.,]\d{2}$"#, options: .regularExpression) != nil else { return value }
            let raised = digits.filter { digit in
                let h = Double(value.height)
                return (0...(value.height / 4)).contains(digit.left - value.right) &&
                    (0.3...0.7).contains(Double(digit.height) / h) &&
                    Double(abs(digit.top - value.top)) <= h * 0.2 && digit.bottom < value.bottom
            }
            guard raised.count == 1, let digit = raised.first else { return value }
            return Token(text: value.text + digit.text, left: value.left, top: value.top, right: digit.right,
                         bottom: value.bottom, angle: value.angle)
        }
    }

    fileprivate static func boardAngle(_ tokens: [Token]) -> Double {
        let degrees = tokens.map(\.angle).filter {
            (FuelBoardFraming.minSkewDegrees...FuelBoardFraming.maxSkewDegrees).contains(abs($0))
        }.sorted()
        guard degrees.count >= 2 else { return 0 }
        let median = degrees[degrees.count / 2]
        return degrees.filter { abs($0 - median) <= FuelBoardFraming.minSkewDegrees }.count > degrees.count / 2 ? median : 0
    }

    public static func associate(tokens input: [Token]) -> Result {
        let original = boardTokens(input)
        let slope = tan(boardAngle(original) * .pi / 180)
        let conditional = input.prefix(512).contains {
            $0.text.count <= 256 && normalizeFuelText($0.text).range(of: paymentHint, options: .regularExpression) != nil
        }

        let grades = original.filter {
            normalizeFuelText($0.text).range(of: #"^S[ -]?\d{1,3}$"#, options: .regularExpression) != nil
        }
        let labels = original.compactMap { token -> (Token, OcrFuelProduct)? in
            var name = normalizeFuelText(token.text)
            if name == "DIESEL", let grade = grades.filter({ aligned(token, $0) && $0.left >= token.right })
                .min(by: { $0.left < $1.left }) {
                name += " " + normalizeFuelText(grade.text)
            }
            guard let product = classifyProduct(name) else { return nil }
            return (token, product)
        }

        var rawPrices: [(Token, Int64)] = []
        for token in original {
            let candidates = PortablePriceOcr.parseCandidates(token.text)
            if !candidates.isEmpty {
                for candidate in candidates {
                    rawPrices.append((token, candidate.priceMilli))
                }
            } else if !labels.isEmpty, token.text.count == 3, token.text.allSatisfy({ $0 >= "0" && $0 <= "9" }) {
                let recovered = "\(token.text.prefix(1)),\(token.text.dropFirst())"
                if let milli = try? PortableMoney.parse(recovered) {
                    rawPrices.append((token, milli))
                }
            }
        }

        var rows: [Row] = []
        var orphans: [Int64] = []
        var assignedByFuel: [OcrFuelProduct: Set<Int64>] = [:]
        var unresolved = false

        for (valueToken, amount) in rawPrices {
            if !plausible(amount) {
                unresolved = true
                continue
            }
            var bestScore = Double.greatestFiniteMagnitude
            var bestProduct: OcrFuelProduct?
            for (labelToken, product) in labels {
                let h = Double(max(labelToken.height, valueToken.height))
                if labelToken == valueToken {
                    bestScore = 0
                    bestProduct = product
                    break
                }
                let rowOffset = abs(valueToken.cy - labelToken.cy - slope * (valueToken.cx - labelToken.cx)) / h
                let sameRow = rowOffset <= 0.75 && Double(valueToken.left) >= Double(labelToken.right) - h
                let below = Double(valueToken.top) >= Double(labelToken.bottom) - h * 0.2
                    && (Double(valueToken.top) - Double(labelToken.bottom)) / h <= 2.0
                    && abs(labelToken.cx - valueToken.cx) <= Double(max(labelToken.right - labelToken.left, valueToken.right - valueToken.left)) * 0.75
                let score: Double?
                if sameRow {
                    score = rowOffset + max(0.0, Double(valueToken.left - labelToken.right)) / (h * 20.0)
                } else if below {
                    score = 1.0 + max(0.0, Double(valueToken.top - labelToken.bottom)) / h + abs(labelToken.cx - valueToken.cx) / (h * 10.0)
                } else {
                    score = nil
                }
                if let s = score, s < bestScore {
                    bestScore = s
                    bestProduct = product
                }
            }
            if let fuel = bestProduct {
                var set = assignedByFuel[fuel] ?? []
                set.insert(amount)
                assignedByFuel[fuel] = set
            } else {
                unresolved = true
                if !orphans.contains(amount) && orphans.count < maxOrphans {
                    orphans.append(amount)
                }
            }
        }

        var conflicts: Set<OcrFuelProduct> = []
        for fuel in assignedByFuel.keys.sorted(by: { $0.rawValue < $1.rawValue }) {
            let amounts = assignedByFuel[fuel] ?? []
            if amounts.count == 1, let single = amounts.first {
                rows.append(Row(product: fuel, amountMilli: single))
            } else {
                unresolved = true
                conflicts.insert(fuel)
                for amount in rawPrices.map({ $0.1 }) where amounts.contains(amount) {
                    if !orphans.contains(amount) && orphans.count < maxOrphans {
                        orphans.append(amount)
                    }
                }
            }
        }
        rows.sort { $0.product.rawValue < $1.product.rawValue }
        return Result(
            rows: rows,
            conditional: conditional,
            unresolved: unresolved,
            orphans: orphans,
            conflictingProducts: conflicts,
            competingAmounts: assignedByFuel.filter { conflicts.contains($0.key) }
        )
    }

    /// Each view casts at most one vote per product. Never infer trust from repeated reads.
    public static func reconcile(_ views: [Result]) -> Result {
        guard (1...maxViews).contains(views.count) else {
            return Result(rows: [], conditional: views.contains { $0.conditional }, unresolved: true)
        }
        let assigned = views.flatMap(\.rows)
        let counts = Dictionary(grouping: assigned, by: { $0 }).mapValues(\.count)
        let doubted = Set(views.flatMap(\.conflictingProducts))
        var competing: [OcrFuelProduct: Set<Int64>] = [:]
        for view in views {
            for (fuel, values) in view.competingAmounts {
                competing[fuel, default: []].formUnion(values)
            }
        }
        var manual = views.flatMap(\.orphans)
        var rows: [Row] = []
        var conflicts: Set<OcrFuelProduct> = []
        var visited: Set<OcrFuelProduct> = []
        for fuel in assigned.map(\.product) + doubted.sorted(by: { $0.rawValue < $1.rawValue })
            where visited.insert(fuel).inserted {
            let amounts = views.compactMap { view -> Int64? in
                let matches = view.rows.filter { $0.product == fuel }
                return matches.count == 1 ? matches.first?.amountMilli : nil
            }
            let votes = Dictionary(grouping: amounts, by: { $0 }).mapValues(\.count)
            if let winner = votes.max(by: { $0.value < $1.value }),
               votes.values.filter({ $0 == winner.value }).count == 1, plausible(winner.key) {
                let explained = (competing[fuel] ?? []).allSatisfy { rival in
                    rival == winner.key || counts.contains { row, count in
                        count >= 2 && row.product != fuel && row.amountMilli == rival
                    }
                }
                let lone = winner.value == 1 && votes.count == 1 && !doubted.contains(fuel)
                if lone || (winner.value >= 2 && explained) {
                    rows.append(Row(product: fuel, amountMilli: winner.key))
                    continue
                }
            }
            conflicts.insert(fuel)
            manual += amounts
        }
        for row in rows where rows.contains(where: { other in
            row.product != other.product && row.amountMilli == other.amountMilli &&
                !views.contains { $0.rows.contains(row) && $0.rows.contains(other) }
        }) {
            conflicts.insert(row.product)
            manual.append(row.amountMilli)
        }
        var seen: Set<Int64> = []
        return Result(
            rows: rows.filter { !conflicts.contains($0.product) },
            conditional: views.contains { $0.conditional },
            unresolved: !conflicts.isEmpty || views.contains { $0.unresolved },
            orphans: Array(manual.filter { seen.insert($0).inserted }.prefix(maxOrphans)),
            conflictingProducts: conflicts,
            competingAmounts: competing.filter { conflicts.contains($0.key) }
        )
    }

    public static func isFuelLabel(_ text: String) -> Bool {
        return classifyProduct(normalizeFuelText(text)) != nil
    }

    public static func classifyProduct(_ normalized: String) -> OcrFuelProduct? {
        if normalized.contains("ETANOL") || normalized.contains("ALCOOL") {
            return .ethanol
        }
        if normalized.contains("DIESEL") {
            if normalized.range(of: #"\bS[ -]?10\b"#, options: .regularExpression) != nil { return .dieselS10 }
            if normalized.range(of: #"\bS[ -]?500\b"#, options: .regularExpression) != nil { return .dieselS500 }
            return normalized.range(of: #"\bS[ -]?\d+"#, options: .regularExpression) == nil ? .dieselS500 : nil
        }
        if normalized.contains("GNV") || normalized.contains("GAS NATURAL") {
            return .cng
        }
        if normalized.contains("PODIUM") || normalized.contains("PREMIUM") || normalized.contains("OCTAPRO") || normalized.contains("RACING") {
            return .gasolinePremiumGrade
        }
        if normalized.contains("ADITIV") || normalized.contains("GRID") {
            return .gasolinePremium
        }
        if normalized.contains("GASOLINA") {
            return .gasolineRegular
        }
        return nil
    }

    private static func normalizeFuelText(_ text: String) -> String {
        return text.folding(options: [.diacriticInsensitive, .caseInsensitive], locale: Locale(identifier: "pt_BR")).uppercased()
    }

    private static func plausible(_ amountMilli: Int64) -> Bool {
        return amountMilli >= 1_000 && amountMilli < maxSuggestedUnitPriceMilli
    }
}

public enum FuelBoardFraming {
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

        public init(left: Int, top: Int, right: Int, bottom: Int, priceHeight: Int, angleDegrees: Double, labeled: Bool) {
            self.left = left
            self.top = top
            self.right = right
            self.bottom = bottom
            self.priceHeight = priceHeight
            self.angleDegrees = angleDegrees
            self.labeled = labeled
        }
    }

    public static let targetPriceHeight = 64
    public static let compactPriceHeight = 40
    public static let maxZoom = 6.0
    public static let minZoom = 0.4
    public static let minSkewDegrees = 2.5
    public static let maxSkewDegrees = 35.0

    public static func locate(tokens: [FuelBoardOcr.Token], width: Int, height: Int) -> Frame? {
        if width <= 0 || height <= 0 { return nil }
        let usable = FuelBoardOcr.boardTokens(tokens)
        let labels = usable.filter { FuelBoardOcr.isFuelLabel($0.text) }
        let prices = usable.filter { token in
            if PortablePriceOcr.parseCandidates(token.text).contains(where: { (1_000..<15_000).contains($0.priceMilli) }) {
                return true
            }
            return token.text.count == 3 && token.text.allSatisfy(\.isNumber) && labels.contains { label in
                token.left >= label.left && abs(label.cy - token.cy) <= Double(max(label.height, token.height)) * 1.5
            }
        }
        guard !prices.isEmpty else { return nil }
        let near = labels.filter { label in
            prices.contains { abs(label.cy - $0.cy) <= Double(max(label.height, $0.height)) * 3 &&
                abs(label.cx - $0.cx) <= Double(width) * 0.65 }
        }
        if near.isEmpty && !prices.contains(where: { a in prices.contains { b in a.right <= b.left || a.bottom <= b.top } }) {
            return nil
        }
        let box = prices + near
        let left = max(0, box.map { $0.left }.min() ?? 0)
        let top = max(0, box.map { $0.top }.min() ?? 0)
        let right = min(width, box.map { $0.right }.max() ?? width)
        let bottom = min(height, box.map { $0.bottom }.max() ?? height)
        if right - left < 8 || bottom - top < 8 { return nil }
        let heights = prices.map { $0.height }.sorted()
        let medianHeight = heights[heights.count / 2]
        return Frame(
            left: left,
            top: top,
            right: right,
            bottom: bottom,
            priceHeight: medianHeight,
            angleDegrees: FuelBoardOcr.boardAngle(usable),
            labeled: !near.isEmpty
        )
    }

    public static func zoomFor(frame: Frame, maxSide: Int = 2048, digitHeight: Int = targetPriceHeight) -> Double {
        let floorVal = digitHeight >= targetPriceHeight ? 1.0 : minZoom
        let wanted = min(maxZoom, max(floorVal, Double(digitHeight) / Double(max(1, frame.priceHeight))))
        let radians = frame.angleDegrees * .pi / 180
        let uprightWidth = Double(frame.width) * abs(cos(radians)) + Double(frame.height) * abs(sin(radians))
        let uprightHeight = Double(frame.height) * abs(cos(radians)) + Double(frame.width) * abs(sin(radians))
        let fit = Double(maxSide) / max(1, uprightWidth, uprightHeight)
        return min(wanted, fit)
    }
}

public enum LiveBoardZoom {
    public static let targetFill = 0.8
    public static let edgeLimit = 0.95
    public static let maxRatio = 5.0
    public static let wideRatio = 1.0
    public static let hysteresis = 0.15
    public static let confirmAnalyses = 2
    public static let releaseAnalyses = 6

    public struct Board: Equatable {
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

    public init(initial: FuelProduct) { products = [initial] }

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
        ordinaryConfirmed = false
    }

    public mutating func add(_ product: FuelProduct) {
        guard !products.contains(product) else { return }
        products.append(product)
        fields[product] = removed.removeValue(forKey: product) ?? ""
        ordinaryConfirmed = false
    }

    public mutating func remove(_ product: FuelProduct) {
        guard products.contains(product) else { return }
        removed[product] = fields.removeValue(forKey: product) ?? ""
        products.removeAll { $0 == product }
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
