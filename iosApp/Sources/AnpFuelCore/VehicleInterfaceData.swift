#if DEBUG && targetEnvironment(simulator)
import Foundation

/// Invented garage, records and road costs references for the interface tests. No real price, distributor or oil is here.
extension InterfaceTestData {
    /// Two vehicles, one of them electric, and a month of records.
    public static let vehicleRecordsArgument = "-AbastevoVehicleRecords"

    static func addVehicleRecords(to snapshot: inout PersistedAppSnapshot, now: Date) {
        let car = VehicleRecord(
            id: "00000000-0000-4000-8000-000000000501", name: "Carro exemplo", propulsion: .flex, primaryFuel: .gasolineRegular,
            tankCapacityMilliLiters: 50_000,
            consumption: try? VehicleConsumption(gasoline: RoadEfficiency(cityTenths: 121, highwayTenths: 147))
        )
        let electric = VehicleRecord(
            id: "00000000-0000-4000-8000-000000000502", name: "Elétrico exemplo", propulsion: .electric,
            primaryFuel: .gasolineRegular, tankCapacityMilliLiters: 0, batteryCapacityWh: 55_000, chargeConnector: .type2,
            consumption: try? VehicleConsumption(kwhPer100KmTenths: 158)
        )
        snapshot.vehicles = [car, electric]
        func instant(_ hoursAgo: Int64) -> Int64 { Int64(now.timeIntervalSince1970 * 1_000) - hoursAgo * 3_600_000 }
        let zone = "America/Cuiaba"
        snapshot.ledgerEntries = [
            LedgerEntryRecord(
                vehicleId: car.id, kind: .refuel, occurredAtMillis: instant(1), timezone: zone, fuel: .gasolineRegular,
                quantityMilli: 32_000, totalCentavos: 19_808, unitPriceMilli: 6_190, fill: .full, odometerMetres: 45_620_000
            ),
            LedgerEntryRecord(
                vehicleId: car.id, kind: .expense, occurredAtMillis: instant(5), timezone: zone, totalCentavos: 1_040,
                category: .tolls, note: "Praça Exemplo Norte"
            ),
            LedgerEntryRecord(
                vehicleId: car.id, kind: .refuel, occurredAtMillis: instant(150), timezone: zone, fuel: .gasolineRegular,
                quantityMilli: 35_000, totalCentavos: 22_015, unitPriceMilli: 6_290, fill: .full, odometerMetres: 45_180_000
            ),
            LedgerEntryRecord(
                vehicleId: electric.id, kind: .charge, occurredAtMillis: instant(8), timezone: zone, totalCentavos: 2_860,
                energyWh: 31_000, socStartPercent: 24, socEndPercent: 80
            ),
        ]
    }

    /// The references as the phone keeps them after a read, so their sheets open without a network.
    static func installVehicleReferences(now: Date) {
        let directory = IosLocalStore.defaultDirectory()
        for (name, body) in [("energy", homeEnergyDocument), ("motor-oils", motorOilDocument)] {
            let file = VehicleReferenceRules.file(name, origin: ApiEnvironment.preview.origin, directory: directory)
            try? VehicleReferenceRules.write(body: Data(body.utf8), etag: nil, checkedAt: now, to: file)
        }
    }

    static let homeEnergyDocument = """
    {"format":"abastevo.home-energy-v1","flag":{"name":"Amarela","month":"2026-12","surcharge_e4":100},"distributors":[
    {"id":"exemplo","name":"Distribuidora Exemplo","cnpj":null,"kwh_e4":7500,"valid_from":"2026-01-01","valid_to":"2099-12-31","act":"Resolução de exemplo"},
    {"id":"modelo","name":"Distribuidora Modelo","cnpj":null,"kwh_e4":8000,"valid_from":null,"valid_to":null,"act":null}]}
    """

    static let motorOilDocument = """
    {"format":"abastevo.motor-oils-v1",
    "years":[{"year":2026,"samples":120,"nonconforming":9},{"year":2025,"samples":110,"nonconforming":12}],
    "brands":[{"brand":"Óleo Exemplo","holder":"Lubrificantes Exemplo","samples":14,"nonconforming":1,"last_year":2026},
    {"brand":"Óleo Modelo","holder":"Lubrificantes Modelo","samples":8,"nonconforming":0,"last_year":2026}],
    "recent_nonconforming":[{"brand":"Óleo Exemplo","holder":"Lubrificantes Exemplo","grade":"5W30","level":"SN","batch":"LOTE-1",
    "bulletin":"Boletim de exemplo","year":2026,"summary":"Viscosidade fora do informado no rótulo."}]}
    """
}
#endif
