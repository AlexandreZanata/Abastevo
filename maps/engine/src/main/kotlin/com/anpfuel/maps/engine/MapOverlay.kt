package com.anpfuel.maps.engine

import java.util.Locale
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.ln
import kotlin.math.pow
import kotlin.math.sqrt
import kotlin.math.tan

enum class MapStationLocationQuality(internal val rank: Int) {
    UNKNOWN(1),
    CITY_CENTROID(2),
    ADDRESS_POINT(3),
    ANP_REPORTED(4),
    CHARGING_SOURCE(4),
    OSM_MAPPED(5),
    REVIEWED(6),
    ;

    /** Pin tiers (best first): reviewed > osm-mapped > anp-reported > address-point. */
    val isPin: Boolean get() = rank >= ADDRESS_POINT.rank

    /** Pin tiers whose point is approximate and drawn with a distinct style. */
    val isApproximate: Boolean get() = this == ANP_REPORTED || this == ADDRESS_POINT
}

enum class MapStationType {
    FUEL,
    CHARGING,
    FUEL_AND_CHARGING,
}

/** Where a toll is charged; a toll shares the overlay but is never a station. */
enum class MapTollKind(internal val symbol: String, internal val selectedSymbol: String) {
    PLAZA(TOLL_PLAZA_SYMBOL, TOLL_PLAZA_SELECTED_SYMBOL),
    FREE_FLOW(TOLL_FREE_FLOW_SYMBOL, TOLL_FREE_FLOW_SELECTED_SYMBOL),
}

data class MapOverlayMarker(
    val uuid: String,
    val latitude: Double,
    val longitude: Double,
    val title: String,
    val fuel: Boolean = true,
    val charging: Boolean = false,
    val locationQuality: MapStationLocationQuality = MapStationLocationQuality.UNKNOWN,
    val subtitle: String = "",
    val hasValidCoordinates: Boolean = true,
    val confirmedByTwoSources: Boolean = false,
    val legalName: String? = null,
    /** Set only by [tollMarker]; such a marker offers neither fuel nor charging. */
    val toll: MapTollKind? = null,
) {
    val canRouteByCoordinates: Boolean
        get() = hasValidCoordinates &&
            latitude in -90.0..90.0 &&
            longitude in -180.0..180.0 &&
            locationQuality.isPin
}

/** A toll pin. [uuid] is the caller's stable identity for it. */
fun tollMarker(uuid: String, latitude: Double, longitude: Double, title: String, kind: MapTollKind) = MapOverlayMarker(
    uuid = uuid,
    latitude = latitude,
    longitude = longitude,
    title = title,
    fuel = false,
    locationQuality = MapStationLocationQuality.OSM_MAPPED,
    toll = kind,
)

sealed interface MapOverlaySelection {
    /** One pin, station or toll, by its marker UUID. */
    data class Station(val uuid: String) : MapOverlaySelection
    data class Cluster(val members: List<MapOverlayMarker>) : MapOverlaySelection
}

data class MapOverlayCluster(
    val id: String,
    val latitude: Double,
    val longitude: Double,
    val markers: List<MapOverlayMarker>,
) {
    val count: Int get() = markers.size
    val isCluster: Boolean get() = markers.size > 1
    val fuel: Boolean get() = markers.any { it.fuel }
    val charging: Boolean get() = markers.any { it.charging }
}

data class MapOverlayPreparation(
    val clusters: List<MapOverlayCluster>,
    val rejected: Int,
    val duplicates: Int,
    val unpinned: List<MapOverlayMarker> = emptyList(),
)

data class MapOverlayLabels(
    val fuel: String = "Fuel",
    val charging: String = "Charging",
    val fuelAndCharging: String = "Fuel and charging",
    val unknownLocation: String = "Location unknown",
    val cityCentroidLocation: String = "Approximate city location",
    val reviewedLocation: String = "Reviewed location",
    val osmMappedLocation: String = "Mapped by the OpenStreetMap community",
    val anpReportedLocation: String = "Location reported by ANP",
    val addressPointLocation: String = "Approximate location from address (IBGE)",
    val sourceChargingLocation: String = "Location reported by the charging source",
    val unnamedCharging: String = "Unnamed charging site",
    val confirmedCharging: String = "Confirmed by 2 sources",
)

data class MapOverlayListItem(
    val uuid: String,
    val title: String,
    val type: MapStationType,
    val typeLabel: String,
    val locationLabel: String,
    val contentDescription: String,
    val legalName: String? = null,
)

private val CANONICAL_UUID = Regex("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
private const val METERS_PER_DEGREE = 111_320.0
private const val EARTH_RADIUS_METERS = 6_371_000.0

fun prepareOverlay(
    markers: List<MapOverlayMarker>,
    radiusMeters: Double = 60.0,
    generation: Long = System.currentTimeMillis(),
): MapOverlayPreparation {
    require(radiusMeters > 0.0)
    val unique = LinkedHashMap<String, MapOverlayMarker>()
    var rejected = 0
    var duplicates = 0
    for (marker in markers) {
        val uuid = marker.uuid.lowercase(Locale.ROOT)
        if (!CANONICAL_UUID.matches(uuid) || marker.latitude !in -90.0..90.0 || marker.longitude !in -180.0..180.0 ||
            (!marker.fuel && !marker.charging && marker.toll == null)
        ) {
            rejected++
            continue
        }
        val normalized = marker.copy(uuid = uuid)
        val previous = unique[uuid]
        if (previous == null) {
            unique[uuid] = normalized
        } else {
            duplicates++
            unique[uuid] = mergeDuplicate(previous, normalized)
        }
    }
    if (unique.isEmpty()) return MapOverlayPreparation(emptyList(), rejected, duplicates)
    // B-BR-MAP-01: unknown/city-centroid never become exact pins. They stay
    // reachable through the accessible list with an explicit warning. Every
    // pin tier (reviewed, osm-mapped, anp-reported, address-point) is drawn.
    val (pinnable, unpinned) = unique.values.partition { it.canRouteByCoordinates }
    if (pinnable.isEmpty()) {
        return MapOverlayPreparation(emptyList(), rejected, duplicates, unpinned = unpinned.toList())
    }

    val meanLatitude = pinnable.sumOf { it.latitude } / pinnable.size
    val latStep = radiusMeters / METERS_PER_DEGREE
    val lonStep = radiusMeters / (METERS_PER_DEGREE * cos(Math.toRadians(meanLatitude)).coerceAtLeast(0.1))
    val clustersByCell = HashMap<Pair<Long, Long>, MutableList<MutableCluster>>()
    val clusters = mutableListOf<MutableCluster>()

    for (marker in pinnable) {
        if (marker.toll != null) {
            // B-BR-MAP-TOLL-01: a toll never joins a station cluster, nor starts one.
            clusters += MutableCluster(marker)
            continue
        }
        val cell = cellOf(marker.latitude, marker.longitude, latStep, lonStep)
        var nearest: MutableCluster? = null
        var nearestDistance = Double.MAX_VALUE
        for (dy in -1L..1L) {
            for (dx in -1L..1L) {
                clustersByCell[cell.first + dy to cell.second + dx]?.forEach { candidate ->
                    val distance = distanceMeters(marker.latitude, marker.longitude, candidate.latitude, candidate.longitude)
                    if (distance <= radiusMeters && distance < nearestDistance) {
                        nearest = candidate
                        nearestDistance = distance
                    }
                }
            }
        }
        if (nearest == null) {
            val cluster = MutableCluster(marker)
            clusters += cluster
            clustersByCell.getOrPut(cell) { mutableListOf() }.add(cluster)
        } else {
            nearest.members += marker
        }
    }

    return MapOverlayPreparation(
        clusters = clusters.mapIndexed { index, cluster ->
            MapOverlayCluster("c$generation-$index", cluster.latitude, cluster.longitude, cluster.members.toList())
        },
        rejected = rejected,
        duplicates = duplicates,
        unpinned = unpinned.toList(),
    )
}

fun overlayListItems(
    clusters: List<MapOverlayCluster>,
    labels: MapOverlayLabels = MapOverlayLabels(),
    unpinned: List<MapOverlayMarker> = emptyList(),
): List<MapOverlayListItem> = (clusters
    .flatMap { it.markers } + unpinned)
    .filter { it.toll == null }
    .distinctBy { it.uuid }
    .sortedWith(compareBy({ it.title.lowercase(Locale.ROOT) }, { it.uuid }))
    .map { marker ->
        val typeLabel = if (marker.confirmedByTwoSources) {
            "${typeLabel(marker, labels)} · ${labels.confirmedCharging}"
        } else typeLabel(marker, labels)
        val locationLabel = locationLabel(marker.locationQuality, labels)
        val description = listOfNotNull(marker.title, marker.legalName, typeLabel, locationLabel, marker.subtitle)
            .filter { it.isNotBlank() }
            .joinToString(", ")
        MapOverlayListItem(
            uuid = marker.uuid,
            title = marker.title,
            type = stationType(marker),
            typeLabel = typeLabel,
            locationLabel = locationLabel,
            contentDescription = description,
            legalName = marker.legalName,
        )
    }

internal const val OVERLAY_CATEGORY_NAME = "Abastevo overlay v1:"

/** Map labels have no per-pin size control, so length is the clutter lever. */
internal const val OVERLAY_NAME_MAX_LENGTH = 40

internal fun String.truncatedOverlayName(maxLength: Int = OVERLAY_NAME_MAX_LENGTH): String {
    require(maxLength > 1)
    if (length <= maxLength) return this
    return take(maxLength - 1) + "…"
}

// BookmarkManager appends decimal suffixes when a category name already exists.
internal fun overlayCategoryName(generation: Long): String = "${OVERLAY_CATEGORY_NAME}g$generation:"

internal fun isOverlayCategoryGeneration(name: String, generation: Long): Boolean =
    name.startsWith(overlayCategoryName(generation)) &&
        name.removePrefix(overlayCategoryName(generation)).all { it in '0'..'9' }

internal fun isOwnedOverlayCategory(name: String): Boolean {
    if (!name.startsWith(OVERLAY_CATEGORY_NAME)) return false
    val suffix = name.removePrefix(OVERLAY_CATEGORY_NAME)
    return suffix.all { it in '0'..'9' } || Regex("g[0-9]+:[0-9]*").matches(suffix)
}

/**
 * One placemark of the station overlay. [kml] is its whole text, so a change of
 * label, symbol or place makes it a different pin; [name] is what the engine
 * reports back for it.
 */
internal data class OverlayPin(val kml: String, val name: String, val latitude: Double, val longitude: Double)

/**
 * [hiddenUuid] is the focused station: its highlight replaces the regular pin
 * (B-BR-MAP-FOCUS-01). A square pin under a round highlight always showed its
 * corners, so the two are never stacked.
 */
internal fun overlayPins(clusters: List<MapOverlayCluster>, hiddenUuid: String? = null): List<OverlayPin> =
    clusters.mapNotNull { cluster ->
        val marker = cluster.markers.singleOrNull()
        when {
            marker == null -> OverlayPin(
                buildString {
                    appendPlacemark(
                        name = cluster.count.toString(),
                        description = "${cluster.count} stations",
                        latitude = cluster.latitude,
                        longitude = cluster.longitude,
                        style = "bluegray",
                        icon = "Information",
                    )
                },
                cluster.count.toString(),
                cluster.latitude,
                cluster.longitude,
            )
            marker.uuid == hiddenUuid -> null
            else -> OverlayPin(
                buildString {
                    appendPlacemark(
                        name = escapeXml(marker.pinLabel()),
                        description = describe(marker),
                        latitude = marker.latitude,
                        longitude = marker.longitude,
                        style = when {
                            marker.toll != null -> "blue"
                            marker.fuel && marker.charging -> "purple"
                            marker.charging -> "teal"
                            // Approximate tiers (anp-reported, address-point) stay visually distinct.
                            marker.locationQuality.isApproximate -> "yellow"
                            else -> "orange"
                        },
                        icon = when {
                            marker.toll != null -> "Information"
                            marker.fuel && marker.charging -> "Gas"
                            marker.charging -> "ChargingStation"
                            else -> "Gas"
                        },
                        customImage = marker.toll?.symbol
                            ?: if (marker.charging && !marker.fuel) STATION_EV_SYMBOL else STATION_FUEL_SYMBOL,
                    )
                },
                marker.pinLabel(),
                marker.latitude,
                marker.longitude,
            )
        }
    }

internal fun buildOverlayKml(
    clusters: List<MapOverlayCluster>,
    categoryName: String = OVERLAY_CATEGORY_NAME,
    hiddenUuid: String? = null,
): String = overlayDocument(categoryName, overlayPins(clusters, hiddenUuid))

internal fun overlayDocument(categoryName: String, pins: List<OverlayPin>): String = buildString {
    appendLine("""<?xml version="1.0" encoding="UTF-8"?>""")
    appendLine("""<kml xmlns="http://www.opengis.net/kml/2.2">""")
    appendLine("  <Document>")
    appendLine("    <name>${escapeXml(categoryName)}</name>")
    pins.forEach { append(it.kml) }
    appendLine("  </Document>")
    appendLine("</kml>")
}

/** What one overlay refresh changes on the map. */
internal data class OverlayDelta(val remove: List<String>, val add: List<OverlayPin>)

/**
 * B-BR-MAP-OVERLAY-01: the engine animates every pin it creates, so a refresh
 * deletes only pins that left and creates only pins that arrived. Pins in both
 * lists stay untouched; the layer is never redrawn as a whole.
 */
internal fun overlayDelta(shown: Set<String>, desired: List<OverlayPin>): OverlayDelta {
    val wanted = desired.distinctBy { it.kml }
    val keys = wanted.mapTo(HashSet()) { it.kml }
    return OverlayDelta(shown.filter { it !in keys }, wanted.filter { it.kml !in shown })
}

/** A bookmark the engine created from an overlay import, in its own coordinates. */
internal data class ImportedOverlayPin(val id: Long, val name: String, val mercatorX: Double, val mercatorY: Double)

/** CoMaps mercator Y, in degrees, for [latitude]. */
internal fun mercatorY(latitude: Double): Double {
    val clamped = latitude.coerceIn(-86.0, 86.0)
    return Math.toDegrees(ln(tan(PI / 4 + Math.toRadians(clamped) / 2)))
}

/**
 * Pairs imported bookmarks with their pins by name, then by the nearest place.
 * Import order is not trusted. Null when the two sets do not correspond.
 */
internal fun matchImportedPins(pins: List<OverlayPin>, imported: List<ImportedOverlayPin>): Map<String, Long>? {
    if (pins.size != imported.size) return null
    val byName = imported.groupBy { it.name }.mapValues { it.value.toMutableList() }
    val matched = HashMap<String, Long>(pins.size)
    for (pin in pins) {
        val candidates = byName[pin.name] ?: return null
        val y = mercatorY(pin.latitude)
        val best = candidates.minByOrNull { (it.mercatorX - pin.longitude).pow(2) + (it.mercatorY - y).pow(2) } ?: return null
        candidates.remove(best)
        matched[pin.kml] = best.id
    }
    return matched
}

private class MutableCluster(val anchor: MapOverlayMarker) {
    val members = mutableListOf(anchor)
    val latitude: Double get() = anchor.latitude
    val longitude: Double get() = anchor.longitude
}

private fun mergeDuplicate(existing: MapOverlayMarker, incoming: MapOverlayMarker): MapOverlayMarker {
    val useIncomingLocation = incoming.hasValidCoordinates &&
        (!existing.hasValidCoordinates || incoming.locationQuality.rank > existing.locationQuality.rank)
    return existing.copy(
        latitude = if (useIncomingLocation) incoming.latitude else existing.latitude,
        longitude = if (useIncomingLocation) incoming.longitude else existing.longitude,
        title = existing.title.ifBlank { incoming.title },
        fuel = existing.fuel || incoming.fuel,
        charging = existing.charging || incoming.charging,
        locationQuality = if (useIncomingLocation) incoming.locationQuality else existing.locationQuality,
        subtitle = existing.subtitle.ifBlank { incoming.subtitle },
        hasValidCoordinates = existing.hasValidCoordinates || incoming.hasValidCoordinates,
        confirmedByTwoSources = existing.confirmedByTwoSources || incoming.confirmedByTwoSources,
    )
}

private fun cellOf(latitude: Double, longitude: Double, latStep: Double, lonStep: Double): Pair<Long, Long> =
    kotlin.math.floor(latitude / latStep).toLong() to kotlin.math.floor(longitude / lonStep).toLong()

private fun distanceMeters(lat1: Double, lon1: Double, lat2: Double, lon2: Double): Double {
    val x = Math.toRadians(lon2 - lon1) * cos(Math.toRadians((lat1 + lat2) / 2.0))
    val y = Math.toRadians(lat2 - lat1)
    return sqrt(x * x + y * y) * EARTH_RADIUS_METERS
}

private fun stationType(marker: MapOverlayMarker): MapStationType = when {
    marker.fuel && marker.charging -> MapStationType.FUEL_AND_CHARGING
    marker.charging -> MapStationType.CHARGING
    else -> MapStationType.FUEL
}

private fun typeLabel(marker: MapOverlayMarker, labels: MapOverlayLabels): String = when {
    marker.fuel && marker.charging -> labels.fuelAndCharging
    marker.charging -> labels.charging
    else -> labels.fuel
}

private fun locationLabel(quality: MapStationLocationQuality, labels: MapOverlayLabels): String = when (quality) {
    MapStationLocationQuality.UNKNOWN -> labels.unknownLocation
    MapStationLocationQuality.CITY_CENTROID -> labels.cityCentroidLocation
    MapStationLocationQuality.REVIEWED -> labels.reviewedLocation
    MapStationLocationQuality.OSM_MAPPED -> labels.osmMappedLocation
    MapStationLocationQuality.ANP_REPORTED -> labels.anpReportedLocation
    MapStationLocationQuality.CHARGING_SOURCE -> labels.sourceChargingLocation
    MapStationLocationQuality.ADDRESS_POINT -> labels.addressPointLocation
}

private fun MapOverlayMarker.pinLabel(): String =
    (if (confirmedByTwoSources) "✓ $title" else title).truncatedOverlayName()

private fun describe(marker: MapOverlayMarker): String = listOf(
    marker.title,
    if (marker.toll != null) "Toll" else typeLabel(marker, MapOverlayLabels()),
    locationLabel(marker.locationQuality, MapOverlayLabels()),
).filter { it.isNotBlank() }.joinToString(" - ")

private fun StringBuilder.appendPlacemark(
    name: String,
    description: String,
    latitude: Double,
    longitude: Double,
    style: String,
    icon: String,
    customImage: String? = null,
) {
    appendLine("    <Placemark>")
    appendLine("      <name>$name</name>")
    appendLine("      <description>${escapeXml(description)}</description>")
    appendLine("      <styleUrl>#placemark-$style</styleUrl>")
    appendLine("""      <ExtendedData xmlns:mwm="https://comaps.app">""")
    appendLine("        <mwm:icon>$icon</mwm:icon>")
    if (customImage != null) {
        // Native CustomImage: symbol from the app's atlas from zoom 1 up, in
        // place of the SDK pin; style/icon stay as the fallback.
        appendLine("        <mwm:properties>")
        appendLine("""          <mwm:value key="CustomImage">1,$customImage</mwm:value>""")
        appendLine("        </mwm:properties>")
    }
    appendLine("      </ExtendedData>")
    appendLine("      <Point><coordinates>$longitude,$latitude</coordinates></Point>")
    appendLine("    </Placemark>")
}

/** Abastevo station art packed into the symbol atlas (maps/style/symbols). */
internal const val STATION_FUEL_SYMBOL = "abastevo-station-fuel"
internal const val STATION_EV_SYMBOL = "abastevo-station-ev"

/** Enlarged, ringed art for the selected station (replaces the SDK selection circle). */
internal const val STATION_FUEL_SELECTED_SYMBOL = "abastevo-station-fuel-selected"
internal const val STATION_EV_SELECTED_SYMBOL = "abastevo-station-ev-selected"

internal const val TOLL_PLAZA_SYMBOL = "abastevo-toll-plaza"
internal const val TOLL_FREE_FLOW_SYMBOL = "abastevo-toll-free-flow"
internal const val TOLL_PLAZA_SELECTED_SYMBOL = "abastevo-toll-plaza-selected"
internal const val TOLL_FREE_FLOW_SELECTED_SYMBOL = "abastevo-toll-free-flow-selected"

internal const val HIGHLIGHT_CATEGORY_NAME = "Abastevo selection v1:"

internal fun highlightCategoryName(generation: Long): String = "${HIGHLIGHT_CATEGORY_NAME}g$generation:"

internal fun isOwnedHighlightCategory(name: String): Boolean {
    if (!name.startsWith(HIGHLIGHT_CATEGORY_NAME)) return false
    return Regex("g[0-9]+:[0-9]*").matches(name.removePrefix(HIGHLIGHT_CATEGORY_NAME))
}

/** One-placemark category drawn over the regular pin of the selected station. */
internal fun buildHighlightKml(marker: MapOverlayMarker, categoryName: String): String = buildString {
    appendLine("""<?xml version="1.0" encoding="UTF-8"?>""")
    appendLine("""<kml xmlns="http://www.opengis.net/kml/2.2">""")
    appendLine("  <Document>")
    appendLine("    <name>${escapeXml(categoryName)}</name>")
    appendPlacemark(
        name = escapeXml(marker.pinLabel()),
        description = describe(marker),
        latitude = marker.latitude,
        longitude = marker.longitude,
        style = when {
            marker.toll != null -> "blue"
            marker.charging && !marker.fuel -> "teal"
            else -> "orange"
        },
        icon = when {
            marker.toll != null -> "Information"
            marker.charging && !marker.fuel -> "ChargingStation"
            else -> "Gas"
        },
        customImage = marker.toll?.selectedSymbol
            ?: if (marker.charging && !marker.fuel) STATION_EV_SELECTED_SYMBOL else STATION_FUEL_SELECTED_SYMBOL,
    )
    appendLine("  </Document>")
    appendLine("</kml>")
}

private fun escapeXml(value: String): String = value
    .replace("&", "&amp;")
    .replace("<", "&lt;")
    .replace(">", "&gt;")
    .replace("\"", "&quot;")
    .replace("'", "&apos;")
