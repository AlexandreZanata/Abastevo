import Foundation
import Observation

/// What the screen shows after a price arrived while the program is on.
public struct PriceSent: Equatable, Sendable {
    public let stationId: String
    public let stationName: String?
    public let summary: PriceSentSummary
}

/// A price that the person just sent.
public struct SentPrice: Equatable, Sendable {
    /// Its rows in the queue of the phone.
    public var ids: [String]
    public var stationId: String
    public var stationName: String?
    /// Location evidence went with the photo receipt (B-BR-COIN-03).
    public var locationSent: Bool

    public init(ids: [String], stationId: String, stationName: String?, locationSent: Bool) {
        self.ids = ids
        self.stationId = stationId
        self.stationName = stationName
        self.locationSent = locationSent
    }
}

/// What was true before the price left.
struct PriceSentBefore: Sendable {
    var program: CoinsProgram
    var missions: MissionList?
    var goal: CityGoal?
    /// The city of the station, or nil when it is not known.
    var city: Municipality?
    var at: Date
    /// The server answered; without it a price only waits on the phone.
    var isOnline: Bool
}

/// The reads around one price. The celebration never waits long: what is not read in time is left out.
@MainActor
struct PriceSentReader {
    static let readWait: TimeInterval = 4
    /// The waits before each question about the validation; all of them take at most `validationWait`.
    static let validationAsks: [TimeInterval] = [0.7, 1.3, 2]
    static let validationWait: TimeInterval = 5

    let services: CoinsServices
    /// The server validated one of these rows of the queue.
    let validated: @MainActor ([String]) async -> Bool
    let sleep: @Sendable (TimeInterval) async -> Void

    func before(city: Municipality?) async -> PriceSentBefore {
        let view = await services.account.wallet()
        let isSignedIn = services.account.isSignedIn
        let closed = PriceSentBefore(program: .unavailable, city: city, at: services.clock(), isOnline: false)
        guard !isSignedIn || CoinsProgram(signedIn: true, view: view, missionsPay: false).isOn else { return closed }
        // Without a wallet only the missions of the city can tell that the program is on; no position is read for this.
        let open = isSignedIn ? nil : await services.missions.missions(position: nil, city: city)?.value
        let recent = services.missions.recentMissions()
        guard isSignedIn || (open ?? recent)?.coins != nil else { return closed }
        // Read again: another driver may have been at the station since the list was drawn.
        let position = await services.location.position(within: CoinsServices.positionWait)
        var fresh = open
        if position != nil || open == nil {
            fresh = await services.missions.missions(position: position, city: city)?.value
        }
        let answer = fresh ?? open ?? recent
        var goal: CityGoal?
        if let city { goal = await services.missions.goal(city) }
        var isOnline = fresh != nil
        if isSignedIn {
            if case .current? = view { isOnline = true } else { isOnline = false }
        }
        return PriceSentBefore(
            program: CoinsProgram(signedIn: isSignedIn, view: view, missionsPay: answer?.coins != nil),
            missions: answer, goal: goal, city: city, at: services.clock(), isOnline: isOnline
        )
    }

    /// Compares `before` with the reads after the send. The server validates a price a moment after it took it, and only
    /// then does the price count for the goal, the visits and the coins, so the validation is asked first.
    func celebration(_ price: SentPrice, before: PriceSentBefore, stillValidating: Bool) async -> PriceSent? {
        var stillValidating = stillValidating
        if stillValidating { stillValidating = await !isValidated(price) }
        guard !Task.isCancelled else { return nil }
        let missions = services.missions
        var goalAfter: CityGoal?
        var standing: OwnStanding?
        if let city = before.city {
            async let goal = within(Self.readWait) { await missions.goal(city) }
            async let own = within(Self.readWait) { await missions.standing(city).value }
            (goalAfter, standing) = await (goal, own)
        }
        let facts = PriceSentFacts(
            stationId: price.stationId, program: before.program, missionsBefore: before.missions, locationSent: price.locationSent,
            goalBefore: before.goal, goalAfter: goalAfter, standingAfter: standing, now: services.clock(), readAt: before.at,
            stillValidating: stillValidating, unpaid: missions.unpaid()
        )
        guard let summary = PriceSentSummary(facts, sent: missions.sent()) else { return nil }
        missions.markSent(SentStation(stationId: price.stationId, coins: summary.coins, mission: summary.mission))
        return PriceSent(stationId: price.stationId, stationName: summary.mission?.stationName ?? price.stationName, summary: summary)
    }

    /// False when the server did not say in time that the price is valid.
    private func isValidated(_ price: SentPrice) async -> Bool {
        await within(Self.validationWait) {
            for wait in Self.validationAsks {
                await sleep(wait)
                guard !Task.isCancelled else { return false }
                if await validated(price.ids) { return true }
            }
            return false
        } ?? false
    }

    /// Nil when `read` takes longer.
    func within<Value: Sendable>(_ wait: TimeInterval, _ read: @escaping @MainActor () async -> Value?) async -> Value? {
        let sleep = sleep
        return await withTaskGroup(of: Value?.self) { group in
            group.addTask { await read() }
            group.addTask {
                await sleep(wait)
                return nil
            }
            defer { group.cancelAll() }
            return await group.next() ?? nil
        }
    }
}

/// "Price sent" (docs/product/community/coins.md). It reads program, missions and city goal while the person reviews the
/// prices, and compares them with the reads after the send. While the program is unavailable it stays silent and the
/// usual feedback is the only one.
@MainActor
@Observable
public final class PriceSentModel {
    /// A price that takes longer than this is told as saved on the phone, as always.
    static let answerWait: TimeInterval = 8

    /// The price is on its way and the usual feedback waits a moment for the answer.
    public private(set) var isWaiting = false
    public private(set) var sent: PriceSent?

    private struct Key: Equatable {
        let stationId: String
        let city: String?
    }

    private let services: CoinsServices
    private let late: LatePriceSent
    private let reader: PriceSentReader
    private var key: Key?
    private var reading: Task<PriceSentBefore, Never>?
    /// The answer of `reading`, for a person who leaves the screen.
    private var known: PriceSentBefore?
    private var step: Task<Void, Never>?
    private var last: (price: SentPrice, outcome: ContributionOutcome)?

    public init(_ services: CoinsServices, late: LatePriceSent) {
        self.services = services
        self.late = late
        reader = late.reader
    }

    /// The person is about to take a photo. A member whom this phone does not know as one, as after a new sign-in,
    /// joining on another phone or a pause of the program, would send it without the location that the visit needs
    /// (B-BR-COIN-03). The camera does not wait for this.
    public func captureOpened() async {
        if services.account.isSignedIn, !services.account.hasJoined { _ = await services.account.wallet() }
    }

    /// The review of the prices is open. `city` is the one of the station, or nil when it is not known.
    public func prepare(stationId: String, city: Municipality?) {
        let next = Key(stationId: stationId, city: city?.ibgeCode)
        guard next != key else { return }
        reset()
        key = next
        let reader = reader
        reading = Task { [weak self] in
            let before = await reader.before(city: city)
            if !Task.isCancelled { self?.known = before }
            return before
        }
    }

    /// The person chose another station or discarded the review.
    public func reset() {
        reading?.cancel()
        reading = nil
        step?.cancel()
        step = nil
        key = nil
        known = nil
        last = nil
        show()
    }

    /// `price` is in the queue of the phone, which knows this much about it.
    public func follow(_ price: SentPrice, _ outcome: ContributionOutcome) {
        guard last?.price != price || last?.outcome != outcome else { return }
        // The queue reads the validation too. What the person already sees stays, unless the price was refused.
        let isShown = sent != nil && last?.price == price
        last = (price, outcome)
        if isShown, case .sent = outcome { return }
        step?.cancel()
        switch outcome {
        case .queued(_, let isRetrying):
            guard !isRetrying else { return show() }
            // Only who is known to take part waits before the first read is over; everyone else has the usual feedback at once.
            show(isWaiting: known.map { $0.isOnline && $0.program.isOn } ?? (reading != nil && services.account.hasJoined))
            step = Task { [weak self] in await self?.waitForAnswer() }
        case .sent(_, let stillValidating):
            show(isWaiting: isWaiting || known?.program.isOn == true)
            step = Task { [weak self] in await self?.finish(price, stillValidating: stillValidating) }
        case .partial:
            show()
        }
    }

    /// The person left before the answer: it is told once in Comunidade.
    public func leave() {
        guard let last else { return }
        if sent == nil, let known, known.program.isOn { late.follow(last.price, before: known) }
        reset()
    }

    private func waitForAnswer() async {
        let before = await readBefore()
        guard !Task.isCancelled else { return }
        guard let before, before.isOnline, before.program.isOn else { return show() }
        show(isWaiting: true)
        await reader.sleep(Self.answerWait)
        if !Task.isCancelled { show() }
    }

    private func finish(_ price: SentPrice, stillValidating: Bool) async {
        let before = await readBefore()
        guard !Task.isCancelled else { return }
        guard let before, before.program.isOn else { return show() }
        show(isWaiting: true)
        let sent = await reader.celebration(price, before: before, stillValidating: stillValidating)
        if !Task.isCancelled { show(sent: sent) }
    }

    private func readBefore() async -> PriceSentBefore? {
        if let known { return known }
        guard let reading else { return nil }
        return await reader.within(PriceSentReader.readWait) { await reading.value }
    }

    private func show(isWaiting: Bool = false, sent: PriceSent? = nil) {
        self.isWaiting = isWaiting
        self.sent = sent
    }
}

/// The celebration of a price whose screen was left before the answer of the server. It lives in the memory of the
/// process, belongs to the account that sent the price, and shows once.
@MainActor
@Observable
public final class LatePriceSent {
    /// As long as the queue of the phone usually needs.
    static let checks = 300
    static let pause: TimeInterval = 2
    static let validity: TimeInterval = 600

    private var news: (owner: String?, at: Date, sent: PriceSent)?
    @ObservationIgnored let reader: PriceSentReader
    private let services: CoinsServices
    private let outcome: ([String]) -> ContributionOutcome
    @ObservationIgnored private var following: Task<Void, Never>?

    /// `outcome` is what the queue of the phone knows about its rows, and `validated` asks the server about them.
    public init(
        _ services: CoinsServices, outcome: @escaping ([String]) -> ContributionOutcome,
        validated: @escaping @MainActor ([String]) async -> Bool,
        sleep: @escaping @Sendable (TimeInterval) async -> Void = { try? await Task.sleep(nanoseconds: UInt64($0 * 1_000_000_000)) }
    ) {
        self.services = services
        self.outcome = outcome
        reader = PriceSentReader(services: services, validated: validated, sleep: sleep)
    }

    /// What to show now. An old answer is news no more, and another account never sees it.
    public var ready: PriceSent? {
        news.flatMap {
            $0.owner == services.account.owner && (0...Self.validity).contains(services.clock().timeIntervalSince($0.at)) ? $0.sent : nil
        }
    }

    public func shown() { news = nil }

    /// Watches the rows of the queue. A newer price takes the place of an older one.
    func follow(_ price: SentPrice, before: PriceSentBefore) {
        following?.cancel()
        news = nil
        let owner = services.account.owner
        following = Task { [weak self] in
            guard let sent = await self?.answer(price, before: before), let self, !Task.isCancelled,
                  self.services.account.owner == owner else { return }
            self.news = (owner, self.services.clock(), sent)
        }
    }

    private func answer(_ price: SentPrice, before: PriceSentBefore) async -> PriceSent? {
        for _ in 0..<Self.checks {
            if Task.isCancelled { return nil }
            switch outcome(price.ids) {
            case .sent(_, let stillValidating):
                return await reader.celebration(price, before: before, stillValidating: stillValidating)
            // A refused price is no reason to celebrate.
            case .partial: return nil
            case .queued: await reader.sleep(Self.pause)
            }
        }
        return nil
    }
}
