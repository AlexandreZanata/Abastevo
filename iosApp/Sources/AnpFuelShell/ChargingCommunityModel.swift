import Foundation
import AnpFuelCore

/// Dated reports about one charging place (Android `ChargingCommunityViewModel`, B-BR-IOS-EV).
@MainActor
final class ChargingCommunityModel: ObservableObject {
    enum Notice {
        case saved, withdrawn, conflict, refused, queueFull, storageFailed
        case voted, reported, ownReport, signIn, offline
    }

    struct Form {
        var connector = ChargingConnector.type2
        var condition = ChargingReportCondition.standard
        var day = AnpCalendar.localTodayIso()
        var price = ""
        var note = ""
        var status: ChargingObservedStatus?
        var scope = ChargingObservedScope.site
        var groupId: String?
        var seenAt = ISO8601DateFormatter().string(from: Date())
        private(set) var editing: ChargingReport?

        init() {}

        init(editing report: ChargingReport) {
            connector = report.connector
            condition = report.condition
            day = report.observedDay
            price = report.priceMilliBrlPerKwh.map { ChargingReportText.price($0, grouped: false) } ?? ""
            note = report.note ?? ""
            if let seen = report.operational {
                status = seen.event
                scope = seen.targetScope
                groupId = seen.connectionGroupId
                seenAt = seen.observedAt
            }
            editing = report
        }

        func draft(placeId: String) -> ChargingReportDraft? {
            let typed = price.trimmingCharacters(in: .whitespaces)
            let milli = ChargingReportDraft.priceMilli(typed)
            guard typed.isEmpty || milli != nil else { return nil }
            let event = status.map {
                ChargingObservedEvent(
                    event: $0, targetScope: scope, connectionGroupId: scope == .site ? nil : groupId,
                    observedAt: seenAt.trimmingCharacters(in: .whitespaces)
                )
            }
            return try? ChargingReportDraft(
                placeId: placeId, connector: connector, priceMilli: milli, condition: condition,
                observedDay: day.trimmingCharacters(in: .whitespaces),
                note: note.components(separatedBy: .newlines).joined(separator: " "), event: event
            )
        }
    }

    let place: ChargingPlace
    @Published var form = Form()
    @Published private(set) var formRefused = false
    @Published private(set) var history: [ChargingReport]?
    @Published private(set) var mine: [ChargingReport] = []
    @Published private(set) var pending: [ChargingReportCommand] = []
    @Published private(set) var isLoading = true
    @Published private(set) var isBusy = false
    @Published private(set) var isUnavailable = false
    @Published private(set) var notice: Notice?
    @Published private var groups: [ChargingConnectionGroup]
    private var owner: AccountDataExportScope?

    init(place: ChargingPlace) {
        self.place = place
        groups = place.groups
    }

    /// The groups this report can name. The server ties a group to its connector and one unit to "equipment".
    var eligibleGroups: [ChargingConnectionGroup] {
        groups.filter { $0.connector.acceptsReports && (form.scope != .equipment || $0.reportedQuantity == 1) }
    }

    func choose(_ connector: ChargingConnector) {
        form.connector = connector
        if let id = form.groupId, groups.first(where: { $0.id == id })?.connector != connector { form.groupId = nil }
    }

    func choose(_ scope: ChargingObservedScope) {
        form.scope = scope
        form.groupId = nil
    }

    func choose(_ group: ChargingConnectionGroup) {
        form.groupId = group.id
        form.connector = group.connector
    }

    func edit(_ report: ChargingReport) {
        form = Form(editing: report)
        formRefused = false
    }

    func cancelEdit() {
        form = Form()
        formRefused = false
    }

    func dismissNotice() { notice = nil }

    /// What waited for a connection leaves first, so the lists below already show it.
    func load(_ app: AppStateViewModel) async {
        let scope = app.privateAccountScope
        if scope != owner {
            owner = scope
            mine = []
            pending = []
            form = Form()
        }
        if let scope {
            pending = await app.chargingReports.pending(scope)
            if !pending.isEmpty, !app.isOfflineSimulation {
                _ = await app.chargingReports.send(scope: scope, client: app.communityGateway)
            }
        }
        await read(app, scope: scope)
    }

    private func read(_ app: AppStateViewModel, scope: AccountDataExportScope?) async {
        isLoading = true
        defer { isLoading = false }
        guard !app.isOfflineSimulation else {
            isUnavailable = true
            return
        }
        let client = app.publicClient
        let published = try? await client.chargingReports(placeId: place.id)
        var owned: [ChargingReport]? = []
        var kept: [ChargingReportCommand] = []
        if let scope {
            owned = try? await app.communityGateway.ownChargingReports(placeId: place.id, scope: scope)
            kept = await app.chargingReports.pending(scope)
        }
        let current = try? await client.fetchChargingPlace(id: place.id)
        guard !Task.isCancelled, owner == scope, app.privateAccountScope == scope else { return }
        if let published { history = published }
        mine = owned ?? mine
        pending = kept
        if let current { groups = current.groups }
        isUnavailable = published == nil || owned == nil
    }

    func save(_ app: AppStateViewModel) async {
        guard let draft = form.draft(placeId: place.id) else {
            formRefused = true
            return
        }
        formRefused = false
        if let report = form.editing {
            await keep(.correct(id: report.id, revision: report.revision ?? 0, draft), done: .saved, on: app)
        } else {
            await keep(.submit(draft), done: .saved, on: app)
        }
    }

    func withdraw(_ report: ChargingReport, on app: AppStateViewModel) async {
        await keep(.withdraw(id: report.id, revision: report.revision ?? 0), done: .withdrawn, on: app)
    }

    /// The command is on the device before the first attempt to send it.
    private func keep(_ change: ChargingReportCommand.Change, done: Notice, on app: AppStateViewModel) async {
        guard !isBusy else { return }
        guard let scope = app.privateAccountScope else {
            notice = .signIn
            return
        }
        isBusy = true
        defer { isBusy = false }
        if let refusal = await app.chargingReports.add(change, scope: scope) {
            notice = Self.notice(refusal, done: done)
            return
        }
        await send(app, scope: scope, done: done)
    }

    func retry(_ app: AppStateViewModel) async {
        guard !isBusy, let scope = app.privateAccountScope else { return }
        isBusy = true
        defer { isBusy = false }
        await send(app, scope: scope, done: .saved)
    }

    private func send(_ app: AppStateViewModel, scope: AccountDataExportScope, done: Notice) async {
        var outcome = ChargingReportOutcome.failed(.offline)
        if !app.isOfflineSimulation {
            outcome = await app.chargingReports.send(scope: scope, client: app.communityGateway)
        }
        guard app.privateAccountScope == scope else { return }
        notice = Self.notice(outcome, done: done)
        // A refused report keeps its fields for a correction. One that only waits is already in the list below.
        if outcome == .saved || outcome == .failed(.offline) { form = Form() }
        await read(app, scope: scope)
        pending = await app.chargingReports.pending(scope)
    }

    func discard(_ command: ChargingReportCommand, on app: AppStateViewModel) async {
        guard !isBusy, let scope = app.privateAccountScope else { return }
        if await !app.chargingReports.discard(id: command.id, scope: scope) { notice = .storageFailed }
        pending = await app.chargingReports.pending(scope)
    }

    func vote(_ vote: ChargingReportVote, for report: ChargingReport, on app: AppStateViewModel) async {
        await answer(app, done: .voted) { client, scope in
            let tally = try await client.voteChargingReport(id: report.id, vote: vote, scope: scope)
            if let index = self.history?.firstIndex(where: { $0.id == report.id }) { self.history?[index].apply(tally) }
        }
    }

    func flag(_ report: ChargingReport, reason: ChargingReportReason, on app: AppStateViewModel) async {
        await answer(app, done: .reported) { client, scope in
            try await client.flagChargingReport(id: report.id, reason: reason, scope: scope)
        }
    }

    /// Votes and flags need the server now; a failure is shown, never kept for later.
    private func answer(
        _ app: AppStateViewModel, done: Notice,
        _ request: @MainActor (CommunityWriteClient, AccountDataExportScope) async throws -> Void
    ) async {
        guard !isBusy else { return }
        guard let scope = app.privateAccountScope else {
            notice = .signIn
            return
        }
        guard !app.isOfflineSimulation else {
            notice = .offline
            return
        }
        isBusy = true
        defer { isBusy = false }
        do {
            try await request(app.communityGateway, scope)
            notice = done
        } catch {
            switch ChargingReportError.from(error) {
            case .refused: notice = .ownReport
            case .signedOut: notice = .signIn
            case .conflict, .invalid, .offline: notice = .offline
            }
        }
    }

    private static func notice(_ outcome: ChargingReportOutcome, done: Notice) -> Notice {
        switch outcome {
        case .saved: return done
        case .queueFull: return .queueFull
        case .storageFailed: return .storageFailed
        case .failed(.offline): return .offline
        case .failed(.conflict): return .conflict
        case .failed(.signedOut): return .signIn
        case .failed(.refused), .failed(.invalid): return .refused
        }
    }
}
