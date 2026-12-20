package com.anpfuel.app.navigation

import com.anpfuel.domain.share.PublicWebLinks

/** Keep state hubs and non-city tools in the browser. Match the portal's public fuel slugs. */
internal val cityLinkPatterns = listOf(
    "", "gasolina-comum/", "gasolina-aditivada/", "gasolina-premium/", "etanol/",
    "diesel-s10/", "diesel-s500/", "gnv/", "glp/",
).flatMap { prefix ->
    val url = "${PublicWebLinks.ORIGIN}/precos/$prefix{uf}/{slug}"
    listOf(url, "$url/")
}
