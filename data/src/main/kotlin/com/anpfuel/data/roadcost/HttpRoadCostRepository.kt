package com.anpfuel.data.roadcost

import com.anpfuel.domain.roadcost.RoadCity
import com.anpfuel.domain.roadcost.RoadCostRepository
import com.anpfuel.domain.roadcost.RoadCostUnavailable
import com.anpfuel.domain.roadcost.RoadOperatorDirectory
import com.anpfuel.domain.roadcost.RoadTrip
import com.anpfuel.domain.roadcost.TollCatalog
import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import org.json.JSONException

/**
 * Catalogs come from the newest of the last downloaded copy and the copy shipped
 * with the app ([seed]), so the first run works offline. The network is asked at
 * most once a day per payload, and only by the explicit calls.
 */
internal class HttpRoadCostRepository(
    private val client: RoadCostHttpClient,
    private val store: RoadCostStore,
    private val seed: (String) -> String?,
    private val now: () -> Long = System::currentTimeMillis,
) : RoadCostRepository {

    /** Separate locks: a slow download never holds back what the device already has. */
    private val memory = Mutex()
    private val network = Mutex()
    private var tolls: TollCatalog? = null
    private var operators: RoadOperatorDirectory? = null
    private var retryAt = 0L

    override suspend fun tolls(): TollCatalog = locked(memory) {
        tolls ?: local(TOLLS, RoadCostJson::tolls, TollCatalog(null, null, emptyList())).also { tolls = it }
    }

    override suspend fun operators(): RoadOperatorDirectory = locked(memory) {
        operators ?: local(OPERATORS, RoadCostJson::operators, RoadOperatorDirectory(null, emptyList(), emptyList(), null))
            .also { operators = it }
    }

    override suspend fun refreshIfDue(): Boolean = locked(network) {
        if (now() < retryAt) return@locked false
        // One list does not wait for the other: a refused one leaves only its own last copy in place.
        val newTolls = renew(TOLLS, RoadCostJson::tolls)
        if (newTolls) memory.withLock { tolls = null }
        val newOperators = renew(OPERATORS, RoadCostJson::operators)
        if (newOperators) memory.withLock { operators = null }
        newTolls || newOperators
    }

    private suspend fun renew(name: String, parse: (String) -> Any): Boolean = try {
        download(name, parse = parse)
    } catch (_: RoadCostUnavailable) {
        retryAt = now() + RETRY_MILLIS
        false
    }

    override suspend fun cities(): List<RoadCity> = locked(network) { fresh(CITIES, parse = RoadCostJson::cities) }

    override suspend fun trip(fromIbge: String, toIbge: String): RoadTrip {
        require(IBGE.matches(fromIbge) && IBGE.matches(toIbge))
        return locked(network) {
            fresh(
                name = "${RoadCostStore.TRIP_PREFIX}$fromIbge-$toIbge",
                route = "trip",
                query = mapOf("from" to fromIbge, "to" to toIbge),
                parse = RoadCostJson::trip,
            )
        }
    }

    /** Newest usable copy already on the device. */
    private fun <T> local(name: String, parse: (String) -> T, empty: T): T {
        val shipped = seed(name)
        val saved = store.load(name)?.body
        return listOfNotNull(saved, shipped)
            .sortedByDescending { RoadCostJson.generatedOn(it)?.toEpochDay() ?: Long.MIN_VALUE }
            .firstNotNullOfOrNull { body -> parsed(body, parse) }
            ?: empty
    }

    /** Today's copy, or the last one when the service does not answer. */
    private suspend fun <T : Any> fresh(
        name: String,
        route: String = name,
        query: Map<String, String> = emptyMap(),
        parse: (String) -> T,
    ): T {
        try {
            download(name, route, query, parse)
        } catch (failure: RoadCostUnavailable) {
            store.load(name)?.let { parsed(it.body, parse) }?.let { return it }
            throw failure
        }
        return store.load(name)?.let { parsed(it.body, parse) } ?: throw RoadCostUnavailable()
    }

    /** @return true when a different payload was saved; it is parsed before it replaces the last one. */
    private suspend fun download(
        name: String,
        route: String = name,
        query: Map<String, String> = emptyMap(),
        parse: (String) -> Any,
    ): Boolean {
        val saved = store.load(name)
        if (saved != null && now() - saved.checkedAt in 0 until REFRESH_MILLIS) return false
        val answer = client.get(route, query, saved?.etag)
        try {
            if (answer.body == null) {
                store.touch(name, saved ?: throw RoadCostUnavailable(), now())
                return false
            }
            parsed(answer.body, parse) ?: throw RoadCostUnavailable()
            store.save(name, answer.body, answer.etag, now())
        } catch (_: IOException) {
            throw RoadCostUnavailable()
        }
        return answer.body != saved?.body
    }

    private fun <T> parsed(body: String, parse: (String) -> T): T? = try {
        parse(body)
    } catch (_: JSONException) {
        null
    }

    private suspend fun <T> locked(lock: Mutex, block: suspend () -> T): T =
        withContext(Dispatchers.IO) { lock.withLock { block() } }

    companion object {
        val REFRESH_MILLIS = TimeUnit.DAYS.toMillis(1)
        val RETRY_MILLIS = TimeUnit.MINUTES.toMillis(15)
        private const val TOLLS = "tolls"
        private const val OPERATORS = "operators"
        private const val CITIES = "cities"
        private val IBGE = Regex("[0-9]{7}")
    }
}
