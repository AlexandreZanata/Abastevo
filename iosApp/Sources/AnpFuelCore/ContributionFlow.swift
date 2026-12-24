import Foundation

/// The guided contribution of Android: the station, its photo, then the prices.
public enum ContributionStep: Int, CaseIterable, Sendable {
    case station = 1
    case photo
    case review

    public var number: Int { rawValue }

    public func reached(from current: ContributionStep) -> Bool { rawValue <= current.rawValue }
}

/// B-BR-LOC-01: the location help while no station is chosen.
public enum StationLocationAssist: Equatable, Sendable {
    case idle
    /// `canAskAgain` is false once iOS stops showing its dialog.
    case permissionDenied(canAskAgain: Bool)
    case locating
    case suggested(stationId: String)
    case noneNearby
    case choices
    case unavailable
    /// The driver typed a name or refused the suggestion: nothing is suggested again in this visit.
    case dismissed
}

public enum ContributionPrices {
    /// Usual pump price of each fuel relative to regular gasoline, in the order they are most often on a board.
    /// It only orders the shortcuts below a reading without a name; the driver always chooses.
    private static let usual: [(fuel: FuelProduct, ratio: Double)] = [
        (.gasolineRegular, 1.00), (.ethanol, 0.70), (.gasolinePremium, 1.04), (.dieselS10, 0.98),
        (.dieselS500, 0.95), (.gasolinePremiumGrade, 1.30), (.cng, 0.72),
    ]

    /// Boards show cents; the third decimal only matters when it is not zero ("6,650" reads "6,65").
    public static func shown(_ raw: String) -> String {
        guard raw.range(of: #"\A[0-9]+[.,][0-9]{2}0\z"#, options: .regularExpression) != nil else { return raw }
        return String(raw.dropLast())
    }

    /// One-tap candidates for a price read without a fuel name; every other fuel stays under "Other".
    public static func likelyFuels(
        amountMilli: Int64?, known: [FuelProduct: Int64], options: [FuelProduct]
    ) -> [FuelProduct] {
        let candidates = usual.filter { options.contains($0.fuel) }
        let scale = usual.compactMap { entry -> Double? in
            guard let amount = known[entry.fuel], amount > 0 else { return nil }
            return Double(amount) / entry.ratio
        }.sorted()
        guard let amountMilli, amountMilli > 0, !scale.isEmpty else { return candidates.prefix(3).map(\.fuel) }
        let gasoline = scale[scale.count / 2]
        let ranked = candidates.enumerated().sorted { left, right in
            let near = abs(Double(amountMilli) - gasoline * left.element.ratio)
            let far = abs(Double(amountMilli) - gasoline * right.element.ratio)
            return near == far ? left.offset < right.offset : near < far
        }
        return ranked.prefix(2).map(\.element.fuel)
    }
}

/// What the driver can do about a refusal; the stored code is internal and is never shown.
public enum ContributionRefusalAdvice: Equatable, Sendable {
    case photoExpired
    case photoRejected
    case check

    public init(code: String?) {
        switch code {
        case "contribution.photo-expired": self = .photoExpired
        case "contribution.photo-rejected": self = .photoRejected
        default: self = .check
        }
    }
}

/// One line of "My contributions": what this device knows, with the server's own answer above it.
public enum ContributionState: Equatable, Sendable {
    case cancelled
    case queued
    case retrying
    case pending
    case accepted
    case disputed
    case rejected

    public init(_ item: CommunityOutboxItem) {
        switch item.status {
        case .cancelled: self = .cancelled
        case .refused, .expired: self = .rejected
        case .draft: self = .queued
        case .pending: self = item.attempts == 0 ? .queued : .retrying
        case .unconfirmed: self = .retrying
        case .accepted:
            switch item.serverState {
            case "VALIDATED": self = .accepted
            case "DISPUTED": self = .disputed
            case "REJECTED", "EXPIRED": self = .rejected
            default: self = .pending
            }
        }
    }
}

/// The result shown after a review is sent. Keeping it on the device is never presented as a server receipt.
public enum ContributionOutcome: Equatable, Sendable {
    case queued(count: Int, retrying: Bool)
    case sent(count: Int, pendingValidation: Bool)
    /// `sent` is zero when every price was refused.
    case partial(sent: Int, advice: ContributionRefusalAdvice)

    public static func resolve(_ submitted: [String], in items: [CommunityOutboxItem]) -> ContributionOutcome {
        let mine = items.filter { submitted.contains($0.id) }
        let states = mine.map { ContributionState($0) }
        let received = states.filter { $0 == .accepted || $0 == .pending || $0 == .disputed }.count
        let refused = mine.filter { ContributionState($0) == .rejected }
        if mine.count == submitted.count, !submitted.isEmpty {
            if received == submitted.count { return .sent(count: received, pendingValidation: states.contains(.pending)) }
            if !refused.isEmpty, received + refused.count == submitted.count {
                let code = refused.compactMap(\.lastCode).first
                return .partial(sent: received, advice: ContributionRefusalAdvice(code: code))
            }
        }
        return .queued(count: submitted.count, retrying: states.contains(.retrying))
    }

    public var isFinal: Bool {
        if case .queued = self { return false }
        return true
    }
}

/// Asks the server once whether it validated a price that it already took (B-BR-COIN-08: the first validated price makes
/// the visit). It only reads: the queue keeps its rows and their rhythm.
@MainActor
public enum ContributionValidation {
    /// True when one of `submitted` is valid; a price that did not arrive, a refusal and a failure are not. `state` is
    /// what the server says now about one receipt.
    public static func isConfirmed(
        _ submitted: [String], in items: [CommunityOutboxItem], state: @MainActor (_ receiptId: String) async throws -> String
    ) async -> Bool {
        for id in submitted {
            guard let item = items.first(where: { $0.id == id }), item.status == .accepted else { continue }
            var known = item.serverState
            if ContributionState(item) == .pending {
                guard let receipt = item.receiptId, let answer = try? await state(receipt) else { return false }
                known = answer
            }
            switch known {
            case "VALIDATED": return true
            // One question at a time: the prices of one photo are decided together.
            case "RECEIVED", "VALIDATING": return false
            default: continue
            }
        }
        return false
    }
}

/// The review photo: zoom and pan inside a fixed crop frame, and the pixels under that frame.
public struct BoardPhotoViewport: Equatable, Sendable {
    public static let cropShare = 0.85
    public static let maxScale = 5.0
    /// A smaller cut has too few pixels for a reading.
    public static let minCropSide = 120

    public var scale: Double
    public var x: Double
    public var y: Double

    public init(scale: Double = 1, x: Double = 0, y: Double = 0) {
        self.scale = scale
        self.x = x
        self.y = y
    }

    /// A gesture stays between the whole photo and 5x, and never leaves an empty edge.
    public func limited(width: Double, height: Double) -> BoardPhotoViewport {
        let zoom = min(max(scale, 1), Self.maxScale)
        let limitX = max(0, (width * zoom - width) / 2)
        let limitY = max(0, (height * zoom - height) / 2)
        return BoardPhotoViewport(scale: zoom, x: min(max(x, -limitX), limitX), y: min(max(y, -limitY), limitY))
    }

    /// Zoom and pan that put the found board inside the crop frame. Nil when nothing is laid out.
    public static func framing(
        _ board: LiveBoardZoom.Board, imageWidth: Int, imageHeight: Int, width: Double, height: Double
    ) -> BoardPhotoViewport? {
        guard imageWidth > 0, imageHeight > 0, width > 0, height > 0 else { return nil }
        let fit = min(width / Double(imageWidth), height / Double(imageHeight))
        let shownWidth = Double(imageWidth) * fit
        let shownHeight = Double(imageHeight) * fit
        let boardWidth = (board.right - board.left) * shownWidth
        let boardHeight = (board.bottom - board.top) * shownHeight
        guard boardWidth > 0, boardHeight > 0 else { return nil }
        let zoom = min(width * cropShare / boardWidth, height * cropShare / boardHeight) * 0.96
        let scale = min(max(zoom, 1), maxScale)
        let centerX = ((board.left + board.right) / 2 - 0.5) * shownWidth
        let centerY = ((board.top + board.bottom) / 2 - 0.5) * shownHeight
        return BoardPhotoViewport(scale: scale, x: -centerX * scale, y: -centerY * scale)
            .limited(width: width, height: height)
    }

    public struct Crop: Equatable, Sendable {
        public let left: Int
        public let top: Int
        public let width: Int
        public let height: Int
    }

    /// The pixels under the crop frame, or nil when the cut is too small to read.
    public func crop(imageWidth: Int, imageHeight: Int, width: Double, height: Double) -> Crop? {
        guard imageWidth > 0, imageHeight > 0, width > 0, height > 0, scale > 0 else { return nil }
        let photoWidth = Double(imageWidth)
        let photoHeight = Double(imageHeight)
        let zoom = min(width / photoWidth, height / photoHeight) * scale
        let halfWidth = width * Self.cropShare / 2
        let halfHeight = height * Self.cropShare / 2
        func column(_ edge: Double) -> Double { (edge - x) / zoom + photoWidth / 2 }
        func row(_ edge: Double) -> Double { (edge - y) / zoom + photoHeight / 2 }
        let left = Int(min(max(column(-halfWidth), 0), photoWidth - 1).rounded())
        let top = Int(min(max(row(-halfHeight), 0), photoHeight - 1).rounded())
        let right = Int(min(max(column(halfWidth), 0), photoWidth).rounded())
        let bottom = Int(min(max(row(halfHeight), 0), photoHeight).rounded())
        guard right - left >= Self.minCropSide, bottom - top >= Self.minCropSide else { return nil }
        return Crop(left: left, top: top, width: right - left, height: bottom - top)
    }
}
