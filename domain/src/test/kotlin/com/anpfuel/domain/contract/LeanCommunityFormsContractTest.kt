package com.anpfuel.domain.contract

import com.anpfuel.domain.portable.AccountInput
import org.junit.jupiter.api.Test

/** What the app checks before it sends a form, against `CommunityForms.lean`. The server has its own replay in Go. */
class LeanCommunityFormsContractTest {
    @Test
    fun theAccountKey() = LeanContract.replay("community/form-key-app") { input ->
        AccountInput.isAccountKey(input["raw"] as String)
    }
}
