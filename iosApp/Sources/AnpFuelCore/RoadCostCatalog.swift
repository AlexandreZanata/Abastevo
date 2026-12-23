import Foundation

/// Tolls and road operators (B-BR-ROAD-01, 02 and 08). Swift port of Android `TollCatalog.kt` and
/// `RoadCostRepository.kt`. Dates are ISO days; money is integer centavos.
/// Zero postfix unwrap operators anywhere in this file.

public enum TollKind: String, CaseIterable, Sendable {
    case plaza = "PLAZA"
    case freeFlow = "FREE_FLOW"
}

/// How far a toll price can be trusted (B-BR-ROAD-02).
public enum TollPriceStatus: String, CaseIterable, Sendable {
    case official = "OFFICIAL"
    case community = "COMMUNITY"
    case unconfirmed = "UNCONFIRMED"
    case unknown = "UNKNOWN"
}

/// One charging point. A nil `bearing` charges both directions.
public struct TollPoint: Equatable, Hashable, Sendable {
    public let latitude: Double
    public let longitude: Double
    public let bearing: Int?

    public init(latitude: Double, longitude: Double, bearing: Int? = nil) {
        self.latitude = latitude
        self.longitude = longitude
        self.bearing = bearing
    }
}

/// Integer centavos for the three published bases. Nil means nobody published it; zero is a real price.
public struct TollPrices: Equatable, Hashable, Sendable {
    public let car: Int64?
    public let moto: Int64?
    public let axle: Int64?

    public init(car: Int64? = nil, moto: Int64? = nil, axle: Int64? = nil) {
        self.car = car
        self.moto = moto
        self.axle = axle
    }

    public var isEmpty: Bool { car == nil && moto == nil && axle == nil }

    func price(of base: TollBase) -> Int64? {
        switch base {
        case .moto: return moto
        case .car: return car
        case .axle: return axle
        }
    }
}

/// One place where a charge happens (B-BR-ROAD-01).
public struct Toll: Identifiable, Equatable, Hashable, Sendable {
    public let id: String
    public let name: String
    public let kind: TollKind
    public let latitude: Double
    public let longitude: Double
    public let points: [TollPoint]
    public let operatorName: String?
    public let operatorId: String?
    public let road: String?
    public let uf: String?
    public let prices: TollPrices
    public let weekendPrices: TollPrices
    public let priceSource: String?
    public let priceDate: String?
    public let priceStatus: TollPriceStatus
    public let byDistance: Bool

    public init(
        id: String, name: String, kind: TollKind, latitude: Double, longitude: Double, points: [TollPoint] = [],
        operatorName: String? = nil, operatorId: String? = nil, road: String? = nil, uf: String? = nil,
        prices: TollPrices = TollPrices(), weekendPrices: TollPrices = TollPrices(), priceSource: String? = nil,
        priceDate: String? = nil, priceStatus: TollPriceStatus = .unknown, byDistance: Bool = false
    ) {
        self.id = id
        self.name = name
        self.kind = kind
        self.latitude = latitude
        self.longitude = longitude
        self.points = points
        self.operatorName = operatorName
        self.operatorId = operatorId
        self.road = road
        self.uf = uf
        self.prices = prices
        self.weekendPrices = weekendPrices
        self.priceSource = priceSource
        self.priceDate = priceDate
        self.priceStatus = priceStatus
        self.byDistance = byDistance
    }
}

public struct TollCatalog: Equatable, Sendable {
    public static let empty = TollCatalog(generatedOn: nil, attribution: nil, tolls: [])
    public let generatedOn: String?
    public let attribution: String?
    public let tolls: [Toll]

    public init(generatedOn: String?, attribution: String?, tolls: [Toll]) {
        self.generatedOn = generatedOn
        self.attribution = attribution
        self.tolls = tolls
    }
}

public struct RoadOperator: Identifiable, Equatable, Sendable {
    public let id: String
    public let name: String
    public let phone: String?
    public let whatsapp: String?
    public let site: String?
    public let freeFlow: Bool
    public let paymentUrl: String?
    public let sourceUrl: String?
    public let checkedOn: String?

    public init(
        id: String, name: String, phone: String? = nil, whatsapp: String? = nil, site: String? = nil,
        freeFlow: Bool = false, paymentUrl: String? = nil, sourceUrl: String? = nil, checkedOn: String? = nil
    ) {
        self.id = id
        self.name = name
        self.phone = phone
        self.whatsapp = whatsapp
        self.site = site
        self.freeFlow = freeFlow
        self.paymentUrl = paymentUrl
        self.sourceUrl = sourceUrl
        self.checkedOn = checkedOn
    }
}

public struct RoadEmergencyContact: Equatable, Hashable, Sendable {
    public let name: String
    public let number: String

    public init(name: String, number: String) {
        self.name = name
        self.number = number
    }
}

/// Contacts and free-flow rules of the operators (B-BR-ROAD-08).
public struct RoadOperatorDirectory: Equatable, Sendable {
    public static let empty = RoadOperatorDirectory(generatedOn: nil, operators: [], emergency: [], freeFlowDueDays: nil)
    public let generatedOn: String?
    public let operators: [RoadOperator]
    public let emergency: [RoadEmergencyContact]
    public let freeFlowDueDays: Int?
    private let byId: [String: RoadOperator]

    public init(
        generatedOn: String?, operators: [RoadOperator], emergency: [RoadEmergencyContact], freeFlowDueDays: Int?
    ) {
        self.generatedOn = generatedOn
        self.operators = operators
        self.emergency = emergency
        self.freeFlowDueDays = freeFlowDueDays
        self.byId = Dictionary(operators.map { ($0.id, $0) }, uniquingKeysWith: { _, last in last })
    }

    public func operatorOf(_ toll: Toll) -> RoadOperator? { toll.operatorId.flatMap { byId[$0] } }
}

/// A municipality with a road connection.
public struct RoadCity: Identifiable, Equatable, Hashable, Codable, Sendable {
    public var id: String { ibge }
    public let ibge: String
    public let name: String
    public let uf: String

    public init(ibge: String, name: String, uf: String) {
        self.ibge = ibge
        self.name = name
        self.uf = uf
    }
}

/// Best route between two municipalities; its tolls carry no charging points.
public struct RoadTrip: Equatable, Sendable {
    public let from: RoadCity
    public let to: RoadCity
    public let distanceMeters: Int64
    public let durationSeconds: Int64
    public let roads: [String]
    public let ufs: [String]
    public let tolls: [Toll]

    public init(
        from: RoadCity, to: RoadCity, distanceMeters: Int64, durationSeconds: Int64, roads: [String], ufs: [String],
        tolls: [Toll]
    ) {
        self.from = from
        self.to = to
        self.distanceMeters = distanceMeters
        self.durationSeconds = durationSeconds
        self.roads = roads
        self.ufs = ufs
        self.tolls = tolls
    }
}

public enum RoadCostError: Error, Equatable, Sendable {
    /// The service could not be read and there is no usable copy on the device.
    case unavailable
    /// No road connects the two municipalities.
    case noRoute
}

/// Public road cost facts. Catalogs answer from the device (last copy or the one shipped with the app); only
/// `refreshIfDue`, `cities` and `trip` may use the network, and a route or position is never sent.
public protocol RoadCostReading: Sendable {
    func tolls() async -> TollCatalog
    func operators() async -> RoadOperatorDirectory
    /// Asks for newer catalogs at most once a day; true when one of them changed.
    func refreshIfDue() async -> Bool
    func cities() async throws -> [RoadCity]
    func trip(from: String, to: String) async throws -> RoadTrip
}
