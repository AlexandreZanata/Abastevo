import Foundation

public struct SavedMapFileContent: Sendable {
    public let places: [SavedMapPlace]
    public let trips: [SavedMapTrip]
    public let contentSha256: String
    public let skippedUnsupported: Int
    public let truncatedFields: Int
}

/// GPX, KML and KMZ exchange (Android `GeoExchange` and `KmzReader`, B-BR-MAP25-04). Reading is all or nothing.
public enum SavedMapFile {
    public enum Format: String, Sendable, CaseIterable {
        case gpx
        case kml
    }

    public static let namespace = "https://abastevo.com.br/ns/saved/1"
    public static let licenseNotice = "Contains public ANP open data, Abastevo community contributions and "
        + "OpenStreetMap-derived route plans. Check the original source terms before redistributing. "
        + "This file may reveal personal places and routes."

    public static func parse(
        _ data: Data, nowMillis: Int64, unnamedPlace: String, unnamedTrip: String
    ) throws -> SavedMapFileContent {
        guard !data.isEmpty else { throw SavedMapError.fileEmpty }
        guard data.count <= SavedMapBounds.fileBytes else { throw SavedMapError.fileTooLarge }
        let hash = SavedMapText.fingerprint(data)
        let root = try StrictSavedXML.parse(SavedMapArchive.isArchive(data) ? SavedMapArchive.document(data) : data)
        var context = ImportContext(hash: hash, nowMillis: nowMillis, unnamedPlace: unnamedPlace, unnamedTrip: unnamedTrip)
        switch root.localName.lowercased() {
        case "gpx": try context.gpx(root)
        case "kml": try context.kml(root)
        default: throw SavedMapError.unsupportedFormat
        }
        let places = context.places
        let trips = context.trips
        guard places.count <= SavedMapBounds.places, trips.count <= SavedMapBounds.trips else { throw SavedMapError.tooManyRecords }
        guard !places.isEmpty || !trips.isEmpty else { throw SavedMapError.noRecords }
        guard Set(places.map(\.id)).count == places.count, Set(trips.map(\.id)).count == trips.count else {
            throw SavedMapError.duplicateRecordID
        }
        return SavedMapFileContent(places: places, trips: trips, contentSha256: hash,
                                   skippedUnsupported: context.skipped, truncatedFields: context.truncated)
    }

    private struct ImportContext {
        let hash: String
        let nowMillis: Int64
        let unnamedPlace: String
        let unnamedTrip: String
        var places: [SavedMapPlace] = []
        var trips: [SavedMapTrip] = []
        var recordOrdinal = 0
        var skipped = 0
        var truncated = 0

        mutating func gpx(_ root: StrictSavedXML.Node) throws {
            let waypoints = root.all("wpt")
            let tracks = root.all("trk")
            let routes = root.all("rte")
            guard waypoints.count <= SavedMapBounds.places,
                  tracks.count + routes.count <= SavedMapBounds.trips else { throw SavedMapError.tooManyRecords }
            for node in waypoints {
                try addPlace(extensions(node), name: node.text("name"), note: node.text("desc") ?? node.text("cmt"),
                             point: coordinate(node))
            }
            for node in tracks {
                let points = node.all("trkseg").flatMap { $0.all("trkpt") }
                guard points.count <= SavedMapBounds.trackPoints else { throw SavedMapError.tooManyPoints }
                try addTrip(extensions(node), name: node.text("name"), note: node.text("desc"), points: points.map { point in
                    try SavedMapTripPoint(point: coordinate(point), elevationCm: elevation(point.text("ele")),
                                          timeMillis: instant(point.text("time")))
                }, canBePlan: false)
            }
            for node in routes {
                let points = node.all("rtept")
                guard points.count <= SavedMapBounds.trackPoints else { throw SavedMapError.tooManyPoints }
                try addTrip(extensions(node), name: node.text("name"), note: node.text("desc"),
                            points: points.map { try SavedMapTripPoint(point: coordinate($0)) }, canBePlan: true)
            }
            let known: Set<String> = ["wpt", "trk", "rte", "metadata", "extensions"]
            skipped += root.children.filter { !known.contains($0.localName) }.count
        }

        mutating func kml(_ node: StrictSavedXML.Node) throws {
            for child in node.children {
                switch child.localName {
                case "Document", "Folder": try kml(child)
                case "Placemark": try placemark(child)
                default: break
                }
            }
        }

        private mutating func placemark(_ node: StrictSavedXML.Node) throws {
            var fields: [String: String] = [:]
            for item in node.first("ExtendedData")?.all("Data") ?? [] {
                guard let key = item.attributes["name"], key.hasPrefix("abv:") else { continue }
                fields[String(key.dropFirst(4))] = item.text("value") ?? ""
            }
            let note = node.text("description").map(Self.withoutMarkup)
            let shapes = geometries(node)
            if shapes.isEmpty { skipped += 1 }
            for shape in shapes {
                guard let text = shape.text("coordinates") else { throw SavedMapError.coordinateMalformed }
                let points = try coordinates(text)
                if shape.localName == "Point" {
                    guard points.count == 1, let only = points.first else { throw SavedMapError.coordinateMalformed }
                    guard places.count < SavedMapBounds.places else { throw SavedMapError.tooManyRecords }
                    try addPlace(fields, name: node.text("name"), note: note, point: only.point)
                } else {
                    guard trips.count < SavedMapBounds.trips else { throw SavedMapError.tooManyRecords }
                    try addTrip(fields, name: node.text("name"), note: note, points: points, canBePlan: true)
                }
            }
        }

        private mutating func geometries(_ node: StrictSavedXML.Node) -> [StrictSavedXML.Node] {
            var found: [StrictSavedXML.Node] = []
            for child in node.children {
                switch child.localName {
                case "Point", "LineString": found.append(child)
                case "MultiGeometry": found += geometries(child)
                case "Polygon", "Track", "MultiTrack", "LinearRing": skipped += 1
                default: break
                }
            }
            return found
        }

        private func coordinates(_ text: String) throws -> [SavedMapTripPoint] {
            let tokens = text.split(whereSeparator: \.isWhitespace)
            guard tokens.count <= SavedMapBounds.trackPoints else { throw SavedMapError.tooManyPoints }
            return try tokens.map { token in
                let parts = token.split(separator: ",", omittingEmptySubsequences: false).map { String($0) }
                guard (2...3).contains(parts.count) else { throw SavedMapError.coordinateMalformed }
                return try SavedMapTripPoint(point: .parse(latitude: parts[1], longitude: parts[0]),
                                             elevationCm: parts.count == 3 ? elevation(parts[2]) : nil)
            }
        }

        private static func withoutMarkup(_ text: String) -> String {
            text.replacingOccurrences(of: "<[^>]{0,200}>", with: " ", options: .regularExpression)
                .replacingOccurrences(of: "\\s+", with: " ", options: .regularExpression)
                .trimmingCharacters(in: .whitespacesAndNewlines)
        }

        private mutating func addPlace(_ fields: [String: String], name: String?, note: String?, point: SavedGeoPoint) throws {
            let stationId = fields["stationId"]?.lowercased()
            let station = fields["kind"] == "STATION" && (stationId.map(SavedMapText.validID) ?? false)
            let source = fields["sourceKind"].flatMap(SavedMapSource.init(rawValue:)) ?? .imported
            places.append(try SavedMapPlace(
                id: id(fields), name: fit(name, max: SavedMapBounds.name) ?? unnamedPlace,
                point: point, stationId: station ? stationId : nil, source: source,
                sourceId: fit(fields["sourceId"], max: SavedMapBounds.sourceID),
                note: fit(note, max: SavedMapBounds.note), createdAtMillis: nowMillis
            ))
        }

        private mutating func addTrip(
            _ fields: [String: String], name: String?, note: String?, points: [SavedMapTripPoint], canBePlan: Bool
        ) throws {
            if points.isEmpty {
                skipped += 1
                return
            }
            let plan = canBePlan && fields["kind"] == SavedMapTrip.Kind.routePlan.rawValue
                && (2...SavedMapBounds.routePoints).contains(points.count) && Set(points.map(\.point)).count == points.count
            let kind: SavedMapTrip.Kind
            if plan {
                kind = .routePlan
            } else if fields["kind"] == SavedMapTrip.Kind.recordedTrack.rawValue {
                kind = .recordedTrack
            } else {
                kind = .importedTrack
            }
            let requestedAvoidance = Set((fields["avoid"] ?? "").split(separator: ",").map {
                $0.trimmingCharacters(in: .whitespacesAndNewlines)
            })
            trips.append(try SavedMapTrip(
                id: id(fields), kind: kind, name: fit(name, max: SavedMapBounds.name) ?? unnamedTrip,
                points: plan ? points.map { try SavedMapTripPoint(point: $0.point) } : points,
                avoid: plan ? requestedAvoidance.intersection(SavedMapTrip.avoidance) : [],
                sourceId: fit(fields["sourceId"], max: SavedMapBounds.sourceID),
                note: fit(note, max: SavedMapBounds.note), createdAtMillis: nowMillis
            ))
        }

        private mutating func id(_ fields: [String: String]) -> String {
            recordOrdinal += 1
            if let given = fields["id"]?.lowercased(), SavedMapText.validID(given) { return given }
            return SavedMapText.deterministicID("\(hash):\(recordOrdinal)")
        }

        private mutating func fit(_ raw: String?, max: Int) -> String? {
            guard let raw else { return nil }
            let text = SavedMapText.cleaned(raw)
            guard !text.isEmpty else { return nil }
            if text.utf16.count <= max { return text }
            truncated += 1
            return SavedMapText.limited(text, limit: max)
        }

        private func coordinate(_ node: StrictSavedXML.Node) throws -> SavedGeoPoint {
            guard let lat = node.attributes["lat"], let lon = node.attributes["lon"] else {
                throw SavedMapError.coordinateMalformed
            }
            return try SavedGeoPoint.parse(latitude: lat, longitude: lon)
        }

        private func extensions(_ node: StrictSavedXML.Node) -> [String: String] {
            var result: [String: String] = [:]
            for child in node.first("extensions")?.children ?? [] where child.name.hasPrefix("abv:") {
                result[child.localName] = child.text.trimmingCharacters(in: .whitespacesAndNewlines)
            }
            return result
        }

        private func elevation(_ text: String?) -> Int? {
            guard let text, var raw = Decimal(string: text, locale: Locale(identifier: "en_US_POSIX")),
                  raw >= -10_001, raw <= 100_001 else { return nil }
            // Reject Decimal's permissive partial parses before rounding.
            guard text.range(of: #"^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$"#,
                             options: .regularExpression) != nil else { return nil }
            var rounded = Decimal()
            NSDecimalRound(&rounded, &raw, 2, .plain)
            let cm = NSDecimalNumber(decimal: rounded * 100).intValue
            return (-1_000_000...10_000_000).contains(cm) ? cm : nil
        }

        private func instant(_ text: String?) -> Int64? {
            guard let text else { return nil }
            let formatter = ISO8601DateFormatter()
            formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
            var date = formatter.date(from: text)
            if date == nil {
                formatter.formatOptions = [.withInternetDateTime]
                date = formatter.date(from: text)
            }
            guard let millis = date.map({ ($0.timeIntervalSince1970 * 1_000).rounded() }),
                  millis >= 0, millis < Double(Int64.max) else { return nil }
            return Int64(millis)
        }
    }

    /// Export has no byte cap, like Android: the record counts are bounded, and "export everything"
    /// must not fail because two large imported tracks add up past 5 MiB.
    public static func write(_ format: Format, places: [SavedMapPlace], trips: [SavedMapTrip]) throws -> Data {
        guard !places.isEmpty || !trips.isEmpty else { throw SavedMapError.nothingToExport }
        guard places.count <= SavedMapBounds.places, trips.count <= SavedMapBounds.trips else {
            throw SavedMapError.tooManyRecords
        }
        let orderedPlaces = places.sorted { $0.id < $1.id }
        let orderedTrips = trips.sorted { $0.id < $1.id }
        switch format {
        case .gpx: return gpx(orderedPlaces, orderedTrips)
        case .kml: return kml(orderedPlaces, orderedTrips)
        }
    }

    private static func gpx(_ places: [SavedMapPlace], _ trips: [SavedMapTrip]) -> Data {
        var document = Data()
        func append(_ text: String) { document.append(contentsOf: text.utf8) }

        let schema = "http://www.topografix.com/GPX/1/1"
        append("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
        append("<gpx version=\"1.1\" creator=\"Abastevo\" xmlns=\"\(schema)\" xmlns:abv=\"\(namespace)\">\n")
        append("<metadata><desc>\(escape(licenseNotice))</desc></metadata>\n")
        for place in places {
            append(position(place.point, tag: "wpt") + text("name", place.name) + text("desc", place.note))
            append(extensions(fields(place)) + "</wpt>\n")
        }
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        for trip in trips {
            let route = trip.kind == .routePlan
            let tag = route ? "rte" : "trk"
            append("<\(tag)>" + text("name", trip.name) + text("desc", trip.note))
            append(extensions(fields(trip)))
            if !route { append("<trkseg>") }
            let pointTag = route ? "rtept" : "trkpt"
            for entry in trip.points {
                let height = entry.elevationCm.map { decimal(Int64($0), scale: 100, digits: 2) }
                let time = entry.timeMillis.map { formatter.string(from: Date(timeIntervalSince1970: Double($0) / 1_000)) }
                append(position(entry.point, tag: pointTag) + text("ele", height) + text("time", time) + "</\(pointTag)>")
            }
            if !route { append("</trkseg>") }
            append("</\(tag)>\n")
        }
        append("</gpx>\n")
        return document
    }

    private static func kml(_ places: [SavedMapPlace], _ trips: [SavedMapTrip]) -> Data {
        var document = Data()
        func append(_ text: String) { document.append(contentsOf: text.utf8) }

        append("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
        append("<kml xmlns=\"http://www.opengis.net/kml/2.2\"><Document>\n")
        append("<description>\(escape(licenseNotice))</description>\n")
        for place in places {
            append("<Placemark>" + text("name", place.name) + text("description", place.note) + extendedData(fields(place)))
            append("<Point><coordinates>\(pair(place.point))</coordinates></Point></Placemark>\n")
        }
        for trip in trips {
            append("<Placemark>" + text("name", trip.name) + text("description", trip.note) + extendedData(fields(trip)))
            let line = trip.points.map { entry in
                pair(entry.point) + (entry.elevationCm.map { "," + decimal(Int64($0), scale: 100, digits: 2) } ?? "")
            }
            append("<LineString><coordinates>\(line.joined(separator: " "))</coordinates></LineString></Placemark>\n")
        }
        append("</Document></kml>\n")
        return document
    }

    private static func fields(_ place: SavedMapPlace) -> [(String, String?)] {
        [("id", place.id), ("kind", place.stationId != nil ? "STATION" : "PLACE"), ("stationId", place.stationId),
         ("sourceKind", place.source.rawValue), ("sourceId", place.sourceId)]
    }

    private static func fields(_ trip: SavedMapTrip) -> [(String, String?)] {
        [("id", trip.id), ("kind", trip.kind.rawValue), ("sourceId", trip.sourceId),
         ("avoid", trip.avoid.isEmpty ? nil : trip.avoid.sorted().joined(separator: ","))]
    }

    private static func position(_ point: SavedGeoPoint, tag: String) -> String {
        "<\(tag) lat=\"\(decimal(point.latitudeMicro, scale: 1_000_000, digits: 6))\" "
            + "lon=\"\(decimal(point.longitudeMicro, scale: 1_000_000, digits: 6))\">"
    }

    /// KML writes the longitude first.
    private static func pair(_ point: SavedGeoPoint) -> String {
        decimal(point.longitudeMicro, scale: 1_000_000, digits: 6) + "," + decimal(point.latitudeMicro, scale: 1_000_000, digits: 6)
    }

    private static func decimal(_ value: Int64, scale: Int64, digits: Int) -> String {
        let sign = value < 0 ? "-" : ""
        let magnitude = abs(value)
        let remainder = String(magnitude % scale)
        return sign + String(magnitude / scale) + "." + String(repeating: "0", count: digits - remainder.count) + remainder
    }

    private static func extensions(_ fields: [(String, String?)]) -> String {
        let content = fields.map { text("abv:" + $0.0, $0.1) }.joined()
        return content.isEmpty ? "" : "<extensions>\(content)</extensions>"
    }

    private static func extendedData(_ fields: [(String, String?)]) -> String {
        let content = fields.map { label, value in
            value.map { "<Data name=\"abv:\(label)\">" + text("value", $0) + "</Data>" } ?? ""
        }.joined()
        return content.isEmpty ? "" : "<ExtendedData>\(content)</ExtendedData>"
    }

    private static func text(_ label: String, _ value: String?) -> String {
        guard let value else { return "" }
        return "<\(label)>\(escape(value))</\(label)>"
    }

    private static func escape(_ value: String) -> String {
        value.replacingOccurrences(of: "&", with: "&amp;")
            .replacingOccurrences(of: "<", with: "&lt;")
            .replacingOccurrences(of: ">", with: "&gt;")
            .replacingOccurrences(of: "\"", with: "&quot;")
            .replacingOccurrences(of: "'", with: "&apos;")
    }
}

/// The KML of a KMZ, read in memory only. Names that leave the archive are refused, not repaired.
enum SavedMapArchive {
    static let entries = 64
    static let expandedBytes = 20 * 1024 * 1024

    static func isArchive(_ data: Data) -> Bool {
        let head = Array(data.prefix(4))
        return head.count == 4 && head[0] == 0x50 && head[1] == 0x4b && [0x03, 0x05, 0x07].contains(head[2])
    }

    static func document(_ data: Data) throws -> Data {
        do {
            let archive = try AnpZipArchive(data: data)
            let files = archive.files
            guard archive.declaredEntries <= entries,
                  files.reduce(0, { $0 + $1.uncompressedSize }) <= expandedBytes else { throw SavedMapError.archiveRefused }
            for file in files {
                let name = file.name.lowercased()
                guard !name.isEmpty, !name.hasPrefix("/"), !name.contains("\\"), !name.contains(":"),
                      !name.split(separator: "/").contains(".."),
                      ![".kmz", ".zip", ".jar", ".gz"].contains(where: { name.hasSuffix($0) }) else {
                    throw SavedMapError.archiveRefused
                }
            }
            let documents = files.filter { !$0.name.contains("/") && $0.name.lowercased().hasSuffix(".kml") }
            guard let chosen = documents.first(where: { $0.name.lowercased() == "doc.kml" }) ?? documents.first else {
                throw SavedMapError.archiveRefused
            }
            guard chosen.uncompressedSize <= SavedMapBounds.fileBytes else { throw SavedMapError.fileTooLarge }
            guard let kml = try archive.extract(chosen.name, maxBytes: SavedMapBounds.fileBytes) else {
                throw SavedMapError.archiveRefused
            }
            return kml
        } catch let error as SavedMapError {
            throw error
        } catch {
            throw SavedMapError.archiveRefused
        }
    }
}
