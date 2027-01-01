package com.anpfuel.domain.contract

import com.anpfuel.domain.contributor.isValidGistId
import com.anpfuel.domain.contributor.isValidGithubLogin
import org.junit.jupiter.api.Test

/** Replays the cases of contracts/lean (Defense): the app refuses early what the server refuses, and nothing else. */
class LeanDefenseContractTest {
    @Test
    fun `CTB-03 the app takes the GitHub names of the server`() =
        LeanContract.replayText("defense/github-login", ::isValidGithubLogin)

    @Test
    fun `CTB-04 the app takes the gist ids of the server`() =
        LeanContract.replayText("defense/gist-id", ::isValidGistId)
}
