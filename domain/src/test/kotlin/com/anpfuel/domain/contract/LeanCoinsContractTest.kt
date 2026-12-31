package com.anpfuel.domain.contract

import com.anpfuel.domain.premium.AdRewardOffer
import com.anpfuel.domain.premium.AdRewardReason
import com.anpfuel.domain.premium.AdRewardRules
import com.anpfuel.domain.premium.AdmissionAuthority
import com.anpfuel.domain.premium.AdmissionScope
import com.anpfuel.domain.premium.PremiumConsumption
import com.anpfuel.domain.premium.PremiumConsumptionResult
import com.anpfuel.domain.premium.PremiumFill
import com.anpfuel.domain.premium.PremiumFuel
import com.anpfuel.domain.premium.PremiumInterval
import com.anpfuel.domain.premium.PremiumSource
import com.anpfuel.domain.premium.PremiumState
import com.anpfuel.domain.premium.PremiumStatus
import com.anpfuel.domain.premium.PremiumTier
import com.anpfuel.domain.premium.PremiumUnit
import com.anpfuel.domain.premium.StoreBillingPeriod
import com.anpfuel.domain.premium.StoreCatalog
import com.anpfuel.domain.premium.StorePricePhase
import com.anpfuel.domain.premium.StoreProduct
import com.anpfuel.domain.premium.StoreProductDetails
import com.anpfuel.domain.premium.StoreProvider
import com.anpfuel.domain.premium.StoreSubscriptionOffer
import com.anpfuel.domain.premium.VehicleAdmissionRule
import com.anpfuel.domain.premium.VehicleCapabilityLease
import com.anpfuel.domain.premium.selectStorePlans
import com.anpfuel.domain.rule.DriverEngagement
import com.anpfuel.domain.rule.DriverEngagementRule
import java.time.Instant
import java.time.LocalDate
import org.junit.jupiter.api.Test

/** Vehicles, costs and Premium plans on the phone against CoinsVehicle and CoinsPlans in contracts/lean. */
class LeanCoinsContractTest {
    @Test
    fun aNewVehicle() = LeanContract.replay("coins/vehicle-admission") { input ->
        VehicleAdmissionRule.decide(
            scope = if (input["hosted"] == true) AdmissionScope.HOSTED else AdmissionScope.LOCAL,
            authority = AdmissionAuthority.valueOf(input["authority"] as String),
            registeredBefore = (input["before"] as Long).toInt(),
            newDistinctIds = (input["new"] as Long).toInt(),
        ).name
    }

    /** Another account and another server are both not the own lease, each one alone. */
    @Test
    fun theOfflineCapability() = LeanContract.replay("coins/vehicle-lease") { input ->
        val held = input["lease"]?.let(::part)
        val strangers = listOf("other" to "origin", "mine" to "other")
        val owners = if (held?.get("mine") == false) strangers else listOf("mine" to "origin")
        owners.map { (account, server) ->
            VehicleAdmissionRule.resolveLocalAuthority(
                lease = held?.let {
                    VehicleCapabilityLease(
                        version = if (it["known"] == true) VehicleCapabilityLease.POLICY_VERSION else 1,
                        accountId = account,
                        origin = server,
                        capability = VehicleCapabilityLease.CAPABILITY,
                        verifiedAt = Instant.ofEpochSecond(it["verified"] as Long),
                        paidThrough = Instant.ofEpochSecond(it["paid_through"] as Long),
                        revoked = it["revoked"] as Boolean,
                    )
                },
                accountId = "mine",
                origin = "origin",
                now = Instant.ofEpochSecond(input["now"] as Long),
            ).name
        }.distinct().joinToString()
    }

    @Test
    fun fromFullTankToFullTank() = LeanContract.replay("coins/consumption") { input ->
        val answer = compute(input)
        listOf(answer.unknown, answer.kmPerUnit, answer.centavosPerKm)
    }

    @Test
    fun thePlanOfGooglePlay() = LeanContract.replay("coins/play-plan") { input ->
        val product = input["product"] as String
        val catalog = StoreCatalog(
            provider = if (input["play"] == true) StoreProvider.PLAY else StoreProvider.APP_STORE,
            products = listOf(StoreProduct(product, listOf(input["plan"] as String))),
        )
        val offers = (input["offers"] as List<*>).map(::part).map { offer ->
            StoreSubscriptionOffer(
                basePlanId = offer["plan"] as String,
                offerId = offer["name"] as String?,
                offerToken = offer["token"] as String,
                phases = (offer["phases"] as List<*>).map(::part).map { phase ->
                    StorePricePhase(
                        formattedPrice = phase["price"] as String,
                        billingPeriod = phase["period"] as String,
                        infiniteRecurring = phase["recurring"] as Boolean,
                        priceAmountMicros = phase["micros"] as Long?,
                        billingCycleCount = (phase["cycles"] as Long?)?.toInt(),
                    )
                },
            )
        }
        selectStorePlans(catalog, listOf(StoreProductDetails(product, offers))).singleOrNull()?.let {
            mapOf(
                "token" to it.offerToken,
                "price" to it.formattedPrice,
                "period" to it.billingPeriod?.let(::iso),
                "free" to it.hasOneMonthFreeTrial,
            )
        }
    }

    @Test
    fun theDayOfThePremiumOffer() = LeanContract.replay("coins/premium-offer-day") { input ->
        val today = LocalDate.ofEpochDay(input["today"] as Long)
        val engagement = DriverEngagement(
            visitDays = (input["visits"] as Long).toInt(),
            premiumOfferDays = (input["days"] as Long).toInt(),
            premiumOfferLastDay = (input["last"] as Long?)?.let(LocalDate::ofEpochDay),
            premiumOfferClosedOn = (input["closed"] as Long?)?.let(LocalDate::ofEpochDay),
        )
        mapOf(
            "may" to DriverEngagementRule.mayOfferPremium(engagement, today),
            "shown" to days(DriverEngagementRule.recordPremiumOfferShown(engagement, today)),
            "closed" to days(DriverEngagementRule.closePremiumOffer(engagement, today)),
        )
    }

    @Test
    fun whoSeesTheOfferOfAnAd() = LeanContract.replay("coins/ad-visibility") { input ->
        val status = (input["status"] as String?)?.let { state ->
            PremiumStatus(
                policyVersion = 1,
                state = PremiumState.valueOf(state),
                reason = "",
                capabilities = if (input["capable"] == true) setOf("vehicles.multiple") else emptySet(),
                validUntil = null,
                retainedDataAccess = true,
                paymentsConfigured = true,
                managementUrl = PremiumStatus.MANAGEMENT_URL,
                tiers = (input["sources"] as List<*>).map {
                    PremiumTier("PRO", PremiumSource.valueOf(it as String), null)
                },
            )
        }
        val offer = (input["enabled"] as Boolean?)?.let {
            AdRewardOffer(it, 60, 5, 0, 0, canRequest = it, AdRewardReason.OK, null, null, null)
        }
        mapOf(
            "offered" to AdRewardRules.offerVisible(
                input["signed_in"] as Boolean, input["build_has_ads"] as Boolean, status, offer,
            ),
        )
    }

    private fun iso(period: StoreBillingPeriod) = "P${period.count}${period.unit.name.first()}"

    private fun days(engagement: DriverEngagement) = mapOf(
        "visits" to engagement.visitDays.toLong(),
        "days" to engagement.premiumOfferDays.toLong(),
        "last" to engagement.premiumOfferLastDay?.toEpochDay(),
        "closed" to engagement.premiumOfferClosedOn?.toEpochDay(),
    )

    private fun compute(interval: Map<String, Any?>): PremiumConsumptionResult = PremiumConsumption.compute(
        PremiumInterval(
            startingFillExcluded = fill(part(interval["first"])),
            fills = (interval["fills"] as List<*>).map { fill(part(it)) },
            distanceMetres = interval["distance"] as Long,
            hasGap = interval["gap"] as Boolean,
            crossesSegment = interval["reset"] as Boolean,
            odometerMissing = interval["missing"] as Boolean,
        ),
    )

    private fun fill(of: Map<String, Any?>) = PremiumFill(
        quantityMilli = of["milli"] as Long,
        totalCentavos = of["cost"] as Long,
        full = of["full"] as Boolean,
        fuel = PremiumFuel.parse(of["fuel"] as String),
        unit = PremiumUnit.parse(of["unit"] as String),
    )

    @Suppress("UNCHECKED_CAST")
    private fun part(value: Any?): Map<String, Any?> = value as Map<String, Any?>
}
