package com.anpfuel.data.enterprise

import androidx.test.ext.junit.runners.AndroidJUnit4
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.Proxy
import java.net.SocketException
import okhttp3.OkHttpClient
import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Assert.fail
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class EnterpriseFixtureTransportTest {
    private val loopback = InetAddress.getByAddress(byteArrayOf(127, 0, 0, 1))

    @Test
    fun defaultKeepsTheOriginalTransportAndOnlyTheExplicitPortOptsIn() {
        val original = OkHttpClient()
        val unchanged = original.newBuilder().enterpriseFixtureTransport(null).build()
        assertSame(original.socketFactory, unchanged.socketFactory)
        assertSame(original.proxy, unchanged.proxy)
        val local = original.newBuilder().enterpriseFixtureTransport("18443").build()
        assertSame(Proxy.NO_PROXY, local.proxy)
        assertSame(original.sslSocketFactory, local.sslSocketFactory)
        assertSame(original.hostnameVerifier, local.hostnameVerifier)
        assertSame(original.dns, local.dns)
        assertEquals(InetSocketAddress(loopback, 18443), fixtureEndpoint(InetSocketAddress(loopback, 443)))

        for (invalid in listOf("", "443", "18444", "127.0.0.1:18443", " 18443")) {
            try {
                original.newBuilder().enterpriseFixtureTransport(invalid)
                fail("Unexpected fixture port accepted")
            } catch (_: IllegalArgumentException) {
                // Only the explicit test reverse port is supported.
            }
        }
    }

    @Test
    fun restrictedSocketRefusesOtherAddressesPortsAndImplicitResolution() {
        val sockets = OkHttpClient.Builder().enterpriseFixtureTransport("18443").build().socketFactory
        val other = InetAddress.getByAddress(byteArrayOf(127, 0, 0, 2))
        for (endpoint in listOf(
            InetSocketAddress(other, 443),
            InetSocketAddress(loopback, 18443),
            InetSocketAddress.createUnresolved("api.anpfuel.example.invalid", 443),
        )) {
            sockets.createSocket().use { socket ->
                refused { socket.connect(endpoint, 100) }
                refused { socket.connect(endpoint) }
            }
        }
        refused { sockets.createSocket("localhost", 443) }
        refused { sockets.createSocket(loopback, 443) }
        refused { sockets.createSocket("localhost", 443, loopback, 0) }
        refused { sockets.createSocket(loopback, 443, loopback, 0) }
    }

    private fun refused(call: () -> Unit) {
        try {
            call()
            fail("Unexpected socket path accepted")
        } catch (error: SocketException) {
            assertEquals("Unexpected enterprise fixture endpoint", error.message)
        }
    }
}
