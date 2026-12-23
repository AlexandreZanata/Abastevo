#if DEBUG && targetEnvironment(simulator)
import Foundation

/// Invented tolls, operators, cities and one route for the interface tests. No real road, company or price is here.
public struct InterfaceRoadCosts: RoadCostReading {
    public init() {}

    public func tolls() async -> TollCatalog { InterfaceTestData.tollCatalog }

    public func operators() async -> RoadOperatorDirectory {
        RoadOperatorDirectory(
            generatedOn: InterfaceTestData.tollDay,
            operators: [
                RoadOperator(
                    id: "exemplo", name: "Concessionária Exemplo", phone: "0800 000 0000", site: "https://example.com",
                    freeFlow: true, paymentUrl: "https://example.com/pagamento", checkedOn: InterfaceTestData.tollDay
                ),
            ],
            emergency: [], freeFlowDueDays: 30
        )
    }

    public func refreshIfDue() async -> Bool { false }

    public func cities() async throws -> [RoadCity] { InterfaceTestData.roadCities }

    public func trip(from: String, to: String) async throws -> RoadTrip {
        let cities = InterfaceTestData.roadCities
        guard let start = cities.first(where: { $0.ibge == from }), let end = cities.first(where: { $0.ibge == to }) else {
            throw RoadCostError.noRoute
        }
        return RoadTrip(
            from: start, to: end, distanceMeters: 412_300, durationSeconds: 18_000, roads: ["BR-000", "MT-000"], ufs: ["MT"],
            tolls: InterfaceTestData.tollCatalog.tolls
        )
    }
}

extension InterfaceTestData {
    /// Opens the calculator without an account and plans the invented route.
    public static let roadCostsArgument = "-AbastevoRoadCosts"

    public static var showsRoadCosts: Bool { isActive && ProcessInfo.processInfo.arguments.contains(roadCostsArgument) }

    static let tollDay = "2026-12-01"

    static let roadCities = [
        RoadCity(ibge: "5107925", name: "Sorriso", uf: "MT"),
        RoadCity(ibge: "5199998", name: "Cidade Exemplo", uf: "MT"),
        RoadCity(ibge: "5199999", name: "Cidade Modelo", uf: "MT"),
    ]

    public static let tollCatalog = TollCatalog(
        generatedOn: tollDay, attribution: "Lista de exemplo para testes",
        tolls: [
            Toll(
                id: "exemplo-norte", name: "Praça Exemplo Norte", kind: .plaza, latitude: -12.5180, longitude: -55.7200,
                points: [TollPoint(latitude: -12.5180, longitude: -55.7200)],
                operatorName: "Concessionária Exemplo", operatorId: "exemplo", road: "BR-000", uf: "MT",
                prices: TollPrices(car: 1_040, moto: 520, axle: 1_040), weekendPrices: TollPrices(car: 1_240),
                priceSource: "Tabela de exemplo", priceDate: tollDay, priceStatus: .official
            ),
            Toll(
                id: "exemplo-portico", name: "Pórtico Exemplo", kind: .freeFlow, latitude: -12.5520, longitude: -55.7000,
                points: [TollPoint(latitude: -12.5520, longitude: -55.7000)],
                operatorName: "Concessionária Exemplo", operatorId: "exemplo", road: "MT-000", uf: "MT",
                prices: TollPrices(car: 780, moto: 0, axle: 780), priceSource: "OSM", priceDate: tollDay, priceStatus: .unconfirmed
            ),
            Toll(
                id: "exemplo-sul", name: "Praça Exemplo Sul", kind: .plaza, latitude: -12.5700, longitude: -55.6900,
                points: [TollPoint(latitude: -12.5700, longitude: -55.6900)],
                road: "MT-000", uf: "MT"
            ),
        ]
    )

    public static let plannedRoute = RouteOnMap(
        revision: UUID(),
        geometry: [(-12.4900, -55.7360), (-12.5180, -55.7200), (-12.5520, -55.7000), (-12.5700, -55.6900), (-12.5900, -55.6790)]
            .map { EvRoutePoint(latitude: $0.0, longitude: $0.1) },
        distanceMeters: 86_400, from: "Origem exemplo", to: "Destino de teste"
    )

    /// A car with its own consumption, so the route shows its fuel too.
    static var roadCostVehicle: VehicleRecord {
        VehicleRecord(
            name: "Carro exemplo", propulsion: .flex, primaryFuel: .gasolineRegular, tankCapacityMilliLiters: 50_000,
            consumption: try? VehicleConsumption(gasoline: RoadEfficiency(cityTenths: 121, highwayTenths: 147))
        )
    }
}
#endif
