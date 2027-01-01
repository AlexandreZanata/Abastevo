package com.anpfuel.domain.contract

import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.model.AveragePrice
import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.model.RetailStation
import com.anpfuel.domain.model.StationPrice
import com.anpfuel.domain.model.UserPreferences
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.premium.AdmissionAuthority
import com.anpfuel.domain.premium.AdmissionOutcome
import com.anpfuel.domain.premium.AdmissionScope
import com.anpfuel.domain.premium.VehicleAdmissionRule
import com.anpfuel.domain.rule.ActiveSurveyWeekRule
import com.anpfuel.domain.rule.AppStartDestinationRule
import com.anpfuel.domain.rule.GeoDistanceRule
import com.anpfuel.domain.rule.IntelligentSearchRankingRule
import com.anpfuel.domain.rule.MaxRegisteredVehiclesRule
import com.anpfuel.domain.rule.NearestBestPriceStationRule
import com.anpfuel.domain.rule.NominatimRateLimitRule
import com.anpfuel.domain.rule.PriceDropDetectionRule
import com.anpfuel.domain.rule.TankFillCostRule
import com.anpfuel.domain.rule.WeekSelectionBeforeSyncRule
import com.anpfuel.domain.valueobject.BatteryCapacity
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.Cnpj
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.GeoCoordinates
import com.anpfuel.domain.valueobject.MunicipalityCatalogEntry
import com.anpfuel.domain.valueobject.PriceAmount
import com.anpfuel.domain.valueobject.Propulsion
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.domain.valueobject.TankCapacity
import com.anpfuel.domain.valueobject.VehiclePriceSource
import java.math.BigDecimal
import java.time.Instant
import java.time.LocalDate
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

/** The rules of the survey on the phone against contracts/lean/Abastevo/Rules/CoreApp.lean. */
class LeanCoreAppContractTest {
    @Test
    fun aSurveyWeekHasAtMostSevenDays() {
        val start = LocalDate.of(2026, 1, 4)
        for (days in -1L..10L) {
            val accepted = try {
                SurveyWeek(start, start.plusDays(days - 1)).inclusiveDayCount == days
            } catch (_: DomainException) {
                false
            }
            assertEquals(days in 1L..7L, accepted, "a survey of $days days")
        }
    }

    @Test
    fun theWeekOfEachScreen() = LeanContract.replay("core/survey-week") { input ->
        val surveys = surveys(input)
        val active = (input["active"] as Long?)?.let { week(it) }
        buildMap<String, Any> {
            ActiveSurveyWeekRule.resolveDisplayWeek(active, surveys)?.let { put("averages", number(it)) }
            ActiveSurveyWeekRule.resolveStationWeek(active, surveys)?.let { put("stations", number(it)) }
        }
    }

    @Test
    fun theFirstScreen() = LeanContract.replay("core/start-screen") { input ->
        val active = (input["active"] as Long?)?.let { week(it) }
        val automatic = input["automatic"] as Boolean
        val screen = AppStartDestinationRule.resolve(
            onboardingCompleted = input["ready"] as Boolean,
            activeSurveyWeek = active,
            importedSurveys = surveys(input),
            autoDownloadLatestWeek = automatic,
        )
        mapOf(
            "screen" to screen.name,
            "asks" to WeekSelectionBeforeSyncRule.requiresWeekSelection(active, automatic),
        )
    }

    @Test
    fun thePriceOfATank() = LeanContract.replay("core/tank-fill") { input ->
        val tank = TankCapacity.of(BigDecimal.valueOf(input["tank"] as Long, 2))
        val (stations, average) = prices(input["week"])
        TankFillCostRule.estimate(vehicle(input, tank), TankFillCostRule.PriceContext(stations, average))?.let {
            mapOf(
                "price" to cents(it.unitPrice),
                "source" to it.unitPriceSource.name,
                "total" to cents(it.totalCost),
            )
        }
    }

    @Test
    fun theAlertOfALowerPrice() = LeanContract.replay("core/price-drop") { input ->
        val (nowStations, nowAverage) = prices(input["now"])
        val (oldStations, oldAverage) = prices(input["before"])
        val (current, previous) = PriceDropDetectionRule.resolveComparisonPrices(
            vehicle = vehicle(input, TankCapacity.of(BigDecimal("50"))),
            currentWeek = PriceDropDetectionRule.WeekPriceContext(nowStations, nowAverage),
            previousWeek = PriceDropDetectionRule.WeekPriceContext(oldStations, oldAverage),
        )
        PriceDropDetectionRule.shouldNotify(current, previous)
    }

    @Test
    fun theSearchForACity() = LeanContract.replay("core/city-search") { input ->
        val cities = (input["cities"] as List<*>).map { city ->
            val (state, name) = city as List<*>
            MunicipalityCatalogEntry(requireNotNull(BrazilianState.fromAbbreviation(state as String)), name as String)
        }
        IntelligentSearchRankingRule.rank(input["query"] as String, cities).map {
            listOf(it.entry.state.abbreviation, it.entry.municipality, it.matchType.name)
        }
    }

    /** BR-028: the four distances that a person may choose, and the one before any choice. */
    @Test
    fun theRadiusOfTheSearchHasFourChoices() {
        assertEquals(listOf(3, 5, 10, 15), UserPreferences.NEAREST_STATION_RADIUS_KM_OPTIONS)
        assertEquals(3_000.0, UserPreferences().getNearestStationRadiusMeters())
        for (km in listOf(3, 5, 10, 15)) {
            assertEquals(km * 1_000.0, UserPreferences(nearestStationRadiusKm = km).getNearestStationRadiusMeters())
        }
    }

    @Test
    fun theNearestCheapStation() = LeanContract.replay("core/nearest-station") { input ->
        val offers = objects(input["offers"])
        val places = offers.associate { cnpj(it["id"] as Long) to it }
        val asked = NearestBestPriceStationRule.selectCandidates(
            offers.map { station(it["id"] as Long, FuelProduct.GASOLINE_REGULAR, it["price"] as Long) },
        )
        val here = place(0)
        val best = NearestBestPriceStationRule.select(
            candidates = asked.filter { places.getValue(it.station.cnpj)["found"] as Boolean }.map {
                val distance = places.getValue(it.station.cnpj)["distance"] as Long
                NearestBestPriceStationRule.Candidate(it.station, it.price, place(distance))
            },
            deviceLocation = here,
            // The distance of a station on the limit is this same number.
            searchRadiusMeters = GeoDistanceRule.distanceMeters(here, place(input["radius"] as Long)),
        )
        buildMap<String, Any> {
            put("asked", asked.map { it.station.cnpj.digits.toLong() })
            best?.let { put("best", it.station.cnpj.digits.toLong()) }
        }
    }

    @Test
    fun thePaceOfTheAddressService() = LeanContract.replay("core/geocode-pace") { input ->
        var last: Instant? = null
        (input["attempts"] as List<*>).filter { at ->
            val now = Instant.ofEpochMilli(at as Long)
            NominatimRateLimitRule.canRequest(now, last).also { passes -> if (passes) last = now }
        }
    }

    @Test
    fun theGarage() = LeanContract.replay("core/garage") { input ->
        var count = (input["count"] as Long).toInt()
        for (add in input["asks"] as List<*>) {
            when {
                add == false -> count = maxOf(0, count - 1)
                admits(count) -> count++
            }
        }
        mapOf("room" to admits(count), "count" to count.toLong())
    }

    /** The question of the save (`SaveVehicleUseCase`); the screen asks the other rule, so both must agree. */
    private fun admits(count: Int): Boolean {
        fun answer(authority: AdmissionAuthority) =
            VehicleAdmissionRule.decide(AdmissionScope.LOCAL, authority, count, 1) == AdmissionOutcome.ACCEPT
        val admitted = answer(AdmissionAuthority.SERVER_VERIFIED)
        assertEquals(MaxRegisteredVehiclesRule.canRegister(count), admitted, "the screen with $count vehicles")
        assertEquals(admitted, AdmissionAuthority.entries.any(::answer), "any authority with $count vehicles")
        return admitted
    }

    private val firstWeek = LocalDate.of(2026, 1, 4)

    private fun week(number: Long): SurveyWeek {
        val start = firstWeek.plusWeeks(number)
        return SurveyWeek(start, start.plusDays(6))
    }

    private fun number(week: SurveyWeek): Long = (week.startDate.toEpochDay() - firstWeek.toEpochDay()) / 7

    private fun surveys(input: Map<String, Any?>): List<PriceSurvey> = objects(input["surveys"]).map { survey ->
        PriceSurvey.create(week(survey["week"] as Long)).apply {
            if (survey["averages"] as Boolean) markSummaryImported(Instant.EPOCH)
            if (survey["stations"] as Boolean) markStationImported(Instant.EPOCH)
        }
    }

    private fun fuel(number: Long): FuelProduct =
        if (number == 0L) FuelProduct.ETHANOL else FuelProduct.GASOLINE_REGULAR

    private fun vehicle(input: Map<String, Any?>, tank: TankCapacity): Vehicle {
        val product = (input["fuel"] as Long?)?.let { fuel(it) }
        val source = (input["chosen"] as Long?)?.let { VehiclePriceSource.specific(cnpj(it)) }
            ?: VehiclePriceSource.cheapest()
        return Vehicle.create(
            displayName = "Vehicle",
            tankCapacity = tank.takeIf { product != null },
            fuelProduct = product,
            priceSource = source,
            propulsion = if (product == null) Propulsion.BEV else Propulsion.ICE,
            batteryCapacity = if (product == null) BatteryCapacity.ofWh(50_000) else null,
        )
    }

    private fun prices(input: Any?): Pair<List<StationPrice>, AveragePrice?> {
        val fields = input as Map<*, *>
        val stations = objects(fields["stations"]).map {
            station(it["id"] as Long, fuel(it["fuel"] as Long), it["price"] as Long)
        }
        val average = (fields["lowest"] as Long?)?.let { lowest ->
            AveragePrice.create(
                priceSurveyId = DomainId.forSurveyWeek(week(1)),
                surveyWeek = week(1),
                state = BrazilianState.PARANA,
                municipality = "CITY",
                fuelProduct = FuelProduct.GASOLINE_REGULAR,
                minimum = money(lowest),
            )
        }
        return stations to average
    }

    private fun station(id: Long, fuel: FuelProduct, price: Long): StationPrice = StationPrice.create(
        priceSurveyId = DomainId.forSurveyWeek(week(1)),
        surveyWeek = week(1),
        station = RetailStation.create(
            cnpj = cnpj(id),
            legalName = "STATION $id",
            tradeName = "STATION $id",
            address = "STREET $id",
            municipality = "CITY",
            state = BrazilianState.PARANA,
            brand = null,
        ),
        fuelProduct = fuel,
        price = money(price),
    )

    private fun cnpj(id: Long): Cnpj = Cnpj.parse(id.toString().padStart(14, '0'))

    /** Steps on one meridian, about 111 m each. */
    private fun place(distance: Long): GeoCoordinates = GeoCoordinates.of(-25.0 + distance * 0.001, -49.0)

    private fun money(cents: Long): PriceAmount = PriceAmount.of(BigDecimal.valueOf(cents, 2))

    private fun cents(amount: PriceAmount): Long = amount.value.movePointRight(2).longValueExact()

    @Suppress("UNCHECKED_CAST")
    private fun objects(list: Any?): List<Map<String, Any?>> = list as List<Map<String, Any?>>
}
