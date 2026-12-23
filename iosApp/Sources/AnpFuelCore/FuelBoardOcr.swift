import Foundation

/// A compiled expression of the board reader. The live camera asks the same questions many times a second.
struct BoardPattern: @unchecked Sendable {
    private let regex: NSRegularExpression?

    init(_ pattern: String) { regex = try? NSRegularExpression(pattern: pattern) }

    /// Matches only when the expression covers the whole text.
    static func whole(_ pattern: String) -> BoardPattern { BoardPattern(#"\A(?:"# + pattern + #")\z"#) }

    private func range(_ text: String) -> NSRange { NSRange(location: 0, length: (text as NSString).length) }

    func found(in text: String) -> Bool {
        regex?.firstMatch(in: text, range: range(text)) != nil
    }

    func all(in text: String) -> [String] {
        let source = text as NSString
        return (regex?.matches(in: text, range: range(text)) ?? []).map { source.substring(with: $0.range) }
    }

    func replacing(in text: String, with template: String) -> String {
        regex?.stringByReplacingMatches(in: text, range: range(text), withTemplate: template) ?? text
    }

    func replacing(in text: String, using change: (String) -> String) -> String {
        let result = NSMutableString(string: text)
        for match in (regex?.matches(in: text, range: range(text)) ?? []).reversed() {
            result.replaceCharacters(in: match.range, with: change((text as NSString).substring(with: match.range)))
        }
        return String(result)
    }
}

/// Human-review suggestions from spatial OCR. No trust, publication or minimum-price selection.
/// Port of Android's `FuelBoardOcr.kt`: both apps must read the same board the same way.
public enum FuelBoardOcr {
    public struct Token: Equatable, Hashable, Sendable {
        public let text: String
        public let left: Int
        public let top: Int
        public let right: Int
        public let bottom: Int
        /// The recognizer's text rotation in degrees (0 when unknown). The box stays axis-aligned.
        public let angle: Double

        public var height: Int { max(1, bottom - top) }
        public var cx: Double { Double(left + right) / 2.0 }
        public var cy: Double { Double(top + bottom) / 2.0 }
        var width: Int { right - left }

        public init(text: String, left: Int, top: Int, right: Int, bottom: Int, angle: Double = 0) {
            self.text = text
            self.left = left
            self.top = top
            self.right = right
            self.bottom = bottom
            self.angle = angle
        }

        func with(text: String? = nil, left: Int? = nil, right: Int? = nil) -> Token {
            Token(text: text ?? self.text, left: left ?? self.left, top: top, right: right ?? self.right,
                  bottom: bottom, angle: angle)
        }

        func encloses(_ other: Token) -> Bool {
            left <= other.left + 2 && top <= other.top + 2 && right >= other.right - 2 && bottom >= other.bottom - 2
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

    /// `conflictingProducts` are fuels this reading withholds. `competingAmounts` holds, for those that showed
    /// different prices under clearly read names, the amounts it saw.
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
    /// Readings of one photo that may be reconciled together.
    public static let maxViews = 4

    /// Suggestion bound, not a price rule: a larger reading is a merged or misread number ("17,57") and a smaller one
    /// lost a digit. Both are left for the contributor, who can still type any valid price.
    static func plausible(_ amountMilli: Int64) -> Bool { (2_000..<15_000).contains(amountMilli) }
}

// MARK: - Reconciliation

extension FuelBoardOcr {
    /// Correlated pixel views improve suggestions, never confer trust or publication.
    ///
    /// A fuel is suggested when two readings agree on its amount and no other amount has as many readings, or when a
    /// single reading saw it and no reading doubted that fuel. A rival price counts against it unless two readings give
    /// that price to a different fuel. Amounts are never averaged, edited or chosen by size.
    public static func reconcile(_ views: [Result]) -> Result {
        guard (1...maxViews).contains(views.count) else {
            return Result(rows: [], conditional: views.contains { $0.conditional }, unresolved: true)
        }
        let assigned = views.flatMap(\.rows)
        let counts = Dictionary(grouping: assigned, by: { $0 }).mapValues(\.count)
        let doubted = Set(views.flatMap(\.conflictingProducts))
        var competing: [OcrFuelProduct: Set<Int64>] = [:]
        for view in views {
            for (fuel, values) in view.competingAmounts { competing[fuel, default: []].formUnion(values) }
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
                let rivals = (competing[fuel] ?? []).filter { plausible($0) && $0 != winner.key }
                let explained = rivals.allSatisfy { rival in
                    counts.contains { row, count in count >= 2 && row.product != fuel && row.amountMilli == rival }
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

    /// True while another reading could still change the suggestions: nothing is suggested yet, a fuel is withheld, or a
    /// reading does not show exactly the reconciled rows.
    public static func needsAnotherView(_ views: [Result]) -> Bool {
        guard (1..<maxViews).contains(views.count) else { return false }
        let settled = reconcile(views)
        let rows = Set(settled.rows)
        return rows.isEmpty || !settled.conflictingProducts.isEmpty || views.contains { Set($0.rows) != rows }
    }
}

// MARK: - Board tokens

extension FuelBoardOcr {
    private static let price = BoardPattern(#"(?<![0-9/.-])[0-9]{1,4}[.,][0-9]{2,3}(?![0-9/])"#)
    private static let iconPrice = BoardPattern.whole(#"[EGDS][0-9]{1,2}[.,][0-9]{2,3}"#)
    private static let zeroDisplay = BoardPattern.whole(#"(?:R\$ ?)?0?0[.,] ?0{2,3}"#)
    private static let integerFragment = BoardPattern.whole(#"[1-9][.,]?"#)
    private static let fractionFragment = BoardPattern.whole(#"[0-9]{2,3}"#)
    private static let numericFragment = BoardPattern.whole(#"[0-9]{1,3}[.,]?"#)
    /// Glare or a panel edge beside the digits ("-389", "4,05|").
    private static let strayMarks = BoardPattern(#"^[-–—=|:'"]+(?=[0-9])|(?<=[0-9])[|:'"]+$"#)
    private static let splitLastDigit = BoardPattern.whole(#"([0-9][.,][0-9]) ([0-9])"#)
    private static let spacedPrice = BoardPattern.whole(#"[0-9]{1,2} +[0-9]{2,3}"#)
    private static let spaces = BoardPattern(" +")
    private static let spaceAfterSeparator = BoardPattern(#"([.,]) +(?=[0-9])"#)
    private static let specPrefix = BoardPattern.whole(#"(?:DIESEL\s*)?S\s*-?"#)
    private static let specDigits = BoardPattern.whole(#"[0-9]{1,3}"#)
    private static let superscripts: [Character] = Array("⁰¹²³⁴⁵⁶⁷⁸⁹")
    private static let superscript = BoardPattern(#"(?<=[0-9][.,][0-9][0-9])[⁰¹²³⁴⁵⁶⁷⁸⁹]"#)
    private static let twoDecimals = BoardPattern.whole(#"(?:R\$\s*)?[0-9]{1,2}[.,][0-9]{2}"#)
    private static let paymentHint = BoardPattern(
        #"\b(VISTA|AVISTA|DINHEIRO|CARTAO|CARTOES|CREDITO|DEBITO|PIX|APP|CLUBE|FIDELIDADE|PROMOCAO|DESCONTO|DESCONTOS|CASHBACK)\b"#
    )
    private static let nonPriceHeading = BoardPattern(
        #"\b(TOTAL|VOLUME|LITROS|TEL|TELEFONE|FONE|WHATSAPP|CONTATO|DATA|VALIDADE|DESCONTOS?|ECONOMIZE|ECONOMIA|CASHBACK)\b"#
    )
    private static let nonPriceNumber = BoardPattern(
        #"[0-9]\s*(?:%|L(?:ITROS?)?\b)|\b[0-9]{1,2}[./-][0-9]{1,2}[./-][0-9]{2,4}\b"#
    )
    private static let quantitySuffix = BoardPattern.whole(#"%|L|LITROS?"#)
    private static let spacedDecimal = BoardPattern(#"(?<=[0-9])\s*([.,])\s*(?=[0-9])"#)
    /// "DIESELS107,59": the specification and the price printed side by side.
    private static let gluedSpec = BoardPattern(#"(?i)(S-?(?:10|500))([0-9][.,][0-9]{2,3})$"#)
    private static let perLitre = BoardPattern(#"(?i)(?<=[0-9])\s*/\s*L(?:ITRO)?\b"#)

    private static func trimmed(_ text: String) -> String { text.trimmingCharacters(in: .whitespacesAndNewlines) }
    private static func hasDigit(_ text: String) -> Bool { text.contains { $0 >= "0" && $0 <= "9" } }

    private static func aligned(_ a: Token, _ b: Token) -> Bool {
        abs(a.cy - b.cy) <= Double(max(a.height, b.height)) * 0.5
    }

    private static func unique<Item: Hashable>(_ items: [Item]) -> [Item] {
        var seen = Set<Item>()
        return items.filter { seen.insert($0).inserted }
    }

    private static func cleaned(_ text: String) -> String {
        var value = spacedDecimal.replacing(in: text, with: "$1")
        value = perLitre.replacing(in: value, with: "")
        value = gluedSpec.replacing(in: value, with: "$1 $2")
        value = repairLabelWords(value)
        return superscript.replacing(in: value) { mark in
            mark.first.flatMap { superscripts.firstIndex(of: $0) }.map(String.init) ?? mark
        }
    }

    /// Exclude a non-price number before restoring dropped separators and before choosing a crop, where the context that
    /// identifies it may be lost.
    static func priceBoardTokens(_ input: [Token]) -> [Token] {
        let tokens = unique(input.prefix(512).filter {
            $0.text.count <= 256 && $0.right > $0.left && $0.bottom > $0.top
        }.map { $0.with(text: cleaned($0.text)) })
        let excluded = tokens.filter { token in
            let text = normalize(token.text)
            return nonPriceHeading.found(in: text) || nonPriceNumber.found(in: text)
        }
        let headings = excluded.filter { !hasDigit($0.text) }
        let suffixes = tokens.filter { quantitySuffix.found(in: normalize(trimmed($0.text))) }
        let fuels = headings.isEmpty ? [] : tokens.filter { isFuelLabel($0.text) }

        func hasNonPriceContext(_ value: Token) -> Bool {
            guard hasDigit(value.text) else { return false }
            if excluded.contains(where: { $0.encloses(value) }) { return true }
            if suffixes.contains(where: { (0...value.height).contains($0.left - value.right) && aligned($0, value) }) { return true }
            // The nearest preceding heading owns the amount until another fuel begins.
            guard let heading = headings.filter({ $0.right <= value.left && aligned($0, value) })
                .max(by: { $0.right < $1.right }) else { return false }
            return !fuels.contains { $0.left >= heading.right && $0.right <= value.left && aligned($0, value) }
        }
        let clean = excluded.isEmpty && suffixes.isEmpty ? tokens : tokens.filter { !hasNonPriceContext($0) }
        // The isolated "500" in "S 500" is a diesel grade, never an LED price of 5.00.
        let prefixes = clean.filter { specPrefix.found(in: normalize(trimmed($0.text))) }
        guard !prefixes.isEmpty else { return clean }
        return clean.map { token in
            let digits = trimmed(token.text)
            guard specDigits.found(in: digits),
                  let prefix = prefixes.filter({ (0...token.height).contains(token.left - $0.right) && aligned($0, token) })
                    .max(by: { $0.right < $1.right }) else { return token }
            return token.with(text: "S" + digits, left: prefix.left)
        }
    }

    /// Some boards print a much smaller final digit above the cents. Never infer a missing digit.
    private static func recoverRaisedDigits(_ tokens: [Token]) -> [Token] {
        let digits = tokens.filter { $0.text.count == 1 && hasDigit($0.text) }
        let complete = tokens.filter { price.found(in: $0.text) }
        return tokens.compactMap { value in
            let text = trimmed(value.text)
            // A complete line such as "6,387" can also return "387" as a child element, never a second price.
            if text.count == 3, fractionFragment.found(in: text), complete.contains(where: { parent in
                parent.encloses(value) && price.all(in: parent.text).contains { $0.hasSuffix(text) }
            }) { return nil }
            guard !digits.isEmpty, twoDecimals.found(in: text) else { return value }
            let height = Double(value.height)
            let raised = digits.filter { digit in
                (0...Int(height * 0.25)).contains(digit.left - value.right) &&
                    (0.3...0.7).contains(Double(digit.height) / height) &&
                    Double(abs(digit.top - value.top)) <= height * 0.2 && digit.bottom < value.bottom
            }
            guard raised.count == 1, let digit = raised.first else { return value }
            return value.with(text: text + digit.text, right: digit.right)
        }
    }

    /// A complete line can be the only recognition of an otherwise clear board.
    static func isPricedFuelLine(_ text: String) -> Bool {
        let amounts = price.all(in: text)
        guard amounts.count == 1, let amount = amounts.first, trimmed(text) != amount, isFuelLabel(text) else { return false }
        let candidates = PortablePriceOcr.parseCandidates(amount)
        return candidates.count == 1 && candidates.contains { plausible($0.priceMilli) }
    }

    /// In a tilted view, a price can sit level with a different fuel. Compare centres along the text baseline. Use
    /// recognizer angles first. If unavailable, two independent full lines must agree through their own boxes.
    private static func boardSlope(_ tokens: [Token]) -> Double {
        let skews = FuelBoardFraming.minSkewDegrees...FuelBoardFraming.maxSkewDegrees
        let reported = tokens.map(\.angle).filter { skews.contains(abs($0)) }
        let angles = reported.count >= 2 ? reported : tokens.compactMap { lineAngle($0, among: tokens) }
        guard angles.count >= 2 else { return 0 }
        let median = angles.sorted()[angles.count / 2]
        let close = angles.filter { abs($0 - median) <= FuelBoardFraming.minSkewDegrees }.count
        guard skews.contains(abs(median)), close > angles.count / 2 else { return 0 }
        return tan(median * .pi / 180)
    }

    private static func lineAngle(_ line: Token, among tokens: [Token]) -> Double? {
        let amounts = price.all(in: line.text)
        guard amounts.count == 1, let amount = amounts.first, line.text.hasSuffix(amount), isFuelLabel(line.text) else { return nil }
        let children = tokens.filter { $0 != line && line.encloses($0) }
        let values = children.filter { $0.text == amount }
        guard let name = children.filter({ line.text.hasPrefix($0.text) && isFuelLabel($0.text) }).min(by: { $0.cx < $1.cx }),
              values.count == 1, let value = values.first, value.left >= name.right else { return nil }
        return atan2(value.cy - name.cy, value.cx - name.cx) * 180 / .pi
    }
}

// MARK: - Association

extension FuelBoardOcr {
    private struct Anchor: Hashable {
        let box: Token
        let fuel: OcrFuelProduct?
    }

    private struct Ranked {
        let fuel: OcrFuelProduct?
        let score: Double
        let label: Token
    }

    private static let gradeCaption = BoardPattern.whole(#"S[ -]?(10|500)"#)
    private static let ethanolGrid = BoardPattern(#"^E ?GRID(?:\b|$)"#)

    public static func associate(tokens input: [Token]) -> Result {
        let original = recoverRaisedDigits(priceBoardTokens(input))
        let slope = boardSlope(original)
        let recovered = recoverSplitPrices(original)
        // A three-digit fraction must not also become a standalone D,DD price.
        let kept = original.filter { token in
            !(numericFragment.found(in: trimmed(token.text)) && recovered.contains { joined in
                joined.left <= token.left && joined.top <= token.top && joined.right >= token.right && joined.bottom >= token.bottom
            })
        }
        let tokens = kept + recovered + recoverBrandHeadings(original) + recoverGradeHeadings(original)
        let conditional = input.prefix(512).contains {
            $0.text.count <= 256 && paymentHint.found(in: normalize($0.text))
        }
        let anchors = boardAnchors(in: tokens)
        // A fuel showing 0,00 has no price today: its name must not take the next row's number.
        let soldOut = Set(tokens.filter { zeroDisplay.found(in: trimmed($0.text)) }.compactMap { zero in
            rank(zero, priced: anchors, anchors: anchors, slope: slope).first?.label
        })
        let priced = anchors.filter { !soldOut.contains($0.box) }
        var review = Assignment(unresolved: anchors.contains { $0.fuel == nil })
        for (value, amount) in values(in: tokens) {
            review.take(amount, value: value, ranked: rank(value, priced: priced, anchors: anchors, slope: slope))
        }
        return review.result(conditional: conditional)
    }

    /// What each number of the board became.
    private struct Assignment {
        var unresolved: Bool
        private var matches: [Row] = []
        private var uncertain: [OcrFuelProduct: [Int64]] = [:]
        private var orphans: [Int64] = []

        init(unresolved: Bool) { self.unresolved = unresolved }

        private mutating func leave(_ amount: Int64) {
            unresolved = true
            // A merged number such as "17,57" blocks its fuel, but it is not worth asking which fuel it belongs to.
            guard (1_000..<15_000).contains(amount), !orphans.contains(amount), orphans.count < maxOrphans else { return }
            orphans.append(amount)
        }

        mutating func take(_ amount: Int64, value: Token, ranked: [Ranked]) {
            guard let best = ranked.first else {
                // Without a nearby label there is no reason to interpret a three-digit code as money. A priced value whose
                // name was misread beyond recovery stays for manual choice instead of being dropped.
                if !fractionFragment.found(in: trimmed(value.text)) { leave(amount) }
                return
            }
            // Ambiguous geometry never auto-assigns.
            if ranked.dropFirst().contains(where: { $0.fuel != best.fuel && abs($0.score - best.score) < 0.35 }) {
                leave(amount)
                return
            }
            guard let fuel = best.fuel else {
                if let possible = uncertainProduct(normalize(best.label.text)) { uncertain[possible, default: []].append(amount) }
                leave(amount)
                return
            }
            matches.append(Row(product: fuel, amountMilli: amount))
        }

        /// A low-confidence priced label may veto another view, never create a row.
        mutating func result(conditional: Bool) -> Result {
            var conflicts = Set(uncertain.keys)
            var competing: [OcrFuelProduct: Set<Int64>] = [:]
            var rows: [Row] = []
            for fuel in unique(matches.map(\.product)) {
                let found = matches.filter { $0.product == fuel }.map(\.amountMilli)
                let possible = uncertain[fuel] ?? []
                if Set(found).count > 1 { competing[fuel] = Set(found) }
                let amounts = unique(found + possible)
                if amounts.count == 1, possible.isEmpty, let only = amounts.first {
                    rows.append(Row(product: fuel, amountMilli: only))
                } else {
                    conflicts.insert(fuel)
                    amounts.forEach { leave($0) }
                }
            }
            return Result(rows: rows, conditional: conditional, unresolved: unresolved, orphans: orphans,
                          conflictingProducts: conflicts, competingAmounts: competing)
        }
    }

    /// Prefer tight element geometry over a whole line that contains both label and number.
    private static func values(in tokens: [Token]) -> [(Token, Int64)] {
        let withPrice = tokens.filter { price.found(in: $0.text) }
        let tight = tokens.filter { token in
            !withPrice.contains { $0 != token && token.encloses($0) && $0.text.count < token.text.count }
        }
        return tight.map(withoutRowIcon).flatMap { token -> [(Token, Int64)] in
            var text = strayMarks.replacing(in: trimmed(token.text), with: "")
            text = splitLastDigit.replacing(in: text, with: "$1$2")
            if spacedPrice.found(in: text) { text = spaces.replacing(in: text, with: ",") }
            text = spaceAfterSeparator.replacing(in: text, with: "$1")
            var raws = price.all(in: text)
            if raws.isEmpty {
                // Bare 3-digit whole token only ("675" -> "6,75"). Never a fragment: S500 specs and years stay untouched.
                let bare = trimmed(text)
                if bare.count == 3, bare.allSatisfy({ $0 >= "0" && $0 <= "9" }) {
                    raws = [String(bare.prefix(1)) + "," + String(bare.dropFirst())]
                }
            }
            return raws.compactMap { raw in
                let candidates = PortablePriceOcr.parseCandidates(raw)
                guard candidates.count == 1, let candidate = candidates.first else { return nil }
                return (token, candidate.priceMilli)
            }
        }
    }

    /// A row icon read as part of the number ("E4,64"): keep the digits' own box, estimated from their height, because
    /// the name usually sits between the icon and the digits.
    private static func withoutRowIcon(_ token: Token) -> Token {
        let text = trimmed(token.text)
        guard iconPrice.found(in: text) else { return token }
        let digits = String(text.dropFirst())
        let shared = token.left + token.width / (digits.count + 1)
        let own = token.right - Int(Double(token.height) * 0.5 * Double(digits.count))
        return token.with(text: digits, left: max(shared, own))
    }

    private static func rank(_ value: Token, priced: [Anchor], anchors: [Anchor], slope: Double) -> [Ranked] {
        priced.compactMap { anchor -> Ranked? in
            guard let score = distance(value, label: anchor.box, anchors: anchors, slope: slope) else { return nil }
            return Ranked(fuel: anchor.fuel, score: score, label: anchor.box)
        }.sorted { $0.score < $1.score }
    }

    private static func distance(_ value: Token, label: Token, anchors: [Anchor], slope: Double) -> Double? {
        if label == value { return 0 }
        let h = Double(max(label.height, value.height))
        let rowOffset = abs(value.cy - label.cy - slope * (value.cx - label.cx)) / h
        // A name above large digits may end past their left edge; only a tight match is a row then.
        let tolerance = value.left >= label.right ? 0.75 : 0.45
        if rowOffset <= tolerance, value.left >= label.right - min(label.height, value.height) {
            return rowOffset + Double(max(0, value.left - label.right)) / (h * 20)
        }
        let gap = Double(value.top - label.bottom)
        let offset = abs(label.cx - value.cx)
        guard gap >= -h * 0.2, gap / h <= 2.0, offset <= Double(max(label.width, value.width)) * 0.7,
              !price.found(in: label.text) else { return nil }
        let hasNameBetween = anchors.contains { anchor in
            let other = anchor.box
            return other != label && other.top > label.bottom && Double(other.top) < value.cy &&
                abs(other.cx - label.cx) < Double(max(other.width, label.width))
        }
        return hasNameBetween ? nil : 1.0 + max(0, gap) / h + offset / (h * 10)
    }

    private static func boardAnchors(in tokens: [Token]) -> [Anchor] {
        let candidates = tokens.filter { labelLike(normalize($0.text)) }
        let labels = candidates.filter { token in
            !(price.found(in: token.text) && candidates.contains {
                $0 != token && token.encloses($0) && $0.text.count < token.text.count
            })
        }
        let captions = tokens.filter { normalize(trimmed($0.text)) == "COMUM" }
        let found = unique(labels.map { anchor($0, labels: labels, captions: captions) })
        return found.filter { anchor in
            !found.contains { parent in overrides(parent, anchor) || brandOwns(parent, anchor) }
        }
    }

    private static func overrides(_ parent: Anchor, _ child: Anchor) -> Bool {
        parent.box != child.box && parent.fuel != nil && parent.fuel != child.fuel &&
            parent.box.encloses(child.box) && parent.box.text.count > child.box.text.count
    }

    /// The small "gasolina" printed under the "G GRID" logo is a caption of that row.
    private static func brandOwns(_ parent: Anchor, _ child: Anchor) -> Bool {
        guard child.fuel == .gasolineRegular, parent.fuel == .gasolinePremium,
              normalize(parent.box.text).replacingOccurrences(of: " ", with: "").hasPrefix("GGRID") else { return false }
        let height = Double(parent.box.height)
        return Double(child.box.height) < height * 0.5 && child.box.top >= parent.box.top &&
            child.box.top - parent.box.bottom <= parent.box.height &&
            Double(abs(child.box.left - parent.box.left)) <= height * 2.5
    }

    private static func anchor(_ token: Token, labels: [Token], captions: [Token]) -> Anchor {
        var text = normalize(token.text)
        var box = token
        if !text.contains("ADITIV"), !text.contains("S10"), !text.contains("S500"),
           let suffix = caption(below: token, among: labels + captions) {
            text += " " + normalize(suffix.text)
            box = Token(text: text, left: min(token.left, suffix.left), top: token.top,
                        right: max(token.right, suffix.right), bottom: suffix.bottom)
        }
        var fuel = product(text)
        if isBrandCaption(text), let parent = heading(of: token, text: text, labels: labels) {
            let name = withGrade(parent, labels: labels)
            if premiumMarker(text) {
                fuel = product(name + " " + text)
            } else if product(name) == .gasolinePremiumGrade {
                fuel = .gasolinePremiumGrade
            } else {
                fuel = name.contains("GASOLINA") ? .gasolinePremium : product(name)
            }
            if uncertainProduct(name) != nil { box = box.with(text: name) }
        }
        if text == "PODIUM", labels.contains(where: {
            $0 != token && $0.encloses(token) && dieselPodium.found(in: normalize($0.text))
        }) { fuel = nil }
        if text == "GRID", fuel == .gasolinePremium, labels.contains(where: { captionsRow($0, brand: token) }) { fuel = .ethanol }
        return Anchor(box: box, fuel: fuel)
    }

    private static func caption(below token: Token, among others: [Token]) -> Token? {
        let height = Double(token.height)
        return others.filter { other in
            guard other != token, Double(other.top) >= Double(token.top) + height * 0.35,
                  Double(other.top - token.bottom) <= height * 0.65,
                  abs(other.cx - token.cx) <= Double(max(other.width, token.width)) * 0.7 else { return false }
            let name = normalize(other.text)
            return name.hasPrefix("ADITIV") || name == "COMUM" || premiumMarker(name) || gradeCaption.found(in: name)
        }.min(by: { $0.top < $1.top })
    }

    /// "Aditivada", "GRID" and the premium brands qualify the name printed above them.
    private static func isBrandCaption(_ text: String) -> Bool {
        if text.contains("GASOLINA") || text.contains("DIESEL") || text.contains("ETANOL") { return false }
        if text.hasPrefix("ADITIV") || text == "GRID" || premiumMarker(text) { return true }
        return (7...10).contains(text.count) && isUpperWord(text) &&
            min(levenshtein(text, "ADITIVADO"), levenshtein(text, "ADITIVADA")) <= 1
    }

    private static func heading(of token: Token, text: String, labels: [Token]) -> Token? {
        labels.filter { other in
            guard other != token, other.top <= token.top,
                  !premiumMarker(text) || Double(token.top - other.bottom) <= Double(other.height) * 0.65,
                  abs(other.cy - token.cy) <= Double(max(other.height, token.height)) * 2.5,
                  abs(other.cx - token.cx) <= Double(max(other.width, token.width)) * 0.7 else { return false }
            let name = normalize(other.text)
            return name.contains("GASOLINA") || name.contains("DIESEL") || name.contains("ETANOL") ||
                ethanolGrid.found(in: name) || uncertainProduct(name) != nil
        }.min(by: { abs($0.cy - token.cy) < abs($1.cy - token.cy) })
    }

    private static func withGrade(_ parent: Token, labels: [Token]) -> String {
        let name = normalize(parent.text)
        guard name.contains("DIESEL"), let grade = labels.filter({ other in
            gradeCaption.found(in: normalize(other.text)) && other.top >= parent.top &&
                Double(other.top - parent.bottom) <= Double(parent.height) * 0.8 &&
                abs(other.cx - parent.cx) <= Double(max(other.width, parent.width)) * 0.7
        }).min(by: { abs($0.cy - parent.cy) < abs($1.cy - parent.cy) }) else { return name }
        return name + " " + normalize(grade.text)
    }

    /// The small "ETANOL ADITIVADO" printed under the E icon, left of the brand, when the icon itself was not read.
    private static func captionsRow(_ caption: Token, brand: Token) -> Bool {
        let height = Double(brand.height)
        return normalize(caption.text).hasPrefix("ETANOL") && !price.found(in: caption.text) &&
            caption.right <= brand.left && brand.left - caption.right <= brand.height * 3 &&
            Double(caption.height) < height * 0.7 && caption.cy >= brand.cy && caption.cy <= Double(brand.bottom) + height * 0.5
    }
}

// MARK: - Recovery of text the recognizer split

extension FuelBoardOcr {
    /// Recover separate grade elements only when the qualifying heading is unique.
    private static func recoverGradeHeadings(_ tokens: [Token]) -> [Token] {
        tokens.compactMap { suffix in
            let qualifier = normalize(trimmed(suffix.text))
            let diesel = standaloneSpec.found(in: qualifier)
            let premium = premiumMarker(qualifier)
            guard diesel || premium || qualifier.hasPrefix("ADITIV"), qualifier.count <= 24, !qualifier.contains("GASOLINA"),
                  !qualifier.contains("DIESEL"), !qualifier.contains("ETANOL"), !price.found(in: qualifier) else { return nil }
            var boxes = Set<[Int]>()
            let headings = tokens.filter { heading in
                let text = normalize(trimmed(heading.text))
                let names: Bool
                if diesel {
                    names = text == "DIESEL"
                } else if premium {
                    names = text.hasPrefix("GASOLINA") && !premiumMarker(text) && !text.contains("DIESEL")
                } else {
                    names = text == "GASOLINA"
                }
                guard names, text.count <= 32, !price.found(in: text),
                      follows(suffix, heading, reach: diesel ? 6 : 2) || (premium && sitsBelow(suffix, heading)) else { return false }
                return boxes.insert([heading.left, heading.top, heading.right, heading.bottom]).inserted
            }
            guard headings.count == 1, let heading = headings.first else { return nil }
            return Token(text: heading.text + " " + suffix.text, left: min(heading.left, suffix.left),
                         top: min(heading.top, suffix.top), right: max(heading.right, suffix.right),
                         bottom: max(heading.bottom, suffix.bottom))
        }
    }

    private static func follows(_ suffix: Token, _ heading: Token, reach: Int) -> Bool {
        let height = max(heading.height, suffix.height)
        return suffix.left >= heading.right - 2 && suffix.left - heading.right <= height * reach &&
            abs(suffix.cy - heading.cy) <= Double(height) * 0.65
    }

    private static func sitsBelow(_ suffix: Token, _ heading: Token) -> Bool {
        suffix.top >= heading.bottom - 2 && Double(suffix.top - heading.bottom) <= Double(heading.height) * 0.65 &&
            abs(suffix.cx - heading.cx) <= Double(max(suffix.width, heading.width)) * 0.7
    }

    /// Distributor boards can place the E/G icon in a separate text element.
    private static func recoverBrandHeadings(_ tokens: [Token]) -> [Token] {
        tokens.compactMap { brand in
            let name = normalize(trimmed(brand.text))
            guard name == "GRID" || name == "PODIUM" else { return nil }
            let prefixes = tokens.filter { prefix in
                let height = max(prefix.height, brand.height)
                return ["E", "G", "D"].contains(trimmed(prefix.text).uppercased()) && prefix.right <= brand.left &&
                    brand.left - prefix.right <= height * 3 && abs(prefix.cy - brand.cy) <= Double(height) * 0.75
            }
            guard prefixes.count == 1, let prefix = prefixes.first else { return nil }
            return Token(text: trimmed(prefix.text).uppercased() + " " + name, left: prefix.left,
                         top: min(prefix.top, brand.top), right: brand.right, bottom: max(prefix.bottom, brand.bottom))
        }
    }

    private struct Split: Equatable {
        let integer: Token
        let fraction: Token
    }

    /// Some physical boards put integer and fraction in separate OCR lines.
    private static func recoverSplitPrices(_ tokens: [Token]) -> [Token] {
        let complete = tokens.filter { price.found(in: $0.text) }
        let labels = tokens.filter { !price.found(in: $0.text) && labelLike(normalize($0.text)) }
        guard !labels.isEmpty else { return [] }
        let integers = tokens.filter { integerFragment.found(in: trimmed($0.text)) }
        let fractions = tokens.filter { fractionFragment.found(in: trimmed($0.text)) }
        let pairs = integers.flatMap { integer in
            fractions.filter { joins(integer, $0, labels: labels, complete: complete) }
                .map { Split(integer: integer, fraction: $0) }
        }
        return pairs.filter { pair in
            pairs.filter { $0.integer == pair.integer }.count == 1 && pairs.filter { $0.fraction == pair.fraction }.count == 1
        }.map { pair in
            Token(text: String(trimmed(pair.integer.text).prefix(1)) + "," + trimmed(pair.fraction.text),
                  left: pair.integer.left, top: min(pair.integer.top, pair.fraction.top),
                  right: pair.fraction.right, bottom: max(pair.integer.bottom, pair.fraction.bottom))
        }
    }

    private static func joins(_ integer: Token, _ fraction: Token, labels: [Token], complete: [Token]) -> Bool {
        let h = Double(max(integer.height, fraction.height))
        let gap = Double(fraction.left - integer.right)
        guard abs(integer.cy - fraction.cy) <= h * 0.25, Double(min(integer.height, fraction.height)) >= h * 0.6,
              gap >= 0, gap <= h * 1.25 else { return false }
        let labeled = labels.contains { label in
            abs(label.cy - integer.cy) <= Double(max(label.height, integer.height)) * 0.75 &&
                integer.left >= label.right && Double(integer.left - label.right) <= h * 4
        }
        let top = min(integer.top, fraction.top)
        let bottom = max(integer.bottom, fraction.bottom)
        return labeled && !complete.contains {
            $0.left <= integer.left + 2 && $0.top <= top + 2 && $0.right >= fraction.right - 2 && $0.bottom >= bottom - 2
        }
    }
}

// MARK: - Fuel names

extension FuelBoardOcr {
    /// The brand alone or beside the board's G icon; "D PODIUM" and "DIESEL PODIUM" are not gasoline.
    private static let podiumRow = BoardPattern.whole(#"(?:G )?(?:PETROBRAS )?PODIUM(?: [0-9]{1,2}[.,][0-9]{2,3})?"#)
    private static let dieselPodium = BoardPattern(#"\bDIESEL\b|^D PODIUM"#)
    private static let premiumBrand = BoardPattern(#"\b(PODIUM|PREMIUM|OCTAPRO|RACING)\b"#)
    private static let anySpec = BoardPattern(#"\bS[ -]?[0-9]+\b"#)
    private static let standaloneSpec = BoardPattern.whole(#"S[ -]?(?:[1IL][0O]|5[0O][0O])"#)
    private static let spec500LookAlike = BoardPattern("S([ -]?)5[0O][0O](?![A-Z0-9])")
    private static let spec10LookAlike = BoardPattern("S([ -]?)[1IL][0O](?![A-Z0-9])")
    private static let dieselSpec = BoardPattern(#"\bS\s*[- ]?\s*(10|500)\b"#)
    private static let spec500 = BoardPattern(#"(?:\b|DIESEL)S\s*[- ]?\s*500\b"#)
    private static let spec10 = BoardPattern(#"(?:\b|DIESEL)S\s*[- ]?\s*10\b"#)
    private static let unknownSpec = BoardPattern(#"(?:\b|DIESEL)S\s*[- ]?\s*[0-9IO][A-Z0-9]*\b"#)
    private static let additiveGasoline = BoardPattern(#"\bGRID\b|^G ?GRID(?:\b|$)"#)
    private static let naturalGas = BoardPattern(#"\bGNV\b|\bGAS NATURAL\b"#)
    private static let gridLogo = BoardPattern.whole("G{1,2}R{1,2}[IL][DO]")

    /// Fuel names, grades and diesel specifications as printed on boards; also used to frame the board.
    public static func isFuelLabel(_ text: String) -> Bool { labelLike(normalize(text)) }

    private static func labelLike(_ text: String) -> Bool {
        product(text) != nil || uncertainProduct(text) != nil || text.contains("DIESEL") || premiumMarker(text) ||
            text.hasPrefix("ADITIV") || anySpec.found(in: text)
    }

    private static func premiumMarker(_ text: String) -> Bool { premiumBrand.found(in: text) }

    private static func isUpperWord(_ text: String) -> Bool { text.allSatisfy { $0 >= "A" && $0 <= "Z" && $0.isASCII } }

    /// One step beyond assignment tolerance may withhold a conflict, never assign a fuel.
    private static func uncertainProduct(_ text: String) -> OcrFuelProduct? {
        let suffix = " ADITIVADO"
        let name = text.hasSuffix(suffix) ? String(text.dropLast(suffix.count)) : text
        guard (4...10).contains(name.count), isUpperWord(name), product(text) == nil else { return nil }
        let ranked = fuzzyFuels.map { (distance: levenshtein(name, $0.word), fuel: $0.fuel) }
        let best = (name.count <= 6 ? 1 : 2) + 1
        guard ranked.map(\.distance).min() == best else { return nil }
        let fuels = Set(ranked.filter { $0.distance == best }.map(\.fuel))
        return fuels.count == 1 ? fuels.first : nil
    }

    /// "S1O", "SIO", "S5OO": the look-alikes O/0 and I/1 inside a diesel specification are name recovery. Any other
    /// specification (S50, S5, S100) stays unknown and manual.
    private static func repairSpec(_ text: String) -> String {
        guard text.contains("DIESEL") || standaloneSpec.found(in: text) else { return text }
        return spec10LookAlike.replacing(in: spec500LookAlike.replacing(in: text, with: "S$1\\500"), with: "S$1\\10")
    }

    static func product(_ raw: String) -> OcrFuelProduct? {
        let text = repairSpec(raw)
        let gasoline = text.contains("GASOLINA")
        if text.contains("DIESEL") || dieselSpec.found(in: text) {
            if gasoline && text.contains("DIESEL") { return nil }
            if spec500.found(in: text) { return .dieselS500 }
            if spec10.found(in: text) { return .dieselS10 }
            // An explicit unknown specification must not become bare Diesel, and a premium name alone cannot establish it.
            return unknownSpec.found(in: text) || premiumMarker(text) ? nil : .dieselS500
        }
        if text.contains("ETANOL") || text.contains("ALCOOL") || ethanolGrid.found(in: text) { return .ethanol }
        // Podium is one gasoline; the other premium brands need the word "gasolina" beside them.
        if premiumMarker(text) { return gasoline || podiumRow.found(in: text) ? .gasolinePremiumGrade : nil }
        if text.contains("V-POWER") || additiveGasoline.found(in: text) { return .gasolinePremium }
        // The caption agrees with its fuel: "aditivado" is etanol or diesel, never gasolina on its own.
        if text.contains("ADITIVADO") && !gasoline { return nil }
        if text.contains("ADITIV") { return .gasolinePremium }
        if gasoline { return .gasolineRegular }
        if naturalGas.found(in: text) { return .cng }
        return fuzzyProduct(text)
    }

    /// Near-miss label recovery for single-word misreads ("ETONOL", "GOSOLINO", "DISEL"). Multi-word texts keep the exact
    /// rules above.
    private static func fuzzyProduct(_ text: String) -> OcrFuelProduct? {
        guard (4...10).contains(text.count), isUpperWord(text) else { return nil }
        let tolerance = text.count <= 6 ? 1 : 2
        return fuzzyFuels.map { (distance: levenshtein(text, $0.word), fuel: $0.fuel) }
            .filter { (1...tolerance).contains($0.distance) }.min(by: { $0.distance < $1.distance })?.fuel
    }

    private static let fuzzyFuels: [(word: String, fuel: OcrFuelProduct)] = [
        ("ETANOL", .ethanol), ("ALCOOL", .ethanol), ("GASOLINA", .gasolineRegular), ("ADITIVADA", .gasolinePremium),
        ("ADITIVADO", .gasolinePremium), ("DIESEL", .dieselS500),
    ]

    private static func levenshtein(_ a: String, _ b: String) -> Int {
        let left = Array(a.utf8)
        let right = Array(b.utf8)
        var previous = Array(0...right.count)
        for (i, x) in left.enumerated() {
            var current = [i + 1]
            for (j, y) in right.enumerated() {
                current.append(min(previous[j + 1] + 1, current[j] + 1, previous[j] + (x == y ? 0 : 1)))
            }
            previous = current
        }
        return previous[right.count]
    }
}

// MARK: - Spelling

extension FuelBoardOcr {
    /// Base letter followed by its accented forms: stylised logos come back with arbitrary marks ("podiùři", "GRĪD").
    private static let baseLetters: [Unicode.Scalar: Unicode.Scalar] = {
        let groups = [
            "AÀÁÂÃÄÅĀĂĄǍǞǠǺȀȂȦḀẠẢẤẦẨẪẬẮẰẲẴẶ", "CÇĆĈĊČḈ", "DĎḊḌḎḐḒĐ", "EÈÉÊËĒĔĖĘĚȄȆȨḔḖḘḚḜẸẺẼẾỀỂỄỆ", "GĜĞĠĢǦǴḠ",
            "IÌÍÎÏĨĪĬĮİǏȈȊḬḮỈỊ", "LĹĻĽḶḸḺḼ", "MḾṀṂ", "NÑŃŅŇǸṄṆṈṊ", "OÒÓÔÕÖŌŎŐƠǑǪǬȌȎȪȬȮȰṌṎṐṒỌỎỐỒỔỖỘỚỜỞỠỢØ", "PṔṖ",
            "RŔŖŘȐȒṘṚṜṞ", "SŚŜŞŠȘṠṢṤṦṨ", "TŢŤȚṪṬṮṰ", "UÙÚÛÜŨŪŬŮŰŲƯǓǕǗǙǛȔȖṲṴṶṸṺỤỦỨỪỬỮỰ", "VṼṾ",
        ]
        var map: [Unicode.Scalar: Unicode.Scalar] = [:]
        for group in groups {
            let letters = Array(group.precomposedStringWithCanonicalMapping.unicodeScalars)
            for letter in letters.dropFirst() { map[letter] = letters[0] }
        }
        return map
    }()

    /// Upper case without accents.
    private static func normalize(_ text: String) -> String {
        let upper = text.uppercased()
        if upper.utf8.allSatisfy({ $0 < 128 }) { return upper }
        var result = String.UnicodeScalarView()
        for scalar in upper.precomposedStringWithCanonicalMapping.unicodeScalars where !(0x300...0x36F).contains(scalar.value) {
            result.append(baseLetters[scalar] ?? scalar)
        }
        return String(result)
    }

    /// Restores fuel words the recognizer misspelled ("Gcsoling", "Etandl", "ADTNADA", "podiuri") before any geometry is
    /// read. Only words close to the closed board vocabulary change.
    static func repairLabelWords(_ text: String) -> String {
        guard text.contains(where: \.isLetter) else { return text }
        return text.split(separator: " ", omittingEmptySubsequences: false)
            .map { repairWord(String($0)) ?? String($0) }.joined(separator: " ")
    }

    private static func repairWord(_ word: String) -> String? {
        let core = normalize(word).trimmingCharacters(in: CharacterSet.alphanumerics.inverted)
        guard (4...11).contains(core.count), !boardWords.contains(core),
              core.filter(\.isLetter).count >= core.count - 1 else { return nil }
        if gridLogo.found(in: core) { return core.hasPrefix("GG") ? "GGRID" : "GRID" }
        if core.hasPrefix("PODI") { return "PODIUM" }
        let letters = String(core.map { $0.isLetter ? $0 : (digitLetters[$0] ?? "I") })
        let ranked = boardWords.map { (word: $0, distance: lookAlikeDistance(letters, $0) / Double($0.count)) }
        guard let best = ranked.min(by: { $0.distance < $1.distance }), best.distance <= maxWordDistance else { return nil }
        return best.word
    }

    /// Edit distance where swapping look-alike letters, or reading two thin strokes as one letter, costs less.
    private static func lookAlikeDistance(_ read: String, _ word: String) -> Double {
        let a = Array(read)
        let b = Array(word)
        var cost = [[Double]](repeating: [Double](repeating: 0, count: b.count + 1), count: a.count + 1)
        for i in 0...a.count { cost[i][0] = Double(i) }
        for j in 0...b.count { cost[0][j] = Double(j) }
        for i in 1...a.count {
            for j in 1...b.count {
                let swap = a[i - 1] == b[j - 1] ? 0.0 : (lookAlike(a[i - 1], b[j - 1]) ? 0.5 : 1.0)
                var best = min(cost[i - 1][j] + 1, cost[i][j - 1] + 1, cost[i - 1][j - 1] + swap)
                if j > 1, "UNH".contains(a[i - 1]), thinPairs.contains(String(b[(j - 2)..<j])) {
                    best = min(best, cost[i - 1][j - 2] + 0.6)
                }
                cost[i][j] = best
            }
        }
        return cost[a.count][b.count]
    }

    private static func lookAlike(_ a: Character, _ b: Character) -> Bool {
        lookAlikes.contains { $0.contains(a) && $0.contains(b) }
    }

    private static let lookAlikes = [
        "AO", "OC", "CG", "GO", "OQ", "OD", "EC", "EF", "ILT", "IJ", "NM", "NH", "UO", "UV", "UL", "EA", "EO", "VY", "SG",
        "GE", "ST", "RF", "RI", "BD", "PR", "AU", "DA", "CE", "NR", "NU", "HM",
    ]
    private static let thinPairs: Set<String> = ["LI", "TI", "II", "IT", "IV"]
    private static let digitLetters: [Character: Character] = ["0": "O", "1": "I", "5": "S"]
    private static let boardWords = ["GASOLINA", "ETANOL", "DIESEL", "ADITIVADA", "ADITIVADO", "COMUM", "PODIUM", "PREMIUM"]
    /// Calibrated on real board readings: above this, ordinary words ("dourado", "ganha") start to match.
    private static let maxWordDistance = 0.27
}
