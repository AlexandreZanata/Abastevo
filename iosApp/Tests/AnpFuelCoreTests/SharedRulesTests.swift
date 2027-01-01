import XCTest
@testable import AnpFuelCore

/// The rules that both apps share, with the same input and the same result (B-BR-PARITY-06).
/// Android's `SharedRulesTest` reads the same files. A file that is missing here belongs to a pending
/// item of `docs/ios/parity-register.json`.
final class SharedRulesTests: XCTestCase {
    private static let files = [
        "savings-v1", "survey-weeks-v1", "contribution-v1", "premium-access-v1", "premium-coins-v1", "limits-v1",
        "format-v1", "account-input-v1", "invitation-code-v1", "price-radar-v1", "driver-work-v1", "session-arrival-v1",
    ]

    func testTheIPhoneGivesTheSharedResults() throws {
        let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().appendingPathComponent("contracts/testdata/parity")
        for name in Self.files {
            let text = try String(contentsOf: folder.appendingPathComponent(name + ".psv"), encoding: .utf8)
            let rows = text.split(separator: "\n").map(String.init).filter { !$0.hasPrefix("#") }
            XCTAssertFalse(rows.isEmpty, name)
            for row in rows {
                let cells = row.split(separator: "|", maxSplits: 2, omittingEmptySubsequences: false)
                    .map { $0.trimmingCharacters(in: CharacterSet(charactersIn: " ")) }
                XCTAssertEqual(cells.count, 3, row)
                XCTAssertEqual(try result(cells[0], cells[1]), cells[2], "\(name): \(row)")
            }
        }
    }

    private struct UnknownRule: Error { let name: String }

    private func result(_ rule: String, _ input: String) throws -> String {
        let parts = input.components(separatedBy: ";")
        switch rule {
        case "city-saving":
            guard let saving = CitySavingsRule.saving(try averages(input)) else { return "none" }
            return "\(saving.product.rawValue);\(saving.litres);\(saving.amountMilli)"
        case "ethanol-parity":
            guard let parity = CitySavingsRule.ethanolParity(try averages(input)) else { return "none" }
            return "\(parity.ratioTenths);\("\(parity.position)".uppercased())"
        case "detour":
            guard let detour = DetourSavings.compare(parts[0], parts[1], parts[2], parts[3], parts[4]) else { return "none" }
            return "\(detour.gross);\(detour.fuel);\(detour.net)"
        case "tank-cost":
            return "\(try XCTUnwrap(TankFillUseCase.totalCentavos(unitMilli: number(parts[0]), milliLiters: number(parts[1]))))"
        case "survey-stale":
            return "\(AnpOfficialRules.isStale(weekEndIso: parts[0], todayIso: parts[1]))"
        case "display-week":
            return AnpOfficialRules.displayWeek(activeWeekId: parts[0], manifests: try weeks(parts[1]).map(manifest))?.id ?? "none"
        case "previous-week":
            let current = try XCTUnwrap(AnpSurveyWeekRef(id: parts[0]))
            return AnpOfficialRules.previousWeek(current: current, weeks: try weeks(parts[1]))?.id ?? "none"
        case "price-drop":
            return "\(AnpOfficialRules.shouldNotify(current: Int64(parts[0]), previous: Int64(parts[1])))"
        case "photo-expired":
            return "\(PortablePhoto.isTransientExpired(capturedAtMillis: try number(parts[0]), nowMillis: try number(parts[1])))"
        case "photo-fits":
            return "\(PortablePhoto.fitsWireCap(try number(input)))"
        case "photo-sample":
            return "\(PortablePhoto.sampleSizeForBounds(width: Int(try number(parts[0])), height: Int(try number(parts[1]))))"
        case "photo-format":
            return "\(PortablePhoto.isSupportedIntentMime(input))"
        case "premium":
            let status = try premium(parts)
            return "\(status.isPremiumActive);\(status.onlyEarned)"
        case "radar-official":
            return ids(PriceRadar.official(
                try surveyRows(parts[4]), limit: try number(parts[0]), today: parts[1], surveyEnd: parts[2],
                announced: parts[3] == "none" ? nil : parts[3]
            ))
        case "radar-community":
            return ids(PriceRadar.community(
                try reports(parts[3]), limit: try number(parts[0]), announced: try announced(parts[2], at: try number(parts[1])),
                now: try number(parts[1]) * 1_000
            ))
        case "radar-fuels":
            return PriceRadar.fuels.map(\.rawValue).sorted().joined(separator: " ")
        case "radar-limit":
            return PriceRadar.limit(input).map { "\($0)" } ?? "none"
        case "limit":
            return "\(try XCTUnwrap(limits[input], input))"
        case "brl":
            return AnpPriceRounding.formatBrl(milli: try number(input)).replacingOccurrences(of: "\u{A0}", with: " ")
        case "session-fresh":
            return String(try PortableAuthFlowTests.reusesAccessToken(skew: number(parts[0]), elapsed: number(parts[1])))
        case "email":
            return "\(AccountInput.isEmail(typed(input)))"
        case "account-key":
            return "\(AccountInput.isAccountKey(typed(input)))"
        case "github-login":
            return "\(ProjectContributorWire.validLogin(typed(input)))"
        case "gist-id":
            return "\(ProjectContributorWire.validGist(typed(input)))"
        case "invitation":
            return "\(EnterpriseCompanyWire.isInvitationCodeComplete(typed(input)));\(EnterpriseCompanyWire.normalizeInvitationCode(typed(input)))"
        case "driver-money":
            return DriverWorkInput.centavos(typed(parts[1]), decimalMark: Character(parts[0])).map(String.init) ?? "none"
        case "driver-km":
            return DriverWorkInput.metres(typed(parts[1]), decimalMark: Character(parts[0])).map(String.init) ?? "none"
        case "driver-per-km":
            return DriverDayEarnings.centavosPerKm(netCentavos: Int64(parts[0]), metres: Int64(parts[1])).map(String.init) ?? "none"
        default:
            throw UnknownRule(name: rule)
        }
    }

    private let limits: [String: Int64] = [
        "survey.stale-days": Int64(AnpOfficialRules.staleThresholdDays),
        "history.minimum-weeks": Int64(AnpOfficialRules.minimumHistoryWeeks),
        "saving.reference-litres": Int64(CitySavingsRule.referenceLitres),
        "saving.minimum-stations": Int64(CitySavingsRule.minimumStations),
        "photo.largest-bytes": PortablePhoto.capBytes,
        "photo.longest-edge": Int64(PortablePhoto.maxEdgePixels),
        "photo.most-pixels": PortablePhoto.maxPixels,
        "photo.life-millis": PortablePhoto.transientTTLMillis,
        "photo.attempts": Int64(PortablePhoto.maxAttempts),
        "price.largest-milli": PortableMoney.maxMilli,
        "radar.most-saved": Int64(PriceRadar.mostSaved),
        "radar.survey-days": Int64(PriceRadar.surveyDays),
        "radar.notice-stations": Int64(PriceRadar.noticeStations),
        "radar.detail-stations": Int64(PriceRadar.detailStations),
        "radar.repeat-days": PriceRadar.repeatDays,
        "radar.period-hours": PriceRadar.periodHours,
    ]

    private func ids(_ stations: [RadarStation]) -> String {
        stations.isEmpty ? "none" : stations.map(\.id).joined(separator: " ")
    }

    private func cells(_ rows: String) -> [[String]] {
        rows.split(separator: " ").map { $0.split(separator: ":").map(String.init) }
    }

    private func surveyRows(_ rows: String) throws -> [RadarStation] {
        try cells(rows).map { RadarStation(id: $0[0], name: $0[0], amountMilli: try number($0[1]), seen: .collected(on: "2026-12-16")) }
    }

    private func announced(_ rows: String, at seconds: Int64) throws -> [RadarAnnouncement] {
        try cells(rows).map { RadarAnnouncement(station: $0[0], fuel: .ethanol, amountMilli: try number($0[1]), at: seconds * 1_000) }
    }

    private func reports(_ rows: String) throws -> [CachedCommunityItem] {
        try cells(rows).map { row in
            CachedCommunityItem(observation: CommunityPriceObservation(
                id: row[0], stationId: row[0], stationName: row[0], municipalityCode: "", product: .ethanol,
                amountMilli: try number(row[1]), condition: .standard, confirmations: 0, disputes: 0, helpfulCount: 0,
                notHelpfulCount: 0, observedAtLabel: "", observedEpochSeconds: try number(row[2]), hasPhotoEvidence: false
            ), expiresAtEpochSeconds: try number(row[3]))
        }
    }

    private func typed(_ text: String) -> String {
        text.replacingOccurrences(of: "\\s", with: " ").replacingOccurrences(of: "\\n", with: "\n")
    }

    private func number(_ text: String) throws -> Int64 { try XCTUnwrap(Int64(text), text) }

    private func averages(_ input: String) throws -> [AnpMunicipalityAverage] {
        try input.split(separator: " ").map { row in
            let cells = row.split(separator: ":").map(String.init)
            return AnpMunicipalityAverage(
                state: .SP, municipality: "SAO PAULO", product: try XCTUnwrap(FuelProduct(rawValue: cells[0])),
                stationCount: Int(try number(cells[3])), unit: nil, averageMilli: try number(cells[1]),
                minimumMilli: try number(cells[2]), maximumMilli: nil
            )
        }
    }

    private func weeks(_ text: String) throws -> [AnpSurveyWeekRef] {
        try text.split(separator: " ").map { try XCTUnwrap(AnpSurveyWeekRef(id: String($0))) }
    }

    private func manifest(_ week: AnpSurveyWeekRef) -> AnpWeekManifest {
        AnpWeekManifest(
            week: week, summarySource: AnpSourceFileDigest(url: "", sha256: "", bytes: 0), stationSource: nil, stationScope: nil,
            averageRowCount: 1, stationRowCount: 0, quarantinedRowCount: 0, averagesFileSha256: "", averagesFileBytes: 0,
            stationsFileSha256: nil, stationsFileBytes: nil, downloadedAtEpochSeconds: 0, publishedOnIso: nil, operationalNote: nil
        )
    }

    private func premium(_ parts: [String]) throws -> PremiumStatusWire {
        let capabilities = (0..<Int(try number(parts[1]))).map { "\"capability.\($0)\"" }.joined(separator: ",")
        let tiers = parts[2].split(separator: " ").map { "{\"tier\":\"premium\",\"source\":\"\($0)\"}" }.joined(separator: ",")
        let json = """
        {"policy_version":1,"state":"\(parts[0])","reason":"","capabilities":[\(capabilities)],"retained_data_access":true,
         "payments_configured":true,"tiers":[\(tiers)]}
        """
        return try PremiumStoreBilling.decoder().decode(PremiumStatusWire.self, from: Data(json.utf8))
    }
}
