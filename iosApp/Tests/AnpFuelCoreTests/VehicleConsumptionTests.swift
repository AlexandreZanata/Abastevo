import XCTest
@testable import AnpFuelCore

/// B-BR-ROAD-07, with the cases of Android's `VehicleConsumptionTest`, `OwnCarParityRuleTest`, `FuelEconomyCatalogTest`
/// and `VehicleConsumptionViewModelTest`.
final class VehicleConsumptionTests: XCTestCase {
    private let pt = Locale(identifier: "pt_BR")

    private func fuel() throws -> RoadEfficiency { try RoadEfficiency(cityTenths: 99, highwayTenths: 107) }
    private func official() throws -> OfficialModel { try OfficialModel(id: "hb20-sense", label: "HYUNDAI HB20 Sense", edition: "2026") }

    func testAnEmptyPairIsNoEfficiencyAndAnImpossibleValueIsRefused() throws {
        XCTAssertNil(try RoadEfficiency.of(nil, nil))
        XCTAssertEqual(try RoadEfficiency.of(99, nil), try RoadEfficiency(cityTenths: 99, highwayTenths: nil))
        for tenths in [0, 4, 1_501] {
            XCTAssertThrowsError(try RoadEfficiency.of(tenths, nil))
            XCTAssertThrowsError(try RoadEfficiency.of(nil, tenths))
        }
    }

    func testConsumptionNeedsAValueAndAPossibleElectricOne() throws {
        XCTAssertThrowsError(try VehicleConsumption())
        XCTAssertThrowsError(try VehicleConsumption(kwhPer100KmTenths: 9))
        XCTAssertThrowsError(try VehicleConsumption(kwhPer100KmTenths: 3_001))
        XCTAssertEqual(try VehicleConsumption(kwhPer100KmTenths: 114).kwhPer100KmTenths, 114)
        for (id, label, edition) in [("", "HB20", "2026"), ("x", " ", "2026"), ("x", "HB20", "")] {
            XCTAssertThrowsError(try OfficialModel(id: id, label: label, edition: edition))
        }
    }

    func testAPropulsionKeepsOnlyTheEnergyTheCarCanUse() throws {
        let both = try VehicleConsumption(ethanol: fuel(), gasoline: fuel(), kwhPer100KmTenths: 150, official: official())
        XCTAssertEqual(both.forPropulsion(.plugInHybrid), both)
        for propulsion in [Propulsion.combustion, .flex, .hybrid, .mildHybrid] {
            // The remaining values are no longer the table row that was picked.
            XCTAssertEqual(both.forPropulsion(propulsion), try VehicleConsumption(ethanol: fuel(), gasoline: fuel()))
        }
        XCTAssertEqual(both.forPropulsion(.electric), try VehicleConsumption(kwhPer100KmTenths: 150))
        XCTAssertNil(try VehicleConsumption(diesel: fuel()).forPropulsion(.electric))
        XCTAssertNil(try VehicleConsumption(kwhPer100KmTenths: 150).forPropulsion(.combustion))
        let flex = try VehicleConsumption(ethanol: fuel(), gasoline: fuel(), official: official())
        XCTAssertEqual(flex.forPropulsion(.combustion), flex)
    }

    func testKnowsWhenBothFlexConsumptionsCanBeCompared() throws {
        XCTAssertTrue(try VehicleConsumption(ethanol: fuel(), gasoline: fuel()).comparesEthanol)
        XCTAssertFalse(try VehicleConsumption(ethanol: fuel()).comparesEthanol)
        XCTAssertFalse(try VehicleConsumption(ethanol: .of(99, nil), gasoline: .of(nil, 150)).comparesEthanol)
    }

    // MARK: - Own-car parity

    private func flex(_ ethanolCity: Int?, _ ethanolHighway: Int?, _ gasolineCity: Int?, _ gasolineHighway: Int?) throws -> VehicleConsumption {
        try VehicleConsumption(ethanol: .of(ethanolCity, ethanolHighway), gasoline: .of(gasolineCity, gasolineHighway))
    }

    private func parity(_ ethanol: Int64, _ gasoline: Int64, _ car: VehicleConsumption?) -> OwnCarParity? {
        OwnCarParityRule.evaluate(ParityPrices(ethanolMilli: ethanol, gasolineMilli: gasoline), consumption: car)
    }

    func testTheCarsOwnRatioReplacesTheGeneralReferenceInBothDirections() throws {
        // 9.9/13.3 = 74.4% in the city and 10.7/15.4 = 69.5% on the highway.
        let car = try flex(99, 107, 133, 154)
        let cheap = try XCTUnwrap(parity(4_090, 6_340, car))
        XCTAssertEqual(cheap.ratioTenths, 645)
        XCTAssertEqual(cheap.city, OwnCarLeg(thresholdTenths: 744, verdict: .ethanol))
        XCTAssertEqual(cheap.highway, OwnCarLeg(thresholdTenths: 695, verdict: .ethanol))
        XCTAssertEqual(cheap.verdict, .ethanol)
        XCTAssertEqual(parity(4_800, 6_000, car)?.verdict, .gasoline)
    }

    func testCityAndHighwayMayDisagreeAndEqualRatiosCostTheSame() throws {
        let split = try XCTUnwrap(parity(4_320, 6_000, flex(99, 107, 133, 154)))
        XCTAssertEqual(split.ratioTenths, 720)
        XCTAssertEqual(split.city?.verdict, .ethanol)
        XCTAssertEqual(split.highway?.verdict, .gasoline)
        XCTAssertNil(split.verdict)
        XCTAssertEqual(parity(4_200, 6_000, try flex(70, 84, 100, 120))?.verdict, .even)
    }

    func testOneCompleteLegIsEnoughAndAHalfLegIsLeftOut() throws {
        let city = try XCTUnwrap(parity(4_000, 6_000, flex(70, nil, 100, 120)))
        XCTAssertEqual(city.city, OwnCarLeg(thresholdTenths: 700, verdict: .ethanol))
        XCTAssertNil(city.highway)
        XCTAssertEqual(city.verdict, .ethanol)
        XCTAssertNil(parity(4_000, 6_000, try flex(70, nil, nil, 120)))
    }

    func testWithoutBothConsumptionsOrUsablePricesTheGeneralReferenceStays() throws {
        let car = try flex(70, 84, 100, 120)
        XCTAssertNil(parity(4_000, 6_000, nil))
        XCTAssertNil(parity(4_000, 6_000, try VehicleConsumption(gasoline: .of(100, 120))))
        XCTAssertNil(parity(0, 6_000, car))
        XCTAssertNil(parity(4_000, 0, car))
    }

    // MARK: - Inmetro table

    private func model(
        _ id: String, brand: String = "FIAT", _ name: String = "MOBI", _ version: String = "LIKE",
        kind: ModelPropulsion = .combustion, fuel: ModelFuel = .flex, ethanol: (Int?, Int?) = (nil, nil),
        gasoline: (Int?, Int?) = (nil, nil), mjKm: Int? = nil, engine: String = "1.0-6V"
    ) -> FuelEconomyModel {
        FuelEconomyModel(
            id: id, category: "Compacto", brand: brand, model: name, version: version, engine: engine, transmission: "M-5",
            propulsion: kind, fuel: fuel, ethanolCity: ethanol.0, ethanolHighway: ethanol.1,
            gasolineCity: gasoline.0, gasolineHighway: gasoline.1, mjKm: mjKm
        )
    }

    func testPublishedValuesBecomeTheVehiclesConsumption() throws {
        let mobi = model("mobi", ethanol: (101, 111), gasoline: (145, 158), mjKm: 140)
        XCTAssertEqual(try mobi.consumption(edition: "2026"), try VehicleConsumption(
            ethanol: .of(101, 111), gasoline: .of(145, 158), official: OfficialModel(id: "mobi", label: "FIAT MOBI LIKE", edition: "2026")
        ))
        // Diesel models publish diesel in the gasoline columns.
        let hilux = try XCTUnwrap(model("hilux", kind: .combustion, fuel: .diesel, gasoline: (93, 106)).consumption(edition: "2026"))
        XCTAssertEqual(hilux.diesel, try RoadEfficiency.of(93, 106))
        XCTAssertNil(hilux.gasoline)
        // 0.41 MJ/km / 3.6 MJ per kWh = 11.4 kWh per 100 km.
        XCTAssertEqual(try model("dolphin", kind: .electric, fuel: .electric, mjKm: 41).consumption(edition: "2026")?.kwhPer100KmTenths, 114)
        let plugIn = try model("song", kind: .pluginHybrid, fuel: .gasoline, gasoline: (150, 112), mjKm: 58).consumption(edition: "2026")
        XCTAssertNil(plugIn?.kwhPer100KmTenths)
        XCTAssertEqual(plugIn?.gasoline, try RoadEfficiency.of(150, 112))
        XCTAssertNil(try model("empty").consumption(edition: "2026"))
        XCTAssertNil(try model("ev", kind: .electric, fuel: .electric).consumption(edition: "2026"))
    }

    func testABlankVersionIsToldApartByItsEngine() throws {
        let virtus = model("virtus", brand: "VW", "VIRTUS", "", gasoline: (130, nil))
        XCTAssertEqual(virtus.name, "VW VIRTUS 1.0-6V")
        XCTAssertEqual(try virtus.consumption(edition: "2026")?.official?.label, "VW VIRTUS 1.0-6V")
        XCTAssertEqual(model("v", brand: "VW", "VIRTUS", "-").name, "VW VIRTUS 1.0-6V")
        XCTAssertEqual(model("v", brand: "VW", "VIRTUS", "", engine: " ").name, "VW VIRTUS")
    }

    private var catalog: FuelEconomyCatalog {
        FuelEconomyCatalog(edition: "2026", sourceUrl: URL(string: "https://www.gov.br/inmetro"), vehicles: [
            model("strada-f", "STRADA", "FREEDOM CS13", gasoline: (130, nil)),
            model("strada-e", "STRADA", "ENDURANCE CS13", gasoline: (130, nil)),
            model("hilux", brand: "TOYOTA", "HILUX", "CHASSI", kind: .combustion, fuel: .diesel, gasoline: (93, nil)),
            model("corolla", brand: "TOYOTA", "COROLLA", "ALTIS HV", kind: .hybrid, gasoline: (175, nil)),
            model("dolphin", brand: "BYD", "DOLPHIN", "GS", kind: .electric, fuel: .electric, mjKm: 42),
            model("song", brand: "BYD", "SONG PLUS", "GS", kind: .pluginHybrid, fuel: .gasoline, gasoline: (150, nil)),
            model("nothing", "STRADA", "SEM VALOR"),
        ])
    }

    private func search(_ query: String, _ propulsion: Propulsion = .combustion, _ fuel: FuelProduct? = .gasolineRegular) -> [String] {
        FuelEconomySearch(catalog).find(query, propulsion: propulsion, fuel: fuel).map(\.id)
    }

    func testEveryTypedWordMustStartAWordOfTheExactVersion() {
        XCTAssertEqual(search("fiat strada"), ["strada-e", "strada-f"])
        XCTAssertEqual(search("STRÁDA endur"), ["strada-e"])
        // "rada" is inside the word, not its start: a loose match would suggest the wrong car.
        for query in ["strada volcano", "rada", "s", "  "] { XCTAssertEqual(search(query), [], query) }
    }

    func testOnlyVersionsTheRegisteredCarCanBeAreOffered() {
        XCTAssertEqual(search("toyota hilux"), [])
        XCTAssertEqual(search("toyota", .combustion, .dieselS10), ["hilux"])
        for propulsion in [Propulsion.hybrid, .mildHybrid, .flex] { XCTAssertEqual(search("toyota", propulsion), ["corolla"]) }
        XCTAssertEqual(search("byd", .electric, nil), ["dolphin"])
        XCTAssertEqual(search("byd", .plugInHybrid), ["song"])
    }

    // MARK: - Form

    private var sense: FuelEconomyModel {
        model("sense", brand: "HYUNDAI", "HB20", "Sense", ethanol: (99, 107), gasoline: (133, 154), engine: "1.0")
    }

    private func draft() -> VehicleEditorDraft {
        var draft = VehicleEditorDraft(locale: pt)
        draft.name = "HB20"
        draft.tankLiters = "50"
        return draft
    }

    private func pick(_ model: FuelEconomyModel, in draft: inout VehicleEditorDraft) {
        let fields = draft.consumptionGroups.flatMap { $0 }
        draft.consumption.pick(model, edition: "2026", fields: fields, locale: pt)
    }

    func testPickingTheExactVersionSavesItsValuesAndRetypingOneMakesThemOwn() throws {
        var draft = draft()
        pick(sense, in: &draft)
        XCTAssertEqual(draft.consumption.inputs[.ethanolCity], "9,9")
        let saved = try XCTUnwrap(draft.build(existing: nil).vehicle.consumption)
        XCTAssertEqual(saved, try sense.consumption(edition: "2026"))
        // A text field that only reports its own text again changes nothing.
        draft.consumption.type(.ethanolCity, "9,9")
        XCTAssertNotNil(draft.consumption.official)
        draft.consumption.type(.ethanolCity, "9.5")
        XCTAssertEqual(try draft.build(existing: nil).vehicle.consumption, try flex(95, 107, 133, 154))
    }

    func testConsumptionIsOptionalAndAnImpossibleValueStopsTheSave() throws {
        var draft = draft()
        for text in ["0,2", "151", "9,99", "abc", "-1"] {
            draft.consumption.type(.gasolineCity, text)
            XCTAssertEqual(draft.consumption.invalid, [.gasolineCity], text)
            XCTAssertThrowsError(try draft.build(existing: nil)) { XCTAssertEqual($0 as? VehicleEditorError, .invalidConsumption) }
        }
        draft.consumption = ConsumptionForm()
        XCTAssertNil(try draft.build(existing: nil).vehicle.consumption)
        draft.consumption.type(.gasolineHighway, "14")
        XCTAssertEqual(try draft.build(existing: nil).vehicle.consumption, try VehicleConsumption(gasoline: .of(nil, 140)))
    }

    func testEditingKeepsTheStoredVersionAndANewEnergyDropsWhatItCannotUse() throws {
        var first = draft()
        pick(sense, in: &first)
        let car = try first.build(existing: nil).vehicle
        var diesel = VehicleEditorDraft(existing: car, locale: pt)
        XCTAssertEqual(try diesel.consumption.build(), car.consumption)
        diesel.fuel = .dieselS10
        XCTAssertTrue(diesel.consumption.isEmpty)
        XCTAssertNil(diesel.consumption.official)
        XCTAssertEqual(diesel.consumptionGroups, [[.dieselCity, .dieselHighway]])

        var electric = VehicleEditorDraft(existing: car, locale: pt)
        electric.selectPropulsion(.electric)
        XCTAssertEqual(electric.consumptionGroups, [[.kwh]])
        XCTAssertTrue(electric.consumption.isEmpty)
    }

    func testAPlugInHybridKeepsItsTypedEnergyNextToThePublishedValues() throws {
        let fields = ConsumptionField.fields(propulsion: .plugInHybrid, fuel: .gasolineRegular)
        var form = ConsumptionForm()
        form.type(.kwh, "15,2")
        form.pick(model("song", "SONG", "DM", kind: .pluginHybrid, fuel: .gasoline, gasoline: (133, 154)), edition: "2026", fields: fields, locale: pt)
        let consumption = try XCTUnwrap(form.build())
        XCTAssertEqual(consumption.kwhPer100KmTenths, 152)
        XCTAssertEqual(consumption.official?.id, "song")
        form.type(.kwh, "16")
        XCTAssertEqual(form.official?.id, "song")
        form.type(.gasolineCity, "16")
        XCTAssertNil(form.official)
    }

    func testSearchStateLimitsTheListAndKeepsTheCount() {
        var search = ModelSearchState()
        search.show(catalog)
        XCTAssertFalse(search.loading)
        XCTAssertEqual(search.edition, "2026")
        search.show((0..<41).map { model("m\($0)") })
        XCTAssertEqual(search.results.count, ModelSearchState.maximumShown)
        XCTAssertEqual(search.matches, 41)
    }

    // MARK: - Storage

    func testRecordsOfOlderVersionsHaveNoConsumptionAndAnUnreadableOneNeverHidesTheVehicle() throws {
        let plain = VehicleRecord(name: "Gol", propulsion: .flex, primaryFuel: .gasolineRegular, tankCapacityMilliLiters: 50_000)
        var fields = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(plain)) as? [String: Any])
        XCTAssertNil(fields["consumption"])
        func restored() throws -> VehicleRecord {
            try JSONDecoder().decode(VehicleRecord.self, from: JSONSerialization.data(withJSONObject: fields))
        }
        XCTAssertEqual(try restored(), plain)

        let car = VehicleRecord(
            name: "HB20", propulsion: .flex, primaryFuel: .gasolineRegular, tankCapacityMilliLiters: 50_000,
            consumption: try VehicleConsumption(ethanol: fuel(), gasoline: .of(133, nil), official: official())
        )
        XCTAssertEqual(try JSONDecoder().decode(VehicleRecord.self, from: JSONEncoder().encode(car)), car)

        let broken: [Any] = [
            ["ethanol": ["cityTenths": 0]], ["gasoline": ["cityTenths": 120], "official": ["id": "x"]], [String: Any](), "text",
            // An electric value on a combustion car belongs to nothing.
            ["kwhPer100KmTenths": 114],
        ]
        for value in broken {
            fields["consumption"] = value
            XCTAssertEqual(try restored(), plain)
        }
    }

    func testParityStartsFromTheTwoSampledAverages() {
        func row(_ fuel: FuelProduct, _ average: Int64, stations: Int) -> AnpMunicipalityAverage {
            AnpMunicipalityAverage(
                state: .MT, municipality: "SORRISO", product: fuel, stationCount: stations, unit: nil,
                averageMilli: average, minimumMilli: nil, maximumMilli: nil
            )
        }
        XCTAssertEqual(
            CitySavingsRule.parityPrices([row(.ethanol, 4_090, stations: 5), row(.gasolineRegular, 6_340, stations: 9)]),
            ParityPrices(ethanolMilli: 4_090, gasolineMilli: 6_340)
        )
        XCTAssertNil(CitySavingsRule.parityPrices([row(.ethanol, 4_090, stations: 4), row(.gasolineRegular, 6_340, stations: 9)]))
    }

    func testAFlexCarIsTheCombustionChoiceAndAnotherFuelNeedsAnotherStation() {
        XCTAssertEqual(Propulsion.formChoices.map(\.localizedLabel).count, 5)
        XCTAssertTrue(Propulsion.combustion.isSameChoice(as: .flex))
        XCTAssertFalse(Propulsion.hybrid.isSameChoice(as: .flex))
        var draft = VehicleEditorDraft()
        draft.propulsion = .combustion
        draft.selectPropulsion(.flex)
        XCTAssertEqual(draft.propulsion, .combustion)
        draft.stationCNPJ = "11222333000181"
        draft.selectFuel(draft.fuel)
        XCTAssertNotNil(draft.stationCNPJ)
        draft.selectFuel(.dieselS10)
        XCTAssertNil(draft.stationCNPJ)
    }
}
