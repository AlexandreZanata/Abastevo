import Foundation

/// A comparison is transient and neither a local edit nor permission to upload a record.
public enum VehicleBackup {
    public struct Car: Equatable, Sendable {
        public let vehicle: VehicleRecord
        public let preference: VehiclePricePreference
        public let order: Int

        public init(vehicle: VehicleRecord, preference: VehiclePricePreference, order: Int) {
            self.vehicle = vehicle
            self.preference = preference
            self.order = order
        }

        func fields() throws -> [String: Any] {
            guard (0...100_000).contains(order) else { throw CommunityWriteError.invalidReceipt }
            var result = try DriverCloudVehicleWire.payload(vehicle)
            if let station = preference.stationCNPJ {
                guard BrazilianCNPJ.normalized(station) == station else { throw CommunityWriteError.invalidReceipt }
                result["price_source"] = "SPECIFIC_STATION"
                result["specific_station_cnpj"] = station
            }
            result["price_drop_alert_enabled"] = preference.priceDropAlertEnabled
            result["sort_order"] = order
            return result
        }
    }

    public struct Choice: Equatable, Identifiable, Sendable {
        public var id: String { car.vehicle.id }
        public let car: Car
        public let download: Bool
        let scope: AccountDataExportScope
        let epoch: Int64
        let consent: Int64
        let enabled: Bool
        let revision: Int64
    }

    private struct Page: Decodable {
        struct Row: Decodable {
            let id: String
            let revision: Int64
            let dataset: String
            let deleted: Bool
            let payload: Payload?
        }
        let items: [Row]
        let nextCursor: String
    }

    private struct Payload: Decodable {
        let id: String
        let displayName: String
        let fuelProduct: String
        let unit: String
        let priceSource: String
        let specificStationCnpj: String?
        let priceDropAlertEnabled: Bool
        let capacityMilli: Int64
        let batteryWh: Int64?
        let propulsion: String?
        let sortOrder: Int
        let archived: Bool

        func decode() throws -> Car {
            let kind: Propulsion
            switch propulsion ?? "ICE" {
            case "ICE": kind = .combustion
            case "BEV": kind = .electric
            case "PHEV": kind = .plugInHybrid
            case "HEV": kind = .hybrid
            case "MHEV": kind = .mildHybrid
            default: throw CommunityWriteError.invalidReceipt
            }
            guard let fuel = FuelProduct.fromWireCode(fuelProduct), fuel.unitWire == unit,
                  kind.supportsFuel || capacityMilli == 0, kind.supportsElectric == (batteryWh != nil),
                  displayName == displayName.trimmingCharacters(in: .whitespacesAndNewlines),
                  priceSource == (specificStationCnpj == nil ? "CHEAPEST_STATION" : "SPECIFIC_STATION") else {
                throw CommunityWriteError.invalidReceipt
            }
            let car = Car(
                vehicle: VehicleRecord(id: id, name: displayName, propulsion: kind, primaryFuel: fuel,
                                       tankCapacityMilliLiters: capacityMilli, batteryCapacityWh: batteryWh ?? 0),
                preference: VehiclePricePreference(stationCNPJ: specificStationCnpj, priceDropAlertEnabled: priceDropAlertEnabled),
                order: sortOrder
            )
            _ = try car.fields()
            return car
        }
    }

    static func compare(data: Data, local: [Car], scope: AccountDataExportScope,
                        epoch: Int64, consent: Int64, enabled: Bool) throws -> [Choice] {
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        let page = try decoder.decode(Page.self, from: data)
        let ids = Set(local.map { $0.vehicle.id })
        guard epoch >= 0, consent >= 0, ids.count == local.count, page.nextCursor.isEmpty,
              page.items.count <= 100 else { throw CommunityWriteError.invalidReceipt }
        var occupied = Set<String>()
        var downloads: [Choice] = []
        for row in page.items {
            guard row.dataset == "vehicles", row.revision > 0, CommunityWire.isUuid(row.id),
                  row.id != "00000000-0000-0000-0000-000000000000", row.id == row.id.lowercased(),
                  occupied.insert(row.id).inserted else { throw CommunityWriteError.invalidReceipt }
            guard !row.deleted else { continue }
            guard let payload = row.payload, payload.id == row.id else { throw CommunityWriteError.invalidReceipt }
            guard !payload.archived else { continue }
            let car = try payload.decode()
            if !ids.contains(row.id) {
                downloads.append(Choice(car: car, download: true, scope: scope, epoch: epoch, consent: consent,
                                        enabled: enabled, revision: row.revision))
            }
        }
        let uploads = try local.filter { !occupied.contains($0.vehicle.id) }.map { car in
            _ = try car.fields()
            return Choice(car: car, download: false, scope: scope, epoch: epoch, consent: consent,
                          enabled: enabled, revision: 0)
        }
        return uploads + downloads.sorted { ($0.car.order, $0.id) < ($1.car.order, $1.id) }
    }
}
