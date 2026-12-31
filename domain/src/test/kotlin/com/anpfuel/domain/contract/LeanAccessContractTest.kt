package com.anpfuel.domain.contract

import com.anpfuel.domain.enterprise.EnterpriseDeviceClock
import com.anpfuel.domain.enterprise.EnterpriseOfflineLease
import com.anpfuel.domain.enterprise.EnterpriseOfflineProtection
import org.junit.jupiter.api.Test

/** The model is in contracts/lean/Abastevo/Rules/AccessExpiry.lean: times are milliseconds. */
class LeanAccessContractTest {
    @Test
    fun aLostDeviceLosesItsDataByItself() = LeanContract.replay("access/device-lease") { input ->
        val contact = clock(input, "contactBoot", "contactElapsed", "contactWall")
        // The default validity of the product, thirty days, is part of the rule.
        val lease = EnterpriseOfflineLease("7b0e2a54-0000-4000-8000-000000000001", contact.wallMillis, contact)
        EnterpriseOfflineProtection.evaluate(lease, clock(input, "boot", "elapsed", "wall")).name
    }

    private fun clock(input: Map<String, Any?>, boot: String, elapsed: String, wall: String) =
        EnterpriseDeviceClock("boot-${input[boot]}", input[elapsed] as Long, input[wall] as Long)
}
