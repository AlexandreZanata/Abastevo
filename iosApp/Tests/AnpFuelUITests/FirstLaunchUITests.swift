import UIKit
import XCTest

/// Opens the real app and walks the first-run journey and the four tabs. It needs no network or account.
/// Every stop leaves a screenshot in the result bundle for visual review.
final class FirstLaunchUITests: XCTestCase {
    private var copy: Bundle?
    private var prefix = ""
    private let hub = "android.enterprise_invitation_entry"
    private let vehicle = "Caminhão exemplo"
    private let trip = ["android.enterprise_invitation_entry", "android.enterprise_trips_open", "android.enterprise_trips_open_trip"]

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

    /// Refusal must be available before sign-in in every Android language.
    @MainActor
    func testEveryLanguageCanDeclineAndReviewWithoutAccepting() throws {
        for language in ["pt-BR", "en", "es", "fr", "de", "ja", "ru", "zh-Hans"] {
            let app = try launch(language: language, prefix: "consent-\(language)", textSize: "UICTContentSizeCategoryL",
                                 extra: ["-AbastevoInterfaceTestFirstRun"])
            let title = app.staticTexts[text("android.terms_gate_title")].firstMatch
            XCTAssertTrue(title.waitForExistence(timeout: 25), language)
            let accept = app.buttons[text("android.terms_gate_accept")].firstMatch
            let decline = app.buttons[text("terms.decline")].firstMatch
            capture(app, "initial")
            reach(decline, in: app)
            XCTAssertFalse(accept.isEnabled, language)
            decline.tap()
            let review = app.buttons[text("terms.review_again")].firstMatch
            XCTAssertTrue(review.waitForExistence(timeout: 10), language)
            XCTAssertFalse(accept.exists, language)
            XCTAssertFalse(app.buttons[text("android.onboarding_view_prices")].firstMatch.exists, language)
            reach(review, in: app)
            review.tap()
            XCTAssertTrue(accept.waitForExistence(timeout: 10), language)
            XCTAssertFalse(accept.isEnabled, language)
            app.terminate()
        }
    }

    /// Candidate listing images, made from the real application with a synthetic survey.
    @MainActor
    func testStoreDeviceScreens() throws {
        let app = try launch(language: "pt-BR", prefix: "store", textSize: "UICTContentSizeCategoryL",
                             extra: ["-AbastevoInterfaceTestData"])
        let savings = app.buttons[text("android.detour_stations")].firstMatch
        XCTAssertTrue(savings.waitForExistence(timeout: 30))
        dismissSystemAlert()
        let vehicle = app.buttons[text("android.vehicle_edit")].firstMatch
        XCTAssertTrue(vehicle.waitForExistence(timeout: 15))
        if app.frame.width >= 760 {
            XCTAssertLessThanOrEqual(vehicle.frame.maxX, savings.frame.minX)
        } else {
            XCTAssertLessThanOrEqual(vehicle.frame.maxY, savings.frame.minY)
        }
        listingImage("01-explore")
        reach(savings, in: app)
        savings.tap()
        let station = app.buttons.matching(NSPredicate(format: "label CONTAINS[c] %@", "POSTO EXEMPLO CENTRO")).firstMatch
        XCTAssertTrue(station.waitForExistence(timeout: 15))
        reach(station, in: app)
        listingImage("02-stations")
        expectBlackBar("stations", in: app)
        station.tap()
        let title = app.staticTexts["POSTO EXEMPLO CENTRO"].firstMatch
        XCTAssertTrue(title.waitForExistence(timeout: 20))
        capture(app, "station-offline")
        expectBlackBar("station-offline", in: app)
        expectLitTab("explore", on: "station-offline", in: app)
        // This page is pushed over the station, so its bar holds the system's back button.
        open("android.quality_entry", showing: "android.quality_reports_entry", name: "quality", in: app)
        capture(app, "quality")
        expectBlackBar("quality", in: app)
        expectLitTab(nil, on: "quality", in: app)
        app.navigationBars.buttons.element(boundBy: 0).tap()
        XCTAssertTrue(title.waitForExistence(timeout: 10))
        expectLitTab("explore", on: "station-offline after quality", in: app)
        back(in: app)
        XCTAssertTrue(station.waitForExistence(timeout: 10))
        back(in: app)
        visit("android.nav_history", name: "chart", in: app) {
            listingImage("03-history")
            expectBlackBar("history", in: app)
        }
        if app.frame.width >= 760 {
            defer { XCUIDevice.shared.orientation = .portrait }
            XCUIDevice.shared.orientation = .landscapeLeft
            XCTAssertGreaterThan(app.frame.width, app.frame.height)
            reach(vehicle, in: app)
            reach(savings, in: app)
            XCTAssertTrue(vehicle.isHittable)
            XCTAssertLessThanOrEqual(vehicle.frame.maxX, savings.frame.minX)
            let week = app.buttons["explore.surveyWeek"].firstMatch
            let simulator = app.buttons[text("android.detour_short")].firstMatch
            for control in [week, vehicle, savings, simulator] {
                XCTAssertTrue(control.isHittable)
                XCTAssertGreaterThanOrEqual(control.frame.minX, app.frame.minX)
                XCTAssertLessThanOrEqual(control.frame.maxX, app.frame.maxX)
            }
            XCTAssertFalse(savings.frame.intersects(simulator.frame))
            // XCUIApplication crops to the pre-rotation window on this iPad simulator.
            // Use the complete physical display, as for the portrait originals.
            listingImage("landscape")
        }
        XCTAssertEqual(app.state, .runningForeground)
    }

    /// Check actual touch frames when both actions switch from a row to a stack.
    @MainActor
    func testSavingsWithAccessibilityType() throws {
        let app = try launch(language: "pt-BR", prefix: "acessibilidade", textSize: "UICTContentSizeCategoryAccessibilityL",
                             extra: ["-AbastevoInterfaceTestData"])
        let stations = app.buttons[text("android.detour_stations")].firstMatch
        let simulate = app.buttons[text("android.detour_short")].firstMatch
        XCTAssertTrue(stations.waitForExistence(timeout: 30))
        dismissSystemAlert()
        reach(stations, in: app)
        XCTAssertTrue(simulate.waitForExistence(timeout: 10))
        let week = app.buttons["explore.surveyWeek"].firstMatch
        XCTAssertTrue(week.waitForExistence(timeout: 5))
        XCTAssertTrue(week.isHittable)
        XCTAssertFalse(week.label.isEmpty)
        for element in [stations, simulate, week] {
            let frame = element.frame
            XCTAssertGreaterThanOrEqual(frame.height, 44)
            XCTAssertGreaterThanOrEqual(frame.minX, app.frame.minX)
            XCTAssertLessThanOrEqual(frame.maxX, app.frame.maxX)
        }
        XCTAssertFalse(stations.frame.intersects(simulate.frame))
        reach(simulate, in: app)
        capture(app, "economia")
        simulate.tap()
        let close = app.buttons["detour.close"].firstMatch
        XCTAssertTrue(close.waitForExistence(timeout: 15))
        let near = app.textFields["detour.near"].firstMatch
        // Form instantiates rows as they scroll into view at large Dynamic Type sizes.
        scroll(to: near, in: app, tries: 4) { app.swipeUp(velocity: .slow) }
        XCTAssertTrue(near.waitForExistence(timeout: 10))
        XCTAssertTrue(near.isHittable)
        capture(app, "preco")
        let initial = near.value as? String
        XCTAssertNotNil(initial)
        // A tap on a list that still glides only stops it, and the field gets no focus.
        _ = settledFrame(of: near, in: app)
        near.tap()
        near.typeText("1")
        XCTAssertNotEqual(near.value as? String, initial)
        close.tap()
        XCTAssertTrue(stations.waitForExistence(timeout: 10))
        XCTAssertTrue(close.waitForNonExistence(timeout: 10))
        reach(simulate, in: app)
        let area = settledFrame(of: simulate, in: app)
        XCTAssertTrue(simulate.isHittable)
        XCTAssertGreaterThanOrEqual(area.width, 100)
        XCTAssertGreaterThanOrEqual(area.height, 48)
        // Far enough from the corner and outside the text: the whole outlined action is interactive.
        simulate.coordinate(withNormalizedOffset: CGVector(dx: 0.08, dy: 0.5)).tap()
        XCTAssertTrue(close.waitForExistence(timeout: 15))
        capture(app, "toque-lateral")
        close.tap()
        XCTAssertTrue(close.waitForNonExistence(timeout: 10))
    }

    @MainActor
    private func listingImage(_ name: String) {
        let attachment = XCTAttachment(data: XCUIScreen.main.screenshot().pngRepresentation, uniformTypeIdentifier: "public.png")
        attachment.name = "\(prefix)-\(name).png"
        attachment.lifetime = .keepAlways
        add(attachment)
    }

    @MainActor
    func testDriverCostAndReminderOptIn() throws {
        let app = try launch(language: "pt-BR", prefix: "motorista", textSize: "UICTContentSizeCategoryL",
                             extra: ["-AbastevoInterfaceTestData"])
        let open = app.buttons[text("android.detour_short")].firstMatch
        XCTAssertTrue(open.waitForExistence(timeout: 30))
        dismissSystemAlert()
        reach(open, in: app)
        open.tap()
        XCTAssertTrue(app.textFields["detour.near"].waitForExistence(timeout: 10))
        let efficiency = app.textFields["detour.efficiency"]
        reach(efficiency, in: app)
        efficiency.tap()
        efficiency.typeText("10")
        let distance = app.textFields["detour.distance"]
        reach(distance, in: app)
        distance.tap()
        distance.typeText("8")
        // The synthetic regular gasoline week has a 6.32 mean and a 6.19 low.
        // 50 L saves 6.50. The additional 0.8 L costs 4.95.
        let result = app.descendants(matching: .any).matching(identifier: "detour.result").firstMatch
        XCTAssertTrue(result.waitForExistence(timeout: 10))
        reach(result, in: app)
        XCTAssertTrue(result.label.contains("1,55"), result.label)
        capture(app, "detour-net")
        app.buttons["detour.close"].tap()
        XCTAssertTrue(open.waitForExistence(timeout: 10))
        page("driver-inbox", tab: "explore", ["android.notifications_screen_title"], in: app)
        checkPriceRadarForAGuest(in: app)
        let reminders = app.buttons[text("android.reminder_title")].firstMatch
        reach(reminders, in: app)
        reminders.tap()
        let monthly = app.switches["reminders.monthly"].firstMatch
        XCTAssertTrue(monthly.waitForExistence(timeout: 10))
        XCTAssertEqual(monthly.value as? String, "0")
        let compare = app.switches["reminders.compare"].firstMatch
        XCTAssertEqual(compare.value as? String, "0")
        // A native Form switch can report the entire labeled row as its frame.
        let switchPoint = CGVector(dx: 0.93, dy: 0.5)
        compare.coordinate(withNormalizedOffset: switchPoint).tap()
        XCTAssertEqual(compare.value as? String, "1")
        let ethanol = app.textFields[text("android.reminder_ethanol")].firstMatch
        let gasoline = app.textFields[text("android.reminder_gasoline")].firstMatch
        XCTAssertTrue(ethanol.waitForExistence(timeout: 10))
        XCTAssertTrue(gasoline.waitForExistence(timeout: 10))
        let save = app.buttons[text("android.reminder_save")].firstMatch
        XCTAssertTrue(save.waitForExistence(timeout: 10))
        XCTAssertFalse(save.isEnabled)
        capture(app, "reminders-no-consent")
        compare.coordinate(withNormalizedOffset: switchPoint).tap()
        XCTAssertEqual(compare.value as? String, "0")
        XCTAssertTrue(ethanol.waitForNonExistence(timeout: 10))
        XCTAssertTrue(gasoline.waitForNonExistence(timeout: 10))
        XCTAssertTrue(save.isEnabled)
        save.tap()
        XCTAssertTrue(monthly.waitForNonExistence(timeout: 10))
        XCTAssertTrue(reminders.waitForExistence(timeout: 10))
        XCTAssertFalse(XCUIApplication(bundleIdentifier: "com.apple.springboard").alerts.firstMatch.exists)
    }

    /// The survey of a city and a fuel is free to read. Only saving a radar needs Premium.
    @MainActor
    private func checkPriceRadarForAGuest(in app: XCUIApplication) {
        let create = app.buttons["radar-create"].firstMatch
        reach(create, in: app)
        create.tap()
        func survey(_ part: String) -> XCUIElement {
            app.staticTexts.matching(NSPredicate(format: "identifier == %@ AND label CONTAINS %@", "radar-coverage", part)).firstMatch
        }
        XCTAssertTrue(survey("6,19").waitForExistence(timeout: 10), "The lowest price of the invented survey")
        let premium = app.buttons["radar-open-premium"].firstMatch
        XCTAssertTrue(premium.exists)
        XCTAssertFalse(app.buttons[text("android.radar_save")].firstMatch.exists)
        capture(app, "radar-editor")
        // A trip to Premium keeps what was typed.
        let price = app.textFields["radar-price"].firstMatch
        reach(price, in: app)
        price.tap()
        price.typeText("5,99")
        reach(premium, in: app)
        premium.tap()
        XCTAssertTrue(price.waitForNonExistence(timeout: 10))
        // The page underneath may still offer its own way back, so the last one that can be touched counts.
        let backs = app.buttons.matching(NSPredicate(format: "label == %@", text("android.action_back")))
        XCTAssertTrue(backs.firstMatch.waitForExistence(timeout: 10))
        backs.allElementsBoundByIndex.last { $0.isHittable }?.tap()
        XCTAssertTrue(price.waitForExistence(timeout: 10))
        XCTAssertEqual(price.value as? String, "5,99")
        let city = app.buttons["radar-city"].firstMatch
        reach(city, in: app)
        city.tap()
        let search = app.textFields["trip-city-search"].firstMatch
        XCTAssertTrue(search.waitForExistence(timeout: 10))
        search.tap()
        search.typeText("modelo")
        let found = app.buttons["Cidade Modelo - MT"].firstMatch
        XCTAssertTrue(found.waitForExistence(timeout: 10))
        found.tap()
        XCTAssertTrue(survey("Cidade Modelo").waitForExistence(timeout: 10), "The survey has no price in this city")
        let cancel = app.buttons[text("android.action_cancel")].firstMatch
        reach(cancel, in: app)
        cancel.tap()
        XCTAssertTrue(premium.waitForNonExistence(timeout: 10))
    }

    @MainActor
    func testDriveControlsAndLiveManeuvers() throws {
        let app = try launch(language: "pt-BR", prefix: "guiar", textSize: "UICTContentSizeCategoryL",
                             extra: ["-AbastevoInterfaceTestData", "-AbastevoDriveControls"])
        let stop = app.buttons["guidance.stop"].firstMatch
        XCTAssertTrue(stop.waitForExistence(timeout: 30))
        dismissSystemAlert()
        XCTAssertTrue(app.staticTexts["guidance.next"].firstMatch.waitForExistence(timeout: 8))
        XCTAssertTrue(app.staticTexts["guidance.estimate"].firstMatch.label.contains("4 min"))
        let controls = ["out", "in", "orientation", "overview", "center", "voice", "steps", "stop"]
            .map { app.buttons["guidance." + $0].firstMatch }
        var frames: [CGRect] = []
        for control in controls {
            XCTAssertTrue(control.waitForExistence(timeout: 6))
            XCTAssertTrue(control.isHittable, control.identifier)
            XCTAssertFalse(control.label.isEmpty)
            let frame = control.frame
            XCTAssertGreaterThanOrEqual(frame.width, 44)
            XCTAssertGreaterThanOrEqual(frame.height, 44)
            XCTAssertGreaterThanOrEqual(frame.minX, app.frame.minX)
            XCTAssertLessThanOrEqual(frame.maxX, app.frame.maxX)
            XCTAssertTrue(frames.allSatisfy { !$0.intersects(frame.insetBy(dx: 1, dy: 1)) })
            frames.append(frame)
        }
        capture(app, "acompanhamento")
        let orientation = app.buttons["guidance.orientation"].firstMatch
        let center = app.buttons["guidance.center"].firstMatch
        XCTAssertEqual(center.value as? String, text("map.active.follow"))
        app.buttons["guidance.out"].firstMatch.tap()
        app.buttons["guidance.in"].firstMatch.tap()
        orientation.tap()
        XCTAssertEqual(orientation.value as? String, text("map.active.course"))
        capture(app, "sentido")
        app.buttons["guidance.overview"].firstMatch.tap()
        XCTAssertEqual(center.value as? String, text("map.active.browse"))
        capture(app, "inteira")
        center.tap()
        XCTAssertEqual(center.value as? String, text("map.active.follow"))
        let voice = app.buttons["guidance.voice"].firstMatch
        XCTAssertEqual(voice.label, text("android.map_guidance_mute"))
        voice.tap()
        XCTAssertEqual(voice.label, text("android.map_guidance_unmute"))
        app.buttons["guidance.steps"].firstMatch.tap()
        let close = app.buttons["guidance.closeSteps"].firstMatch
        XCTAssertTrue(close.waitForExistence(timeout: 10))
        for index in 0...1 {
            let step = app.descendants(matching: .any)["guidance.step.\(index)"].firstMatch
            XCTAssertTrue(step.waitForExistence(timeout: 5))
            XCTAssertTrue(step.label.contains(index == 0 ? "Rua Exemplo" : "Chegue ao destino"))
        }
        capture(app, "manobras")
        close.tap()
        XCTAssertTrue(close.waitForNonExistence(timeout: 10))
        XCTAssertEqual(voice.label, text("android.map_guidance_unmute"))
        voice.tap()
        XCTAssertEqual(voice.label, text("android.map_guidance_mute"))
        stopDrive(in: app)
        XCTAssertFalse(center.exists)
        try reviewPlannedRoute()
    }

    @MainActor
    private func reviewPlannedRoute() throws {
        let app = try launchPlannedRoute(prefix: "guiar")
        let edit = app.buttons["map.route.edit"].firstMatch
        XCTAssertEqual(edit.label, text("android.map_route_edit"))
        XCTAssertTrue(app.buttons["map.route.start"].firstMatch.exists)
        XCTAssertFalse(app.buttons["guidance.stop"].firstMatch.exists)
        capture(app, "previa")
        // The turns open over the route and leave it as it was.
        app.buttons["map.route.steps"].firstMatch.tap()
        let close = app.buttons["guidance.closeSteps"].firstMatch
        XCTAssertTrue(close.waitForExistence(timeout: 10))
        capture(app, "previa-manobras")
        close.tap()
        XCTAssertTrue(close.waitForNonExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["Destino exemplo"].firstMatch.exists)
        edit.tap()
        XCTAssertTrue(app.buttons["map.route.slot.origin"].firstMatch.waitForExistence(timeout: 10))
        captureWithScroll(app, "editor", parts: 3)
        XCTAssertFalse(XCUIApplication(bundleIdentifier: "com.apple.springboard").alerts.firstMatch.exists)
    }

    @MainActor
    func testDriveSignalLossWithAccessibilityText() throws {
        let app = try launch(language: "pt-BR", prefix: "guiar", textSize: "UICTContentSizeCategoryAccessibilityL",
                             extra: ["-AbastevoInterfaceTestData", "-AbastevoDriveControls", "-AbastevoDriveSignalLoss"])
        let stop = app.buttons["guidance.stop"].firstMatch
        XCTAssertTrue(stop.waitForExistence(timeout: 30))
        dismissSystemAlert()
        XCTAssertTrue(app.staticTexts[text("android.map23_gps_lost")].firstMatch.waitForExistence(timeout: 10))
        XCTAssertFalse(app.staticTexts["guidance.next"].firstMatch.exists)
        let orientation = app.buttons["guidance.orientation"].firstMatch
        XCTAssertTrue(orientation.waitForExistence(timeout: 5))
        XCTAssertFalse(orientation.isEnabled)
        XCTAssertTrue(stop.isHittable)
        XCTAssertGreaterThanOrEqual(stop.frame.height, 44)
        XCTAssertLessThanOrEqual(stop.frame.maxY, app.frame.maxY)
        capture(app, "sinal")
        stopDrive(in: app)
    }

    /// Android closes the route with the guidance, so the page below it is back.
    @MainActor
    private func stopDrive(in app: XCUIApplication) {
        let stop = app.buttons["guidance.stop"].firstMatch
        stop.tap()
        if !stop.waitForNonExistence(timeout: 10) {
            // It fails either way. The second tap only tells a tap that was lost from a button that does not work.
            stop.tap()
            XCTFail(stop.waitForNonExistence(timeout: 10) ? "Only the second tap stopped the guidance" : "Two taps did not stop the guidance")
        }
        XCTAssertTrue(app.buttons[text("android.detour_stations")].firstMatch.waitForExistence(timeout: 10))
        XCTAssertFalse(app.buttons["map.route.edit"].firstMatch.exists)
    }

    /// The route of the drive tests before its guidance starts.
    @MainActor
    private func launchPlannedRoute(prefix: String, extra: [String] = []) throws -> XCUIApplication {
        let app = try launch(
            language: "pt-BR", prefix: prefix, textSize: "UICTContentSizeCategoryL",
            extra: ["-AbastevoInterfaceTestData", "-AbastevoDriveControls", "-AbastevoDrivePreview"] + extra
        )
        XCTAssertTrue(app.buttons["map.route.edit"].firstMatch.waitForExistence(timeout: 30))
        dismissSystemAlert()
        return app
    }

    @MainActor
    func testElectricEstimateUsesThePersonalPreviewAndClearsAfterEditing() throws {
        let app = try launchPlannedRoute(prefix: "eletrica", extra: ["-AbastevoElectricDrive"])
        app.buttons["map.route.edit"].firstMatch.tap()
        let electric = app.buttons["ev.fromRoute"].firstMatch
        reach(electric, in: app)
        electric.tap()
        let soc = app.textFields["ev.soc"].firstMatch
        XCTAssertTrue(soc.waitForExistence(timeout: 10))
        let calculate = app.buttons["ev.calculate"].firstMatch
        // The page starts with the points and roads of the route, as Android's editor does.
        XCTAssertTrue(app.staticTexts["Parada elétrica"].firstMatch.exists)
        XCTAssertTrue(app.staticTexts[text("android.map22_tolls")].firstMatch.exists)
        capture(app, "veiculo")
        let home = app.buttons["home_charging"].firstMatch
        reach(home, in: app)
        home.tap()
        let bill = app.textFields[text("android.home_charging_bill")].firstMatch
        XCTAssertTrue(bill.waitForExistence(timeout: 10))
        let price = app.staticTexts[text("android.home_charging_from_bill")].firstMatch
        XCTAssertFalse(price.exists, "Nothing is priced before the person gives a value")
        bill.tap()
        bill.typeText("0,95")
        XCTAssertTrue(price.waitForExistence(timeout: 10))
        capture(app, "custo-em-casa")
        let leave = app.buttons[text("android.feed_close")].firstMatch
        reach(leave, in: app)
        leave.tap()
        XCTAssertTrue(bill.waitForNonExistence(timeout: 10))
        reach(calculate, in: app)
        XCTAssertTrue(calculate.isEnabled)
        capture(app, "itinerario")
        calculate.tap()
        let road = app.staticTexts["ev.road"].firstMatch
        reach(road, in: app)
        // Two simulated 185-second legs require 7 minutes, not the direct estimate of 4.
        XCTAssertTrue(road.label.contains("7 min"), road.label)
        capture(app, "estimativa")
        let save = app.buttons["ev.save"].firstMatch
        reach(save, in: app)
        XCTAssertTrue(save.isEnabled)
        save.tap()
        XCTAssertTrue(app.staticTexts[text("android.ev_saved")].firstMatch.waitForExistence(timeout: 8))
        XCTAssertFalse(save.isEnabled)
        capture(app, "salvo")
        reach(soc, in: app)
        soc.tap()
        soc.typeText("0")
        soc.typeText(XCUIKeyboardKey.delete.rawValue)
        reach(calculate, in: app)
        for _ in 0..<2 { app.swipeUp() }
        XCTAssertFalse(road.exists)
        XCTAssertFalse(save.exists)
        XCTAssertFalse(app.staticTexts[text("android.ev_saved")].firstMatch.exists)
    }

    /// Launch with a protected personal plan and then reopen without the seeding flags.
    @MainActor
    func testInterruptedGuidanceNeedsExplicitChoiceAndDiscardSurvivesRelaunch() throws {
        let app = try launch(language: "pt-BR", prefix: "retomada", textSize: "UICTContentSizeCategoryL",
                             extra: ["-AbastevoInterfaceTestData", "-AbastevoInterruptedDrive"])
        let explore = app.buttons[text("android.detour_stations")].firstMatch
        XCTAssertTrue(explore.waitForExistence(timeout: 30))
        XCTAssertFalse(app.buttons["guidance.stop"].firstMatch.exists)
        XCTAssertFalse(XCUIApplication(bundleIdentifier: "com.apple.springboard").alerts.firstMatch.exists)
        tabButton("map", in: app).tap()
        let recovery = app.buttons["map.guidance.recovery"].firstMatch
        XCTAssertTrue(recovery.waitForExistence(timeout: 30))
        XCTAssertEqual(recovery.label, text("android.map23_resume"))
        XCTAssertFalse(app.buttons[text("map.active.open")].firstMatch.exists)
        XCTAssertFalse(app.staticTexts["Destino de teste"].firstMatch.exists)
        capture(app, "mapa")
        recovery.tap()
        let calculate = app.buttons[text("map.route.calculate")].firstMatch
        let discard = app.buttons[text("android.map25_record_discard")].firstMatch
        XCTAssertTrue(calculate.waitForExistence(timeout: 10))
        XCTAssertTrue(discard.waitForExistence(timeout: 10))
        capture(app, "escolha")
        calculate.tap()
        let target = app.staticTexts["Destino de teste"].firstMatch
        let close = app.buttons["map.route.close"].firstMatch
        XCTAssertTrue(close.waitForExistence(timeout: 25))
        XCTAssertTrue(target.waitForExistence(timeout: 15))
        capture(app, "previa")
        app.buttons["map.route.edit"].firstMatch.tap()
        XCTAssertFalse(app.buttons["guidance.stop"].firstMatch.exists)
        let stop = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "Parada exemplo")).firstMatch
        XCTAssertTrue(stop.waitForExistence(timeout: 10))
        capture(app, "previa-editor")
        let closeEditor = app.buttons["map.route.editor.close"].firstMatch
        closeEditor.tap()
        XCTAssertTrue(closeEditor.waitForNonExistence(timeout: 10))
        close.tap()
        XCTAssertTrue(recovery.waitForExistence(timeout: 15))
        recovery.tap()
        XCTAssertTrue(discard.waitForExistence(timeout: 10))
        discard.tap()
        XCTAssertTrue(recovery.waitForNonExistence(timeout: 10))
        app.terminate()
        app.launchArguments.removeAll { $0 == "-AbastevoInterfaceTestData" || $0 == "-AbastevoInterruptedDrive" }
        app.launch()
        XCTAssertTrue(explore.waitForExistence(timeout: 30))
        tabButton("map", in: app).tap()
        XCTAssertTrue(app.textFields["map.search"].firstMatch.waitForExistence(timeout: 20))
        XCTAssertFalse(recovery.exists)
        XCTAssertFalse(app.buttons[text("map.active.open")].firstMatch.exists)
        capture(app, "descartada")
    }

    @MainActor
    func testNativeMapOffersSeparateStationAndChargerPanels() throws {
        let app = try launch(language: "pt-BR", prefix: "mapa", textSize: "UICTContentSizeCategoryL",
                             extra: ["-AbastevoInterfaceTestData"])
        XCTAssertTrue(app.buttons[text("android.detour_stations")].firstMatch.waitForExistence(timeout: 30))
        dismissSystemAlert()
        tabButton("map", in: app).tap()
        dismissSystemAlert()
        capture(app, "suggestion")
        let offer = app.buttons["map.region.dismiss"].firstMatch
        XCTAssertTrue(offer.waitForExistence(timeout: 10))
        offer.tap()
        XCTAssertTrue(offer.waitForNonExistence(timeout: 10))
        let details = app.buttons["map.controls"].firstMatch
        details.tap()
        XCTAssertTrue(app.buttons["map.route.plan"].firstMatch.waitForExistence(timeout: 10))
        capture(app, "controls")
        details.tap()
        // Many matches open a list, and the choice opens its panel on the map.
        for (place, kind) in [("Posto Exemplo Norte", "station"), ("Eletroposto Exemplo Centro", "charger")] {
            searchMap("EXEMPLO", in: app)
            let result = app.buttons.matching(NSPredicate(format: "label BEGINSWITH[c] %@", place)).firstMatch
            XCTAssertTrue(result.waitForExistence(timeout: 15))
            if kind == "station" { capture(app, "choices") }
            reach(result, in: app)
            result.tap()
            let expand = app.buttons[text("android.station_details")].firstMatch
            XCTAssertTrue(expand.waitForExistence(timeout: 20))
            XCTAssertTrue(app.staticTexts[place].firstMatch.waitForExistence(timeout: 10))
            XCTAssertTrue(app.buttons["map.recenter"].firstMatch.isHittable)
            capture(app, kind)
            if kind == "charger" { keepsItsCharger(in: app) }
            expand.tap()
            let collapse = app.buttons[text("android.station_collapse")].firstMatch
            XCTAssertTrue(collapse.waitForExistence(timeout: 10))
            capture(app, kind + "-expanded")
            collapse.tap()
            XCTAssertTrue(expand.waitForExistence(timeout: 10))
            app.buttons[text("android.feed_close")].firstMatch.tap()
            XCTAssertTrue(expand.waitForNonExistence(timeout: 10))
            XCTAssertTrue(app.buttons["map.filters"].firstMatch.waitForExistence(timeout: 10))
        }
        // The only match goes straight to its route, as on Android.
        searchMap("EXEMPLO NORTE", in: app)
        let close = app.buttons["map.route.close"].firstMatch
        XCTAssertTrue(close.waitForExistence(timeout: 20))
        dismissSystemAlert()
        XCTAssertTrue(app.staticTexts["Posto Exemplo Norte"].firstMatch.waitForExistence(timeout: 10))
        XCTAssertTrue(app.buttons["map.route.edit"].firstMatch.waitForExistence(timeout: 30))
        capture(app, "route")
        close.tap()
        XCTAssertTrue(close.waitForNonExistence(timeout: 10))
        XCTAssertTrue(app.buttons["map.filters"].firstMatch.waitForExistence(timeout: 10))
    }

    /// A charger has a bookmark like a station, and its open panel survives a visit to another tab.
    @MainActor
    private func keepsItsCharger(in app: XCUIApplication) {
        let add = app.buttons[text("android.map25_favorite_add")].firstMatch
        let remove = app.buttons[text("android.map25_favorite_remove")].firstMatch
        XCTAssertTrue(add.waitForExistence(timeout: 10))
        add.tap()
        XCTAssertTrue(remove.waitForExistence(timeout: 10))
        tabButton("explore", in: app).tap()
        XCTAssertTrue(app.buttons[text("android.detour_stations")].firstMatch.waitForExistence(timeout: 10))
        tabButton("map", in: app).tap()
        XCTAssertTrue(app.staticTexts["Eletroposto Exemplo Centro"].firstMatch.waitForExistence(timeout: 20))
        XCTAssertTrue(remove.waitForExistence(timeout: 10))
        remove.tap()
        XCTAssertTrue(add.waitForExistence(timeout: 10))
    }

    /// Pins, sheet and filter of the invented tolls on the map, then the same tolls on the route card and in its editor.
    @MainActor
    func testMapTollsForVisualReview() throws {
        let map = try launchWithRecords(prefix: "pedagio", extra: ["-AbastevoRoadCosts"])
        tabButton("map", in: map).tap()
        dismissSystemAlert()
        let offer = map.buttons["map.region.dismiss"].firstMatch
        if offer.waitForExistence(timeout: 10) { offer.tap() }
        let pin = map.descendants(matching: .any)["map-toll-exemplo-norte"].firstMatch
        let surface = map.maps.firstMatch
        XCTAssertTrue(surface.waitForExistence(timeout: 20))
        // The map frames the stations, and this toll lies north of them all, behind the controls.
        surface.pinch(withScale: 0.5, velocity: -1)
        XCTAssertTrue(pin.waitForExistence(timeout: 20))
        capture(map, "pins")
        pin.tap()
        let close = map.buttons["toll-close"].firstMatch
        XCTAssertTrue(close.waitForExistence(timeout: 10))
        XCTAssertTrue(map.staticTexts["toll-status"].firstMatch.exists)
        capture(map, "sheet")
        close.tap()
        XCTAssertTrue(close.waitForNonExistence(timeout: 10))
        for isShown in [false, true] {
            map.buttons["map.filters"].firstMatch.tap()
            let filter = map.buttons["map-filter-tolls"].firstMatch
            XCTAssertTrue(filter.waitForExistence(timeout: 10))
            reach(filter, in: map)
            XCTAssertEqual(filter.isSelected, !isShown)
            filter.tap()
            XCTAssertEqual(filter.isSelected, isShown)
            capture(map, isShown ? "filter-on" : "filter-off")
            map.buttons[text("android.map_apply")].firstMatch.tap()
            XCTAssertTrue(isShown ? pin.waitForExistence(timeout: 10) : pin.waitForNonExistence(timeout: 10))
            XCTAssertTrue(filter.waitForNonExistence(timeout: 10))
        }

        let drive = try launch(
            language: "pt-BR", prefix: "pedagio", textSize: "UICTContentSizeCategoryL",
            extra: ["-AbastevoInterfaceTestData", "-AbastevoDriveControls", "-AbastevoRoadCosts"]
        )
        XCTAssertTrue(drive.buttons["guidance.stop"].firstMatch.waitForExistence(timeout: 30))
        dismissSystemAlert()
        XCTAssertFalse(drive.buttons["map-route-tolls"].firstMatch.exists, "Nothing about tolls opens while driving")
        stopDrive(in: drive)

        let route = try launchPlannedRoute(prefix: "pedagio", extra: ["-AbastevoRoadCosts"])
        let tolls = route.buttons["map-route-tolls"].firstMatch
        XCTAssertTrue(tolls.waitForExistence(timeout: 15))
        capture(route, "route-card")
        let edit = route.buttons["map.route.edit"].firstMatch
        reach(edit, in: route)
        edit.tap()
        let total = route.staticTexts["route-tolls-total"].firstMatch
        XCTAssertTrue(route.buttons["map.route.slot.origin"].firstMatch.waitForExistence(timeout: 10))
        reach(total, in: route)
        captureWithScroll(route, "editor-tolls", parts: 2)
        XCTAssertEqual(route.state, .runningForeground)
    }

    /// Writes in the field over the map and searches with the keyboard.
    @MainActor
    private func searchMap(_ query: String, in app: XCUIApplication) {
        let field = app.textFields["map.search"].firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 30))
        let clear = app.buttons[text("android.map_clear_search")].firstMatch
        if clear.exists { clear.tap() }
        field.tap()
        field.typeText(query + "\n")
    }

    /// Every main screen with an invented survey, stations and prices, to compare with the Android captures.
    @MainActor
    func testMainScreensWithPricesForVisualReview() throws {
        // One unreachable page fails the test but still lets the others be captured.
        continueAfterFailure = true
        let app = try launch(language: "pt-BR", prefix: "dados", textSize: "UICTContentSizeCategoryL", extra: ["-AbastevoInterfaceTestData"])
        let savings = app.buttons[text("android.detour_stations")]
        XCTAssertTrue(savings.waitForExistence(timeout: 30), "Terms and setup are already done with the invented data")
        dismissSystemAlert()
        let compare = app.buttons[text("android.detour_short")].firstMatch
        reach(compare, in: app)
        compare.tap()
        XCTAssertTrue(app.textFields["detour.near"].waitForExistence(timeout: 10))
        captureWithScroll(app, "detour", parts: 2)
        app.buttons["detour.close"].tap()
        XCTAssertTrue(savings.waitForExistence(timeout: 10))
        captureWithScroll(app, "explore", parts: 3)
        visit("android.nav_stations", name: "stations", in: app, parts: 2) {
            let station = app.buttons.matching(NSPredicate(format: "label CONTAINS[c] %@", "POSTO EXEMPLO CENTRO")).firstMatch
            reach(station, in: app)
            station.tap()
            let heading = app.staticTexts["POSTO EXEMPLO CENTRO"].firstMatch
            XCTAssertTrue(heading.waitForExistence(timeout: 20))
            captureWithScroll(app, "station", parts: 6)
            back(in: app)
        }
        visit("android.nav_history", name: "history", in: app) { captureChosenBar(in: app) }
        visit("android.nav_vehicles", name: "vehicles", in: app) {
            let records = app.buttons[text("android.ledger_entries_title")].firstMatch
            reach(records, in: app)
            records.tap()
            XCTAssertTrue(app.buttons[text("android.monthly_open")].waitForExistence(timeout: 10))
            capture(app, "vehicle-records")
            app.navigationBars.buttons.element(boundBy: 0).tap()
        }
        visit("android.nav_settings", name: "settings", in: app, parts: 5)
        visit("android.nav_location", name: "city", in: app) {
            let state = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Mato Grosso,")).firstMatch
            // The states below the first screen are only drawn when the list gets there.
            reach(state, in: app)
            state.tap()
            XCTAssertTrue(app.staticTexts[String(format: text("android.location_municipality_label"), "Mato Grosso")]
                .firstMatch.waitForExistence(timeout: 10))
            capture(app, "city-municipalities")
            back(in: app)
        }
        let weekChip = text("android.a11y_survey_week_chip_latest").components(separatedBy: "%").first ?? ""
        let week = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", weekChip)).firstMatch
        if week.waitForExistence(timeout: 5) {
            week.tap()
            XCTAssertTrue(app.buttons[text("android.week_picker_latest")].waitForExistence(timeout: 10))
            capture(app, "weeks")
            app.swipeUp()
            capture(app, "weeks-b")
            closeSheet(showing: app.buttons[text("android.week_picker_latest")], in: app)
        }
        tabButton("community", in: app).tap()
        captureWithScroll(app, "community", parts: 2)
        app.swipeDown()
        app.swipeDown()
        // The tab has a fuel of its own. Nothing is saved for this one and the invented server has no answer.
        let fuel = app.buttons[text("android.history_fuel_product_label")].firstMatch
        reach(fuel, in: app)
        fuel.tap()
        let ethanol = app.buttons["Etanol"].firstMatch
        XCTAssertTrue(ethanol.waitForExistence(timeout: 10))
        ethanol.tap()
        reach(app.staticTexts[text("android.feed_unavailable")].firstMatch, in: app)
        capture(app, "community-ethanol")
        app.swipeDown()
        app.swipeDown()
        visit("android.community_hero_cta", name: "capture", in: app, parts: 2) { photographPrices(in: app) }
        visit("android.forum_card_title", name: "forum", in: app) {
            let post = app.buttons.matching(NSPredicate(format: "label CONTAINS[c] %@", "Cinco hábitos")).firstMatch
            XCTAssertTrue(post.waitForExistence(timeout: 20))
            post.tap()
            XCTAssertTrue(app.buttons[text("android.forum_like")].firstMatch.waitForExistence(timeout: 20))
            captureWithScroll(app, "forum-post", parts: 3)
            expectLitTab("community", on: "forum-post", in: app)
            let fresh = app.buttons["1 nova resposta"]
            XCTAssertTrue(fresh.waitForExistence(timeout: 10))
            fresh.tap()
            XCTAssertTrue(app.staticTexts["Calibrei ontem e já senti a diferença."].waitForExistence(timeout: 10))
            capture(app, "forum-new-reply")
            let signIn = app.buttons[text("android.forum_sign_in_to_participate")].firstMatch
            reach(signIn, in: app)
            capture(app, "forum-sign-in")
            signIn.tap()
            let withKey = app.buttons[text("android.auth_key_login")].firstMatch
            XCTAssertTrue(withKey.waitForExistence(timeout: 10))
            capture(app, "forum-sign-in-page")
            expectLitTab(nil, on: "forum-sign-in-page", in: app)
            app.navigationBars.buttons.element(boundBy: 0).tap()
            XCTAssertTrue(withKey.waitForNonExistence(timeout: 10))
            XCTAssertTrue(signIn.waitForExistence(timeout: 10), "Back returns to the topic that asked for the sign-in")
            app.navigationBars.buttons.element(boundBy: 0).tap()
            let filters = app.buttons[text("android.forum_filters")].firstMatch
            XCTAssertTrue(filters.waitForExistence(timeout: 10))
            filters.tap()
            XCTAssertTrue(app.buttons[text("android.forum_filter_apply")].firstMatch.waitForExistence(timeout: 10))
            capture(app, "forum-filters")
            app.navigationBars.buttons[text("android.forum_filter_cancel")].firstMatch.tap()
            XCTAssertTrue(app.buttons[text("android.forum_filter_apply")].firstMatch.waitForNonExistence(timeout: 10))
        }
        tabButton("map", in: app).tap()
        dismissSystemAlert()
        capture(app, "map")
        let filters = app.buttons[text("android.map_filters")].firstMatch
        if filters.waitForExistence(timeout: 5) {
            filters.tap()
            capture(app, "map-filters")
            closeSheet(showing: app.buttons[text("map.saved")].firstMatch, in: app)
        }
        tabButton("profile", in: app).tap()
        captureWithScroll(app, "profile", parts: 3)
        app.swipeDown()
        app.swipeDown()
        app.swipeDown()
        visit("android.driver_hub_title", name: "driver", in: app, parts: 2) {
            let shift = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", text("android.driver_hub_open_work"))).firstMatch
            reach(shift, in: app)
            expectLitTab("profile", on: "driver", in: app)
            shift.tap()
            capture(app, "driver-shift")
            expectLitTab(nil, on: "driver-shift", in: app)
            app.navigationBars.buttons.element(boundBy: 0).tap()
        }
        visit("android.premium_section_title", name: "premium", id: "profile.premium", in: app, parts: 2)
        visit("android.profile_tool_help_title", name: "help", in: app) {
            for id in ["help.contact", "help.terms", "help.deletion"] {
                reach(app.descendants(matching: .any).matching(identifier: id).firstMatch, in: app)
            }
            capture(app, "help-contact")
        }
        XCTAssertEqual(app.state, .runningForeground)
    }

    /// The pages behind the tabs, each reached by its own buttons, to compare with the Android captures.
    @MainActor
    func testInnerPagesForVisualReview() throws {
        continueAfterFailure = true
        let app = try launchInner()

        page("notifications", tab: "explore", ["android.notifications_screen_title"], in: app)
        // An unread row says so before its title (Android `NotificationsScreen.kt`, `contentDescription`).
        let unread = text("android.notifications_unread") + ". Combustível ficou mais barato"
        let notice = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", unread)).firstMatch
        reach(notice, in: app)
        notice.tap()
        XCTAssertTrue(app.staticTexts[text("android.notice_explanation")].waitForExistence(timeout: 10))
        capture(app, "notice-drop")
        app.buttons[text("android.feed_close")].firstMatch.tap()
        let storm = app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Tempestade de exemplo")).firstMatch
        reach(storm, in: app)
        storm.tap()
        XCTAssertTrue(app.staticTexts[text("android.weather_instructions")].waitForExistence(timeout: 10))
        capture(app, "notice-weather")
        app.buttons[text("android.feed_close")].firstMatch.tap()
        let survey = app.buttons.matching(NSPredicate(format: "label CONTAINS %@", text("android.notifications_new_week_title"))).firstMatch
        reach(survey, in: app)
        survey.tap()
        let note = app.staticTexts["Aviso de exemplo: nem todas as cidades foram pesquisadas."].firstMatch
        XCTAssertTrue(note.waitForExistence(timeout: 10), "The notice of a week ends with what ANP warned about it")
        reach(note, in: app)
        capture(app, "notice-week")
        app.buttons[text("android.feed_close")].firstMatch.tap()
        let radar = app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "POSTO EXEMPLO CENTRO: ")).firstMatch
        reach(radar, in: app)
        radar.tap()
        XCTAssertTrue(app.staticTexts[text("android.radar_official_note")].waitForExistence(timeout: 10))
        capture(app, "notice-radar")
        // The row behind the sheet starts with the title of the notice, and the station with its own name.
        app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "POSTO EXEMPLO CENTRO")).firstMatch.tap()
        XCTAssertTrue(app.staticTexts["POSTO EXEMPLO CENTRO"].firstMatch.waitForExistence(timeout: 20))
        capture(app, "notice-radar-station")
        back(in: app)
        page("suggest-station", tab: "explore", ["android.nav_stations", "android.suggest_open_action"], in: app, parts: 2)
        page("questions", tab: "explore", ["android.nav_stations", "android.master_explore_open"], in: app)
        page("questions-answer", tab: "explore", ["android.nav_stations", "android.master_explore_open", "questions.high"], in: app, parts: 2)
        let actions = ["android.nav_stations", "android.master_explore_open", "questions.actions", "android.master_explore_open_official"]
        page("quality", tab: "explore", actions, in: app)
        app.buttons[text("android.occurrence_timeline")].firstMatch.tap()
        capture(app, "occurrence-timeline")
        app.buttons[text("android.occurrence_filter_type")].firstMatch.tap()
        XCTAssertTrue(app.buttons[text("android.occurrence_apply")].firstMatch.waitForExistence(timeout: 10))
        capture(app, "occurrence-filter")
        app.buttons[text("android.feed_close")].firstMatch.tap()
        let occurrence = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", text("android.occurrence_action_label"))).firstMatch
        reach(occurrence, in: app)
        occurrence.tap()
        XCTAssertTrue(app.staticTexts["Procedimento de exemplo"].waitForExistence(timeout: 10))
        capture(app, "occurrence-detail")
        page("vehicle-edit", tab: "explore", ["android.nav_vehicles", "Carro exemplo"], in: app, parts: 2)
        page("record-add", tab: "explore", ["android.nav_vehicles", "android.ledger_entries_title", "android.ledger_entry_add_expense"], in: app)
        page("month", tab: "explore", ["android.nav_vehicles", "android.ledger_entries_title", "android.monthly_open"], in: app)
        page("records-all", tab: "explore", ["android.nav_vehicles", "ledger.cloud_export"], in: app, parts: 2)
        page("records-sync", tab: "explore", ["android.nav_vehicles", "ledger.cloud_export", "android.ledger_sync_title"], in: app, parts: 3)
        page("records-analysis", tab: "explore", ["android.nav_vehicles", "ledger.cloud_export", "ledger.server.analysis"], in: app)
        page("settings", tab: "explore", ["android.nav_settings"], in: app, parts: 2)
        page("alerts", tab: "explore", ["android.nav_settings", "alerts.title"], in: app)
        page("training-consent", tab: "explore", ["android.nav_settings", "privacy.ocr_consent"], in: app)
        page("drivers", tab: "community", ["android.drivers_ranking"], in: app)
        page("driver-profile", tab: "community", ["android.drivers_ranking", "*Ana Exemplo"], in: app)
        page("driver-mine", tab: "community", ["android.drivers_ranking", "android.drivers_mine"], in: app)
        page("new-topic", tab: "community", ["android.forum_card_title", "android.forum_new_topic"], in: app, parts: 2)
        // A guest hears first what the text still needs.
        let publish = app.buttons[text("android.forum_topic_publish")].firstMatch
        reach(publish, in: app)
        publish.tap()
        reach(app.staticTexts[text("android.forum_topic_validation_title_empty")].firstMatch, in: app)
        capture(app, "new-topic-empty")
        page("bulletin", tab: "community", ["android.forum_card_title", "*Boletim de exemplo: gasolina comum"], in: app, parts: 2)
        XCTAssertEqual(app.state, .runningForeground)
    }

    /// What a signed-in reader opens from a station: quality, own reports, profile and claim.
    @MainActor
    func testStationPagesForVisualReview() throws {
        continueAfterFailure = true
        let app = try launchWithRecords(prefix: "posto", extra: ["-AbastevoInterfaceTestCompany"])
        page("list", tab: "explore", ["android.nav_stations"], in: app)
        openExampleStation(in: app)
        // The correction form asks the server who the reader is, which the invented account has no answer for.
        XCTAssertTrue(app.buttons[text("android.station_correction_title")].firstMatch.waitForExistence(timeout: 10))
        let rate = app.buttons[text("android.station_page_rating_save")].firstMatch
        reach(rate, in: app)
        capture(app, "experience")
        open("android.quality_entry", showing: "android.quality_reports_entry", name: "quality", in: app)
        open("android.quality_periods", showing: "android.quality_current", name: "quality-periods", in: app)
        app.buttons[text("android.quality_current")].firstMatch.tap()
        let assay = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Teor de etanol")).firstMatch
        reach(assay, in: app)
        assay.tap()
        XCTAssertTrue(app.buttons[text("android.quality_reports_link")].firstMatch.waitForExistence(timeout: 10))
        capture(app, "quality-sample")
        back(in: app)
        open("android.quality_reports_entry", showing: "android.quality_reports_anp", name: "quality-reports", in: app)
        app.swipeUp()
        capture(app, "quality-reports-2")
        app.navigationBars.buttons.element(boundBy: 0).tap()
        app.navigationBars.buttons.element(boundBy: 0).tap()
        let owner = app.buttons[text("android.station_page_owner_action")].firstMatch
        reach(owner, in: app)
        capture(app, "business")
        XCTAssertFalse(app.buttons["station-representation"].exists, "As on Android, no button leads to the representation yet")
        app.terminate()

        let owned = try launchWithRecords(prefix: "posto", extra: ["-AbastevoInterfaceTestCompany", "-AbastevoStationRepresentation"])
        page("list-again", tab: "explore", ["android.nav_stations"], in: owned)
        openExampleStation(in: owned)
        open("station-representation", showing: "station-claim", name: "profile", in: owned)
        open("station-claim", showing: "android.station_claim_open", name: "claim", in: owned)
        XCTAssertEqual(owned.state, .runningForeground)
    }

    @MainActor
    private func openExampleStation(in app: XCUIApplication) {
        let station = app.buttons.matching(NSPredicate(format: "label CONTAINS[c] %@", "POSTO EXEMPLO CENTRO")).firstMatch
        reach(station, in: app)
        station.tap()
        XCTAssertTrue(app.staticTexts["POSTO EXEMPLO CENTRO"].firstMatch.waitForExistence(timeout: 20))
    }

    /// Taps a button of the open page and records what it leads to. A key with a dot is a text of the catalog.
    @MainActor
    private func open(_ key: String, showing next: String, name: String, in app: XCUIApplication) {
        let button = app.buttons[key.contains(".") ? text(key) : key].firstMatch
        XCTAssertTrue(button.waitForExistence(timeout: 10), name)
        reach(button, in: app)
        button.tap()
        XCTAssertTrue(app.buttons[next.contains(".") ? text(next) : next].firstMatch.waitForExistence(timeout: 15), name)
        capture(app, name)
    }

    @MainActor
    func testInnerMapPagesForVisualReview() throws {
        continueAfterFailure = true
        let app = try launchInner()
        page("map-downloads", tab: "map", ["android.map_download"], in: app, parts: 2)
        expectLitTab("map", on: "map-downloads", in: app)
        page("saved-places", tab: "map", ["android.map_filters", "map.saved"], in: app, parts: 2)
        page("saved-route", tab: "map", ["android.map_filters", "map.saved", "Abrir · Rota exemplo"], in: app, parts: 2)
        page("charging", tab: "map", ["android.map_filters", "ev.catalog.title"], in: app, parts: 2)
        let charger = ["android.map_filters", "ev.catalog.title", "ELETROPOSTO EXEMPLO CENTRO"]
        page("charging-site", tab: "map", charger, in: app, parts: 2)
        expectLitTab("map", on: "charging-site", in: app)
        page("charging-community", tab: "map", charger + ["android.charging_place_report_status"], in: app, parts: 3)
        page("charging-route", tab: "map", ["android.map_filters", "map.ev_route"], in: app, parts: 2)
        XCTAssertEqual(app.state, .runningForeground)
    }

    @MainActor
    func testInnerProfilePagesForVisualReview() throws {
        continueAfterFailure = true
        let app = try launchInner()
        page("sign-in", tab: "profile", ["android.profile_action_sign_in"], in: app)
        page("sign-up", tab: "profile", ["android.profile_action_sign_in", "android.auth_create_with_email"], in: app, parts: 2)
        page("sign-in-key", tab: "profile", ["android.profile_action_sign_in", "android.auth_key_login"], in: app)
        page("sign-in-recovery", tab: "profile", ["android.profile_action_sign_in", "android.auth_lost_key"], in: app)
        page("contributions", tab: "profile", ["android.profile_tool_contributions_title"], in: app)
        page("games", tab: "profile", ["android.games_title"], in: app, parts: 2)
        page("games-2048", tab: "profile", ["android.games_title", "android.game_tiles_title"], in: app)
        for identifier in ["game_help", "game_options"] {
            let control = app.buttons[identifier].firstMatch
            XCTAssertTrue(control.waitForExistence(timeout: 5), identifier)
            XCTAssertTrue(control.isHittable, identifier)
            XCTAssertGreaterThanOrEqual(control.frame.width, 48, identifier)
            XCTAssertGreaterThanOrEqual(control.frame.height, 48, identifier)
        }
        page("games-cargo", tab: "profile", ["android.games_title", "android.game_cargo_title"], in: app)
        page("games-solitaire", tab: "profile", ["android.games_title", "android.game_solitaire_title"], in: app)
        page("games-checkers", tab: "profile", ["android.games_title", "android.game_checkers_title"], in: app)
        page("games-dominoes", tab: "profile", ["android.games_title", "android.game_dominoes_title"], in: app)
        page("company", tab: "profile", ["android.enterprise_invitation_entry"], in: app)
        verifyPrivacy(in: app)
        page("contributors", tab: "profile", ["android.contributors_entry_title"], in: app, parts: 2, closesAtTheEnd: true)
        page("contributor-claim", tab: "profile", ["android.contributors_entry_title", "android.claim_entry_button"], in: app)
        XCTAssertEqual(app.state, .runningForeground)
    }

    /// What an account adds to Community: votes on a price, the composer of a conversation and the form of a topic.
    @MainActor
    func testSignedInCommunityPagesForVisualReview() throws {
        continueAfterFailure = true
        let app = try launchWithRecords(prefix: "conta", extra: ["-AbastevoInterfaceTestCompany"])
        tabButton("community", in: app).tap()
        let helpful = app.buttons[text("android.community_helpful_helpful")].firstMatch
        XCTAssertTrue(helpful.waitForExistence(timeout: 20))
        let confirm = app.buttons[text("android.community_confirm_price")].firstMatch
        reach(confirm, in: app)
        capture(app, "price-votes")
        let report = app.buttons[text("android.community_helpful_report")].firstMatch
        reach(report, in: app)
        report.tap()
        XCTAssertTrue(app.buttons[text("android.community_report_wrong_station")].firstMatch.waitForExistence(timeout: 10))
        capture(app, "price-report")
        app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.1)).tap()
        XCTAssertTrue(app.buttons[text("android.community_report_wrong_station")].firstMatch.waitForNonExistence(timeout: 10))

        page("account-topic", tab: "community", ["android.forum_card_title", "android.forum_new_topic"], in: app, parts: 2)
        page("account-forum-topic", tab: "community", ["android.forum_card_title", "*Qual app vocês usam"], in: app)
        let more = app.navigationBars.buttons[text("android.safety_more_actions")].firstMatch
        XCTAssertTrue(more.waitForExistence(timeout: 20))
        more.tap()
        let reportTopic = app.buttons[text("android.safety_report_topic")].firstMatch
        XCTAssertTrue(reportTopic.waitForExistence(timeout: 10))
        reportTopic.tap()
        let send = app.buttons[text("android.forum_report_submit")].firstMatch
        XCTAssertTrue(send.waitForExistence(timeout: 10))
        capture(app, "account-forum-report")
        let cancel = app.buttons[text("android.action_cancel")].firstMatch
        reach(cancel, in: app)
        cancel.tap()
        XCTAssertTrue(send.waitForNonExistence(timeout: 10))
        page("account-article", tab: "community", ["android.forum_card_title", "*Cinco hábitos"], in: app)
        let hint = text("android.forum_comment_composer_hint")
        let composer = app.descendants(matching: .any)
            .matching(NSPredicate(format: "placeholderValue == %@ OR label == %@", hint, hint)).firstMatch
        reach(composer, in: app)
        composer.tap()
        composer.typeText("Vou conferir os pneus hoje.")
        capture(app, "account-composer")
        XCTAssertEqual(app.state, .runningForeground)
    }

    /// Abastevo Coins for a member: Community, the missions map, the wallet with an exchange, the ranking of the month,
    /// the guardian of a station and what a sent price says. Everything is invented and no server takes part.
    @MainActor
    func testCoinsForVisualReview() throws {
        continueAfterFailure = true
        let app = try launchWithRecords(prefix: "moedas", extra: ["-AbastevoInterfaceTestCompany", "-AbastevoInterfaceTestCoins"])
        tabButton("community", in: app).tap()
        let hero = app.buttons["coins.hero.contribute"].firstMatch
        XCTAssertTrue(hero.waitForExistence(timeout: 20), "Community must open with the nearest mission")
        XCTAssertTrue(missionAmount(in: app).exists)
        captureWithScroll(app, "community", parts: 2)

        let map = app.buttons["coins.missions.map"].firstMatch
        reach(map, in: app)
        map.tap()
        XCTAssertTrue(app.buttons["coins.map.contribute"].firstMatch.waitForExistence(timeout: 20))
        capture(app, "map")
        back(in: app)

        let tile = app.buttons["coins.tile"].firstMatch
        reach(tile, in: app)
        tile.tap()
        let exchange = app.buttons["coins.exchange"].firstMatch
        XCTAssertTrue(exchange.waitForExistence(timeout: 10), "The wallet must offer the exchange")
        captureWithScroll(app, "wallet", parts: 3)
        reach(exchange, in: app)
        exchange.tap()
        let confirm = app.alerts.buttons[text("android.coins_exchange_confirm")].firstMatch
        XCTAssertTrue(confirm.waitForExistence(timeout: 5), "Coins are never spent without a question")
        capture(app, "wallet-question")
        confirm.tap()
        XCTAssertTrue(exchange.waitForNonExistence(timeout: 10), "20 coins are not enough for another exchange")
        capture(app, "wallet-after")
        back(in: app)

        let ranking = app.buttons["coins.ranking"].firstMatch
        reach(ranking, in: app)
        ranking.tap()
        XCTAssertTrue(app.buttons[text("android.drivers_mine")].firstMatch.waitForExistence(timeout: 10))
        captureWithScroll(app, "ranking", parts: 2)
        app.buttons[text("android.feed_close")].firstMatch.tap()

        let guardian = app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Posto Exemplo Centro")).firstMatch
        XCTAssertTrue(guardian.waitForExistence(timeout: 10))
        try sendPriceForCoins(in: app)
        XCTAssertEqual(app.state, .runningForeground)
    }

    /// What a mission is worth, as VoiceOver reads it. These tests run in Portuguese.
    @MainActor
    private func missionAmount(in app: XCUIApplication) -> XCUIElement {
        app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "vale 20 moedas")).firstMatch
    }

    /// Types one price for the nearest mission. The answer comes after the page was left, so Community tells it.
    @MainActor
    private func sendPriceForCoins(in app: XCUIApplication) throws {
        let hero = app.buttons["coins.hero.contribute"].firstMatch
        reach(hero, in: app)
        hero.tap()
        let ways = app.buttons["other-ways"].firstMatch
        XCTAssertTrue(ways.waitForExistence(timeout: 10), "The station of the mission is already chosen")
        reach(ways, in: app)
        ways.tap()
        let type = app.buttons[text("capture.type_prices")].firstMatch
        XCTAssertTrue(type.waitForExistence(timeout: 5))
        type.tap()
        let price = app.textFields.matching(NSPredicate(format: "identifier BEGINSWITH %@", "price-")).firstMatch
        XCTAssertTrue(price.waitForExistence(timeout: 10))
        reach(price, in: app)
        price.tap()
        // The field keeps what is typed, as on Android: without the comma this is six thousand reais, which is refused.
        price.typeText("6,199")
        app.swipeDown()
        let send = app.buttons["send-prices"].firstMatch
        XCTAssertTrue(send.waitForExistence(timeout: 10))
        send.tap()
        // The usual message waits a moment for the answer of the server, which never comes here.
        let leave = app.alerts.buttons[text("android.capture_back_community")].firstMatch
        XCTAssertTrue(leave.waitForExistence(timeout: 30), "The usual message must tell that the price is kept")
        leave.tap()
        let done = app.buttons["coins.sent.done"].firstMatch
        XCTAssertTrue(done.waitForExistence(timeout: 30), "Community must tell what the price did")
        captureWithScroll(app, "price-sent", parts: 1)
        app.buttons["coins.sent.next"].firstMatch.tap()
        XCTAssertTrue(app.buttons[text("android.coins_next_go")].firstMatch.waitForExistence(timeout: 20))
        capture(app, "map-sent")
    }

    /// Joining from the invitation with its rules, the missions of a day that is full, then the wallet that only shows
    /// while the program is off.
    @MainActor
    func testCoinsInvitationAndPauseForVisualReview() throws {
        continueAfterFailure = true
        let invited = try launchWithRecords(prefix: "convite", extra: ["-AbastevoInterfaceTestCompany", "-AbastevoInterfaceTestCoinsInvite"])
        tabButton("community", in: invited).tap()
        let pill = invited.buttons["coins.pill"].firstMatch
        XCTAssertTrue(pill.waitForExistence(timeout: 20))
        capture(invited, "community")
        pill.tap()
        let join = invited.buttons["coins.join"].firstMatch
        XCTAssertTrue(join.waitForExistence(timeout: 10))
        capture(invited, "join")
        let rules = invited.buttons[text("android.coins_see_rules")].firstMatch
        reach(rules, in: invited)
        rules.tap()
        let understood = invited.buttons[text("android.coins_rules_close")].firstMatch
        XCTAssertTrue(invited.staticTexts[text("android.coins_rules_worth_title")].firstMatch.waitForExistence(timeout: 5))
        capture(invited, "rules")
        reach(understood, in: invited)
        understood.tap()
        XCTAssertTrue(understood.waitForNonExistence(timeout: 5))
        reach(join, in: invited)
        join.tap()
        // The system asks for the location before the joining, and "no" still joins (B-BR-COIN-01). It asks only once, so
        // a simulator that answered before goes on without the question.
        dismissSystemAlert(within: 10)
        XCTAssertTrue(
            invited.staticTexts[text("android.coins_balance_label")].firstMatch.waitForExistence(timeout: 10),
            "Joining must open the wallet, whatever the answer about the location"
        )
        capture(invited, "wallet-new")

        let full = try launchWithRecords(prefix: "dia-cheio", extra: ["-AbastevoInterfaceTestCompany", "-AbastevoInterfaceTestCoinsFullDay"])
        tabButton("community", in: full).tap()
        XCTAssertTrue(full.buttons["coins.hero.contribute"].firstMatch.waitForExistence(timeout: 20), "The station still needs its price")
        XCTAssertFalse(missionAmount(in: full).exists, "No amount is promised when the day is full")
        captureWithScroll(full, "community", parts: 2)
        let map = full.buttons["coins.missions.map"].firstMatch
        reach(map, in: full)
        map.tap()
        XCTAssertTrue(full.buttons["coins.map.contribute"].firstMatch.waitForExistence(timeout: 20))
        capture(full, "map")

        let paused = try launchWithRecords(prefix: "pausa", extra: ["-AbastevoInterfaceTestCompany", "-AbastevoInterfaceTestCoinsPaused"])
        tabButton("community", in: paused).tap()
        let row = paused.buttons["coins.paused"].firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 20))
        XCTAssertFalse(paused.buttons["coins.pill"].firstMatch.exists, "The header is the usual one while the program is off")
        capture(paused, "community")
        row.tap()
        XCTAssertTrue(paused.staticTexts[text("android.coins_balance_label")].firstMatch.waitForExistence(timeout: 10))
        XCTAssertFalse(paused.buttons["coins.exchange"].firstMatch.exists, "Nothing is exchanged while the program is off")
        captureWithScroll(paused, "wallet", parts: 2)
    }

    /// The closed calculator, then the calculator, the tolls of a route and one toll, all from invented roads.
    @MainActor
    func testRoadCostPagesForVisualReview() throws {
        continueAfterFailure = true
        let calculator = ["android.driver_hub_title", "android.road_open_calculator"]
        let closed = try launchInner()
        page("trip-locked", tab: "profile", calculator, in: closed)
        XCTAssertTrue(closed.buttons["trip-open-premium"].firstMatch.waitForExistence(timeout: 10))
        XCTAssertFalse(closed.buttons["trip-calculate"].firstMatch.exists, "The calculator is part of Premium")

        let app = try launchWithRecords(prefix: "estrada", extra: ["-AbastevoRoadCosts"])
        page("trip", tab: "profile", calculator, in: app)
        for (field, city) in [("trip-from", "Cidade Exemplo - MT"), ("trip-to", "Cidade Modelo - MT")] {
            let open = app.buttons[field].firstMatch
            reach(open, in: app)
            open.tap()
            let search = app.textFields["trip-city-search"].firstMatch
            XCTAssertTrue(search.waitForExistence(timeout: 10))
            search.tap()
            search.typeText("cidade")
            let found = app.buttons[city].firstMatch
            XCTAssertTrue(found.waitForExistence(timeout: 10))
            if field == "trip-from" { capture(app, "trip-city") }
            found.tap()
            XCTAssertTrue(search.waitForNonExistence(timeout: 10))
        }
        let source = app.staticTexts["trip-prefilled"].firstMatch
        reach(source, in: app)
        XCTAssertTrue(source.label.contains("Carro exemplo"), source.label)
        capture(app, "trip-energy")
        let calculate = app.buttons["trip-calculate"].firstMatch
        reach(calculate, in: app)
        capture(app, "trip-extras")
        calculate.tap()
        XCTAssertTrue(app.staticTexts["trip-total"].firstMatch.waitForExistence(timeout: 10))
        captureWithScroll(app, "trip-result", parts: 2)

        page("driver-road", tab: "profile", ["android.driver_hub_title"], in: app)
        for (toll, name) in [("exemplo-norte", "toll-plaza"), ("exemplo-portico", "toll-free-flow"), ("exemplo-sul", "toll-unknown")] {
            let open = app.buttons["sample-toll-" + toll].firstMatch
            reach(open, in: app)
            open.tap()
            let close = app.buttons["toll-close"].firstMatch
            XCTAssertTrue(close.waitForExistence(timeout: 10))
            XCTAssertTrue(app.staticTexts["toll-status"].firstMatch.exists)
            capture(app, name)
            close.tap()
            XCTAssertTrue(close.waitForNonExistence(timeout: 10))
        }
        let tolls = app.buttons["map-route-tolls"].firstMatch
        reach(tolls, in: app)
        capture(app, "route-tolls-row")
        tolls.tap()
        XCTAssertTrue(app.staticTexts["route-tolls-total"].firstMatch.waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["route-fuel-and-tolls"].firstMatch.exists)
        captureWithScroll(app, "route-tolls", parts: 2)
        let expense = app.buttons["route-add-expense"].firstMatch
        reach(expense, in: app)
        expense.tap()
        XCTAssertTrue(expense.waitForNonExistence(timeout: 10))
        XCTAssertTrue(app.buttons[text("android.action_back")].firstMatch.waitForExistence(timeout: 10))
        capture(app, "toll-expense")
        XCTAssertEqual(app.state, .runningForeground)
    }

    /// The rights open over the page and the full policy opens inside the app; both leave the page as it was.
    @MainActor
    private func verifyPrivacy(in app: XCUIApplication) {
        page("privacy", tab: "profile", ["android.profile_tool_privacy_title"], in: app)
        for (id, shot, close) in [("privacy.policy", "privacy-policy", "terms.reader.close"),
                                  ("privacy.rights", "privacy-rights", "privacy.rights.close")] {
            let row = app.buttons[id].firstMatch
            reach(row, in: app)
            row.tap()
            let done = app.buttons[close].firstMatch
            XCTAssertTrue(done.waitForExistence(timeout: 8), id)
            capture(app, shot)
            reach(done, in: app)
            done.tap()
            XCTAssertTrue(done.waitForNonExistence(timeout: 8), id)
        }
        XCTAssertTrue(app.buttons["privacy.revoke"].firstMatch.exists)
        app.swipeUp()
        capture(app, "privacy-consent")
        app.swipeUp()
        capture(app, "privacy-consent-2")
    }

    /// The signed-in pages of the invented account.
    @MainActor
    private func verifyAccount(in app: XCUIApplication) {
        let account = "android.profile_action_manage_account"
        page("account", tab: "profile", [account], in: app, parts: 4)
        page("account-name", tab: "profile", [account, "android.auth_edit_name"], in: app)
        page("account-email", tab: "profile", [account, "android.auth_add_recovery_email"], in: app)
        page("account-photo", tab: "profile", [account, "android.drivers_photo_change"], in: app)
        returnToTabs("profile", in: app)
        // The page of the photo keeps the bottom bar, and a tap on the chosen tab goes back to its first page.
        openProfile(in: app)
        app.swipeDown()
        app.swipeDown()
        visit("android.premium_section_title", name: "premium-active", id: "profile.premium", in: app, parts: 3) {
            let manage = app.buttons[text("android.premium_manage")].firstMatch
            reach(manage, in: app)
            manage.tap()
            capture(app, "premium-management")
            app.navigationBars.buttons.element(boundBy: 0).tap()
        }
    }

    /// The garage, its records and the driver page with invented entries, and the sheets of the road costs references.
    @MainActor
    func testVehiclePagesForVisualReview() throws {
        continueAfterFailure = true
        let app = try launchWithRecords(prefix: "garagem", extra: ["-AbastevoVehicleRecords"])
        let garage = "android.nav_vehicles"
        page("garage", tab: "explore", [garage], in: app, parts: 2)
        page("form-electric", tab: "explore", [garage, "Elétrico exemplo"], in: app, parts: 3)
        page("form", tab: "explore", [garage, "Carro exemplo"], in: app, parts: 3)
        searchSheet("consumption-search", opensWith: app.buttons[text("android.consumption_find")].firstMatch,
                    field: "consumption_search", query: "onix", finds: "onix", in: app)
        page("vehicle-charging", tab: "explore", [garage, "android.charging_explore_title"], in: app, parts: 2)
        page("entries", tab: "explore", [garage, "android.ledger_entries_title"], in: app, parts: 2)
        page("entry-form", tab: "explore", [garage, "android.ledger_entries_title", "android.ledger_entry_add_refuel"], in: app, parts: 3)
        page("month-records", tab: "explore", [garage, "android.ledger_entries_title", "android.monthly_open"], in: app, parts: 3)

        page("driver-choice", tab: "profile", ["android.driver_hub_title"], in: app, parts: 2)
        page("driver-refuel-refused", tab: "profile", ["android.driver_hub_title", "Elétrico exemplo", "android.driver_hub_quick_refuel"],
             in: app, parts: 2)
        page("driver-work", tab: "profile", ["android.driver_hub_title", "Carro exemplo", "android.driver_hub_open_work"], in: app, parts: 6)
        searchSheet("motor-oil", opensWith: app.buttons["motor_oil"].firstMatch,
                    field: "motor_oil_search", query: "modelo", finds: "Óleo Modelo", in: app)
        verifyDriverShift(in: app)
        XCTAssertEqual(app.state, .runningForeground)
    }

    /// A shift starts with its odometer, pauses, and closes only with a final reading.
    @MainActor
    private func verifyDriverShift(in app: XCUIApplication) {
        let first = app.textFields["driver_start_km"].firstMatch
        let start = app.buttons[text("driver.work.start")].firstMatch
        reach(first, in: app)
        XCTAssertFalse(start.isEnabled, "A shift needs its first odometer")
        first.tap()
        first.typeText("45620")
        reach(start, in: app)
        start.tap()
        let pause = app.buttons[text("driver.work.pause")].firstMatch
        XCTAssertTrue(pause.waitForExistence(timeout: 10))
        captureWithScroll(app, "driver-running", parts: 2)
        reach(pause, in: app)
        pause.tap()
        XCTAssertTrue(app.buttons[text("driver.work.resume")].firstMatch.waitForExistence(timeout: 10))
        capture(app, "driver-paused")
        let last = app.textFields["driver_end_km"].firstMatch
        let finish = app.buttons[text("driver.end_shift")].firstMatch
        reach(last, in: app)
        XCTAssertFalse(finish.isEnabled, "A shift needs its last odometer")
        last.tap()
        last.typeText("45650")
        reach(finish, in: app)
        finish.tap()
        XCTAssertTrue(first.waitForExistence(timeout: 10), "The next shift can start")
        capture(app, "driver-closed")
    }

    /// Opens a sheet with a search field, searches and closes it with its own button.
    @MainActor
    private func searchSheet(_ name: String, opensWith button: XCUIElement, field: String, query: String, finds result: String,
                             in app: XCUIApplication) {
        // The page was captured to its end, so the button is above.
        scroll(to: button, in: app, tries: 12) { app.swipeDown() }
        reach(button, in: app)
        button.tap()
        let search = app.textFields[field].firstMatch
        XCTAssertTrue(search.waitForExistence(timeout: 10), name)
        search.tap()
        search.typeText(query)
        let found = app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS[c] %@", result)).firstMatch
        XCTAssertTrue(found.waitForExistence(timeout: 10), name)
        capture(app, name)
        app.buttons[text("android.feed_close")].firstMatch.tap()
        XCTAssertTrue(search.waitForNonExistence(timeout: 10), name)
    }

    /// The company and signed-in pages with an invented account, company and records, to compare with the Android captures.
    @MainActor
    private func verifyCompanyInvitation(in app: XCUIApplication, hub: String) {
        page("pilot", tab: "profile", [hub, "android.enterprise_context_invitation"], in: app)
        let apply = app.buttons["company.pilot.apply"].firstMatch
        reach(apply, in: app)
        XCTAssertTrue(app.buttons["company.pilot.lookup"].firstMatch.exists)
        XCTAssertTrue(app.staticTexts[text("android.enterprise_pilot_apply_title")].firstMatch.exists)
        // The code opens a company, so the field hides it.
        let entry = app.secureTextFields.firstMatch
        reach(entry, in: app)
        entry.tap()
        entry.typeText("X")
        XCTAssertTrue(app.buttons["company.pilot.apply"].firstMatch.waitForNonExistence(timeout: 5))
    }

    @MainActor
    private func verifyTrackingPages(in app: XCUIApplication, hub: String) {
        page("tracking", tab: "profile", [hub, "android.enterprise_tracking_indicator_open"], in: app)
        XCTAssertTrue(app.staticTexts[text("android.enterprise_tracking_mine_now_inactive")].firstMatch.waitForExistence(timeout: 10))
        // What is collected comes first, as on Android, so the company's policy is further down.
        let policy = app.staticTexts[text("android.enterprise_tracking_policy_expected")].firstMatch
        reach(policy, in: app)
        capture(app, "tracking-policy")
        let refresh = app.buttons[text("android.enterprise_tracking_policy_refresh")].firstMatch
        XCTAssertTrue(refresh.waitForExistence(timeout: 10))
        XCTAssertFalse(refresh.isEnabled, "A simulator fixture must not contact a real company")
        let history = app.staticTexts[text("android.enterprise_tracking_cause_permission_revoked")].firstMatch
        reach(history, in: app)
        XCTAssertTrue(history.waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts[text("android.enterprise_tracking_indicator_approximate")].firstMatch.exists)
        let positions = app.staticTexts["company.tracking.fixes.pending"].firstMatch
        let batches = app.staticTexts["company.tracking.batches"].firstMatch
        reach(batches, in: app)
        XCTAssertEqual(positions.label, String(format: text("android.enterprise_tracking_pending"), Int64(0)))
        XCTAssertEqual(batches.label, String(format: text("android.enterprise_tracking_batches"), Int64(1), Int64(0)))
        let savedEnd = app.staticTexts["company.tracking.status.gps.session.end"].firstMatch
        reach(savedEnd, in: app)
        XCTAssertEqual(savedEnd.label, text("android.enterprise_sync_saved"))
        let accepted = app.staticTexts["company.tracking.status.gps.session.start"].firstMatch
        XCTAssertTrue(accepted.waitForExistence(timeout: 5))
        XCTAssertEqual(accepted.label, text("android.enterprise_sync_accepted"))
        capture(app, "tracking-history")
        page("tracking-privacy", tab: "profile", [hub, "android.enterprise_tracking_indicator_open",
                                                  "enterprise.tracking.privacy"], in: app, parts: 2)
        // The full localized paragraph can exceed XCTest's 128-character identifier limit.
        let expectedRetention = text("enterprise.tracking.retention.body")
        let retention = app.staticTexts.matching(NSPredicate(format: "label == %@", expectedRetention)).firstMatch
        for _ in 0..<3 where !retention.exists { app.swipeUp() }
        XCTAssertTrue(retention.waitForExistence(timeout: 5))
        XCTAssertFalse(app.buttons[text("android.enterprise_tracking_policy_refresh")].firstMatch.exists)
    }

    @MainActor
    func testApprovedPilotKeepsManualEntryAndOmitsCompanyMediaAndTracking() throws {
        let app = try launch(
            language: "pt-BR", prefix: "piloto", textSize: "UICTContentSizeCategoryL",
            extra: ["-AbastevoInterfaceTestData", "-AbastevoInterfaceTestCompany", "-AbastevoInterfaceTestPilot"]
        )
        XCTAssertTrue(app.buttons[text("android.detour_stations")].waitForExistence(timeout: 30))
        dismissSystemAlert()
        let hub = "android.enterprise_invitation_entry"
        page("inicio", tab: "profile", [hub, "Entrar em Transportadora Exemplo"], in: app)
        let notice = app.descendants(matching: .any)["company.mode.PILOT"].firstMatch
        XCTAssertTrue(notice.waitForExistence(timeout: 8))
        XCTAssertFalse(app.buttons["company.panel.open"].firstMatch.exists)
        let assets = app.buttons[text("android.enterprise_assets_open")].firstMatch
        reach(assets, in: app)
        XCTAssertFalse(app.buttons[text("android.enterprise_tracking_indicator_open")].firstMatch.exists)
        page("abastecimento", tab: "profile",
             [hub, "android.enterprise_fuelings_open_list", "android.enterprise_fuelings_new", "Caminhão exemplo"], in: app)
        let save = app.buttons["enterprise-fueling-save"].firstMatch
        reach(save, in: app)
        XCTAssertFalse(app.buttons[text("enterprise.receipt.take_photo")].firstMatch.exists)
        XCTAssertFalse(app.buttons[text("enterprise.receipt.choose_photo")].firstMatch.exists)
        capture(app, "manual")
    }

    @MainActor
    func testCompanyTripPagesForVisualReview() throws {
        continueAfterFailure = true
        let app = try launchCompany()
        openProfile(in: app)
        captureWithScroll(app, "profile", parts: 2)
        verifyAccount(in: app)
        page("contributions", tab: "profile", ["android.profile_tool_contributions_title"], in: app)

        page("chooser", tab: "profile", [hub], in: app, parts: 2)
        verifyCompanyInvitation(in: app, hub: hub)
        page("home", tab: "profile", [hub, "Entrar em Transportadora Exemplo"], in: app, parts: 4)
        XCTAssertTrue(app.staticTexts[text("android.enterprise_panel_team")].firstMatch.waitForExistence(timeout: 6))
        XCTAssertTrue(app.buttons["company.panel.open"].firstMatch.exists)
        verifyTrackingPages(in: app, hub: hub)
        verifyCompanyMemberPages(in: app)
        page("trips", tab: "profile", [hub, "android.enterprise_trips_open"], in: app, parts: 3)
        verifyTripStart(in: app)
        page("trip", tab: "profile", trip, in: app, parts: 6)
        page("trip-event", tab: "profile", trip + ["android.enterprise_trips_add_event"], in: app)
        page("trip-problem", tab: "profile", trip + ["android.enterprise_incident_new"], in: app, parts: 2)
        page("trip-finish", tab: "profile", trip + ["android.enterprise_trips_finish"], in: app)
        let mission = [hub, "android.enterprise_trips_open", "android.enterprise_missions_open"]
        page("mission", tab: "profile", mission, in: app, parts: 2)
        verifyMissionDecline(in: app)
        // The text of the company is only searched. The driver picks the place before there is a route
        // (Android `NativeRouteSheet.kt`, `initialDestinationQuery`).
        page("mission-navigate", tab: "profile", mission + ["android.enterprise_route_navigate"], in: app)
        XCTAssertEqual(app.searchFields.firstMatch.value as? String, "Filial Modelo, Avenida Modelo, 900")
        XCTAssertFalse(app.buttons["map.route.close"].firstMatch.exists)
        verifyReturnedTrip(in: app)
        verifySignOutQuestion(in: app)
        XCTAssertEqual(app.state, .runningForeground)
    }

    /// The member's own payments and notices, and the choice of another company over the company in use.
    @MainActor
    private func verifyCompanyMemberPages(in app: XCUIApplication) {
        page("reimbursements", tab: "profile", [hub, "android.enterprise_reimbursements_open"], in: app, parts: 2)
        let total = app.descendants(matching: .any)["enterprise-reimbursement-total"].firstMatch
        scroll(to: total, in: app, tries: 8) { app.swipeDown() }
        XCTAssertTrue(total.exists)
        page("notices", tab: "profile", [hub, "android.enterprise_notices_open"], in: app, parts: 2)
        page("home-again", tab: "profile", [hub], in: app)
        verifyCompanyReadAgain(in: app)
        let change = app.buttons["enterprise-context-switch"].firstMatch
        reach(change, in: app)
        change.tap()
        let close = app.buttons["enterprise-context-close"].firstMatch
        XCTAssertTrue(app.buttons["enterprise-context-personal"].firstMatch.waitForExistence(timeout: 10))
        capture(app, "company-switch")
        reach(close, in: app)
        close.tap()
        XCTAssertTrue(close.waitForNonExistence(timeout: 10))
    }

    /// The departure checklist opens over the start and informs it; one that is not finished does not stop the trip.
    @MainActor
    private func verifyTripStart(in app: XCUIApplication) {
        let start = app.buttons["enterprise-trip-start"].firstMatch
        reach(start, in: app)
        start.tap()
        let car = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Utilitário exemplo")).firstMatch
        XCTAssertTrue(car.waitForExistence(timeout: 10))
        reach(car, in: app)
        car.tap()
        let open = app.buttons["enterprise-trip-departure-open"].firstMatch
        XCTAssertTrue(open.waitForExistence(timeout: 10))
        captureWithScroll(app, "trip-start", parts: 2)
        reach(open, in: app)
        open.tap()
        let begin = app.buttons["enterprise-checklist-start"].firstMatch
        XCTAssertTrue(begin.waitForExistence(timeout: 10))
        reach(begin, in: app)
        begin.tap()
        XCTAssertTrue(app.staticTexts["enterprise-checklist-progress"].firstMatch.waitForExistence(timeout: 10))
        capture(app, "trip-start-checklist")
        let close = app.buttons["enterprise-trip-departure-close"].firstMatch
        reach(close, in: app)
        close.tap()
        XCTAssertTrue(close.waitForNonExistence(timeout: 10))
        let reading = app.textFields[text("android.enterprise_trips_departure_value")].firstMatch
        reach(reading, in: app)
        reading.tap()
        reading.typeText("48100")
        XCTAssertTrue(app.buttons["enterprise-trip-save-start"].firstMatch.isEnabled, "An unfinished checklist must not stop the start")
    }

    /// Leaving the app keeps the company and its records, and says that they need to be confirmed again.
    @MainActor
    private func verifyCompanyReadAgain(in app: XCUIApplication) {
        XCUIDevice.shared.press(.home)
        XCTAssertTrue(app.wait(for: .runningBackground, timeout: 15) || app.state == .runningBackgroundSuspended)
        app.activate()
        let confirm = app.buttons["enterprise-context-reconfirm"].firstMatch
        XCTAssertTrue(confirm.waitForExistence(timeout: 15))
        XCTAssertTrue(app.buttons["enterprise-context-switch"].firstMatch.exists)
        capture(app, "home-unconfirmed")
        reach(confirm, in: app)
        confirm.tap()
        XCTAssertTrue(confirm.waitForNonExistence(timeout: 10))
    }

    /// The mission on the screen can be declined only with a reason, and a cancel changes nothing.
    @MainActor
    private func verifyMissionDecline(in app: XCUIApplication) {
        let decline = app.buttons["enterprise-mission-decline"].firstMatch
        reach(decline, in: app)
        decline.tap()
        let save = app.buttons["enterprise-mission-save-decline"].firstMatch
        XCTAssertTrue(save.waitForExistence(timeout: 10))
        XCTAssertFalse(save.isEnabled, "A decline without a reason must not be possible")
        capture(app, "mission-decline")
        app.buttons[text("android.enterprise_trips_cancel")].firstMatch.tap()
        XCTAssertTrue(save.waitForNonExistence(timeout: 10))
        XCTAssertTrue(decline.waitForExistence(timeout: 10))
    }

    /// The company returned the finished trip: the reason, who acts next and the note that answers it.
    @MainActor
    private func verifyReturnedTrip(in app: XCUIApplication) {
        page("trips-again", tab: "profile", [hub, "android.enterprise_trips_open"], in: app)
        let finished = app.buttons.matching(NSPredicate(format: "label == %@", text("android.enterprise_trips_open_trip"))).element(boundBy: 1)
        reach(finished, in: app)
        finished.tap()
        let refresh = app.buttons["enterprise-trip-review-refresh"].firstMatch
        reach(refresh, in: app)
        refresh.tap()
        let note = app.buttons["enterprise-trip-note"].firstMatch
        XCTAssertTrue(note.waitForExistence(timeout: 10))
        reach(note, in: app)
        capture(app, "trip-returned")
        note.tap()
        XCTAssertTrue(app.buttons["enterprise-trip-save-note"].firstMatch.waitForExistence(timeout: 10))
        capture(app, "trip-note")
        app.buttons[text("android.enterprise_trips_cancel")].firstMatch.tap()
        XCTAssertTrue(app.buttons["enterprise-trip-save-note"].firstMatch.waitForNonExistence(timeout: 10))
    }

    /// The account holds an open trip and unsent records, so leaving asks twice and a cancel keeps everything.
    @MainActor
    private func verifySignOutQuestion(in app: XCUIApplication) {
        page("account-again", tab: "profile", ["android.profile_action_manage_account"], in: app)
        let logout = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", text("android.auth_logout"))).firstMatch
        reach(logout, in: app)
        logout.tap()
        let leave = app.buttons["sign-out-leave"].firstMatch
        XCTAssertTrue(leave.waitForExistence(timeout: 10))
        capture(app, "sign-out-trip")
        leave.tap()
        XCTAssertTrue(app.buttons["sign-out-send"].firstMatch.waitForExistence(timeout: 10))
        capture(app, "sign-out-work")
        let cancel = app.buttons["sign-out-cancel"].firstMatch
        reach(cancel, in: app)
        cancel.tap()
        XCTAssertTrue(cancel.waitForNonExistence(timeout: 10))
        XCTAssertTrue(logout.waitForExistence(timeout: 10), "A cancelled question keeps the account signed in")
    }

    @MainActor
    func testCompanyCostPagesForVisualReview() throws {
        continueAfterFailure = true
        let app = try enterCompany()
        page("fuelings", tab: "profile", [hub, "android.enterprise_fuelings_open_list"], in: app, parts: 2)
        page("fueling-vehicle", tab: "profile", [hub, "android.enterprise_fuelings_open_list", "android.enterprise_fuelings_new"], in: app)
        page("fueling-new", tab: "profile", [hub, "android.enterprise_fuelings_open_list", "android.enterprise_fuelings_new", vehicle],
             in: app, parts: 4)
        page("expenses", tab: "profile", [hub, "android.enterprise_expenses_open_list"], in: app, parts: 2)
        page("expense", tab: "profile", [hub, "android.enterprise_expenses_open_list", "android.enterprise_expenses_open"], in: app, parts: 2)
        page("expense-new", tab: "profile", [hub, "android.enterprise_expenses_open_list", "android.enterprise_expenses_new", vehicle],
             in: app, parts: 3)
        page("assets", tab: "profile", [hub, "android.enterprise_assets_open"], in: app)
        page("asset", tab: "profile", [hub, "android.enterprise_assets_open", vehicle], in: app, parts: 3)
        XCTAssertEqual(app.state, .runningForeground)
    }

    @MainActor
    func testCompanyRecordPagesForVisualReview() throws {
        continueAfterFailure = true
        let app = try enterCompany()
        page("queue", tab: "profile", [hub, "android.enterprise_sync_open"], in: app, parts: 3)
        let decided = NSPredicate(format: "label CONTAINS %@", text("android.enterprise_sync_review_refused"))
        let refused = app.buttons.matching(decided).firstMatch
        reach(refused, in: app)
        refused.tap()
        let hide = app.buttons["enterprise-sync-hide"]
        XCTAssertTrue(hide.waitForExistence(timeout: 10))
        captureWithScroll(app, "queue-record", parts: 2)
        reach(hide, in: app)
        hide.tap()
        let confirm = app.alerts.buttons[text("android.enterprise_sync_hide_confirm")]
        XCTAssertTrue(confirm.waitForExistence(timeout: 10))
        capture(app, "queue-hide")
        confirm.tap()
        XCTAssertTrue(app.staticTexts[text("android.enterprise_sync_hidden")].waitForExistence(timeout: 10))
        app.navigationBars.buttons.element(boundBy: 0).tap()
        let history = app.buttons["enterprise-sync-mode-history"]
        scroll(to: history, in: app, tries: 8) { app.swipeDown() }
        history.tap()
        captureWithScroll(app, "queue-history", parts: 2)

        // The older fueling was accepted, and the invented company returned it for correction.
        page("fueling-list-again", tab: "profile", [hub, "android.enterprise_fuelings_open_list"], in: app)
        let received = app.buttons.matching(NSPredicate(format: "label == %@", text("android.enterprise_fuelings_open"))).element(boundBy: 1)
        reach(received, in: app)
        received.tap()
        let refresh = app.buttons["enterprise-fueling-review-refresh"]
        reach(refresh, in: app)
        refresh.tap()
        let correct = app.buttons["enterprise-fueling-correct"]
        XCTAssertTrue(correct.waitForExistence(timeout: 10))
        app.swipeDown()
        captureWithScroll(app, "fueling-returned", parts: 2)
        reach(correct, in: app)
        correct.tap()
        XCTAssertTrue(app.buttons["enterprise-fueling-correction-sign"].waitForExistence(timeout: 10))
        capture(app, "fueling-correction")

        page("trip-route", tab: "profile", trip + ["Filial Modelo"], in: app)
        dismissSystemAlert()
        captureWithScroll(app, "trip-route-refused", parts: 2)

        verifyChecklistRun(in: app)
        XCTAssertEqual(app.state, .runningForeground)
    }

    /// Leaving the questions loses no answer, and the finished checklist shows the result of this device.
    @MainActor
    private func verifyChecklistRun(in app: XCUIApplication) {
        let moment = [hub, "android.enterprise_checklists_open", vehicle]
        let departure = moment + ["android.enterprise_checklists_context_departure"]
        page("checklist-moment", tab: "profile", moment, in: app)
        page("checklist", tab: "profile", departure, in: app)
        let start = app.buttons["enterprise-checklist-start"]
        reach(start, in: app)
        start.tap()
        let wrong = app.buttons[text("android.enterprise_checklists_answer_not_ok")].firstMatch
        XCTAssertTrue(wrong.waitForExistence(timeout: 10))
        reach(wrong, in: app)
        wrong.tap()
        captureWithScroll(app, "checklist-questions", parts: 3)

        page("checklist-kept", tab: "profile", departure, in: app)
        let progress = app.staticTexts["enterprise-checklist-progress"].firstMatch
        reach(progress, in: app)
        XCTAssertEqual(progress.label, String(format: text("android.enterprise_checklists_progress"), Int64(1), Int64(3)))
        let right = app.buttons.matching(NSPredicate(format: "label == %@", text("android.enterprise_checklists_answer_ok")))
        for question in 1...2 {
            let answer = right.element(boundBy: question)
            reach(answer, in: app)
            answer.tap()
        }
        let complete = app.buttons["enterprise-checklist-complete"].firstMatch
        XCTAssertTrue(complete.waitForExistence(timeout: 10))
        XCTAssertFalse(complete.isEnabled, "A critical problem must be acknowledged first")
        let acknowledge = app.switches[text("android.enterprise_checklists_acknowledge")].firstMatch
        reach(acknowledge, in: app)
        acknowledge.tap()
        reach(complete, in: app)
        complete.tap()
        XCTAssertTrue(app.staticTexts["enterprise-checklist-saved"].firstMatch.waitForExistence(timeout: 10))
        captureWithScroll(app, "checklist-result", parts: 2)
        XCTAssertTrue(progress.waitForNonExistence(timeout: 5))
    }

    /// The introduction page by page, the city question and the city list before any survey is on the device.
    @MainActor
    func testFirstStepsForVisualReview() throws {
        let app = try launch(language: "pt-BR", prefix: "inicio", textSize: "UICTContentSizeCategoryL",
                             extra: ["-AbastevoInterfaceTestFirstRun"])
        let consent = app.switches[text("android.terms_gate_check")]
        XCTAssertTrue(consent.waitForExistence(timeout: 25))
        reach(consent, in: app)
        consent.coordinate(withNormalizedOffset: CGVector(dx: 0.93, dy: 0.5)).tap()
        let accept = app.buttons[text("android.terms_gate_accept")]
        reach(accept, in: app)
        capture(app, "termos-marcados")
        accept.tap()

        let tour = app.buttons[text("android.onboarding_take_tour")].firstMatch
        XCTAssertTrue(tour.waitForExistence(timeout: 20))
        tour.tap()
        for (key, shot) in [("android.onboarding_title_offline", "sem-internet"),
                            ("android.onboarding_title_contribute", "contribuir"), ("android.onboarding_premium_title", "premium")] {
            XCTAssertTrue(app.staticTexts[text(key)].firstMatch.waitForExistence(timeout: 10), key)
            capture(app, shot)
            let next = app.buttons[text("android.action_next")].firstMatch
            reach(next, in: app)
            next.tap()
        }
        let start = app.buttons[text("android.onboarding_action_get_started")].firstMatch
        XCTAssertTrue(start.waitForExistence(timeout: 10))
        capture(app, "pronto")
        start.tap()

        // The city can be answered while the survey is still on its way, or without one.
        let choose = app.buttons[text("android.onboarding_setup_manual")].firstMatch
        XCTAssertTrue(choose.waitForExistence(timeout: 20))
        capture(app, "cidade")
        reach(choose, in: app)
        choose.tap()
        XCTAssertTrue(app.staticTexts[text("android.location_picker_title")].firstMatch.waitForExistence(timeout: 20))
        capture(app, "estados")
        XCTAssertEqual(app.state, .runningForeground)
    }

    /// A tap on a bar of the trend writes its week and price under the chart.
    @MainActor
    private func captureChosenBar(in app: XCUIApplication) {
        let chart = app.otherElements[text("android.a11y_price_trend_chart")].firstMatch
        XCTAssertTrue(chart.waitForExistence(timeout: 10))
        let bar = chart.buttons.firstMatch
        XCTAssertTrue(bar.waitForExistence(timeout: 5))
        bar.tap()
        XCTAssertTrue(bar.isSelected)
        capture(app, "history-week")
    }

    @MainActor
    private func launchInner() throws -> XCUIApplication {
        try launchWithRecords(prefix: "interna")
    }

    @MainActor
    private func launchCompany() throws -> XCUIApplication {
        try launchWithRecords(prefix: "empresa", extra: ["-AbastevoInterfaceTestCompany"])
    }

    /// The choice of company lasts for one launch, so every walk that starts inside it chooses first.
    @MainActor
    private func enterCompany() throws -> XCUIApplication {
        let app = try launchCompany()
        page("entered", tab: "profile", [hub, "Entrar em Transportadora Exemplo"], in: app)
        return app
    }

    @MainActor
    private func launchWithRecords(prefix: String, extra: [String] = []) throws -> XCUIApplication {
        let app = try launch(
            language: "pt-BR", prefix: prefix, textSize: "UICTContentSizeCategoryL", extra: ["-AbastevoInterfaceTestData"] + extra
        )
        XCTAssertTrue(app.buttons[text("android.detour_stations")].waitForExistence(timeout: 30))
        dismissSystemAlert()
        return app
    }

    /// The company has no tab bar, as on Android, so its pages are left one by one.
    @MainActor
    private func returnToTabs(_ tab: String, in app: XCUIApplication) {
        // A page that covers the tab bar still leaves it in the tree, so it must also be free to tap.
        for _ in 0..<8 {
            let button = tabButton(tab, in: app)
            if button.exists, button.isHittable { return }
            if let close = routeClose(in: app) {
                close.tap()
                _ = close.waitForNonExistence(timeout: 5)
                continue
            }
            // The button that closes the route editor scrolls away with a long list of steps.
            if app.buttons["map.route.editor.close"].firstMatch.exists {
                app.swipeDown()
                continue
            }
            let back = app.navigationBars.buttons.element(boundBy: 0)
            guard appears(back, within: 5) else { return }
            back.tap()
        }
    }

    /// The editor lies over the route, so it leaves first.
    @MainActor
    private func routeClose(in app: XCUIApplication) -> XCUIElement? {
        ["map.route.editor.close", "map.route.close"].map { app.buttons[$0].firstMatch }.first { $0.exists && $0.isHittable }
    }

    /// Starts at a tab, taps each button in turn and records the page it reaches. One that could not be opened
    /// does not stop the next ones.
    @MainActor
    private func page(
        _ name: String, tab: String, _ path: [String], in app: XCUIApplication, parts: Int = 1, closesAtTheEnd: Bool = false
    ) {
        returnToTabs(tab, in: app)
        let start = tabButton(tab, in: app)
        XCTAssertTrue(appears(start, within: 10), name)
        start.tap()
        let old = app.navigationBars.firstMatch
        if old.exists { _ = old.waitForNonExistence(timeout: 3) }
        // An alert that was already on the screen took the tap.
        if dismissSystemAlert(within: 0) { start.tap() }
        // A simulator that has just started can lose the tap, and every step would then look in the wrong tab.
        if !becomesLit(tab, in: app) { tabButton(tab, in: app).tap() }
        for key in path {
            // A path step is a copy key, or the name of something invented. "*" finds it inside a longer label,
            // as in a forum card, which starts with the author.
            let inside = key.hasPrefix("*")
            let title = inside ? String(key.dropFirst()) : key.contains(".") ? text(key) : key
            let button = app.buttons.matching(NSPredicate(format: inside ? "label CONTAINS %@" : "label BEGINSWITH %@", title)).firstMatch
            _ = appears(button, within: 5)
            scroll(to: button, in: app, tries: 8) { app.swipeUp() }
            // A slow simulator draws the row after the page has scrolled past it.
            scroll(to: button, in: app, tries: 8) { app.swipeDown() }
            guard button.exists, button.isHittable else {
                XCTFail("\(name) does not show \(title)")
                capture(app, "\(name)-missing")
                return
            }
            guard tapDestination(key, button: button, in: app) else { return }
        }
        // A route covers the screen with its map and leaves by its own button, as on Android.
        if ["trip-route", "saved-route"].contains(name) {
            XCTAssertTrue(app.buttons["map.route.close"].firstMatch.waitForExistence(timeout: 15)
                || app.buttons["map.route.editor.close"].firstMatch.waitForExistence(timeout: 5), "\(name) must show the way back")
            captureWithScroll(app, name, parts: parts)
            return
        }
        let bar = app.navigationBars.firstMatch
        XCTAssertTrue(bar.waitForExistence(timeout: 10), name)
        let ways = bar.buttons.allElementsBoundByIndex.filter {
            closesAtTheEnd ? $0.frame.midX > bar.frame.width * 2 / 3 : $0.frame.midX < bar.frame.width / 3
        }
        XCTAssertEqual(ways.count, 1, "\(name) must show one way back")
        captureWithScroll(app, name, parts: parts)
        expectBlackBar(name, in: app)
    }

    /// The tab that the bar of an inner page keeps lit, as Android's `NavigationTab.fromRoute` does. Nil on a page that
    /// belongs to no tab. A pushed page needs a moment to take the place of the one before it.
    @MainActor
    private func expectLitTab(_ key: String?, on name: String, in app: XCUIApplication) {
        let tabs = ["explore", "community", "map", "profile"]
        var lit: [String] = []
        for _ in 0..<10 {
            lit = tabs.filter { tab in
                app.buttons.matching(identifier: text("android.nav_\(tab)")).allElementsBoundByIndex
                    .contains { $0.isSelected && $0.isHittable }
            }
            if lit == [key].compactMap({ $0 }) { return }
            Thread.sleep(forTimeInterval: 0.3)
        }
        XCTFail("\(name) must light \(key ?? "no tab"), not \(lit)")
    }

    /// Page bars are solid black. One without a color of its own lets the page through as gray (86 of 255 over a light
    /// page), so both edges of its picture are read, below the round corners of a sheet and beside its buttons. The
    /// contributors have a dark green bar, with 16 as its brightest channel.
    @MainActor
    private func expectBlackBar(_ name: String, in app: XCUIApplication) {
        let bar = app.navigationBars.firstMatch
        guard bar.waitForExistence(timeout: 10), let picture = bar.screenshot().image.cgImage else {
            return XCTFail("\(name) has no page bar")
        }
        for x in [5, picture.width - 6] {
            let place = CGRect(x: x, y: picture.height * 9 / 10, width: 1, height: 1)
            var color = [UInt8](repeating: 255, count: 4)
            color.withUnsafeMutableBytes { bytes in
                guard let pixel = picture.cropping(to: place) else { return }
                CGContext(
                    data: bytes.baseAddress, width: 1, height: 1, bitsPerComponent: 8, bytesPerRow: 4,
                    space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
                )?.draw(pixel, in: CGRect(x: 0, y: 0, width: 1, height: 1))
            }
            XCTAssertLessThanOrEqual(color.prefix(3).max() ?? 255, 20, "The bar of \(name) must be black, not \(color)")
        }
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
        let app = try launch(language: language, prefix: "\(language)-\(dark ? "dark" : "light")", textSize: textSize,
                             extra: ["-AbastevoInterfaceTestFirstRun"])

        let prices = app.buttons[text("android.onboarding_view_prices")]
        let consent = app.switches[text("android.terms_gate_check")]
        if consent.waitForExistence(timeout: 20) {
            capture(app, "1-terms")
            if language == "pt-BR" {
                for (key, title, shot) in [("android.terms_gate_read_terms", "Termos de Uso e Moderação", "termos"),
                                           ("android.terms_gate_read_privacy", "Política de Privacidade", "privacidade")] {
                    let read = app.buttons[text(key)].firstMatch
                    reach(read, in: app)
                    read.tap()
                    let close = app.buttons["terms.reader.close"].firstMatch
                    XCTAssertTrue(close.waitForExistence(timeout: 8))
                    XCTAssertTrue(app.staticTexts[title].firstMatch.waitForExistence(timeout: 8))
                    capture(app, shot)
                    close.tap()
                    XCTAssertTrue(close.waitForNonExistence(timeout: 8))
                }
            }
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
        open("android.contributors_entry_title", closing: "android.feed_close", in: app)
        // Explore shows its own shortcuts only after a survey, so the stations page opens from Profile.
        for key in [
            "android.profile_tool_settings_title", "android.profile_tool_stations_title",
        ] {
            open(key, in: app)
        }
        open("android.premium_section_title", id: "profile.premium", in: app)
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
        // A button that leaves the screen after the list was read has no frame, and asking for it fails the test.
        let placed = matches.allElementsBoundByIndex.compactMap { button in
            (try? button.snapshot()).map { (button: button, middle: $0.frame.midY) }
        }
        return placed.max { $0.middle < $1.middle }?.button ?? matches.firstMatch
    }

    @MainActor
    private func becomesLit(_ key: String, in app: XCUIApplication) -> Bool {
        for _ in 0..<10 {
            let button = tabButton(key, in: app)
            if button.exists, button.isSelected { return true }
            Thread.sleep(forTimeInterval: 0.3)
        }
        return false
    }

    @MainActor
    private func openProfile(in app: XCUIApplication) {
        let tab = tabButton("profile", in: app)
        XCTAssertTrue(tab.waitForExistence(timeout: 10))
        tab.tap()
    }

    /// The button whose label starts with this copy. A card whose title joins two texts has an identifier instead.
    @MainActor
    private func destination(_ title: String, id: String?, in app: XCUIApplication) -> XCUIElement {
        if let id { return app.buttons[id].firstMatch }
        return app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", title)).firstMatch
    }

    /// Opens a destination whose button starts with this copy, records it and returns.
    @MainActor
    private func open(
        _ key: String, id: String? = nil, closing: String = "android.action_back", in app: XCUIApplication
    ) {
        let title = text(key)
        let button = destination(title, id: id, in: app)
        reach(button, in: app)
        button.tap()
        let close = app.buttons[text(closing)].firstMatch
        XCTAssertTrue(close.waitForExistence(timeout: 10), title)
        capture(app, "8-\(key.split(separator: ".").last ?? "screen")")
        close.tap()
        XCTAssertTrue(close.waitForNonExistence(timeout: 10), title)
    }

    /// XCUITest can report a shortcut as hittable when only the edge above a tab is visible.
    @MainActor
    private func tapDestination(_ key: String, button: XCUIElement, in app: XCUIApplication) -> Bool {
        let shortcuts = ["android.nav_location", "android.nav_history", "android.nav_stations",
                         "android.nav_vehicles", "android.nav_settings"]
        guard shortcuts.contains(key) else {
            button.tap()
            return true
        }
        let tab = tabButton("explore", in: app)
        for attempt in 0...4 {
            if tab.exists, button.exists, button.isHittable {
                let frame = button.frame
                if !frame.isEmpty, frame.maxY < tab.frame.minY, app.frame.contains(frame) {
                    button.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).tap()
                    return true
                }
            }
            if attempt < 4 { app.swipeUp(velocity: .slow) }
        }
        capture(app, "covered-\(key)")
        XCTFail("Could not reveal \(key) above the tab bar")
        return false
    }

    /// The three steps of a contribution. The simulator has no camera, so a drawn board stands in for the photo.
    @MainActor
    private func photographPrices(in app: XCUIApplication) {
        app.swipeDown()
        // The community card behind this page has the same name, in capitals.
        let station = app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Posto Exemplo Centro")).firstMatch
        reach(station, in: app)
        station.tap()
        let camera = app.buttons["capture-photo"].firstMatch
        XCTAssertTrue(camera.waitForExistence(timeout: 5), "The chosen station must offer the camera")
        capture(app, "capture-station")
        reach(camera, in: app)
        camera.tap()
        let shutter = app.buttons["capture-shutter"].firstMatch
        XCTAssertTrue(shutter.waitForExistence(timeout: 10), "The camera must show its shutter")
        capture(app, "capture-camera")
        shutter.tap()
        let add = app.buttons["add-fuel"].firstMatch
        XCTAssertTrue(add.waitForExistence(timeout: 10), "The photo must open the review")
        // The fields open when the reading ends.
        let ready = XCTNSPredicateExpectation(predicate: NSPredicate(format: "isEnabled == true"), object: add)
        XCTAssertEqual(XCTWaiter.wait(for: [ready], timeout: 40), .completed)
        XCTAssertTrue(app.buttons["send-prices"].firstMatch.exists)
        captureWithScroll(app, "capture-review", parts: 2)
        app.swipeDown()
        app.buttons[text("android.capture_enlarge")].firstMatch.tap()
        capture(app, "capture-photo")
        app.buttons[text("android.feed_close")].firstMatch.tap()
        reach(add, in: app)
        add.tap()
        capture(app, "capture-fuel")
        app.buttons[text("android.feed_close")].firstMatch.tap()
        let change = app.buttons["change-station"].firstMatch
        reach(change, in: app)
        change.tap()
        let discard = app.buttons["discard-draft"].firstMatch
        XCTAssertTrue(discard.waitForExistence(timeout: 5), "A photo is not lost without a question")
        capture(app, "capture-change")
        discard.tap()
        XCTAssertTrue(app.textFields["station-query"].firstMatch.waitForExistence(timeout: 5))
    }

    /// Opens a page, records it from the top, runs the extra steps and returns.
    @MainActor
    private func visit(
        _ key: String, name: String, id: String? = nil, in app: XCUIApplication, parts: Int = 1, then steps: () -> Void = {}
    ) {
        let title = text(key)
        let button = destination(title, id: id, in: app)
        reach(button, in: app)
        guard tapDestination(key, button: button, in: app) else { return }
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

    /// Pulls a sheet down by its handle, or taps beside it when it covers only half the screen.
    @MainActor
    private func closeSheet(showing element: XCUIElement, in app: XCUIApplication) {
        let handle = app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.12))
        handle.press(forDuration: 0.1, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.98)))
        if !element.waitForNonExistence(timeout: 3) {
            app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.08)).tap()
        }
        XCTAssertTrue(element.waitForNonExistence(timeout: 5), "The sheet must close")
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

    /// `waitForExistence` first looks after a full second, even for something that is already on the screen. A tap
    /// returns when the app is idle again, so a look right away finds the new page.
    @MainActor
    private func appears(_ element: XCUIElement, within timeout: TimeInterval) -> Bool {
        element.exists || (timeout > 0 && element.waitForExistence(timeout: timeout))
    }

    /// Every check reads the whole screen from the app, up to half a second on a full page, so it stops at the
    /// first yes. `for … where` would go on asking until the last try.
    @MainActor
    private func scroll(to element: XCUIElement, in app: XCUIApplication, tries: Int, swipe: () -> Void) {
        for _ in 0..<tries {
            if element.exists, element.isHittable, !isUnderTabBar(element, in: app) { return }
            swipe()
        }
    }

    /// A button with only its upper edge above the tab bar already counts as hittable, and a tap on its middle goes
    /// to the bar. Under a sheet the bar takes no tap, so it covers nothing there.
    @MainActor
    private func isUnderTabBar(_ element: XCUIElement, in app: XCUIApplication) -> Bool {
        let middle = element.frame.midY
        guard middle > app.frame.midY else { return false }
        // A page over the tabs has a bar of its own, and the one below it may still be in the tree.
        return app.buttons.matching(identifier: text("android.nav_explore")).allElementsBoundByIndex.contains {
            middle >= $0.frame.minY && $0.isHittable
        }
    }

    @MainActor
    private func reach(_ element: XCUIElement, in app: XCUIApplication) {
        scroll(to: element, in: app, tries: 12) { app.swipeUp() }
        scroll(to: element, in: app, tries: 12) { app.swipeDown() }
        XCTAssertTrue(element.isHittable, element.debugDescription)
    }

    /// The page may still move while a sheet and its keyboard leave, and a tap would go to where the element was.
    /// Its place counts once the keyboard is gone and two reads 0.3 s apart agree.
    @MainActor
    private func settledFrame(of element: XCUIElement, in app: XCUIApplication) -> CGRect {
        XCTAssertTrue(app.keyboards.firstMatch.waitForNonExistence(timeout: 10), "The keyboard must leave with its sheet")
        var last = element.frame
        for _ in 0..<20 {
            Thread.sleep(forTimeInterval: 0.3)
            let now = element.frame
            if now == last { return now }
            last = now
        }
        XCTFail("The element never stopped moving: \(element.debugDescription)")
        return last
    }

    /// A permission prompt belongs to the system; the app must keep working when it is declined.
    @MainActor
    @discardableResult
    private func dismissSystemAlert(within timeout: TimeInterval = 2) -> Bool {
        let alert = XCUIApplication(bundleIdentifier: "com.apple.springboard").alerts.firstMatch
        guard appears(alert, within: timeout) else { return false }
        alert.buttons.element(boundBy: alert.buttons.count - 1).tap()
        return true
    }

    @MainActor
    private func capture(_ app: XCUIApplication, _ name: String) {
        let image = XCTAttachment(screenshot: app.screenshot())
        image.name = "\(prefix)-\(name)"
        image.lifetime = .keepAlways
        add(image)
    }
}
