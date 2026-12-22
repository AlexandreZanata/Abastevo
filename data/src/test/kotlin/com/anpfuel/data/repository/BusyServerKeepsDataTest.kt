package com.anpfuel.data.repository

import com.anpfuel.application.port.CommunityReadsFlagProvider
import com.anpfuel.application.usecase.community.CommunityPriceGroupsOutcome
import com.anpfuel.application.usecase.community.GetCommunityPriceGroupsUseCase
import com.anpfuel.application.usecase.directory.GetServerStationDetailUseCase
import com.anpfuel.application.usecase.directory.GetServerStationsUseCase
import com.anpfuel.application.usecase.directory.ServerStationDetailOutcome
import com.anpfuel.application.usecase.directory.ServerStationsOutcome
import com.anpfuel.data.local.dao.BackendPriceCacheDao
import com.anpfuel.data.local.entity.BackendPriceCacheEntity
import com.anpfuel.data.remote.BackendPriceGroupsJsonCodec
import com.anpfuel.data.remote.BackendStationPriceHttpClient
import com.anpfuel.data.remote.DirectoryStationHttpClient
import com.anpfuel.data.remote.OkHttpClientFactory
import com.anpfuel.data.remote.interceptor.RetryInterceptor
import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.discovery.ServerStationPage
import com.anpfuel.domain.repository.ServerStationCache
import io.mockk.coEvery
import io.mockk.mockk
import io.mockk.slot
import kotlinx.coroutines.test.runTest
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.params.ParameterizedTest
import org.junit.jupiter.params.provider.ValueSource

/** The production read clients and their retry policy against a server that refuses: what was read before stays readable. */
class BusyServerKeepsDataTest {
    @Volatile private var refusal: Int? = null
    private val server = MockWebServer().apply {
        dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                refusal?.let { return MockResponse().setResponseCode(it).setHeader("Retry-After", "0").setBody("{}") }
                val path = request.requestUrl!!.encodedPath
                return MockResponse().setBody(
                    when {
                        path.endsWith("/prices") -> PRICES
                        path == "/v1/stations" -> """{"items":[$STATION],"next_cursor":null}"""
                        else -> STATION
                    },
                )
            }
        }
        start()
    }
    private val enabled = object : CommunityReadsFlagProvider { override fun isEnabled() = true }
    /** The production client refuses cleartext, so the test server gets only its retry policy. */
    private val http = OkHttpClient.Builder()
        .addInterceptor(OkHttpClientFactory.createForApiReads().interceptors.filterIsInstance<RetryInterceptor>().single())
        .build()
    private val directory = DirectoryStationGatewayImpl(
        DirectoryStationHttpClient(http, server.url("/").toString()),
    )

    @AfterEach
    fun stop() = server.shutdown()

    @ParameterizedTest
    @ValueSource(ints = [429, 500, 503])
    fun `station prices come from the last answer`(status: Int) = runTest {
        val rows = mutableMapOf<String, BackendPriceCacheEntity>()
        val dao = mockk<BackendPriceCacheDao>()
        val saved = slot<BackendPriceCacheEntity>()
        coEvery { dao.upsert(capture(saved)) } answers { rows[saved.captured.key] = saved.captured }
        coEvery { dao.findByKey(any()) } answers { rows[firstArg()] }
        val client = BackendStationPriceHttpClient(http, server.url("/").toString())
        val prices = GetCommunityPriceGroupsUseCase(enabled, BackendPriceHttpGatewayImpl(client), BackendPriceCacheRepositoryImpl(dao))
        val first = prices(ID)
        assertTrue(first is CommunityPriceGroupsOutcome.Fresh, "$first")
        val fresh = first as CommunityPriceGroupsOutcome.Fresh

        refusal = status
        val busy = prices(ID)

        assertTrue(busy is CommunityPriceGroupsOutcome.StaleCache, "$busy")
        val stored = (busy as CommunityPriceGroupsOutcome.StaleCache).groups
        assertEquals(BackendPriceGroupsJsonCodec.encode(fresh.groups), BackendPriceGroupsJsonCodec.encode(stored))
        assertEquals(6030L, stored.groups.single().official?.amountMilliBrl)
    }

    @ParameterizedTest
    @ValueSource(ints = [429, 500, 503])
    fun `stations come from the last answer`(status: Int) = runTest {
        val cache = MemoryStations()
        val list = GetServerStationsUseCase(enabled, directory, cache)
        val detail = GetServerStationDetailUseCase(enabled, directory, cache)
        val first = list()
        assertTrue(first is ServerStationsOutcome.Fresh, "$first")
        val firstDetail = detail(ID)
        assertTrue(firstDetail is ServerStationDetailOutcome.Fresh, "$firstDetail")

        refusal = status

        assertEquals(listOf(ID), (list() as ServerStationsOutcome.StaleCache).page.items.map { it.stationId })
        assertEquals(ID, (detail(ID) as ServerStationDetailOutcome.StaleCache).station.stationId)
    }

    @Test
    fun `a first read without stored data is a refusal, never an empty answer`() = runTest {
        refusal = 503

        val outcome = GetServerStationsUseCase(enabled, directory, MemoryStations())()

        assertTrue(outcome is ServerStationsOutcome.Unavailable, "$outcome")
        val cause = (outcome as ServerStationsOutcome.Unavailable).cause
        assertEquals(503, (cause as DirectoryStationHttpClient.DirectoryHttpException).code)
    }

    private class MemoryStations : ServerStationCache {
        private var page: ServerStationPage? = null
        private val details = mutableMapOf<String, ServerStation>()
        override suspend fun loadPage(): ServerStationPage? = page
        override suspend fun savePage(page: ServerStationPage) { this.page = page }
        override suspend fun loadDetail(stationId: String): ServerStation? = details[stationId]
        override suspend fun saveDetail(station: ServerStation) { details[station.stationId] = station }
        override suspend fun clear() { page = null; details.clear() }
    }

    private companion object {
        const val ID = "d6c74c23-63db-4c24-a2e5-408cb23bad26"
        const val STATION = """{"station_id":"$ID","display_name":"Posto Central","municipality_code":"3550308",
            "state":"SP","location_quality":"unknown","coordinates":null,"current_revision_id":null}"""
        const val PRICES = """{"items":[{"station_id":"$ID","fuel_product":"GASOLINE_REGULAR","unit":"L",
            "condition":{"kind":"STANDARD","qualifier_id":null},"official":{"source":"ANP","amount_milli_brl":6030,
            "currency":"BRL","collected_on":"2026-09-24","survey_week":{"start":"2026-09-20","end":"2026-09-26"},
            "revision_id":"aac027be-d331-40e4-8d63-52ec3b8d2f41"},"community":null}],"generated_at":"2026-09-28T00:00:00Z"}"""
    }
}
