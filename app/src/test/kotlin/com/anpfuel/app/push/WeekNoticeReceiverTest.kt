package com.anpfuel.app.push

import com.anpfuel.app.push.WeekNoticeReceiver.Outcome
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

class WeekNoticeReceiverTest {

    private class Client : WeekNoticeTopicClient {
        var leaves = 0
        override suspend fun join() = Unit
        override suspend fun leave() { leaves++ }
    }

    private class State(var value: Long?) : WeekNoticeTopicState {
        override fun joinedAtMillis() = value
        override fun setJoinedAtMillis(value: Long?) { this.value = value }
    }

    private val notice = mapOf("kind" to "anp_week", "v" to "1", "survey_start" to "2026-12-07", "survey_end" to "2026-12-13")
    private val client = Client()
    private val state = State(1_000L)
    private var canPost = true
    private var newestSeen: String? = "2026-12-06"
    private val scheduled = mutableListOf<Long>()

    private fun receiver() = WeekNoticeReceiver(
        topic = WeekNoticeTopic(true, { canPost }, client, state) { 2_000L },
        newestSeenEnd = { newestSeen },
        scheduleSync = { scheduled += it },
        jitterMillis = { 123_456L },
    )

    @Test
    fun `a new week schedules the sync after the jitter`() = runTest {
        assertEquals(Outcome.SCHEDULED, receiver().onData(notice))
        assertEquals(listOf(123_456L), scheduled)
    }

    @Test
    fun `a first notice on a device without a baseline also syncs`() = runTest {
        newestSeen = null
        assertEquals(Outcome.SCHEDULED, receiver().onData(notice))
    }

    @Test
    fun `a week the device already has does nothing`() = runTest {
        for (seen in listOf("2026-12-13", "2026-12-20")) {
            newestSeen = seen
            assertEquals(Outcome.ALREADY_HAVE, receiver().onData(notice))
        }
        assertEquals(emptyList<Long>(), scheduled)
    }

    @Test
    fun `malformed or foreign messages do nothing`() = runTest {
        for (data in listOf(emptyMap(), notice + ("kind" to "promo"), notice + ("v" to "2"), notice - "survey_end")) {
            assertEquals(Outcome.IGNORED, receiver().onData(data))
        }
        assertEquals(emptyList<Long>(), scheduled)
        assertEquals(0, client.leaves)
    }

    @Test
    fun `with notifications off the device leaves instead of syncing`() = runTest {
        canPost = false
        assertEquals(Outcome.LEFT_TOPIC, receiver().onData(notice))
        assertEquals(1, client.leaves)
        assertEquals(null, state.value)
        assertEquals(emptyList<Long>(), scheduled)
    }
}
