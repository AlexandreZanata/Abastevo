package com.anpfuel.data.remote

import com.anpfuel.data.remote.interceptor.AnpUserAgentInterceptor
import com.anpfuel.data.remote.interceptor.HttpsOnlyInterceptor
import com.anpfuel.data.remote.interceptor.RetryInterceptor
import okhttp3.ConnectionPool
import okhttp3.OkHttpClient
import java.util.concurrent.TimeUnit

object OkHttpClientFactory {

    private const val CONNECT_TIMEOUT_SECONDS = 30L
    private const val READ_TIMEOUT_SECONDS = 60L
    private const val WRITE_TIMEOUT_SECONDS = 60L

    /** The default repeats like the ANP file download needs; [createForApiReads] is for our own server. */
    fun create(
        maxRetries: Int = RetryInterceptor.DEFAULT_MAX_RETRIES,
    ): OkHttpClient = create(RetryInterceptor(maxRetries = maxRetries, recoverDisconnect = maxRetries == 0))

    /** Reads of the Abastevo API: at most one more attempt, and never after a rate limit. */
    fun createForApiReads(): OkHttpClient =
        create(RetryInterceptor(RetryInterceptor.API_MAX_RETRIES, RetryInterceptor.API_STATUSES))

    /** No replay of credentials or signed operations, including private reads over POST. */
    internal fun createForPrivateApi(transferSeconds: Long = 10): OkHttpClient =
        builder(RetryInterceptor(maxRetries = 0))
            .followRedirects(false)
            .followSslRedirects(false)
            .connectTimeout(10, TimeUnit.SECONDS)
            .readTimeout(transferSeconds, TimeUnit.SECONDS)
            .writeTimeout(transferSeconds, TimeUnit.SECONDS)
            .build()

    private fun create(retry: RetryInterceptor): OkHttpClient =
        builder(retry)
            .connectTimeout(CONNECT_TIMEOUT_SECONDS, TimeUnit.SECONDS)
            .readTimeout(READ_TIMEOUT_SECONDS, TimeUnit.SECONDS)
            .writeTimeout(WRITE_TIMEOUT_SECONDS, TimeUnit.SECONDS)
            .build()

    private fun builder(retry: RetryInterceptor): OkHttpClient.Builder =
        OkHttpClient.Builder()
            // Retire idle sockets before the server's minute, including on the write paths.
            .connectionPool(ConnectionPool(5, 30, TimeUnit.SECONDS))
            .retryOnConnectionFailure(false)
            .addInterceptor(HttpsOnlyInterceptor())
            .addInterceptor(AnpUserAgentInterceptor())
            .addInterceptor(retry)
            .addNetworkInterceptor(RetryInterceptor.singleExchangeGuard)
}
