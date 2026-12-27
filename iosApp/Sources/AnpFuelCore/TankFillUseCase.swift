import Foundation

/// Thin shared-fixture use case executed by the iPhone shell (P12-T04).
///
/// Given station unit prices in integer milli-BRL and a tank capacity, this
/// selects the cheapest station and computes the exact tank-fill total via
/// `PortableMoney`. It is the use case the SwiftUI host runs against the
/// frozen golden vectors until P17 wires live reads.
///
/// NOT COMPILED: no Swift/Xcode toolchain on this Linux host. First real
/// build/test runs on macOS (Xcode 26.4); see iosApp/README.md.
public struct StationPrice: Equatable {
    public let station: String
    public let unitMilli: Int64
    public init(station: String, unitMilli: Int64) {
        self.station = station
        self.unitMilli = unitMilli
    }
}

public struct TankFillResult: Equatable {
    public let station: String
    public let unitMilli: Int64
    public let capacityMilliLiters: Int64
    public let totalMilli: Int64
}

public enum TankFillUseCaseError: Error, Equatable {
    case noPrices
}

public enum TankFillUseCase {
    /// Cheapest station by unit price; ties break toward the first listed.
    public static func cheapest(prices: [StationPrice]) throws -> StationPrice {
        var best: StationPrice?
        for price in prices {
            if let current = best {
                if price.unitMilli < current.unitMilli { best = price }
            } else {
                best = price
            }
        }
        guard let found = best else { throw TankFillUseCaseError.noPrices }
        return found
    }

    /// Exact tank-fill total for the cheapest station.
    public static func fillCheapest(
        prices: [StationPrice],
        capacityMilliLiters: Int64
    ) throws -> TankFillResult {
        let best = try cheapest(prices: prices)
        let total = try PortableMoney.multiplyTankFill(
            unitMilli: best.unitMilli,
            capacityMilliLiters: capacityMilliLiters
        )
        return TankFillResult(
            station: best.station,
            unitMilli: best.unitMilli,
            capacityMilliLiters: capacityMilliLiters,
            totalMilli: total
        )
    }
}

/// BR-023. Only a station quote can identify a possible destination.
public struct VehicleTankEstimate: Equatable, Sendable {
    public enum Source: Equatable, Sendable { case specific, cheapest, minimum }

    public let source: Source
    public let station: AnpStationWeekPrice?
    public let unitMilli: Int64
    public let totalCentavos: Int64

    private func directoryMatches(in directory: [StationRecord], city: Municipality) -> [StationRecord]? {
        guard let station, station.matches(city), let cnpj = BrazilianCNPJ.normalized(station.cnpj) else { return nil }
        return directory.filter {
            $0.municipalityCode == city.ibgeCode && BrazilianCNPJ.normalized($0.cnpj) == cnpj
        }
    }

    public func needsDirectoryLookup(in directory: [StationRecord], city: Municipality) -> Bool {
        directoryMatches(in: directory, city: city)?.isEmpty == true
    }

    /// Scene restoration compares current public offers. No private trip, user query, GPS fix or route is encoded.
    public func homeRouteKey(scope: VehicleLocalScope, city: Municipality, week: AnpSurveyWeekRef) -> String? {
        guard let station, station.matches(city), let cnpj = BrazilianCNPJ.normalized(station.cnpj) else { return nil }
        let fields: [String?] = ["anp-home-v1", scope.origin, scope.accountId, city.ibgeCode, week.id, cnpj]
        guard let bytes = try? JSONEncoder().encode(fields) else { return nil }
        return AnpDigest.sha256Hex(bytes)
    }

    /// Return to the same public destination even if the vehicle list has reordered or the original card is offscreen.
    public static func restoredHomeIndex(
        for key: String, offers: [Self?], scope: VehicleLocalScope, city: Municipality, week: AnpSurveyWeekRef
    ) -> Int? {
        guard !key.isEmpty else { return nil }
        return offers.firstIndex { $0?.homeRouteKey(scope: scope, city: city, week: week) == key }
    }

    public struct HomeRoute: Identifiable, Sendable {
        public var id: String { station.id }
        public let station: StationRecord
        public let target: MapStationRoute.Target
    }

    public func homeRoute(in directory: [StationRecord], city: Municipality) -> HomeRoute? {
        guard let matches = directoryMatches(in: directory, city: city), matches.count == 1,
              let match = matches.first, CommunityWire.isUuid(match.id),
              let target = MapStationRoute.target(for: match, in: city) else { return nil }
        return HomeRoute(station: match, target: target)
    }

    public func routeStation(in directory: [StationRecord], city: Municipality) -> StationRecord? {
        guard let route = homeRoute(in: directory, city: city), route.target == .pin else { return nil }
        return route.station
    }
}

extension TankFillUseCase {
    /// Keep the selected survey and the vehicle fuel independent of the Explore filter.
    public static func vehicleEstimate(
        vehicle: VehicleRecord, preference: VehiclePricePreference, city: Municipality, rows: AnpWeekRows
    ) -> VehicleTankEstimate? {
        let volume = vehicle.tankCapacityMilliLiters
        guard vehicle.propulsion.supportsFuel, vehicle.primaryFuel.unitWire == "L",
              (1...PortableMoney.maxCapacityMilliLiters).contains(volume),
              let quote = officialUnitPrice(
                  rows: rows, city: city, product: vehicle.primaryFuel, station: preference.stationCNPJ
              ) else { return nil }
        guard let total = totalCentavos(unitMilli: quote.unitMilli, milliLiters: volume) else { return nil }
        return VehicleTankEstimate(
            source: quote.source, station: quote.station, unitMilli: quote.unitMilli, totalCentavos: total
        )
    }

    /// Milli-BRL per litre × millilitres gives micro-BRL. Round once, directly to centavos.
    static func totalCentavos(unitMilli: Int64, milliLiters: Int64) -> Int64? {
        let (micro, overflow) = unitMilli.multipliedReportingOverflow(by: milliLiters)
        return overflow ? nil : micro / 10_000 + (micro % 10_000 >= 5_000 ? 1 : 0)
    }

    static func officialUnitPrice(
        rows: AnpWeekRows, city: Municipality, product: FuelProduct, station: String?
    ) -> (source: VehicleTankEstimate.Source, station: AnpStationWeekPrice?, unitMilli: Int64)? {
        let range = PortableMoney.minMilli...PortableMoney.maxMilli
        let preferred = station.flatMap(BrazilianCNPJ.normalized)
        var cheapest: AnpStationWeekPrice?
        for row in rows.stations where row.product == product && row.matches(city) && range.contains(row.priceMilli) {
            if let preferred, BrazilianCNPJ.normalized(row.cnpj) == preferred {
                return (.specific, row, row.priceMilli)
            }
            if row.priceMilli < (cheapest?.priceMilli ?? Int64.max) { cheapest = row }
        }
        if let cheapest { return (.cheapest, cheapest, cheapest.priceMilli) }
        guard let average = rows.averages.first(where: { $0.product == product && $0.matches(city) }),
              let minimum = average.minimumMilli, range.contains(minimum) else { return nil }
        if product.unitWire == "L", let raw = average.unit {
            let unit = raw.lowercased().filter { !$0.isWhitespace }
            guard ["l", "litro", "litros", "r$/l", "r$/litro", "r$/litros"].contains(unit) else { return nil }
        }
        return (.minimum, nil, minimum)
    }
}
