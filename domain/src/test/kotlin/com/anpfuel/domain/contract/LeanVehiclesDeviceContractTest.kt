package com.anpfuel.domain.contract

import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.discovery.DeviceProximityRule
import com.anpfuel.domain.discovery.NearbyServerStation
import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.discovery.StationLocationQuality
import com.anpfuel.domain.driver.DriverClock
import com.anpfuel.domain.driver.DriverDayEarnings
import com.anpfuel.domain.driver.DriverDistanceScope
import com.anpfuel.domain.driver.DriverGpsFix
import com.anpfuel.domain.driver.DriverGpsPolicy
import com.anpfuel.domain.driver.DriverGpsQuality
import com.anpfuel.domain.driver.DriverWorkInput
import com.anpfuel.domain.model.AveragePrice
import com.anpfuel.domain.rule.CitySavingsRule
import com.anpfuel.domain.rule.DetourSavings
import com.anpfuel.domain.rule.DiscountComparison
import com.anpfuel.domain.rule.DiscountPayment
import com.anpfuel.domain.rule.PersonalDiscount
import com.anpfuel.domain.rule.PumpPrice
import com.anpfuel.domain.share.PublicWebLinks
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.PriceAmount
import com.anpfuel.domain.valueobject.SurveyWeek
import java.time.LocalDate
import org.junit.jupiter.api.Test

/** Savings, places, links and driver input against Rules/Vehicles{Savings,Places,Device,Work}.lean. */
class LeanVehiclesDeviceContractTest {
    @Test
    fun theDifferenceOfACity() = LeanContract.replay("vehicles/city-saving") { input ->
        val prices = input.list("surveys").map { survey ->
            AveragePrice.create(
                priceSurveyId = DomainId.generate(),
                surveyWeek = SurveyWeek.fromIsoDates("2026-12-20", "2026-12-26"),
                state = BrazilianState.MATO_GROSSO,
                municipality = "Sorriso",
                fuelProduct = FuelProduct.valueOf(survey["fuel"] as String),
                stationCount = (survey["stations"] as Long?)?.toInt(),
                average = cents(survey["average"]),
                minimum = cents(survey["lowest"]),
            )
        }
        val saving = CitySavingsRule.saving(prices)
        val parity = CitySavingsRule.ethanolParity(prices)
        mapOf("fuel" to saving?.fuelProduct?.name,
            "saving" to saving?.amount?.value?.movePointRight(2)?.longValueExact(),
            "parity" to parity?.ratioTenths?.toLong(), "side" to parity?.position?.name)
    }

    @Test
    fun theCostOfADetour() = LeanContract.replay("vehicles/detour") { input ->
        fun text(key: String) = thousandths(input.long(key))
        DetourSavings.compare(text("near"), text("other"), text("litres"), text("km_per_litre"), text("extra"))
            ?.let { mapOf("gross" to it.gross, "fuel" to it.fuel, "net" to it.net) }
    }

    @Test
    fun theListWithPersonalDiscounts() = LeanContract.replay("vehicles/discount-rank") { input ->
        @Suppress("UNCHECKED_CAST")
        val extra = input["extra"] as Map<String, Long>
        DiscountComparison.rank(
            rows = input.list("quotes").map {
                val day = (it["day"] as Long?)?.let(::day)
                PumpPrice(it["id"] as String, it["brand"] as String?, it.long("cents"), day)
            },
            offers = input.list("offers").map {
                PersonalDiscount(
                    it["target"] as String, it["by_brand"] as Boolean, FuelProduct.valueOf(it["fuel"] as String),
                    DiscountPayment.valueOf(it["payment"] as String), day(it.long("last_day")), it.long("amount"),
                    it["percent"] as Boolean,
                )
            },
            fuel = FuelProduct.GASOLINE_REGULAR,
            payment = DiscountPayment.PIX,
            today = day(input.long("today")),
            near = thousandths(input.long("near")),
            litres = thousandths(input.long("litres")),
            kmPerLitre = thousandths(input.long("km_per_litre")),
            extraKm = extra.mapValues { thousandths(it.value) },
        ).map { mapOf("id" to it.quote.id, "personal" to it.personal, "net" to it.net) }
    }

    @Test
    fun theStationOfAPhoto() = LeanContract.replay("vehicles/photo-station") { input ->
        val stations = input.list("stations").map { row ->
            val pin = row["pin"] as Boolean
            near(id = row.long("id"), distance = row.long("distance"), city = if (row["in_city"] as Boolean) 1L else 2L,
                quality = if (pin) StationLocationQuality.REVIEWED else StationLocationQuality.CITY_CENTROID)
        }
        val city = FeedCity(ibge(1), BrazilianState.MATO_GROSSO, "Sorriso").takeIf { input["city_known"] as Boolean }
        val choices = DeviceProximityRule.photoChoices(stations, input.long("accuracy").toDouble(), city)
        mapOf("plausible" to choices.plausible.map(::number), "suggestion" to choices.suggestion?.let(::number))
    }

    @Test
    fun theCityOfTheDevice() = LeanContract.replay("vehicles/device-city") { input ->
        val stations = input.list("stations").mapIndexed { index, row ->
            near(index + 1L, row.long("distance"), row["city"] as Long?, point = row.long("point"))
        }
        DeviceProximityRule.municipalityOf(stations)?.ibgeCode?.takeLast(1)?.toLong()
    }

    @Test
    fun theLinksOfAStation() = LeanContract.replay("vehicles/station-link") { input ->
        val id = input["id"] as String
        mapOf("station" to PublicWebLinks.station(id),
            "history" to PublicWebLinks.stationHistory(id, input["language"] as String))
    }

    @Test
    fun theAddressOfACity() = LeanContract.replay("vehicles/city-slug") { input ->
        PublicWebLinks.slug(input["name"] as String)
    }

    @Test
    fun aTypedAmountOrDistance() = LeanContract.replay("vehicles/typed-number") { input ->
        val text = input["text"] as String
        val region = (input["region"] as String).single()
        if (input["kind"] == "MONEY") DriverWorkInput.centavos(text, region) else DriverWorkInput.metres(text, region)
    }

    /**
     * The positions of the model are metres on a meridian. The tiny excess keeps a whole number of metres whole after
     * the sphere, and the limits have a millimetre more for the same reason.
     */
    @Test
    fun theDistanceOfThePhone() = LeanContract.replay("vehicles/gps-track") { input ->
        val policy = DriverGpsPolicy(1, 30.0, 10_000, 10_000, 100.001, 5.001)
        val track = input.list("fixes").fold(
            DriverGpsQuality.empty(DriverDistanceScope("owner", "origin", "car", "session"), policy),
        ) { track, row ->
            val latitude = Math.toDegrees(row.long("at") * (1 + 1e-7) / 6_371_000.0)
            val fix = DriverGpsFix(if (row["valid"] as Boolean) latitude else Double.NaN, 0.0,
                row.long("accuracy").toDouble(), clock(row.long("boot"), row.long("time")))
            track.append(fix, clock(row.long("now_boot"), row.long("now")))
        }.estimate()
        mapOf("distance" to track.distanceMetres, "accepted" to track.acceptedFixes, "gap" to track.hasGap,
            "complete" to track.complete, "rejected" to track.rejected)
    }

    @Test
    fun theEarningsPerKmOfADay() = LeanContract.replay("vehicles/work-day") { input ->
        DriverDayEarnings.centavosPerKm(input["net"] as Long?, input["metres"] as Long?)
    }

    private fun near(
        id: Long, distance: Long, city: Long?, point: Long = id,
        quality: StationLocationQuality = StationLocationQuality.REVIEWED,
    ) = NearbyServerStation(
        ServerStation.create(
            stationId = "00000000-0000-4000-8000-" + "$id".padStart(12, '0'), displayName = "Station $id",
            locationQuality = quality,
            latitude = -12.0 - point / 1000.0, longitude = -55.0, cnpjNormalized = null,
            municipalityCode = city?.let(::ibge), state = "MT", currentRevisionId = null,
        ),
        distance.toDouble(),
    )

    private fun number(station: NearbyServerStation): Long = station.station.stationId.takeLast(12).toLong()
    private fun ibge(city: Long) = "510000$city"
    private fun clock(boot: Long, time: Long) = DriverClock("boot-$boot", time, 1_000_000 + time)
    private fun day(day: Long): LocalDate = LocalDate.of(2026, 12, day.toInt())
    private fun cents(value: Any?) = (value as Long?)?.let { PriceAmount.of(it.toBigDecimal().movePointLeft(2)) }
    private fun thousandths(value: Long): String = value.toBigDecimal().movePointLeft(3).toPlainString()

    private fun Map<String, Any?>.long(key: String): Long = this[key] as Long

    @Suppress("UNCHECKED_CAST")
    private fun Map<String, Any?>.list(key: String) = this[key] as List<Map<String, Any?>>
}
