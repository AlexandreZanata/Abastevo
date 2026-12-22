package com.anpfuel.data.remote.roadcost

import com.anpfuel.domain.weather.WeatherAlert
import com.anpfuel.domain.weather.WeatherAlertGateway
import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import okhttp3.Request
import org.json.JSONObject

/** B-BR-ROAD-09: INMET alerts of one municipality. Only its public IBGE code travels, without session or location. */
class WeatherAlertsHttpClient(http: OkHttpClient, baseUrl: String) : WeatherAlertGateway {

    private val base = baseUrl.toHttpUrl()
    private val client = http.newBuilder().followRedirects(false).followSslRedirects(false)
        .callTimeout(20, TimeUnit.SECONDS).build()

    override suspend fun alerts(municipalityCode: String): List<WeatherAlert> = withContext(Dispatchers.IO) {
        require(IBGE.matches(municipalityCode)) { "municipality must be an IBGE code" }
        val url = base.newBuilder().addPathSegments("v1/road-costs/weather-alerts")
            .addQueryParameter("municipality", municipalityCode).build()
        val request = Request.Builder().url(url).header("Accept", "application/json").get().build()
        client.newCall(request).execute().use { response ->
            if (response.code != 200) throw IOException("weather-alerts-${response.code}")
            val source = response.body?.source() ?: throw IOException("weather-alerts-empty")
            if (source.request(BUDGET + 1)) throw IOException("weather-alerts-over-budget")
            try {
                VehicleReferenceJson.weatherAlerts(JSONObject(source.readUtf8()))
            } catch (e: Exception) {
                throw IOException("weather-alerts-invalid", e)
            }
        }
    }

    private companion object {
        const val BUDGET = 256L * 1024
        val IBGE = Regex("[0-9]{7}")
    }
}
