import Foundation
import XCTest
@testable import AnpFuelCore

final class StationDossierTests: XCTestCase {
    private let stationId = "d6c74c23-63db-4c24-a2e5-408cb23bad26"

    private func fixture(_ directory: String, _ name: String) throws -> [String: Any] {
        #if SWIFT_PACKAGE
        let repo = (0..<4).reduce(URL(fileURLWithPath: #filePath)) { url, _ in url.deletingLastPathComponent() }
        let url = repo.appendingPathComponent("contracts/testdata/\(directory)/\(name).json")
        #else
        let url = try XCTUnwrap(Bundle(for: Self.self).url(forResource: name, withExtension: "json"))
        #endif
        let data = try Data(contentsOf: url)
        let shape = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        return shape["value"] as? [String: Any] ?? shape
    }

    private func data(_ object: [String: Any]) throws -> Data {
        try JSONSerialization.data(withJSONObject: object, options: .sortedKeys)
    }

    func testCanonicalAndLegacyRoutesRequireTheExactSameIdentity() throws {
        let fixture = try self.fixture("api", "station-valid")
        let cnpj = try XCTUnwrap(fixture["cnpj_normalized"] as? String)
        let canonical = StationDossierIdentity.canonical(stationId.uppercased())
        let legacy = StationDossierIdentity.legacyCNPJ(cnpj)
        let wire = try data(fixture)

        XCTAssertEqual(canonical.path, "/v1/stations/\(stationId)")
        XCTAssertEqual(legacy.path, "/v1/stations/by-cnpj/\(cnpj)")
        let byId = try StationDossierCodec.identity(wire, expected: canonical)
        let byCNPJ = try StationDossierCodec.identity(wire, expected: legacy)
        XCTAssertEqual(byId.station, byCNPJ.station)
        XCTAssertEqual(byId.station.id, stationId)
        XCTAssertNil(byId.officialAnchor, "The earlier public contract lacks an official anchor.")
        XCTAssertTrue(byId.station.pinTier.allowsMapPin)
        XCTAssertNil(StationDossierIdentity.legacyCNPJ("04218406000100").path)
        XCTAssertThrowsError(try StationDossierCodec.identity(wire, expected: .canonical(UUID().uuidString)))
        XCTAssertThrowsError(try StationDossierCodec.identity(wire, expected: .legacyCNPJ("12ABC34501DE35")))
    }

    func testRegistryFixtureNamesAndLocationClaimsDoNotGainUnsupportedAuthority() throws {
        let registry = try fixture("registry", "registry-api-sample")
        let records = try XCTUnwrap(registry["items"] as? [[String: Any]])
        for record in records {
            let cnpj = try XCTUnwrap(record["cnpj"] as? String)
            let legal = try XCTUnwrap(record["razaoSocial"] as? String)
            let trade = try XCTUnwrap(record["nomeFantasia"] as? String)
            let quality = try XCTUnwrap(record["location_quality"] as? String)
            var station = try fixture("api", "station-valid")
            station["cnpj_normalized"] = cnpj
            station["legal_name"] = legal
            station["display_name"] = trade
            station["address"] = record["endereco"]
            station["address_source"] = quality == "reviewed" ? "anp" : "cnefe"
            station["location_quality"] = quality
            station["coordinates"] = record["coordenadas"]
            if !(record["autorizacao"] is NSNull) {
                station["official"] = [
                    "source": "registry-api", "display_name": legal, "state": "SP",
                    "finished_at": try XCTUnwrap(registry["generated_at"] as? String),
                ]
            }

            let identity = StationDossierIdentity.legacyCNPJ(cnpj)
            XCTAssertNotNil(identity.path, "Keep the entire CNPJ, including letters and leading zeros.")
            let dossier = try StationDossierCodec.identity(data(station), expected: identity)
            XCTAssertEqual(dossier.station.cnpj, cnpj)
            XCTAssertEqual(dossier.station.name, trade)
            XCTAssertEqual(dossier.secondaryLegalName, legal)
            XCTAssertEqual(dossier.station.pinTier.allowsMapPin, quality == "reviewed")
            if record["autorizacao"] is NSNull {
                XCTAssertNil(dossier.officialAnchor)
            } else {
                XCTAssertEqual(dossier.officialAnchor?.source, "registry-api")
                XCTAssertNotNil(dossier.officialAnchor?.finishedDate)
            }
        }
    }

    func testDirectoryAddressDoesNotReadCoordinatesIBGEOrRepeatedLegalName() throws {
        let fields = ["street": "lat -23.55 lon -46.63", "number": "100", "municipio": "3550308/SP"]
        XCTAssertTrue(StationDossierAddress.line(fields, state: .SP).isEmpty)
        let supported = ["logradouro": "Avenida Central", "numero": "100", "bairro": "Centro", "city": "São Paulo"]
        let line = StationDossierAddress.line(supported, state: .SP)
        XCTAssertTrue(line.contains("Avenida Central, 100"))
        XCTAssertTrue(line.contains("Centro"))
        XCTAssertTrue(line.contains("São Paulo/SP"))

        var station = try fixture("api", "station-valid")
        station["legal_name"] = "  POSTO   CENTRAL  "
        station["address_source"] = "future-source"
        let parsed = try StationDossierCodec.identity(data(station), expected: .canonical(stationId))
        XCTAssertNil(parsed.secondaryLegalName)
        XCTAssertNil(parsed.addressSource)
    }

    func testMapDiscoveryFixtureRemainsListOnlyWhenLocationIsUnknown() throws {
        let corpus = try fixture("map-discovery", "cases-v1")
        let cases = try XCTUnwrap(corpus["cases"] as? [[String: Any]])
        let missing = try XCTUnwrap(cases.first { $0["id"] as? String == "MAP-C05-MISSING-COORDINATE" })
        let raw = try XCTUnwrap(missing["station"] as? [String: Any])
        let location = try XCTUnwrap(raw["location"] as? [String: Any])
        let id = try XCTUnwrap(raw["id"] as? String)
        let name = try XCTUnwrap(raw["name"] as? String)
        let quality = try XCTUnwrap(location["quality"] as? String)
        let station: [String: Any] = [
            "station_id": id, "display_name": name, "location_quality": quality,
            "coordinates": NSNull(),
        ]
        let dossier = try StationDossierCodec.identity(data(station), expected: .canonical(id))
        let expected = try XCTUnwrap(missing["expected"] as? [String: Any])
        XCTAssertEqual(dossier.station.pinTier.allowsMapPin, expected["pin"] as? Bool)
        XCTAssertEqual(dossier.station.name, name)
    }

    func testOfficialAndCommunityPriceGroupsReplayWithoutBlending() throws {
        let wire = try fixture("api", "price-groups-valid")
        let officialOnly = try StationDossierCodec.prices(data(wire), stationId: stationId)
        XCTAssertEqual(officialOnly.official.first?.amountMilli, 6_030)
        XCTAssertTrue(officialOnly.community.isEmpty)
        XCTAssertThrowsError(try StationDossierCodec.prices(data(wire), stationId: UUID().uuidString))

        let at = Date(timeIntervalSince1970: 1_790_553_600)
        let expiry = at.addingTimeInterval(60)
        let vectors = ["high-quorum", "conflicting-prices-disputed", "no-data-unknown"]
        for name in vectors {
            let corpus = try fixture("consensus", name)
            let expected = try XCTUnwrap(corpus["expect"] as? [String: Any])
            let verdict = try XCTUnwrap(expected["verdict"] as? String)
            let availability = verdict == "PRICE" ? "AVAILABLE" : verdict
            let projected: [String: Any] = [
                "source": "COMMUNITY", "availability": availability, "currency": "BRL",
                "amount_milli_brl": expected["amount_milli"] ?? NSNull(),
                "confidence": expected["confidence"] ?? "UNKNOWN",
                "freshness": expected["freshness"] ?? "UNKNOWN",
                "independent_supporters": expected["supporters"] ?? 0,
                "confirmation_count": expected["confirmations"] ?? 0,
                "algorithm_version": try XCTUnwrap(corpus["consensus_version"]), "projection_version": 1,
                "expires_at": expiry.ISO8601Format(),
            ]
            var page = wire
            var groups = try XCTUnwrap(page["items"] as? [[String: Any]])
            groups[0]["community"] = projected
            page["items"] = groups
            let parsed = try StationDossierCodec.prices(data(page), stationId: stationId)
            let community = try XCTUnwrap(parsed.community[.gasolineRegular])
            XCTAssertEqual(community.availability.rawValue, availability)
            XCTAssertEqual(community.amount(at: at), expected["amount_milli"] as? Int64)
            XCTAssertNil(community.amount(at: expiry), "An expired community amount never becomes current.")
            XCTAssertEqual(parsed.official.first?.amountMilli, 6_030)
        }
    }

    func testExplorationFixtureRefusesWrongUnitAndMixedSources() throws {
        let exploration = try fixture("mobile-expansion", "exploration-v1")
        let cases = try XCTUnwrap(exploration["cases"] as? [[String: Any]])
        let unitCase = try XCTUnwrap(cases.first { $0["id"] as? String == "cng-litre-refused" })
        let sourceCase = try XCTUnwrap(cases.first { $0["id"] as? String == "source-mixing-refused" })
        let invalidUnit = try XCTUnwrap(unitCase["value"] as? [String: Any])
        let invalidSource = try XCTUnwrap(sourceCase["value"] as? [String: Any])
        let product = try XCTUnwrap(invalidUnit["product"] as? [String: Any])
        let source = try XCTUnwrap(invalidSource["source"] as? [String: Any])
        var wire = try fixture("api", "price-groups-valid")
        var groups = try XCTUnwrap(wire["items"] as? [[String: Any]])
        groups[0]["fuel_product"] = product["fuel"]
        groups[0]["unit"] = product["unit"]
        wire["items"] = groups
        XCTAssertThrowsError(try StationDossierCodec.prices(data(wire), stationId: stationId))
        groups = try XCTUnwrap(try fixture("api", "price-groups-valid")["items"] as? [[String: Any]])
        var official = try XCTUnwrap(groups[0]["official"] as? [String: Any])
        official["source"] = source["kind"]
        groups[0]["official"] = official
        wire["items"] = groups
        XCTAssertThrowsError(try StationDossierCodec.prices(data(wire), stationId: stationId))
    }

    func testDirectorySearchNormalizationHonorsItsServerBounds() {
        XCTAssertEqual(StationDossierCodec.normalizedSearch("  São  "), "São")
        XCTAssertEqual(StationDossierCodec.normalizedSearch("  P  "), "")
        XCTAssertEqual(StationDossierCodec.normalizedSearch(String(repeating: "ó", count: 101)).unicodeScalars.count, 100)
    }
}

extension StationDossierTests {
    func testMapStationNeverSubstitutesAnotherSourceWeekProductOrExpiredPrice() throws {
        var page = try fixture("api", "price-groups-valid")
        let now = Date(timeIntervalSince1970: 1_790_553_600)
        let expiry = now.addingTimeInterval(60)
        let week = try XCTUnwrap(AnpSurveyWeekRef(startIso: "2026-09-20", endIso: "2026-09-26"))
        let next = try XCTUnwrap(AnpSurveyWeekRef(startIso: "2026-09-27", endIso: "2026-10-03"))
        let groups = try StationDossierCodec.prices(data(page), stationId: stationId)
        XCTAssertNil(MapStationPrice.community(groups.community[.gasolineRegular], now: now))
        XCTAssertEqual(MapStationPrice.official(groups.official, product: .gasolineRegular, week: week)?.amountMilli, 6_030)
        XCTAssertNil(MapStationPrice.official(groups.official, product: .gasolineRegular, week: next))
        XCTAssertNil(MapStationPrice.official(groups.official, product: .ethanol, week: week))

        var rows = try XCTUnwrap(page["items"] as? [[String: Any]])
        for offset in [-1, 1] {
            rows[0]["community"] = [
                "source": "COMMUNITY", "availability": "AVAILABLE", "currency": "BRL",
                "amount_milli_brl": 5_999, "confidence": "HIGH", "freshness": "FRESH",
                "independent_supporters": 2, "confirmation_count": 1,
                "algorithm_version": "v1", "projection_version": 1,
                "last_observation_received_at": now.addingTimeInterval(Double(offset)).ISO8601Format(),
                "expires_at": expiry.ISO8601Format(),
            ] as [String: Any]
            page["items"] = rows
            let result = try StationDossierCodec.prices(data(page), stationId: stationId)
            let quote = try XCTUnwrap(result.community[.gasolineRegular])
            XCTAssertEqual(MapStationPrice.community(quote, now: now)?.amountMilli, offset < 0 ? 5_999 : nil)
            XCTAssertNil(MapStationPrice.community(quote, now: expiry))
        }
    }

    func testMapTankQuotePreservesMilliBrlAndDoesNotMultiplyCylinderOrGasByLitres() {
        func cost(_ product: FuelProduct, _ propulsion: Propulsion = .combustion, _ capacity: Int64 = 50_500) -> Int64? {
            let vehicle = VehicleRecord(
                name: "A", propulsion: propulsion, primaryFuel: product, tankCapacityMilliLiters: capacity
            )
            return MapStationPrice.tankMilli(vehicle: vehicle, product: product, unitMilli: 5_999)
        }
        XCTAssertEqual(cost(.gasolineRegular), 302_950)
        XCTAssertNil(cost(.gasolineRegular, .electric))
        XCTAssertNil(cost(.lpgP13))
        XCTAssertNil(cost(.cng))
        XCTAssertNil(cost(.ethanol, .flex, .max))
        let vehicle = VehicleRecord(
            name: "B", propulsion: .combustion, primaryFuel: .gasolineRegular, tankCapacityMilliLiters: 45_000
        )
        XCTAssertNil(MapStationPrice.tankMilli(vehicle: vehicle, product: .dieselS10, unitMilli: 5_999))
    }

    func testMapDirectionsRequireOneReviewedFuelEntranceAndAnActiveCompletePage() throws {
        let station = try StationDossierCodec.identity(
            data(fixture("api", "station-valid")), expected: .canonical(stationId)
        ).station
        let pin = try XCTUnwrap(MapStationRoute.pin(for: station))
        let target = EvRoutePoint(latitude: pin.latitude + 0.001, longitude: pin.longitude, label: station.name)
        let now = "2026-09-28T00:00:00Z"
        let item: [String: Any] = [
            "assertion_id": UUID().uuidString.lowercased(), "kind": "FUEL_STATION", "name": "A",
            "source": "ANP", "station_uuid": stationId, "services": ["FUEL"], "location_quality": "reviewed",
            "display_point": "station", "coordinates": ["latitude_deg": String(pin.latitude), "longitude_deg": String(pin.longitude)],
            "entrance": ["latitude_deg": String(target.latitude), "longitude_deg": String(target.longitude)],
            "prices": [], "clocks": ["observed_at": now, "published_at": now, "fetched_at": now],
            "rights": ["source": "ANP", "license": "test", "attribution": "test", "source_sha256": String(repeating: "a", count: 64)],
            "capabilities": ["pin_eligible": true, "entrance_known": true],
        ]
        func entrance(_ items: [[String: Any]], status: String = "ACTIVE", cursor: Any = NSNull()) throws -> EvRoutePoint? {
            let page: [String: Any] = [
                "generation": ["id": UUID().uuidString.lowercased(), "key": "one", "source_revision": "2",
                               "status": status, "activated_at": now],
                "items": items, "next_cursor": cursor, "generated_at": now,
            ]
            return try MapStationRoute.entrance(data(page), station: station, source: .anp)
        }
        XCTAssertEqual(try entrance([item, item]), target)
        XCTAssertNil(try entrance([item], status: "REVOKED"))
        XCTAssertNil(try entrance([item], cursor: "next"))
        XCTAssertNil(try entrance([]))
        for (key, value) in [
            "source": "COMMUNITY", "station_uuid": UUID().uuidString, "services": ["CHARGING"],
            "location_quality": "osm-mapped", "capabilities": ["pin_eligible": false, "entrance_known": true],
            "entrance": ["latitude_deg": String(pin.latitude + 0.01), "longitude_deg": String(pin.longitude)],
        ] as [String: Any] {
            var refused = item
            refused[key] = value
            XCTAssertNil(try entrance([refused]), key)
        }
        var different = item
        different["entrance"] = ["latitude_deg": String(pin.latitude - 0.001), "longitude_deg": String(pin.longitude)]
        XCTAssertNil(try entrance([item, different]))
        XCTAssertThrowsError(try MapStationRoute.entrance(Data(), station: station, source: .anp))

        let query = try XCTUnwrap(MapStationRoute.query(station: station, source: .community))
        XCTAssertEqual(Set(query.map(\.name)), ["source", "limit", "min_lat", "max_lat", "min_lon", "max_lon"])
        XCTAssertEqual(query.first { $0.name == "source" }?.value, "COMMUNITY")
        XCTAssertFalse(query.contains { $0.value == station.id || $0.value == station.cnpj })
    }
}

extension StationDossierTests {
    func testStationOriginIsDistinctFromTheLongerLivedContributionClaim() {
        XCTAssertTrue(MapStationRoute.admitsOrigin(ageSeconds: 15, accuracyMeters: 100))
        XCTAssertFalse(MapStationRoute.admitsOrigin(ageSeconds: 15.001, accuracyMeters: 5))
        XCTAssertFalse(MapStationRoute.admitsOrigin(ageSeconds: -1, accuracyMeters: 5))
        XCTAssertFalse(MapStationRoute.admitsOrigin(ageSeconds: 0, accuracyMeters: 100.001))
        XCTAssertFalse(MapStationRoute.admitsOrigin(ageSeconds: 0, accuracyMeters: .nan))
    }
}

extension StationDossierTests {
    func testLateMapFixDoesNotCrossSessionsOriginsOrReentry() throws {
        let owner = try XCTUnwrap(SavedMapScope(owner: "first", origin: ApiEnvironment.staging.origin))
        let generation = UUID()
        let request = try XCTUnwrap(MapStationRoute.LocationRequest(scope: owner, generation: generation))
        XCTAssertTrue(request.matches(scope: owner, generation: generation))
        XCTAssertFalse(request.matches(scope: nil, generation: generation))
        XCTAssertFalse(request.matches(scope: owner, generation: UUID()))
        XCTAssertNil(MapStationRoute.LocationRequest(scope: nil, generation: generation))
        for changed in [
            SavedMapScope(owner: SavedMapScope.guest, origin: owner.origin),
            SavedMapScope(owner: "second", origin: owner.origin),
            SavedMapScope(owner: owner.owner, origin: ApiEnvironment.preview.origin)
        ] {
            XCTAssertFalse(request.matches(scope: try XCTUnwrap(changed), generation: generation))
        }
    }
}

extension StationDossierTests {
    func testNearbyBandUsesHalfUpCentavosBeforeRadiusAndDistanceTies() {
        typealias Price = NearbySurveyRule.PriceDistance
        let cheap = Price(cnpj: "1", milli: 5250, metres: 3100)
        let near = Price(cnpj: "2", milli: 5360, metres: 1600)
        let high = Price(cnpj: "3", milli: 5370, metres: 100)
        let tied = Price(cnpj: "4", milli: 5350, metres: 1600)
        XCTAssertEqual(NearbySurveyRule.winner([cheap, near, high], radiusKm: 3), near)
        XCTAssertEqual(NearbySurveyRule.winner([cheap, near, high, tied], radiusKm: 3), tied)
        XCTAssertNil(NearbySurveyRule.winner([cheap, high], radiusKm: 3))
        XCTAssertNil(NearbySurveyRule.winner([cheap], radiusKm: 100))
        XCTAssertEqual(NearbySurveyRule.winner([cheap], radiusKm: 5), cheap)
        XCTAssertNil(NearbySurveyRule.winner([Price(cnpj: "x", milli: Int64.max, metres: 0)], radiusKm: 3))
        XCTAssertNil(NearbySurveyRule.winner([Price(cnpj: "x", milli: 5200, metres: .nan)], radiusKm: 3))
    }

    func testOfficialListUsesMatchingCityFuelAndStableEightCandidateLimit() {
        let city = Municipality(ibgeCode: "3550308", name: "São Paulo", state: .SP)
        func row(_ id: Int, fuel: FuelProduct = .ethanol, state: BrazilianState = .SP) -> AnpStationWeekPrice {
            AnpStationWeekPrice(
                cnpj: String(id), tradeName: "Ação", legalName: nil, brand: nil, address: "",
                municipality: "SAO PAULO", state: state, product: fuel, priceMilli: 5000, collectedOnIso: nil
            )
        }
        let prices = (1...9).reversed().map { row($0) } + [row(0, state: .MT), row(0, fuel: .cng)]
        let ordered = NearbySurveyRule.prices(prices, city: city, product: .ethanol)
        XCTAssertEqual(ordered.count, 9)
        XCTAssertEqual(NearbySurveyRule.candidates(ordered).map(\.cnpj), (1...8).map { String($0) })
        XCTAssertEqual(NearbySurveyRule.filtered(ordered, query: "acao").count, 9)
        XCTAssertTrue(NearbySurveyRule.filtered(ordered, query: "absent").isEmpty)
    }
}
