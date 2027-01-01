import XCTest
@testable import AnpFuelCore

/// B-BR-EMP-844, BUC-EMP-421: the Kotlin cases of `EnterpriseNoticeHttpGatewayTest` and `EnterpriseCompanyNoticeFlowTest`.
final class EnterpriseCompanyNoticeTests: XCTestCase {
    private func id(_ number: Int) -> String { "7b0e2a54-0000-4000-8000-" + String(format: "%012d", number) }

    private func row(_ number: Int = 40, kind: String = "exp.reimbursement.changed", params: [String: Any] = ["change": "PAYMENT"],
                     read: Any = NSNull(), with changes: [String: Any] = [:]) -> [String: Any] {
        var value: [String: Any] = ["id": id(number), "kind": kind, "template": kind, "params": params, "link_path": NSNull(),
                                    "created_at": "2026-12-20T12:00:00Z", "read_at": read]
        value.merge(changes) { _, new in new }
        return value
    }

    private func answer(_ rows: [[String: Any]], cursor: String = "", mode: String = "PILOT") -> [String: Any] {
        ["notices": rows, "next_cursor": cursor, "data_mode": mode]
    }

    func testTheMemberReadsNewAndReadNotices() throws {
        let page = try EnterpriseNoticeWire.page(answer([row(), row(41, read: "2026-12-20T13:00:00Z")], cursor: "next-page"), unreadOnly: false)
        XCTAssertEqual(page.items.map(\.isUnread), [true, false])
        XCTAssertEqual(page.next, "next-page")
        XCTAssertThrowsError(try EnterpriseNoticeWire.page(answer([row(41, read: "2026-12-20T13:00:00Z")]), unreadOnly: true),
                             "A read notice in the list of new ones")
    }

    func testEveryRegisteredKindHasItsOwnMeaningAndALaterKindStaysReadable() throws {
        let cases: [(String, [String: Any], EnterpriseNoticeSubject)] = [
            ("org.lifecycle.closure_requested", ["closes_on": "2027-01-31"], .closure(day: "2027-01-31")),
            ("exp.reimbursement.changed", ["change": "PAYMENT"], .reimbursement(reversed: false)),
            ("exp.reimbursement.changed", ["change": "REVERSAL"], .reimbursement(reversed: true)),
            ("exp.advance.changed", ["change": "GIVEN"], .advance(.given)),
            ("exp.advance.changed", ["change": "SETTLEMENT"], .advance(.settlement)),
            ("exp.advance.changed", ["change": "RETURN"], .advance(.returned)),
            ("exp.advance.changed", ["change": "REVERSAL"], .advance(.reversal)),
            ("auth.delegation.changed", ["change": "GIVEN", "role": "SUPERVISOR"], .delegation(role: "SUPERVISOR", ended: false)),
            ("auth.delegation.changed", ["change": "ENDED", "role": "FINANCE"], .delegation(role: "FINANCE", ended: true)),
            ("appr.record.decided", ["record": "FUELING", "outcome": "RETURNED"], .decision(.fueling, rejected: false)),
            ("appr.record.decided", ["record": "TRIP", "outcome": "REJECTED"], .decision(.trip, rejected: true)),
            ("find.finding.raised", ["count": "9999999999"], .findings(9_999_999_999)),
            ("data.watch.changed", ["change": "DECREASE", "source": "ANP", "survey_end": "2026-12-12"], .prices(rose: false, day: "2026-12-12")),
            ("org.lifecycle.suspension_changed", ["change": "SUSPENDED", "reason": "BILLING"], .suspension(.billing, ended: false)),
            ("org.lifecycle.suspension_changed", ["change": "REACTIVATED", "reason": "OWNER_REQUEST"], .suspension(.ownerRequest, ended: true)),
            ("idn.invitation.locked", [:], .invitationLocked),
            ("fleet.tenure.ended", ["count": "1"], .fleet(.tenureEnded, 1)),
            ("maint.service.overdue", ["count": "7"], .fleet(.serviceOverdue, 7)),
            ("maint.reading.missing", ["count": "3"], .fleet(.readingMissing, 3)),
            ("report.export.ready", ["format": "CSV"], .other),
        ]
        let rows = cases.enumerated().map { index, value in row(40 + index, kind: value.0, params: value.1) }
        let page = try EnterpriseNoticeWire.page(answer(rows), unreadOnly: false)
        XCTAssertEqual(page.items.map(\.subject), cases.map(\.2))
        // A later kind may have another template and a link; the app opens nothing from it.
        let later = row(kind: "report.export.ready", params: [:], with: ["template": "report.export.ready.v1", "link_path": "/reports/1"])
        XCTAssertNoThrow(try EnterpriseNoticeWire.page(answer([later]), unreadOnly: false))
    }

    func testAnAnswerThatContradictsItselfIsNoAnswer() {
        let decided = "appr.record.decided", suspended = "org.lifecycle.suspension_changed"
        var listless = answer([])
        listless["notices"] = nil
        let bad: [(String, [String: Any])] = [
            ("unknown change", answer([row(params: ["change": "OTHER"])])), ("missing parameter", answer([row(params: [:])])),
            ("extra parameter", answer([row(params: ["change": "PAYMENT", "amount": "10"])])),
            ("owner role", answer([row(kind: "auth.delegation.changed", params: ["change": "GIVEN", "role": "OWNER"])])),
            ("approved record", answer([row(kind: decided, params: ["record": "TRIP", "outcome": "APPROVED"])])),
            ("reason in the notice", answer([row(kind: decided, params: ["record": "TRIP", "outcome": "RETURNED", "reason": "text"])])),
            ("unknown suspension", answer([row(kind: suspended, params: ["change": "CLOSED", "reason": "BILLING"])])),
            ("unknown suspension reason", answer([row(kind: suspended, params: ["change": "SUSPENDED", "reason": "OTHER"])])),
            ("person of an invitation", answer([row(kind: "idn.invitation.locked", params: ["person": "x"])])),
            ("no service", answer([row(kind: "maint.service.overdue", params: ["count": "0"])])),
            ("supplier of a tenure", answer([row(kind: "fleet.tenure.ended", params: ["count": "1", "supplier": "x"])])),
            ("zero findings", answer([row(kind: "find.finding.raised", params: ["count": "0"])])),
            ("other source", answer([row(kind: "data.watch.changed", params: ["change": "INCREASE", "source": "OTHER", "survey_end": "2026-12-12"])])),
            ("impossible day", answer([row(kind: "org.lifecycle.closure_requested", params: ["closes_on": "2026-02-30"])])),
            ("other template", answer([row(with: ["template": "exp.other"])])), ("kind", answer([row(kind: "Not a kind")])),
            ("outside link", answer([row(with: ["link_path": "https://other.example.invalid"])])),
            ("read before created", answer([row(read: "2026-12-20T11:59:59Z")])), ("extra field", answer([row(with: ["title": "text"])])),
            ("repeated notice", answer([row(), row()])), ("cursor without items", answer([], cursor: "n")),
            ("cursor", answer([row()], cursor: "a b")), ("mode", answer([row()], mode: "OTHER")), ("missing list", listless),
            ("too many", answer((100...120).map { row($0) })),
        ]
        for (name, json) in bad {
            XCTAssertThrowsError(try EnterpriseNoticeWire.page(json, unreadOnly: false), name) {
                XCTAssertEqual($0 as? EnterpriseAccessError, .unavailable, name)
            }
        }
    }

    func testAReadMarkAcceptsOnlyItsOwnNoticeAndOperation() throws {
        func receipt(_ notice: [String: Any], operation: String? = nil) -> [String: Any] {
            ["notice": notice, "operation_id": operation ?? id(90), "replayed": true, "data_mode": "PILOT"]
        }
        let read = "2026-12-20T13:00:00Z"
        let value = try EnterpriseNoticeWire.readReceipt(receipt(row(read: read)), noticeId: id(40), operationId: id(90))
        XCTAssertEqual(value.readAtMillis, EnterpriseValues.parseInstantMillis(read))
        for bad in [receipt(row()), receipt(row(41, read: read)), receipt(row(read: read), operation: id(91))] {
            XCTAssertThrowsError(try EnterpriseNoticeWire.readReceipt(bad, noticeId: id(40), operationId: id(90)))
        }
    }

    // MARK: - The board on the screen

    private func notice(_ number: Int, read: Bool = false) throws -> EnterpriseNotice {
        try XCTUnwrap(EnterpriseNotice(id: id(number), subject: .reimbursement(reversed: false), createdAtMillis: 1_000,
                                       readAtMillis: read ? 61_000 : nil))
    }

    private func page(_ items: [EnterpriseNotice], next: String? = nil) throws -> EnterpriseNoticePage {
        try XCTUnwrap(EnterpriseNoticePage(items: items, next: next))
    }

    private func opened(_ page: EnterpriseNoticePage, unreadOnly: Bool = false) throws -> EnterpriseNoticeBoard {
        var board = EnterpriseNoticeBoard()
        let request = try XCTUnwrap(board.open(online: true))
        board.settle(request, .success(page), nowMillis: 5)
        if unreadOnly {
            let filtered = try XCTUnwrap(board.refresh(unreadOnly: true))
            board.settle(filtered, .success(page), nowMillis: 6)
        }
        return board
    }

    func testANoticeIsReadOnlyAfterTheServerConfirmsAndARetryRepeatsTheOperation() throws {
        var board = try opened(page([notice(1), notice(2)]))
        let first = try XCTUnwrap(board.markRead(id(1)))
        XCTAssertNil(board.markRead(id(1)), "One question at a time")
        board.settle(first, .failure(EnterpriseAccessError.unavailable))
        XCTAssertEqual(board.list.page?.items.first?.isUnread, true, "An unanswered mark changes nothing")
        XCTAssertEqual(board.unconfirmed, id(1))
        XCTAssertEqual(board.list.error, .unavailable)
        let again = try XCTUnwrap(board.markRead(id(1)))
        XCTAssertEqual(again.operationId, first.operationId, "The retry repeats the same operation")
        board.settle(again, .success(try notice(1, read: true)))
        XCTAssertEqual(board.list.page?.items.map(\.isUnread), [false, true])
        XCTAssertNil(board.unconfirmed)
        XCTAssertNil(board.list.error)
        let other = try XCTUnwrap(board.markRead(id(2)))
        XCTAssertNotEqual(other.operationId, first.operationId)
        board.settle(other, .success(try notice(2, read: true)))
        XCTAssertNil(board.markRead(id(2)))
        XCTAssertNil(board.markRead(id(9)))
    }

    func testAConfirmedNoticeLeavesTheListOfNewOnes() throws {
        var board = try opened(page([notice(1)], next: "n1"), unreadOnly: true)
        let mark = try XCTUnwrap(board.markRead(id(1)))
        board.settle(mark, .success(try notice(1, read: true)))
        XCTAssertEqual(board.list.page?.items, [])
        XCTAssertNil(board.list.page?.next)
        XCTAssertTrue(board.list.filter)
    }

    func testAConfirmationOfOtherContentChangesNothing() throws {
        var board = try opened(page([notice(1)]))
        let mark = try XCTUnwrap(board.markRead(id(1)))
        let changed = try XCTUnwrap(EnterpriseNotice(id: id(1), subject: .other, createdAtMillis: 1_000, readAtMillis: 61_000))
        board.settle(mark, .success(changed))
        XCTAssertEqual(board.list.page?.items.first?.isUnread, true)
        XCTAssertEqual(board.unconfirmed, id(1))
    }

    func testADenialWithdrawsEveryNoticeAlsoFromAReadMark() throws {
        for refusal in [EnterpriseAccessError.accessDenied, .signInRequired, .stale] {
            for byMark in [false, true] {
                var board = try opened(page([notice(1)]))
                if byMark {
                    let mark = try XCTUnwrap(board.markRead(id(1)))
                    board.settle(mark, .failure(refusal))
                } else {
                    let request = try XCTUnwrap(board.refresh(unreadOnly: false))
                    board.settle(request, .failure(refusal), nowMillis: 9)
                }
                XCTAssertNil(board.list.page)
                XCTAssertNil(board.list.checkedAtMillis)
                XCTAssertEqual(board.list.error, refusal)
                XCTAssertNil(board.unconfirmed)
            }
        }
    }

    func testALateMarkOfOneCompanyNeverTouchesTheListOfAnother() throws {
        var board = try opened(page([notice(1)]))
        let late = try XCTUnwrap(board.markRead(id(1)))
        let next = try XCTUnwrap(board.open(online: true))
        board.settle(next, .success(try page([notice(1), notice(9)])), nowMillis: 8)
        board.settle(late, .success(try notice(1, read: true)))
        XCTAssertEqual(board.list.page?.items.map(\.isUnread), [true, true])
        board.withdraw()
        XCTAssertNil(board.list.page)
        XCTAssertFalse(board.list.isOpen)
    }
}
