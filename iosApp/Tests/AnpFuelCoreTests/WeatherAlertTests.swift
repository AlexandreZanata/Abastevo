import Foundation
import XCTest
@testable import AnpFuelCore

/// B-BR-NOTIF-10 and B-BR-ROAD-09, with the cases of the Android tests.
final class WeatherAlertTests: XCTestCase {
    private let now: Int64 = 1_797_865_200_000
    private let hour: Int64 = 3_600_000
    private let curitiba = Municipality(ibgeCode: "4106902", name: "Curitiba", state: .PR)

    private func alert(
        _ id: String, _ severity: WeatherSeverity = .danger, starts: Int64? = nil, ends: Int64? = nil
    ) throws -> WeatherAlert {
        try XCTUnwrap(WeatherAlert(
            id: id, event: "Tempestade", severity: severity, startsAt: starts ?? now - 3 * hour, endsAt: ends ?? now + hour,
            risks: ["Granizo"], instructions: ["Ligue 199"], sourceUrl: nil
        ))
    }

    func testNewAlertsComeWorstFirstThenByStart() throws {
        let later = try alert("later", starts: now)
        let potential = try alert("potential", .potentialDanger)
        let great = try alert("great", .greatDanger)
        let sooner = try alert("sooner")
        XCTAssertEqual(
            WeatherAlertRule.toNotify([later, potential, great, sooner], known: [], now: now).map(\.id),
            ["great", "sooner", "later", "potential"]
        )
    }

    func testAnAlertAlreadyToldOrOverIsNotRepeated() throws {
        let ending = try alert("ending", ends: now)
        let fresh = try alert("fresh")
        let known = try alert("known")
        XCTAssertEqual(WeatherAlertRule.toNotify([ending, known, fresh, fresh], known: ["known"], now: now), [fresh])
        XCTAssertTrue(ending.isOver(now: now))
        XCTAssertFalse(fresh.isOver(now: now))
    }

    func testAnAlertNeedsAnIdAnEventAndAnEndAfterItsStart() {
        func make(_ id: String, _ event: String, _ end: Int64) -> WeatherAlert? {
            WeatherAlert(id: id, event: event, severity: .danger, startsAt: 10, endsAt: end, risks: [], instructions: [], sourceUrl: nil)
        }
        XCTAssertNil(make(" ", "Tempestade", 20))
        XCTAssertNil(make("x", "", 20))
        XCTAssertNil(make("x", "Tempestade", 10))
        XCTAssertNotNil(make("x", "Tempestade", 11))
    }

    func testTheAnswerKeepsTheWordsAndOnlyTheLinksOfTheInstitute() throws {
        func row(_ id: String, _ severity: String, _ url: String) -> String {
            """
            {"id":"\(id)","event":"Tempestade","severity":"\(severity)","starts_at":"2026-12-21T09:00:00-03:00",
            "ends_at":"2026-12-22T09:00:00-03:00","risks":["Granizo"," "],"instructions":["Ligue 199"],"source_url":"\(url)"}
            """
        }
        let rows = [
            row("1", "GREAT_DANGER", "https://alertas2.inmet.gov.br/1"),
            row("2", "SEVERE", "https://alertas2.inmet.gov.br/2"),
            row("3", "DANGER", "https://inmet.gov.br.example.com/3"),
            #"{"id":"4"}"#, "null",
        ].joined(separator: ",")
        let answer = #"{"source":"INMET","fetched_at":"2026-12-21T12:00:00Z","stale":false,"alerts":[\#(rows)]}"#
        let alerts = try WeatherAlertWire.alerts(Data(answer.utf8))
        XCTAssertEqual(alerts.map(\.id), ["1", "3"])
        XCTAssertEqual(alerts[0].severity, .greatDanger)
        XCTAssertEqual(alerts[0].startsAt, LedgerTime.parse("2026-12-21T12:00:00Z"))
        XCTAssertEqual(alerts[0].risks, ["Granizo"])
        XCTAssertEqual(alerts[0].sourceUrl?.absoluteString, "https://alertas2.inmet.gov.br/1")
        XCTAssertNil(alerts[1].sourceUrl)
        XCTAssertNil(WeatherAlertWire.instituteLink("http://alertas2.inmet.gov.br/1"))
        XCTAssertNil(WeatherAlertWire.instituteLink("https://person@inmet.gov.br/1"))
    }

    func testAFailureIsNeverReadAsNoAlerts() {
        for body in ["not json", #"{"source":"INMET"}"#, #"{"source":"OTHER","alerts":[]}"#,
                     #"{"source":"INMET","alerts":[\#(Array(repeating: "null", count: 51).joined(separator: ","))]}"#] {
            XCTAssertThrowsError(try WeatherAlertWire.alerts(Data(body.utf8)), body)
        }
        XCTAssertEqual(try WeatherAlertWire.alerts(Data(#"{"source":"INMET","stale":true,"alerts":[]}"#.utf8)), [])
    }

    func testOnlyAMunicipalityCodeIsAsked() async {
        let client = AbastevoHttpClient(environment: .preview)
        for code in ["Curitiba", "410690", "41069021", "４１０６９０２", ""] {
            do {
                _ = try await client.weatherAlerts(municipalityCode: code)
                XCTFail("asked for \(code)")
            } catch {
                XCTAssertEqual(error as? HttpClientError, .invalidRequest)
            }
        }
    }

    func testAnAlertIsToldOnceForTheChosenMunicipality() throws {
        var state = PersonalInboxState()
        state.recordWeather([try alert("54321")], city: curitiba, now: now)
        state.recordWeather([try alert("54321")], city: curitiba, now: now + hour / 2)
        let notice = try XCTUnwrap(state.local.first)
        XCTAssertEqual(state.local.count, 1)
        XCTAssertEqual(notice.id, "local.weather:54321")
        XCTAssertEqual(notice.content, .weather(try alert("54321"), curitiba))
        XCTAssertEqual(notice.created, now)
        XCTAssertTrue(notice.local)
        XCTAssertEqual(try JSONDecoder().decode(PersonalNotice.self, from: JSONEncoder().encode(notice)), notice)
    }

    func testTheWorstAlertOfOneCheckIsListedFirst() throws {
        var state = PersonalInboxState()
        state.recordWeather([try alert("a", .potentialDanger), try alert("z", .greatDanger)], city: curitiba, now: now)
        XCTAssertEqual(PersonalInboxState.merge(state.local, now: now).map(\.id), ["local.weather:z", "local.weather:a"])
    }

    func testACorrectedAlertUpdatesTheNoticeWithoutTurningItUnread() throws {
        var state = PersonalInboxState()
        state.recordWeather([try alert("54321")], city: curitiba, now: now)
        state.markLocal(id: nil)
        let extended = try alert("54321", ends: now + 3 * hour)
        state.recordWeather([extended], city: curitiba, now: now + 60_000)
        XCTAssertEqual(state.local.map(\.content), [.weather(extended, curitiba)])
        XCTAssertEqual(state.local.map(\.read), [true])
        XCTAssertEqual(state.local.map(\.created), [now])
    }

    func testAnAlertLeavesTheInboxWhenItIsOver() throws {
        var state = PersonalInboxState()
        state.recordWeather([try alert("54321")], city: curitiba, now: now)
        XCTAssertEqual(PersonalInboxState.merge(state.local, now: now + hour - 1).count, 1)
        XCTAssertTrue(PersonalInboxState.merge(state.local, now: now + hour).isEmpty)
        state.trim(now: now + hour)
        XCTAssertTrue(state.local.isEmpty)
    }

    func testTheSwitchStartsOffAndACheckWaitsThreeHours() {
        var choice = WeatherAlertChoice()
        XCTAssertFalse(choice.isOn)
        XCTAssertFalse(choice.isDue(cityCode: "4106902", now: now))
        choice.set(true)
        XCTAssertFalse(choice.isDue(cityCode: nil, now: now))
        XCTAssertTrue(choice.isDue(cityCode: "4106902", now: now))
        choice.checked(cityCode: "4106902", now: now)
        XCTAssertFalse(choice.isDue(cityCode: "4106902", now: now + 3 * hour - 1))
        XCTAssertTrue(choice.isDue(cityCode: "4106902", now: now + 3 * hour))
        XCTAssertTrue(choice.isDue(cityCode: "4106902", now: now - 1))
        XCTAssertTrue(choice.isDue(cityCode: "5107925", now: now + 1))
        choice.set(false)
        XCTAssertFalse(choice.isDue(cityCode: "5107925", now: now + 24 * hour))
        choice.set(true)
        XCTAssertTrue(choice.isDue(cityCode: "4106902", now: now + 1))
    }

    func testAnAlertRingsOnceOnTheDeviceAndLeavesItWhenOver() throws {
        var choice = WeatherAlertChoice()
        XCTAssertTrue(choice.reserveRing(try alert("54321")))
        XCTAssertFalse(choice.reserveRing(try alert("54321")))
        choice.follow([try alert("54321", ends: now + 2 * hour), try alert("silent")])
        XCTAssertEqual(choice.takeEnded(now: now + hour), [])
        XCTAssertEqual(choice.takeEnded(now: now + 2 * hour), ["54321"])
        XCTAssertEqual(choice.takeEnded(now: now + 2 * hour), [])
        XCTAssertTrue(choice.reserveRing(try alert("silent")))
        for number in 0..<150 { _ = choice.reserveRing(try alert("n\(number)")) }
        XCTAssertEqual(choice.takeEnded(now: now + hour).count, 100)
    }

    func testTheChoiceIsKeptOnTheDevice() throws {
        let suite = "weather-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let store = WeatherAlertChoiceStore(defaults: defaults)
        XCTAssertEqual(store.load(), WeatherAlertChoice())
        var choice = WeatherAlertChoice()
        choice.set(true)
        store.save(choice)
        XCTAssertEqual(WeatherAlertChoiceStore(defaults: defaults).load(), choice)
    }
}
