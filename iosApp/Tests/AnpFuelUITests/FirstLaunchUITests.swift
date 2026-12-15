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
        try walk(language: "pt-BR", appearance: .light, textSize: "UICTContentSizeCategoryL")
    }

    @MainActor
    func testEveryTabOpensWithAccessibilityTextInDarkMode() throws {
        try walk(language: "en", appearance: .dark, textSize: "UICTContentSizeCategoryAccessibilityL")
    }

    @MainActor
    private func walk(language: String, appearance: XCUIDevice.Appearance, textSize: String) throws {
        let tests = Bundle(for: Self.self)
        let path = try XCTUnwrap(tests.path(forResource: language, ofType: "lproj"), "The app catalog must be in the test bundle")
        copy = try XCTUnwrap(Bundle(path: path))
        prefix = "\(language)-\(appearance == .dark ? "dark" : "light")"
        XCUIDevice.shared.appearance = appearance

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

        for (index, key) in ["explore", "community", "map", "profile"].enumerated() {
            let tab = app.buttons[text("android.nav_\(key)")].firstMatch
            XCTAssertTrue(tab.waitForExistence(timeout: 20), key)
            tab.tap()
            dismissSystemAlert()
            XCTAssertTrue(tab.waitForExistence(timeout: 10), key)
            capture(app, "\(index + 4)-\(key)")
            guard key != "map" else { continue }
            for part in ["b", "c"] {
                app.swipeUp()
                capture(app, "\(index + 4)-\(key)-\(part)")
            }
        }
        XCTAssertEqual(app.state, .runningForeground)
    }

    private func text(_ key: String) -> String {
        let value = copy?.localizedString(forKey: key, value: nil, table: nil) ?? key
        XCTAssertNotEqual(value, key, "Missing copy")
        return value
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
