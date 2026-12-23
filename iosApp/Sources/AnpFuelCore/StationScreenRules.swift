import Foundation

/// Android's `StationDirectoryVisibilityRule`: the directory adds only the stations that the survey rows do not show.
public enum StationDirectoryVisibility {
    public static func additional(_ directory: [StationRecord], besides shownCnpjs: [String]) -> [StationRecord] {
        let shown = Set(shownCnpjs)
        return directory.filter { $0.cnpj.isEmpty || !shown.contains($0.cnpj) }
    }
}

extension MapStationRoute {
    public enum Target: Equatable, Sendable {
        /// The verified position of the station.
        case pin
        /// A text for the place search, where the driver confirms the match before any route.
        case search(String)
    }

    private static let searchLimit = 100

    /// A station without a verified position still routes by its address, never by the empty coordinates of the record.
    public static func target(for station: StationRecord, in city: Municipality?) -> Target? {
        if pin(for: station) != nil { return .pin }
        let address = [station.address, station.neighborhood].map(oneLine).filter { !$0.isEmpty }.joined(separator: ", ")
        guard !address.isEmpty else { return nil }
        let place = adding(city, to: address)
        let name = oneLine(station.name)
        let full = name.isEmpty || contains(place, name) ? place : name + ", " + place
        // The search reads a limited text. The street and the city find the place without the name.
        return .search(full.unicodeScalars.count <= searchLimit ? full : place)
    }

    private static func adding(_ city: Municipality?, to address: String) -> String {
        guard let city else { return address }
        guard contains(address, city.name) else { return address + ", " + city.name + " - " + city.state.rawValue }
        return contains(address, city.state.rawValue) ? address : address + ", " + city.state.rawValue
    }

    private static func contains(_ text: String, _ part: String) -> Bool {
        text.range(of: part, options: [.caseInsensitive, .diacriticInsensitive]) != nil
    }

    private static func oneLine(_ text: String) -> String {
        text.split(whereSeparator: \.isWhitespace).joined(separator: " ")
    }
}

/// What the page of a reader's quality reports does when the app, the account or the connection changes
/// (Android `QualityReportsViewModel.resume` and `pause`).
public enum QualityReportResume: Equatable, Sendable {
    /// The app is not in front: nothing private shows and every answer still on its way is dropped.
    case hide
    /// Another reader, or none: nothing of the one before stays.
    case clear
    /// The same reader came back: the text, the opened report and the receipt stay.
    case keep

    public init(shown: QualityReportScope?, current: QualityReportScope?, isActive: Bool) {
        if !isActive {
            self = .hide
        } else {
            self = current != nil && shown == current ? .keep : .clear
        }
    }
}

/// The line that stands in for the list of official occurrences. Records that are on the page stay, marked as old.
public enum OccurrenceNotice: Equatable, Sendable {
    case unavailable
    case unsupportedFilter
    case empty

    public init?(failure: QualityReadError?, isSourceAvailable: Bool?, hasRecords: Bool, isLoading: Bool) {
        guard !hasRecords, !isLoading else { return nil }
        switch failure {
        case .invalid?: self = .unsupportedFilter
        case .unavailable?, .disabled?: self = .unavailable
        case nil: self = isSourceAvailable == false ? .unavailable : .empty
        }
    }
}
