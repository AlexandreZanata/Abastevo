package com.anpfuel.domain.contract

import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.discovery.StationLocationQuality
import com.anpfuel.domain.map.MapAssertion
import com.anpfuel.domain.map.MapAssertionCorpus
import com.anpfuel.domain.map.MapCapabilities
import com.anpfuel.domain.map.MapClocks
import com.anpfuel.domain.map.MapContractException
import com.anpfuel.domain.map.MapDisplayPoint
import com.anpfuel.domain.map.MapIdentities
import com.anpfuel.domain.map.MapLocation
import com.anpfuel.domain.map.MapLocationQuality
import com.anpfuel.domain.map.MapPrice
import com.anpfuel.domain.map.MapPriceUnit
import com.anpfuel.domain.map.MapProduct
import com.anpfuel.domain.map.MapRights
import com.anpfuel.domain.map.MapService
import com.anpfuel.domain.map.MapSource
import com.anpfuel.domain.map.StationPinQuery
import com.anpfuel.domain.map.isSafeMapPackagePath
import com.anpfuel.domain.map.saved.TrackRecordingPolicy
import com.anpfuel.domain.routing.NavigationFix
import com.anpfuel.domain.routing.NavigationFixPolicy
import com.anpfuel.domain.routing.RoutePoint
import com.anpfuel.domain.routing.reviewedEntrance
import java.time.Instant
import java.time.LocalDate
import java.time.format.DateTimeParseException
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

/** The map of the phone against contracts/lean/Abastevo/Rules/MapsPublication.lean and MapsPhone.lean. */
class LeanMapsContractTest {
    @Test
    fun thePointOfAPlace() = LeanContract.replay("maps/location") {
        accepted {
            val location = MapLocation(
                latitudeDeg = it.text("lat"), longitudeDeg = it.text("lon"),
                quality = MapLocationQuality.fromWire(it["quality"] as String),
                displayPoint = (it["spot"] as String?)?.let(MapDisplayPoint::fromWire),
                entranceLatitudeDeg = it.text("entranceLat"), entranceLongitudeDeg = it.text("entranceLon"),
            )
            val flags = MapCapabilities(false, it["pin"] as Boolean, it["entrance"] as Boolean, false)
            corpus(assertion(location = location, capabilities = flags))
        }
    }

    @Test
    fun thePricesOfAPlace() = LeanContract.replay("maps/prices") { input ->
        accepted {
            val source = MapSource.fromWire(input["source"] as String)
            val prices = (input["prices"] as List<*>).map(::part).map {
                MapPrice(
                    source = MapSource.fromWire(it["source"] as String), stationId = uuid(it["station"]!!),
                    product = MapProduct.fromWire(it["product"] as String),
                    unit = MapPriceUnit.entries.find { unit -> unit.wire == it["unit"] }
                        ?: throw MapContractException("unit"),
                    amountMilliBrl = it["amount"] as Long, observedAt = LocalDate.of(2026, 10, 5),
                    periodStart = day(it["first"]), periodEnd = day(it["last"]),
                )
            }
            val flags = MapCapabilities(input["known"] as Boolean, false, false, false)
            val station = input["station"]?.let(::uuid)
            corpus(assertion(source = source, station = station, prices = prices, capabilities = flags))
        }
    }

    @Test
    fun aGenerationIsWholeOrNothing() = LeanContract.replay("maps/publication") { input ->
        accepted {
            val items = (input["items"] as List<*>).map(::part).map {
                assertion(
                    id = uuid(it["id"]!!), source = MapSource.fromWire(it["source"] as String),
                    clocks = MapClocks(
                        Instant.parse(it["observed"] as String), Instant.parse(it["published"] as String),
                        Instant.parse(it["fetched"] as String),
                    ),
                    rights = MapRights(
                        MapSource.fromWire(it["rightsSource"] as String), it["license"] as String,
                        "a".repeat((it["attribution"] as Long).toInt()), if (it["hash"] == true) "a".repeat(64) else "",
                    ),
                    capabilities = MapCapabilities(false, false, false, it["live"] as Boolean),
                )
            }
            corpus(*items.toTypedArray())
        }
    }

    @Test
    fun thePathOfAMapFile() = LeanContract.replay("maps/package-path") { isSafeMapPackagePath(it["path"] as String) }

    @Test
    fun whichPositionIsUsed() = LeanContract.replay("maps/navigation-fix") {
        fun int(name: String) = it[name] as Long
        val fix = NavigationFix(
            latitude = int("lat").toDouble(), longitude = int("lon").toDouble(), accuracyMeters = int("accuracy") / 10f,
            timeMillis = int("wall"), elapsedRealtimeNanos = int("at"), speedMetersPerSecond = int("speed") / 10f,
            bearingDegrees = int("bearing").toFloat(),
        )
        val used = NavigationFixPolicy.accepts(fix, int("now"))
        val kept = TrackRecordingPolicy.accept(fix, int("now"), previous = null) != null
        assertEquals(used, kept, "a track uses the same gate")
        used
    }

    /** The station is at 0, 0, so thousandths of a degree are the same numbers for the phone and for the model. */
    @Test
    fun theEntranceOfAStation() = LeanContract.replay("maps/reviewed-entrance") { input ->
        fun degrees(value: Any?) = (value as Long / 1000.0).toString()
        val answers = (input["answers"] as List<*>).map(::part).map {
            val reviewed = it["reviewed"] as Boolean
            val point = it["point"] as List<*>
            val entrance = (it["entrance"] as List<*>?)?.takeIf { reviewed }
            val drawn = if (it["drawnAtEntrance"] == true) MapDisplayPoint.ENTRANCE else MapDisplayPoint.STATION
            val location = MapLocation(
                latitudeDeg = degrees(point[0]), longitudeDeg = degrees(point[1]),
                quality = if (reviewed) MapLocationQuality.REVIEWED else MapLocationQuality.OSM_MAPPED,
                displayPoint = if (reviewed) drawn else MapDisplayPoint.OSM_NODE,
                entranceLatitudeDeg = entrance?.let { e -> degrees(e[0]) },
                entranceLongitudeDeg = entrance?.let { e -> degrees(e[1]) },
            )
            assertion(
                station = uuid(it["station"]!!), location = location,
                services = setOf(if (it["fuel"] == true) MapService.FUEL else MapService.CHARGING),
                capabilities = MapCapabilities(false, true, location.entranceKnown, false),
            )
        }
        RoutePoint(0.0, 0.0, "Station").reviewedEntrance(uuid(1L), answers)?.let {
            assertEquals(false, it.approximateEntrance)
            listOf(Math.round(it.latitude * 1000), Math.round(it.longitude * 1000))
        }
    }

    @Test
    fun thePinsOfACity() = LeanContract.replay("maps/city-pins") { input ->
        val tiers = listOf(
            StationLocationQuality.CITY_CENTROID, StationLocationQuality.ADDRESS_POINT,
            StationLocationQuality.ANP_REPORTED,
            StationLocationQuality.OSM_MAPPED, StationLocationQuality.REVIEWED,
        )
        val stations = (input["stations"] as List<*>).map(::part).map {
            val place = if (it["point"] == true) -25.0 else null
            ServerStation.create(
                stationId = uuid(it["id"]!!), displayName = "Station",
                locationQuality = tiers[(it["rank"] as Long).toInt()],
                latitude = place, longitude = place, cnpjNormalized = null, municipalityCode = "410000${it["city"]}",
                state = if (it["state"] == 41L) "PR" else "SC", currentRevisionId = null,
            )
        }
        StationPinQuery("4100001", limit = (input["limit"] as Long).toInt()).select(stations)
            .map { it.stationId.takeLast(12).toLong() }
    }

    private val instant = Instant.parse("2026-10-18T12:00:00Z")

    private fun assertion(
        id: String = uuid(1L), source: MapSource = MapSource.ANP, station: String? = uuid(1L),
        location: MapLocation = MapLocation(null, null, MapLocationQuality.UNKNOWN, null, null, null),
        services: Set<MapService> = setOf(MapService.FUEL), prices: List<MapPrice> = emptyList(),
        clocks: MapClocks = MapClocks(instant, instant, instant),
        rights: MapRights = MapRights(source, "ADMITTED", "synthetic", "a".repeat(64)),
        capabilities: MapCapabilities,
    ) = MapAssertion(
        id = id, source = source, kind = "FUEL_STATION", name = "Station",
        identities = MapIdentities(station, null, null, null, null, null, null),
        location = location, services = services,
        prices = prices, charging = null, clocks = clocks, rights = rights, capabilities = capabilities,
    )

    private fun corpus(vararg assertions: MapAssertion) =
        MapAssertionCorpus("abastevo.map-assertions-v1", 1, "g", assertions.toList())

    /** Only the refusals of the contract count: another exception is a defect and stays visible. */
    private fun accepted(build: () -> Any): Boolean = try {
        build()
        true
    } catch (_: MapContractException) {
        false
    } catch (_: DateTimeParseException) {
        false
    }

    private fun uuid(number: Any) = "00000000-0000-4000-8000-" + number.toString().padStart(12, '0')
    private fun day(number: Any?) = (number as Long?)?.let { LocalDate.of(2026, 10, it.toInt()) }

    @Suppress("UNCHECKED_CAST")
    private fun part(value: Any?) = value as Map<String, Any?>
    private fun Map<String, Any?>.text(name: String) = this[name]?.toString()
}
