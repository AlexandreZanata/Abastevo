package com.anpfuel.app.push

import java.io.IOException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class WeekNoticeTopicTest {

    private class FakeClient : WeekNoticeTopicClient {
        var joins = 0
        var leaves = 0
        var failure: Exception? = null
        var joinDelayMillis = 0L
        override suspend fun join() { failure?.let { throw it }; delay(joinDelayMillis); joins++ }
        override suspend fun leave() { failure?.let { throw it }; leaves++ }
    }

    private class FakeState(var value: Long? = null) : WeekNoticeTopicState {
        override fun joinedAtMillis() = value
        override fun setJoinedAtMillis(value: Long?) { this.value = value }
    }

    private val day = 24L * 60 * 60 * 1000
    private val client = FakeClient()
    private val state = FakeState()
    private var canPost = true
    private var now = 100 * day

    private fun topic(configured: Boolean = true) = WeekNoticeTopic(configured, { canPost }, client, state) { now }

    @Test
    fun `a build without Firebase never touches the topic`() = runTest {
        topic(configured = false).reconcile()
        assertEquals(0, client.joins + client.leaves)
        assertFalse(topic(configured = false).mayReceive())
    }

    @Test
    fun `joins once while notifications are allowed and rejoins weekly`() = runTest {
        val topic = topic()
        topic.reconcile()
        topic.reconcile()
        assertEquals(1, client.joins)
        assertEquals(now, state.value)
        assertTrue(topic.mayReceive())
        now += 7 * day
        topic.reconcile()
        assertEquals(2, client.joins)
        now -= 30 * day // the clock went back
        topic.reconcile()
        assertEquals(3, client.joins)
    }

    @Test
    fun `leaves when notifications stop`() = runTest {
        val topic = topic()
        topic.reconcile()
        canPost = false
        assertFalse(topic.wanted())
        topic.reconcile()
        topic.reconcile()
        assertEquals(1, client.leaves)
        assertNull(state.value)
        assertFalse(topic.mayReceive())
    }

    @Test
    fun `a failed call changes nothing and is retried`() = runTest {
        val topic = topic()
        client.failure = IOException("offline")
        topic.reconcile()
        assertNull(state.value)
        client.failure = null
        topic.reconcile()
        assertEquals(1, client.joins)
        canPost = false
        client.failure = IOException("offline")
        topic.reconcile()
        assertEquals(now, state.value)
    }

    @Test
    fun `a new token rejoins unless it came from joining`() = runTest {
        val topic = topic()
        topic.reconcile()
        topic.tokenChanged()
        assertEquals(1, client.joins)
        now += day
        topic.tokenChanged()
        assertEquals(2, client.joins)
        canPost = false
        now += day
        topic.tokenChanged()
        assertEquals(1, client.leaves)
        assertNull(state.value)
    }

    @Test
    fun `checks at the same time join once`() = runTest {
        val topic = topic()
        client.joinDelayMillis = 1_000
        repeat(5) { launch { topic.reconcile() } }
        testScheduler.advanceUntilIdle()
        assertEquals(1, client.joins)
    }

    @Test
    fun `wanted follows the notification permission`() {
        val topic = topic()
        assertTrue(topic.wanted())
        canPost = false
        assertFalse(topic.wanted())
        assertFalse(topic(configured = false).wanted())
    }
}
