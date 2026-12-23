import AnpFuelCore
import MapKit
import SwiftUI

/// One pin of the map with the stations and chargers behind it (Android `prepareOverlay`).
struct MapPlaceGroup: Identifiable {
    let pin: MapPinGroup
    let places: [MapSearchSelection]

    var id: String { pin.id }
    var coordinate: CLLocationCoordinate2D { CLLocationCoordinate2D(latitude: pin.latitude, longitude: pin.longitude) }

    var title: String {
        if places.count == 1, let only = places.first { return StationText.display(only.title) }
        // The number is text in the catalog, so it keeps the separators of the language.
        return String(localized: "android.map_cluster_title", defaultValue: "Cluster (\(places.count.formatted()) stations)")
    }

    /// Places without a position are only in the list.
    static func make(_ places: [MapSearchSelection], around middle: EvCoordinate?, chosen: MapPinMember?) -> [MapPlaceGroup] {
        var known: [String: MapSearchSelection] = [:]
        var members: [MapPinMember] = []
        for place in places {
            guard let member = place.pin else { continue }
            known[member.key] = place
            members.append(member)
        }
        let all: [MapPinGroup] = MapPinGroups.make(members)
        let home: String? = chosen.flatMap { member in all.first { $0.holds(member) }?.id }
        let drawn: [MapPinGroup] = MapPinGroups.drawn(all, around: middle, keeping: home)
        return drawn.map { group in
            MapPlaceGroup(pin: group, places: group.members.compactMap { known[$0.key] })
        }
    }

    /// Room for every station, about 1.5 km for a single one.
    static func frame(_ stations: [StationRecord]) -> MapCameraPosition? {
        let points = stations.map { MKMapPoint(CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude)) }
        guard let left = points.map(\.x).min(), let right = points.map(\.x).max(),
              let top = points.map(\.y).min(), let bottom = points.map(\.y).max() else { return nil }
        return .framing(MKMapRect(x: left, y: top, width: right - left, height: bottom - top), margin: 5_000)
    }
}

extension MapSearchSelection {
    /// nil without a position good enough for a pin, and for the places of Apple.
    var pin: MapPinMember? {
        switch self {
        case .station(let station):
            guard let point = MapStationRoute.pin(for: station) else { return nil }
            return MapPinMember(id: station.id, kind: .station, latitude: point.latitude, longitude: point.longitude)
        case .charging(let place):
            guard let point = place.coordinate else { return nil }
            return MapPinMember(id: place.id, kind: .charger, latitude: point.latitude, longitude: point.longitude)
        case .apple:
            return nil
        }
    }

    var symbol: MapPinImage.Kind {
        if case .charging = self { return .charging }
        return .fuel
    }

    /// Android `overlayListItems`.
    static func ordered(_ places: [MapSearchSelection]) -> [MapSearchSelection] {
        MapListPlace.ordered(places) { place in
            MapListPlace(id: place.id, title: StationText.display(place.title), hasPosition: place.pin != nil)
        }
    }
}
