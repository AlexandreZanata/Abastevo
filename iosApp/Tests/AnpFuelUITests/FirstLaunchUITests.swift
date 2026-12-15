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

    @MainActor
    private func walk(language: String, dark: Bool, textSize: String) throws {
        let tests = Bundle(for: Self.self)
        let path = try XCTUnwrap(tests.path(forResource: language, ofType: "lproj"), "The app catalog must be in the test bundle")
        copy = try XCTUnwrap(Bundle(path: path))
        prefix = "\(language)-\(dark ? "dark" : "light")"

        let app = XCUIApplication()
        app.launchArguments = [
            "-AppleLanguages", "(\(language))", "-AppleLocale", language.replacingOccurrences(of: "-", with: "_"),
            "-UIPreferredContentSizeCategoryName", textSize,
        ]
        app.launch()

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
        for key in ["android.contributors_entry_title", "android.premium_entry_title", "profile.network_settings"] {
            open(key, in: app)
        }
        tabButton("explore", in: app).tap()
        open("android.master_explore_open", in: app)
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
        let close = app.buttons[text("android.feed_close")].firstMatch
        XCTAssertTrue(close.waitForExistence(timeout: 10), title)
        capture(app, "8-\(key.split(separator: ".").last ?? "screen")")
        close.tap()
        XCTAssertTrue(close.waitForNonExistence(timeout: 10), title)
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
