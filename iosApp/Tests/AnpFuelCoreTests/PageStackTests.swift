import XCTest
@testable import AnpFuelCore

/// Pages lie over the tabs as on Android: back always shows the page that opened the one on the screen.
final class PageStackTests: XCTestCase {
    private enum Page: Equatable { case settings, account, garage, hub, signIn, premium }

    private var stack = PageStack<Page>()

    override func setUp() { stack = PageStack<Page>() }

    /// Opens a page and lets it reach the screen.
    @discardableResult
    private func show(_ page: Page) -> UUID {
        let id = UUID()
        stack.open(page)
        stack.appeared(id, at: stack.pages.last?.level ?? 0)
        return id
    }

    private var pages: [Page] { stack.pages.map(\.page) }

    func testAPageOpensOverTheOneThatAskedForIt() {
        show(.hub)
        show(.garage)
        show(.signIn)
        XCTAssertEqual(pages, [.hub, .garage, .signIn])
        XCTAssertEqual(stack.top, .signIn)
        XCTAssertEqual(stack.page(over: 0), .hub)
        XCTAssertEqual(stack.page(over: 1), .garage)
        XCTAssertEqual(stack.page(over: 2), .signIn)
        XCTAssertNil(stack.page(over: 3))
    }

    func testClosingTheTopReturnsToThePageBelow() {
        show(.hub)
        show(.signIn)
        stack.closeTop()
        XCTAssertEqual(stack.top, .hub)
        stack.closeTop()
        XCTAssertNil(stack.top)
        stack.closeTop()
        XCTAssertNil(stack.top)
    }

    func testClosingAPageTakesTheOnesOverIt() {
        show(.settings)
        show(.account)
        show(.premium)
        stack.close(from: 2)
        XCTAssertEqual(pages, [.settings])
        show(.garage)
        XCTAssertEqual(stack.page(over: 1), .garage)
    }

    func testTheSamePageOpensOnceForADoubleTapButAgainOverAnother() {
        show(.hub)
        stack.open(.hub)
        XCTAssertEqual(pages, [.hub])
        show(.garage)
        show(.hub)
        XCTAssertEqual(pages, [.hub, .garage, .hub])
    }

    /// Two pages asked for in one step: the last one wins, as when there was a single page.
    func testAPageThatNeverReachedTheScreenIsReplaced() {
        stack.open(.settings)
        stack.open(.account)
        XCTAssertEqual(pages, [.account])
        XCTAssertEqual(stack.page(over: 0), .account)
    }

    /// A station, or a page of a screen's own, is not in the list but still covers what lies under it.
    func testAPageOpensOverAScreensOwnPage() {
        let station = UUID()
        stack.appeared(station, at: 1)
        show(.signIn)
        XCTAssertNil(stack.page(over: 0), "The tabs already show the station")
        XCTAssertEqual(stack.page(over: 1), .signIn)
        stack.closeTop()
        stack.disappeared(station)
        show(.settings)
        XCTAssertEqual(stack.page(over: 0), .settings)
    }

    /// The system may or may not say that a covered page left the screen. Both must open the next one in the right place.
    func testACoveredPageMayLeaveTheScreenAndReturn() {
        let hub = show(.hub)
        let garage = show(.garage)
        stack.disappeared(hub)
        show(.signIn)
        XCTAssertEqual(stack.page(over: 2), .signIn)
        stack.disappeared(garage)
        stack.closeTop()
        stack.appeared(garage, at: 2)
        show(.premium)
        XCTAssertEqual(stack.page(over: 2), .premium)
        XCTAssertEqual(pages, [.hub, .garage, .premium])
    }

    func testALateGoodbyeOfTheOldPageDoesNotHideTheNewOne() {
        let old = UUID()
        stack.appeared(old, at: 1)
        stack.appeared(UUID(), at: 1)
        stack.disappeared(old)
        show(.signIn)
        XCTAssertEqual(stack.page(over: 1), .signIn)
    }

    /// A screen's own page that closes itself and asks for sign-in in the same step.
    func testAWaitingPageTakesThePlaceOfTheOneThatLeft() {
        show(.garage)
        stack.appeared(UUID(), at: 2)
        stack.open(.signIn)
        XCTAssertEqual(stack.page(over: 2), .signIn)
        stack.left(level: 2)
        XCTAssertNil(stack.page(over: 2))
        XCTAssertEqual(stack.page(over: 1), .signIn)
        XCTAssertEqual(pages, [.garage, .signIn])
    }

    func testAScreensOwnPageTakesThePagesOverIt() {
        show(.garage)
        stack.appeared(UUID(), at: 2)
        show(.premium)
        stack.left(level: 2)
        XCTAssertEqual(pages, [.garage])
        show(.signIn)
        XCTAssertEqual(stack.page(over: 1), .signIn)
    }

    func testATabClosesEveryPageButNotTheStationUnderThem() {
        stack.appeared(UUID(), at: 1)
        show(.signIn)
        show(.settings)
        stack.closeAll()
        XCTAssertTrue(stack.pages.isEmpty)
        show(.signIn)
        XCTAssertEqual(stack.page(over: 1), .signIn)
    }

    /// Three covers cannot leave one by one in the same step. Only the page under the lowest one lets go.
    func testOnlyTheLowestPageIsToldToCloseWhenSeveralLeave() {
        show(.settings)
        show(.account)
        show(.premium)
        stack.closeAll()
        XCTAssertTrue(stack.stayed(level: 0))
        XCTAssertFalse(stack.stayed(level: 1))
        XCTAssertFalse(stack.stayed(level: 2))
        show(.settings)
        show(.account)
        stack.closeTop()
        XCTAssertTrue(stack.stayed(level: 1))
        stack.appeared(UUID(), at: 2)
        show(.premium)
        stack.left(level: 2)
        XCTAssertTrue(stack.stayed(level: 1))
        XCTAssertFalse(stack.stayed(level: 2), "The page of the screen itself already left")
    }

    func testAGuestWhoSignsInKeepsTheWork() {
        XCTAssertTrue(AccountChange.keepsWork(from: nil, to: "a"))
        XCTAssertTrue(AccountChange.keepsWork(from: "a", to: "a"))
        XCTAssertTrue(AccountChange.keepsWork(from: nil, to: nil))
        XCTAssertFalse(AccountChange.keepsWork(from: "a", to: "b"), "One account never sees what another one typed")
        XCTAssertFalse(AccountChange.keepsWork(from: "a", to: nil))
    }
}
