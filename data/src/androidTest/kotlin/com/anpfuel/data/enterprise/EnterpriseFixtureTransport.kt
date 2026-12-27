package com.anpfuel.data.enterprise

import androidx.test.platform.app.InstrumentationRegistry
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.Proxy
import java.net.Socket
import java.net.SocketAddress
import java.net.SocketException
import javax.net.SocketFactory
import okhttp3.OkHttpClient

/** Keep the signed HTTPS authority, TLS and restricted fixture DNS intact on non-root emulators. */
internal fun OkHttpClient.Builder.enterpriseFixtureTransport(
    port: String? = InstrumentationRegistry.getArguments().getString("enterpriseLoopbackPort"),
): OkHttpClient.Builder {
    if (port == null) return this
    require(port == "18443") { "Unexpected enterprise fixture port" }
    return proxy(Proxy.NO_PROXY).socketFactory(LoopbackSockets)
}

private fun refused(): Nothing = throw SocketException("Unexpected enterprise fixture endpoint")

internal fun fixtureEndpoint(endpoint: SocketAddress?): InetSocketAddress {
    val loopback = InetAddress.getByAddress(byteArrayOf(127, 0, 0, 1))
    if (endpoint !is InetSocketAddress || endpoint.address != loopback || endpoint.port != 443) refused()
    return InetSocketAddress(loopback, 18443)
}

/** OkHttp connects an unbound TCP socket after DNS and then layers the original TLS socket over it. */
private object LoopbackSockets : SocketFactory() {
    override fun createSocket(): Socket = object : Socket(Proxy.NO_PROXY) {
        override fun connect(endpoint: SocketAddress?) = connect(endpoint, 0)

        override fun connect(endpoint: SocketAddress?, timeout: Int) {
            super.connect(fixtureEndpoint(endpoint), timeout)
        }
    }

    override fun createSocket(host: String, port: Int): Socket = refused()
    override fun createSocket(address: InetAddress, port: Int): Socket = refused()
    override fun createSocket(host: String, port: Int, local: InetAddress, localPort: Int): Socket = refused()
    override fun createSocket(address: InetAddress, port: Int, local: InetAddress, localPort: Int): Socket = refused()
}
