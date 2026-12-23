import Foundation

/// Road cost choices kept on this device only. Swift port of Android `RoadCostPreferences.kt` and
/// `RoadCostPreferenceStore.kt`. Zero postfix unwrap operators anywhere in this file.

/// The trip calculator as the person left it, in the text they typed. A route planned on the map is never part
/// of it, only the two cities they chose.
public struct TripPlan: Equatable, Sendable, Codable {
    public var from: RoadCity?
    public var to: RoadCity?
    public var roundTrip = false
    public var vehicleClass = TollVehicleClass.car
    public var energy = TripEnergy.gasoline
    public var cityConsumption = ""
    public var highwayConsumption = ""
    public var cityShare = ""
    public var price = ""
    public var margin = ""
    public var tank = ""
    public var parking = ""
    public var food = ""
    public var lodging = ""
    public var other = ""
    public var people = ""

    public init() {}

    private enum CodingKeys: String, CodingKey {
        case from, to, energy, price, margin, tank, parking, food, lodging, other, people
        case roundTrip = "round_trip"
        case vehicleClass = "vehicle_class"
        case cityConsumption = "city_consumption"
        case highwayConsumption = "highway_consumption"
        case cityShare = "city_share"
    }

    /// A field another version wrote differently falls back alone; the rest of the plan stays.
    public init(from decoder: Decoder) throws {
        let row = try decoder.container(keyedBy: CodingKeys.self)
        func text(_ key: CodingKeys) -> String { (try? row.decode(String.self, forKey: key)) ?? "" }
        from = try? row.decode(RoadCity.self, forKey: .from)
        to = try? row.decode(RoadCity.self, forKey: .to)
        roundTrip = (try? row.decode(Bool.self, forKey: .roundTrip)) ?? false
        vehicleClass = TollVehicleClass(rawValue: text(.vehicleClass)) ?? .car
        energy = TripEnergy(rawValue: text(.energy)) ?? .gasoline
        cityConsumption = text(.cityConsumption)
        highwayConsumption = text(.highwayConsumption)
        cityShare = text(.cityShare)
        price = text(.price)
        margin = text(.margin)
        tank = text(.tank)
        parking = text(.parking)
        food = text(.food)
        lodging = text(.lodging)
        other = text(.other)
        people = text(.people)
    }

    public func encode(to encoder: Encoder) throws {
        var row = encoder.container(keyedBy: CodingKeys.self)
        try row.encodeIfPresent(from, forKey: .from)
        try row.encodeIfPresent(to, forKey: .to)
        try row.encode(roundTrip, forKey: .roundTrip)
        try row.encode(vehicleClass.rawValue, forKey: .vehicleClass)
        try row.encode(energy.rawValue, forKey: .energy)
        try row.encode(cityConsumption, forKey: .cityConsumption)
        try row.encode(highwayConsumption, forKey: .highwayConsumption)
        try row.encode(cityShare, forKey: .cityShare)
        try row.encode(price, forKey: .price)
        try row.encode(margin, forKey: .margin)
        try row.encode(tank, forKey: .tank)
        try row.encode(parking, forKey: .parking)
        try row.encode(food, forKey: .food)
        try row.encode(lodging, forKey: .lodging)
        try row.encode(other, forKey: .other)
        try row.encode(people, forKey: .people)
    }
}

public protocol RoadCostPreferences: AnyObject, Sendable {
    var tollVehicleClass: TollVehicleClass { get set }
    var tripPlan: TripPlan? { get set }
}

/// One small file beside the app state, which stays out of backups like Android's shared preferences.
public final class RoadCostPreferenceStore: RoadCostPreferences, @unchecked Sendable {
    private struct Stored: Codable {
        var vehicleClass: String?
        var plan: TripPlan?

        private enum CodingKeys: String, CodingKey {
            case vehicleClass = "toll_vehicle_class"
            case plan = "trip_plan"
        }

        init() {}

        init(from decoder: Decoder) throws {
            let row = try decoder.container(keyedBy: CodingKeys.self)
            vehicleClass = try? row.decode(String.self, forKey: .vehicleClass)
            plan = try? row.decode(TripPlan.self, forKey: .plan)
        }
    }

    private let file: URL
    private let lock = NSLock()

    public init(directory: URL = IosLocalStore.defaultDirectory()) {
        file = directory.appendingPathComponent("road-cost-preferences-v1.json")
    }

    public var tollVehicleClass: TollVehicleClass {
        get { read().vehicleClass.flatMap(TollVehicleClass.init(rawValue:)) ?? .car }
        set { change { $0.vehicleClass = newValue.rawValue } }
    }

    public var tripPlan: TripPlan? {
        get { read().plan }
        set { change { $0.plan = newValue } }
    }

    private func read() -> Stored {
        lock.lock()
        defer { lock.unlock() }
        return stored()
    }

    private func change(_ edit: (inout Stored) -> Void) {
        lock.lock()
        defer { lock.unlock() }
        var next = stored()
        edit(&next)
        try? FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
        guard let data = try? JSONEncoder().encode(next) else { return }
        try? data.write(to: file, options: .atomic)
        var kept = file
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? kept.setResourceValues(values)
    }

    private func stored() -> Stored {
        (try? Data(contentsOf: file)).flatMap { try? JSONDecoder().decode(Stored.self, from: $0) } ?? Stored()
    }
}
