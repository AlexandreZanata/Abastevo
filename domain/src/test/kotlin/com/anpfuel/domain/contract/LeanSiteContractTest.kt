package com.anpfuel.domain.contract

import com.anpfuel.domain.share.PublicWebLinks
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

/** Replays the cases of contracts/lean (SiteAddress): the app writes the address of a city like the public site. */
class LeanSiteContractTest {
    @Test
    fun `the app writes the readable part of an address like the site`() =
        LeanContract.replay("site/readable-text") { input ->
            assertEquals(setOf("name"), input.keys)
            PublicWebLinks.slug(input["name"] as String)
        }
}
