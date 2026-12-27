import Foundation

public enum FirstSurveyPhase: Equatable, Sendable {
    /// Nothing was asked for, or the driver skipped it.
    case idle
    case discovering
    /// BR-018: automatic updates are off, so nothing downloads before a week is chosen.
    case needsChoice
    case importing
    case ready
    case failed
}

public struct FirstSurveyState: Equatable, Sendable {
    public var phase: FirstSurveyPhase
    public var catalog: [AnpSurveyCatalogEntry]
    /// Kept without its catalog entry when the app starts again after the download.
    public var week: AnpSurveyWeekRef?
    public var error: String?

    public init(
        phase: FirstSurveyPhase = .idle, catalog: [AnpSurveyCatalogEntry] = [], week: AnpSurveyWeekRef? = nil, error: String? = nil
    ) {
        self.phase = phase
        self.catalog = catalog
        self.week = week
        self.error = error
    }

    public var isRunning: Bool { phase == .discovering || phase == .importing }

    /// A city waits for these phases instead of being saved against another week.
    public var holdsCityChoice: Bool { isRunning || phase == .failed }

    public var isLatest: Bool { week != nil && week == catalog.first?.week }

    /// The weeks the driver can change to.
    public var otherWeeks: [AnpSurveyCatalogEntry] { catalog.filter { $0.week != week } }

    /// UC-009: an older week is confirmed before its download.
    public func needsConfirmation(_ entry: AnpSurveyCatalogEntry) -> Bool {
        entry != catalog.first && entry.week != week
    }
}

/// B-BR-FIRST-01: downloads the first survey while the driver chooses a city.
///
/// It lives longer than any screen on purpose: the city list opens over Explore with the introduction already gone.
/// One survey is downloaded at a time, and a week chosen by the driver replaces the one in progress.
@MainActor
public final class FirstSurveyDownload {
    public struct Source {
        let discover: @MainActor () async throws -> [AnpSurveyCatalogEntry]
        let startsAlone: @MainActor () -> Bool
        let importWeek: @MainActor (AnpSurveyCatalogEntry) async throws -> Void
        let describe: @MainActor (Error) -> String

        public init(
            discover: @escaping @MainActor () async throws -> [AnpSurveyCatalogEntry],
            startsAlone: @escaping @MainActor () -> Bool,
            importWeek: @escaping @MainActor (AnpSurveyCatalogEntry) async throws -> Void,
            describe: @escaping @MainActor (Error) -> String
        ) {
            self.discover = discover
            self.startsAlone = startsAlone
            self.importWeek = importWeek
            self.describe = describe
        }
    }

    public private(set) var state = FirstSurveyState() {
        didSet { if state != oldValue { changed(state) } }
    }
    private let source: Source
    private let changed: @MainActor (FirstSurveyState) -> Void
    private var job: Task<Void, Never>?
    private var ticket = 0

    public init(_ source: Source, changed: @escaping @MainActor (FirstSurveyState) -> Void = { _ in }) {
        self.source = source
        self.changed = changed
    }

    /// Finds the newest survey and downloads it. Drops whatever an earlier first run left.
    public func start() {
        replace(with: FirstSurveyState(phase: .discovering)) { [source] publish in
            let listed = try await source.discover()
            guard !listed.isEmpty else { throw AnpSurveyClientError.emptyCatalog }
            // The first screen shows averages, so a week that has only the stations cannot be the first one.
            let catalog = listed.filter { $0.summaryUrl != nil }
            guard let newest = catalog.first else { throw AnpSurveyRefusal.empty }
            let found = FirstSurveyState(phase: .needsChoice, catalog: catalog)
            guard source.startsAlone() else { return publish(found) }
            try await Self.bring(newest, from: source, into: found, publish)
        }
    }

    /// The survey of an interrupted first run is already on the device.
    public func resume(_ week: AnpSurveyWeekRef) {
        guard state.phase == .idle else { return }
        state = FirstSurveyState(phase: .ready, week: week)
    }

    /// Downloads this week instead. Choosing the one already in hand changes nothing.
    public func select(_ entry: AnpSurveyCatalogEntry) {
        guard state.catalog.contains(entry), entry.week != state.week || state.phase == .failed else { return }
        download(entry)
    }

    /// Repeats the same week, or the list when no week was known yet.
    public func retry() {
        guard state.phase == .failed else { return }
        if let entry = state.catalog.first(where: { $0.week == state.week }) { download(entry) } else { start() }
    }

    /// A week chosen in the list of weeks is in use now. It replaces a finished first download of another week and
    /// any failed one, also of this same week: the wait would hold the chosen city although the prices are here.
    public func weekChosen(_ id: String) {
        guard !state.isRunning, state.phase != .idle, state.phase == .failed || state.week?.id != id else { return }
        cancel()
    }

    /// Skipping, or choosing a week elsewhere, ends the first download.
    public func cancel() {
        ticket += 1
        job?.cancel()
        state = FirstSurveyState()
    }

    public func settled() async -> FirstSurveyState {
        while state.isRunning, let job { await job.value }
        return state
    }

    private func download(_ entry: AnpSurveyCatalogEntry) {
        var next = state
        next.phase = .importing
        next.week = entry.week
        next.error = nil
        replace(with: next) { [source, next] publish in
            try await Self.bring(entry, from: source, into: next, publish)
        }
    }

    private static func bring(
        _ entry: AnpSurveyCatalogEntry, from source: Source, into state: FirstSurveyState,
        _ publish: @MainActor (FirstSurveyState) -> Void
    ) async throws {
        var next = state
        next.phase = .importing
        next.week = entry.week
        publish(next)
        try await source.importWeek(entry)
        next.phase = .ready
        publish(next)
    }

    private func replace(
        with initial: FirstSurveyState,
        _ work: @escaping @MainActor (@escaping @MainActor (FirstSurveyState) -> Void) async throws -> Void
    ) {
        let previous = job
        ticket += 1
        let current = ticket
        previous?.cancel()
        state = initial
        job = Task { @MainActor [weak self] in
            // The replaced week must be finished with before another one is written.
            await previous?.value
            do {
                try Task.checkCancellation()
                try await work { next in self?.publish(next, ticket: current) }
            } catch {
                // Our own cancellation is no failure. An interrupted download can be repeated.
                guard !Task.isCancelled, let self else { return }
                var failed = self.state
                failed.phase = .failed
                failed.error = self.source.describe(error)
                self.publish(failed, ticket: current)
            }
        }
    }

    private func publish(_ next: FirstSurveyState, ticket: Int) {
        if ticket == self.ticket { state = next }
    }
}
