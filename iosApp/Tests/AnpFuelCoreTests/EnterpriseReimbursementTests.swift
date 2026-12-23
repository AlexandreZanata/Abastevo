import XCTest
@testable import AnpFuelCore

/// B-BR-EMP-780, BUC-EMP-401: the Kotlin cases of `OwnReimbursementTest`, `EnterpriseReimbursementHttpGatewayTest` and
/// `EnterpriseOwnReimbursementFlowTest`.
final class EnterpriseReimbursementTests: XCTestCase {
    private func id(_ number: Int) -> String { "7b0e2a54-0000-4000-8000-" + String(format: "%012d", number) }
    private var employee: String { id(5) }

    private func cost(_ number: Int = 70, due: Int64, paid: Int64, category: String = "TOLL", revision: Int64 = 1) throws -> EnterpriseReimbursement {
        try XCTUnwrap(EnterpriseReimbursement(expenseId: id(number), category: category, reportingDay: "2026-11-15",
                                              revision: revision, due: due, paid: paid))
    }

    private func row(_ number: Int = 70, due: String = "3250", paid: String = "2000", rest: String = "1250",
                     state: String = "PARTIALLY_SETTLED", with changes: [String: Any] = [:]) -> [String: Any] {
        var value: [String: Any] = [
            "expense_id": id(number), "source": "DIRECT", "category": "TOLL", "asset_id": id(80), "reporting_day": "2026-11-15",
            "employee_id": employee, "employee_name": "Synthetic member", "state": state, "revision": 2,
            "due_centavos": due, "paid_centavos": paid, "remaining_centavos": rest,
        ]
        value.merge(changes) { _, new in new }
        return value
    }

    private func answer(_ rows: [[String: Any]], cursor: String = "", total: Any = "3050", with changes: [String: Any] = [:]) -> [String: Any] {
        var value: [String: Any] = ["items": rows, "open_records": 2, "open_centavos": total, "next_cursor": cursor, "data_mode": "SYNTHETIC"]
        value.merge(changes) { _, new in new }
        return value
    }

    private func read(_ json: [String: Any], history: Bool = false) throws -> EnterpriseReimbursementPage {
        try EnterpriseReimbursementWire.page(json, employeeId: employee, history: history)
    }

    func testStateAndRestFollowFromTheAmountOwedAndTheAmountPaid() throws {
        let expected: [(EnterpriseReimbursement, EnterpriseReimbursement.State, Int64)] = [
            (try cost(due: 3_250, paid: 0), .open, 3_250),
            (try cost(due: 3_250, paid: 1), .partlyPaid, 3_249),
            (try cost(due: 3_250, paid: 3_250), .settled, 0),
            (try cost(due: 0, paid: 2_000), .overpaid, 0),
            (try cost(due: 1_000_000_000_000, paid: 999_999_999_999), .partlyPaid, 1),
        ]
        for (value, state, rest) in expected {
            XCTAssertEqual(value.state, state)
            XCTAssertEqual(value.remaining, rest)
        }
        XCTAssertEqual(try cost(due: 0, paid: 2_000).toReturn, 2_000)
        XCTAssertEqual(try cost(due: 3_250, paid: 0).toReturn, 0)
        XCTAssertNoThrow(try cost(due: 1, paid: 0, category: "FUEL"))
        let refused: [(due: Int64, paid: Int64, category: String, revision: Int64)] = [
            (-1, 0, "TOLL", 1), (1_000_000_000_001, 0, "TOLL", 1), (1, 1, "PEDAGIO", 1), (1, 0, "TOLL", 0),
        ]
        for value in refused {
            XCTAssertNil(EnterpriseReimbursement(expenseId: id(70), category: value.category, reportingDay: "2026-11-15",
                                                 revision: value.revision, due: value.due, paid: value.paid))
        }
        XCTAssertFalse("\(try cost(due: 100, paid: 0))".contains("100"))
    }

    func testTheMemberReadsExactBalances() throws {
        let fuel = row(71, due: "1800", paid: "0", rest: "1800", state: "OPEN", with: ["source": "FUELING", "category": "FUEL"])
        let page = try read(answer([row(), fuel], cursor: "next-page"))
        XCTAssertEqual(page.items.map(\.remaining), [1_250, 1_800])
        XCTAssertEqual(page.openTotal, 3_050)
        XCTAssertEqual(page.openRecords, 2)
        XCTAssertEqual(page.next, "next-page")
        XCTAssertEqual(try read(answer([row()], total: "9999999999999999999")).openTotal, 9_999_999_999_999_999_999,
                       "The total can pass the range of a signed 64-bit number and stays exact")
        let over = try read(answer([row(due: "0", paid: "2000", rest: "0", state: "OVERPAID")]))
        XCTAssertEqual(over.items.first?.state, .overpaid)
        XCTAssertEqual(over.items.first?.toReturn, 2_000)
        let settled = answer([row(paid: "3250", rest: "0", state: "SETTLED")])
        XCTAssertThrowsError(try read(settled), "Settled costs need the history")
        XCTAssertEqual(try read(settled, history: true).items.first?.state, .settled)
    }

    func testAnotherMembersRecordRefusesTheWholeAnswer() {
        XCTAssertThrowsError(try read(answer([row(), row(71, with: ["employee_id": id(6)])]))) {
            XCTAssertEqual($0 as? EnterpriseAccessError, .accessDenied)
        }
    }

    func testAnAnswerThatContradictsItselfIsNoAnswer() {
        var untotalled = answer([row()])
        untotalled["open_centavos"] = nil
        let bad: [(String, [String: Any])] = [
            ("rest", answer([row(rest: "1249")])), ("state", answer([row(state: "OPEN")])), ("unknown state", answer([row(state: "FUTURE")])),
            ("number as money", answer([row(with: ["due_centavos": 3250])])), ("decimal money", answer([row(due: "32.50")])),
            ("leading zero", answer([row(due: "03250")])), ("fuel as direct", answer([row(with: ["category": "FUEL"])])),
            ("unknown type", answer([row(with: ["category": "OTHER_THING"])])), ("unknown source", answer([row(with: ["source": "TRIP"])])),
            ("day", answer([row(with: ["reporting_day": "2026-02-30"])])), ("revision", answer([row(with: ["revision": 0])])),
            ("extra field", answer([row(with: ["paid_by": id(8)])])), ("repeated cost", answer([row(), row()])),
            ("cursor without items", answer([], cursor: "n")), ("total as number", answer([row()], total: 3050)),
            ("negative total", answer([row()], total: "-1")), ("total beyond the contract", answer([row()], total: "99999999999999999999")),
            ("mode", answer([row()], with: ["data_mode": "OTHER"])), ("missing total", untotalled),
            ("records as text", answer([row()], with: ["open_records": "2"])), ("too many", answer((100...150).map { row($0) })),
        ]
        for (name, json) in bad {
            XCTAssertThrowsError(try read(json), name) { XCTAssertEqual($0 as? EnterpriseAccessError, .unavailable, name) }
        }
    }

    // MARK: - The list on the screen

    private func page(_ numbers: [Int], next: String? = nil) throws -> EnterpriseReimbursementPage {
        try XCTUnwrap(EnterpriseReimbursementPage(items: numbers.map { try cost($0, due: 3_250, paid: 2_000) },
                                                  openRecords: 2, openTotal: 3_050, next: next))
    }

    func testAPageJoinsOnlyThePageThatFollowsIt() throws {
        let first = try page([1, 2], next: "next-1")
        let whole = try XCTUnwrap(first.followed(by: try page([3])))
        XCTAssertEqual(whole.items.map(\.id), [id(1), id(2), id(3)])
        XCTAssertNil(whole.next)
        XCTAssertNil(first.followed(by: first))
        XCTAssertNil(try page([3]).followed(by: first))
        XCTAssertNil(EnterpriseReimbursementPage(items: [], openRecords: 0, openTotal: 0, next: "next"))
        XCTAssertNil(EnterpriseReimbursementPage(items: [], openRecords: -1, openTotal: 0, next: nil))
    }

    func testTheTotalAndTheCostsComeFromTheServerWithTheTimeOfTheConsultation() throws {
        var list = EnterpriseOwnList<EnterpriseReimbursementPage>()
        let opened = try XCTUnwrap(list.open(online: true))
        XCTAssertTrue(list.isBusy)
        XCTAssertNil(list.refresh(filter: true), "One question at a time")
        list.settle(opened, .success(try page([1, 2], next: "n1")), nowMillis: 5)
        XCTAssertEqual(list.page?.openTotal, 3_050)
        XCTAssertEqual(list.checkedAtMillis, 5)
        let more = try XCTUnwrap(list.more())
        XCTAssertEqual(more.cursor, "n1")
        XCTAssertFalse(more.filter)
        list.settle(more, .success(try page([3])), nowMillis: 6)
        XCTAssertEqual(list.page?.items.map(\.id), [id(1), id(2), id(3)])
        XCTAssertNil(list.more())
        let history = try XCTUnwrap(list.refresh(filter: true))
        XCTAssertNil(history.cursor)
        XCTAssertTrue(history.filter)
        list.settle(history, .success(try page([1])), nowMillis: 7)
        XCTAssertTrue(list.filter)
    }

    func testOfflineShowsNothingAndAnOutageKeepsTheEarlierAnswerWithItsOwnTime() throws {
        for outage in [EnterpriseAccessError.unavailable, .rateLimited, .offline] {
            var list = EnterpriseOwnList<EnterpriseReimbursementPage>()
            XCTAssertNil(list.open(online: false))
            XCTAssertNil(list.page)
            XCTAssertFalse(list.isBusy)
            let first = try XCTUnwrap(list.refresh(filter: false))
            list.settle(first, .success(try page([1])), nowMillis: 5)
            let late = try XCTUnwrap(list.refresh(filter: true))
            list.settle(late, .failure(outage), nowMillis: 600)
            XCTAssertEqual(list.checkedAtMillis, 5)
            XCTAssertFalse(list.filter, "The earlier answer keeps its own filter")
            XCTAssertEqual(list.error, outage)
            XCTAssertEqual(list.page?.items.count, 1)
        }
    }

    func testADenialOrALostSessionWithdrawsTheBalance() throws {
        for refusal in [EnterpriseAccessError.accessDenied, .signInRequired, .stale] {
            var list = EnterpriseOwnList<EnterpriseReimbursementPage>()
            let first = try XCTUnwrap(list.open(online: true))
            list.settle(first, .success(try page([1])), nowMillis: 5)
            let second = try XCTUnwrap(list.refresh(filter: false))
            list.settle(second, .failure(refusal), nowMillis: 6)
            XCTAssertNil(list.page)
            XCTAssertNil(list.checkedAtMillis)
            XCTAssertEqual(list.error, refusal)
            XCTAssertEqual(list.isOpen, refusal != .stale, "Without its owner only a new opening asks again")
        }
    }

    func testALateAnswerNeverAppearsAfterTheScreenLeft() throws {
        var list = EnterpriseOwnList<EnterpriseReimbursementPage>()
        let late = try XCTUnwrap(list.open(online: true))
        list.withdraw()
        list.settle(late, .success(try page([1])), nowMillis: 5)
        XCTAssertNil(list.page)
        XCTAssertFalse(list.isOpen)
        let next = try XCTUnwrap(list.open(online: true))
        list.settle(late, .success(try page([1])), nowMillis: 5)
        XCTAssertTrue(list.isBusy)
        list.settle(next, .success(try page([9], next: "n1")), nowMillis: 6)
        XCTAssertEqual(list.page?.items.map(\.id), [id(9)])
        let repeated = try XCTUnwrap(list.more())
        list.settle(repeated, .success(try page([9], next: "n2")), nowMillis: 7)
        XCTAssertEqual(list.error, .unavailable, "A page that repeats a cost changes nothing")
        XCTAssertEqual(list.page?.items.count, 1)
    }
}
