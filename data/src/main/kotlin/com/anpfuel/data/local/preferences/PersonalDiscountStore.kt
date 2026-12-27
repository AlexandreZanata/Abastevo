package com.anpfuel.data.local.preferences

import android.content.Context
import com.anpfuel.domain.rule.DiscountPayment
import com.anpfuel.domain.rule.PersonalDiscount
import com.anpfuel.domain.valueobject.FuelProduct
import java.time.LocalDate
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import org.json.JSONObject

/** Device-wide offers only. Never store detours, inputs to the comparison, or source prices. */
class PersonalDiscountStore internal constructor(
    private val read: () -> Set<String>,
    private val write: (Set<String>) -> Boolean,
) {
    constructor(context: Context) : this(
        read = { context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getStringSet("offers", emptySet()).orEmpty() },
        write = { context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putStringSet("offers", it).commit() },
    )

    suspend fun load(): Set<PersonalDiscount> = withContext(Dispatchers.IO) { readOffers() }

    private fun readOffers(): Set<PersonalDiscount> = read().mapNotNullTo(mutableSetOf()) { raw ->
        runCatching {
            val item = JSONObject(raw)
            PersonalDiscount(
                item.getString("target"), item.getBoolean("brand"),
                FuelProduct.valueOf(item.getString("fuel")), DiscountPayment.valueOf(item.getString("payment")),
                LocalDate.parse(item.getString("expiry")), item.getLong("amount"), item.getBoolean("percent"),
            )
        }.getOrNull()
    }

    suspend fun save(expected: Set<PersonalDiscount>, offers: Set<PersonalDiscount>): Boolean =
        withContext(Dispatchers.IO) {
            lock.withLock {
                if (readOffers() != expected) return@withLock false
                write(offers.mapTo(mutableSetOf(), ::encode))
            }
        }

    private fun encode(item: PersonalDiscount): String =
        JSONObject()
            .put("target", item.target).put("brand", item.byBrand)
            .put("fuel", item.fuel.name).put("payment", item.payment.name)
            .put("expiry", item.expiry.toString()).put("amount", item.amount).put("percent", item.percent)
            .toString()

    private companion object {
        const val PREFS = "personal_discounts_v1"
        val lock = Mutex()
    }
}
