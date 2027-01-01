import XCTest
@testable import AnpFuelCore

private let row: [SolitairePlace] = [.stock, .waste, .pile(0), .pile(1), .pile(2), .pile(3)]

/// The table. An extension, so that a run of this one class has both.
extension SolitaireGameTests {
    func testEveryColumnThatCanExistStaysInTheTrayAndShowsEveryOpenCard() {
        for closed in 0...6 {
            for open in 1...13 {
                let tops = SolitaireTable.tops(solitaireColumn(closed, open))
                let steps = zip(tops, tops.dropFirst()).map { $1 - $0 }
                XCTAssertEqual(tops.count, closed + open)
                XCTAssertEqual(tops[0], SolitaireTable.columnTop)
                XCTAssertLessThanOrEqual(tops[tops.count - 1] + SolitaireTable.cardHeight, SolitaireTable.trayTop + SolitaireTable.trayHeight - 4.9)
                XCTAssertTrue(steps.prefix(closed).allSatisfy { (3.99...10.01).contains($0) }, "\(closed) \(open) \(steps)")
                XCTAssertTrue(steps.dropFirst(closed).allSatisfy { (18...48.01).contains($0) }, "\(closed) \(open) \(steps)")
            }
        }
        XCTAssertTrue(SolitaireTable.tops(solitaireColumn(0, 0)).isEmpty)
    }

    func testTheApprovedPage() {
        XCTAssertEqual(SolitaireTable.tops(solitaireColumn(4, 3)), [283, 293, 303, 313, 323, 371, 419])
        XCTAssertEqual(row.map(SolitaireTable.left), [12, 68, 180, 236, 292, 348])
        XCTAssertEqual(SolitaireTable.left(.column(6)), 348)
        XCTAssertEqual(SolitaireTable.title + SolitaireTable.board, 634)
        let page = solitaire("8DQC6H5S9C4S9H7C3CKD;KHJH;3 0 4 2;180;/KC")
        XCTAssertEqual(row.map { SolitaireTable.edges(page, $0) }, [5, 1, 2, 0, 3, 1])
    }

    func testEveryOpenCardAnswersInItsOwnStrip() {
        for seed in UInt32(1)...6 {
            for (i, state) in randomSolitaire(seed: seed, length: 100).enumerated() where i % 10 == 0 {
                for (k, column) in state.columns.enumerated() {
                    let middle = SolitaireTable.left(.column(k)) + SolitaireTable.cardWidth / 2
                    let tops = SolitaireTable.tops(column).dropFirst(column.closed.count) + [SolitaireTable.trayTop + SolitaireTable.trayHeight]
                    for (index, (top, next)) in zip(tops, tops.dropFirst()).enumerated() {
                        for (x, y) in [(middle - 27, top + 0.5), (middle + 27, next - 0.5)] {
                            XCTAssertEqual(SolitaireTable.hit(state, x: x, y: y), SolitaireSpot(place: .column(k), index: index))
                        }
                    }
                }
            }
        }
    }

    func testTheOutsideIsNoPlace() {
        let state = solitaire(";;0 0 0 0;0;/KC")
        for (x, y) in [(150, 210), (206, 148), (206, 622), (-1, 300), (413, 300), (.nan, 300), (50, .nan), (.infinity, 300)] as [(Float, Float)] {
            XCTAssertNil(SolitaireTable.hit(state, x: x, y: y), "\(x) \(y)")
        }
    }
}
