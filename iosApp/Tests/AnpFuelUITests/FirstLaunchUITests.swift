import XCTest

/// Opens the real app and walks the first-run journey and the four tabs. It needs no network or account.
/// Every stop leaves a screenshot in the result bundle for visual review.
final class FirstLaunchUITests: XCTestCase {
    private var copy: Bundle?
    private var prefix = ""

    override func setUp() {
        super.setUp()
        continueAfterFailure = false
    }

    @MainActor
    func testFirstRunReachesEveryTabInPortuguese() throws {
        try walk(language: "pt-BR", dark: false, textSize: "UICTContentSizeCategoryL")
    }

    @MainActor
    func testEveryTabOpensWithAccessibilityTextInTheDarkTheme() throws {
        try walk(language: "en", dark: true, textSize: "UICTContentSizeCategoryAccessibilityL")
    }

    /// Every main screen with an invented survey, stations and prices, to compare with the Android captures.
    @MainActor
    func testMainScreensWithPricesForVisualReview() throws {
        // One unreachable page fails the test but still lets the others be captured.
        continueAfterFailure = true
        let app = try launch(language: "pt-BR", prefix: "dados", textSize: "UICTContentSizeCategoryL", extra: ["-AbastevoInterfaceTestData"])
        let savings = app.buttons[text("android.home_savings_action")]
        XCTAssertTrue(savings.waitForExistence(timeout: 30), "Terms and setup are already done with the invented data")
        dismissSystemAlert()
        captureWithScroll(app, "explore", parts: 3)
        visit("android.nav_stations", name: "stations", in: app) {
            let station = app.buttons.matching(NSPredicate(format: "label CONTAINS[c] %@", "POSTO EXEMPLO CENTRO")).firstMatch
            reach(station, in: app)
            station.tap()
            let heading = app.staticTexts["POSTO EXEMPLO CENTRO"].firstMatch
            XCTAssertTrue(heading.waitForExistence(timeout: 20))
            captureWithScroll(app, "station", parts: 3)
            back(in: app)
        }
        visit("android.nav_history", name: "history", in: app)
        visit("android.nav_vehicles", name: "vehicles", in: app) {
            let records = app.buttons[text("android.ledger_entries_title")].firstMatch
            reach(records, in: app)
            records.tap()
            XCTAssertTrue(app.buttons[text("android.monthly_open")].waitForExistence(timeout: 10))
            capture(app, "vehicle-records")
            app.navigationBars.buttons.element(boundBy: 0).tap()
        }
        visit("android.nav_settings", name: "settings", in: app, parts: 3)
        visit("android.nav_location", name: "city", in: app) {
            let state = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Mato Grosso,")).firstMatch
            if state.waitForExistence(timeout: 5), state.isHittable {
                state.tap()
                capture(app, "city-municipalities")
                back(in: app)
            }
        }
        let weekChip = text("android.a11y_survey_week_chip_latest").components(separatedBy: "%").first ?? ""
        let week = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", weekChip)).firstMatch
        if week.waitForExistence(timeout: 5) {
            week.tap()
            XCTAssertTrue(app.buttons[text("android.week_picker_latest")].waitForExistence(timeout: 10))
            capture(app, "weeks")
            app.swipeUp()
            capture(app, "weeks-b")
            app.swipeDown()
            app.swipeDown()
        }
        tabButton("community", in: app).tap()
        captureWithScroll(app, "community", parts: 2)
        app.swipeDown()
        app.swipeDown()
        visit("android.community_action_contribute", name: "capture", in: app)
        visit("android.forum_card_title", name: "forum", in: app) {
            let post = app.buttons.matching(NSPredicate(format: "label CONTAINS[c] %@", "Cinco hábitos")).firstMatch
            XCTAssertTrue(post.waitForExistence(timeout: 20))
            post.tap()
            XCTAssertTrue(app.buttons[text("android.forum_like")].firstMatch.waitForExistence(timeout: 20))
            captureWithScroll(app, "forum-post", parts: 3)
            app.navigationBars.buttons.element(boundBy: 0).tap()
        }
        tabButton("map", in: app).tap()
        dismissSystemAlert()
        capture(app, "map")
        let filters = app.buttons[text("android.map_filters")].firstMatch
        if filters.waitForExistence(timeout: 5) {
            filters.tap()
            capture(app, "map-filters")
            app.swipeDown(velocity: .fast)
        }
        tabButton("profile", in: app).tap()
        captureWithScroll(app, "profile", parts: 3)
        app.swipeDown()
        app.swipeDown()
        app.swipeDown()
        visit("android.driver_hub_title", name: "driver", in: app, parts: 2) {
            let shift = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", text("android.driver_hub_open_work"))).firstMatch
            reach(shift, in: app)
            shift.tap()
            capture(app, "driver-shift")
            app.navigationBars.buttons.element(boundBy: 0).tap()
        }
        visit("android.premium_entry_title", name: "premium", in: app)
        visit("android.profile_tool_help_title", name: "help", in: app)
        XCTAssertEqual(app.state, .runningForeground)
    }

    @MainActor
    private func launch(language: String, prefix: String, textSize: String, extra: [String] = []) throws -> XCUIApplication {
        let tests = Bundle(for: Self.self)
        let path = try XCTUnwrap(tests.path(forResource: language, ofType: "lproj"), "The app catalog must be in the test bundle")
        copy = try XCTUnwrap(Bundle(path: path))
        self.prefix = prefix
        let app = XCUIApplication()
        app.launchArguments = [
            "-AppleLanguages", "(\(language))", "-AppleLocale", language.replacingOccurrences(of: "-", with: "_"),
            "-UIPreferredContentSizeCategoryName", textSize,
        ] + extra
        app.launch()
        return app
    }

    @MainActor
    private func walk(language: String, dark: Bool, textSize: String) throws {
        let app = try launch(language: language, prefix: "\(language)-\(dark ? "dark" : "light")", textSize: textSize)

        let prices = app.buttons[text("android.onboarding_view_prices")]
        let consent = app.switches[text("android.terms_gate_check")]
        if consent.waitForExistence(timeout: 20) {
            capture(app, "1-terms")
            let accept = app.buttons[text("android.terms_gate_accept")]
            reach(accept, in: app)
            XCTAssertFalse(accept.isEnabled, "Terms can never be accepted without the tick")
            reach(consent, in: app)
            consent.coordinate(withNormalizedOffset: CGVector(dx: 0.93, dy: 0.5)).tap()
            reach(accept, in: app)
            XCTAssertTrue(accept.isEnabled)
            accept.tap()
        }
        XCTAssertTrue(prices.waitForExistence(timeout: 20))
        capture(app, "2-introduction")
        reach(prices, in: app)
        prices.tap()
        let skip = app.buttons[text("android.onboarding_action_skip")]
        XCTAssertTrue(skip.waitForExistence(timeout: 20))
        capture(app, "3-first-survey")
        reach(skip, in: app)
        skip.tap()

        let profile = app.buttons[text("android.nav_profile")].firstMatch
        XCTAssertTrue(profile.waitForExistence(timeout: 20))
        let start = app.buttons[text("android.nav_explore")].firstMatch
        XCTAssertTrue(start.exists, "Skipping the survey must open the four tabs")
        openProfile(in: app)
        let theme = app.switches[text("android.profile_dark_theme_title")]
        reach(theme, in: app)
        if (theme.value as? String == "1") != dark {
            theme.coordinate(withNormalizedOffset: CGVector(dx: 0.93, dy: 0.5)).tap()
        }
        XCTAssertEqual(theme.value as? String, dark ? "1" : "0")

        for (index, key) in ["explore", "community", "map", "profile"].enumerated() {
            let tab = tabButton(key, in: app)
            XCTAssertTrue(tab.waitForExistence(timeout: 20), key)
            tab.tap()
            dismissSystemAlert()
            XCTAssertTrue(tabButton(key, in: app).isSelected, key)
            capture(app, "\(index + 4)-\(key)")
            guard key != "map" else { continue }
            for part in ["b", "c"] {
                app.swipeUp()
                capture(app, "\(index + 4)-\(key)-\(part)")
            }
        }
        for key in ["android.contributors_entry_title", "android.premium_entry_title", "android.profile_tool_settings_title"] {
            open(key, in: app)
        }
        tabButton("explore", in: app).tap()
        open("android.nav_stations", in: app)
        XCTAssertEqual(app.state, .runningForeground)
    }

    private func text(_ key: String) -> String {
        let value = copy?.localizedString(forKey: key, value: nil, table: nil) ?? key
        XCTAssertNotEqual(value, key, "Missing copy")
        return value
    }

    /// The header has a Profile button and Explore has a Community segment; the tab bar is the lowest match.
    @MainActor
    private func tabButton(_ key: String, in app: XCUIApplication) -> XCUIElement {
        let matches = app.buttons.matching(identifier: text("android.nav_\(key)"))
        return matches.allElementsBoundByIndex.max { $0.frame.midY < $1.frame.midY } ?? matches.firstMatch
    }

    @MainActor
    private func openProfile(in app: XCUIApplication) {
        let tab = tabButton("profile", in: app)
        XCTAssertTrue(tab.waitForExistence(timeout: 10))
        tab.tap()
    }

    /// Opens a destination whose button starts with this copy, records it and returns.
    @MainActor
    private func open(_ key: String, in app: XCUIApplication) {
        let title = text(key)
        let button = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", title)).firstMatch
        reach(button, in: app)
        button.tap()
        let close = app.buttons[text("android.action_back")].firstMatch
        XCTAssertTrue(close.waitForExistence(timeout: 10), title)
        capture(app, "8-\(key.split(separator: ".").last ?? "screen")")
        close.tap()
        XCTAssertTrue(close.waitForNonExistence(timeout: 10), title)
    }

    /// Opens a page, records it from the top, runs the extra steps and returns.
    @MainActor
    private func visit(_ key: String, name: String, in app: XCUIApplication, parts: Int = 1, then steps: () -> Void = {}) {
        let title = text(key)
        let button = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", title)).firstMatch
        reach(button, in: app)
        button.tap()
        XCTAssertTrue(app.buttons[text("android.action_back")].firstMatch.waitForExistence(timeout: 10), title)
        captureWithScroll(app, name, parts: parts)
        steps()
        back(in: app)
    }

    @MainActor
    private func back(in app: XCUIApplication) {
        let buttons = app.buttons.matching(identifier: text("android.action_back"))
        let hittable = buttons.allElementsBoundByIndex.last { $0.isHittable }
        (hittable ?? buttons.firstMatch).tap()
        _ = app.wait(for: .runningForeground, timeout: 2)
    }

    @MainActor
    private func captureWithScroll(_ app: XCUIApplication, _ name: String, parts: Int) {
        capture(app, name)
        guard parts > 1 else { return }
        for part in 2...parts {
            app.swipeUp()
            capture(app, "\(name)-\(part)")
        }
    }

    @MainActor
    private func reach(_ element: XCUIElement, in app: XCUIApplication) {
        for _ in 0..<12 where !(element.exists && element.isHittable) { app.swipeUp() }
        for _ in 0..<12 where !(element.exists && element.isHittable) { app.swipeDown() }
        XCTAssertTrue(element.isHittable, element.debugDescription)
    }

    /// A permission prompt belongs to the system; the app must keep working when it is declined.
    @MainActor
    private func dismissSystemAlert() {
        let alert = XCUIApplication(bundleIdentifier: "com.apple.springboard").alerts.firstMatch
        guard alert.waitForExistence(timeout: 2) else { return }
        alert.buttons.element(boundBy: alert.buttons.count - 1).tap()
    }

    @MainActor
    private func capture(_ app: XCUIApplication, _ name: String) {
        let image = XCTAttachment(screenshot: app.screenshot())
        image.name = "\(prefix)-\(name)"
        image.lifetime = .keepAlways
        add(image)
    }
}
