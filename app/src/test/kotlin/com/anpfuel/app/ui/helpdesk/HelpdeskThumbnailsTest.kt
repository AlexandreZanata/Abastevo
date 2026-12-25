package com.anpfuel.app.ui.helpdesk

import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskGateway
import io.mockk.coEvery
import io.mockk.mockk
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.async
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertArrayEquals
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class HelpdeskThumbnailsTest {

    private val asked = mutableListOf<String>()
    private val answers = HashMap<String, CompletableDeferred<ByteArray>>()
    private var refusal: HelpdeskError? = null
    private var held = false
    private val gateway = mockk<HelpdeskGateway> {
        coEvery { thumbnail(any()) } coAnswers {
            val address = firstArg<String>()
            asked += address
            refusal?.let { throw HelpdeskException(it) }
            if (held) answers.getOrPut(address) { CompletableDeferred() }.await() else address.toByteArray()
        }
    }
    private val thumbnails = HelpdeskThumbnails(gateway)

    private fun file(id: String, address: String? = "/content/$id?t=1") = serverFile(id).copy(thumbnailUrl = address)

    @Test
    fun `one copy per file, whatever address a later read gives`() = runTest {
        val first = thumbnails.of(file("a"))
        val again = thumbnails.of(file("a", "/content/a?t=2"))
        val without = thumbnails.of(file("a", null))

        assertArrayEquals(first, again)
        assertArrayEquals(first, without)
        assertEquals(listOf("/content/a?t=1"), asked)
    }

    @Test
    fun `a file without a small copy is not asked for`() = runTest {
        assertNull(thumbnails.of(file("a", null)))
        assertEquals(emptyList<String>(), asked)
    }

    @Test
    fun `two are fetched at a time and a tile that left gives up its turn`() = runTest(StandardTestDispatcher()) {
        held = true
        val a = async { thumbnails.of(file("a")) }
        val twice = async { thumbnails.of(file("a")) }
        val b = async { thumbnails.of(file("b")) }
        val c = async { thumbnails.of(file("c")) }
        val d = async { thumbnails.of(file("d")) }
        runCurrent()
        assertEquals(listOf("/content/a?t=1", "/content/b?t=1"), asked)

        c.cancel()
        answers.getValue("/content/a?t=1").complete(byteArrayOf(1))
        runCurrent()

        assertEquals(listOf("/content/a?t=1", "/content/b?t=1", "/content/d?t=1"), asked)
        // The second tile of the same file does not wait behind the others.
        assertTrue(twice.isCompleted)
        assertArrayEquals(byteArrayOf(1), a.await())
        assertArrayEquals(byteArrayOf(1), twice.await())
        answers.getValue("/content/b?t=1").complete(byteArrayOf(2))
        answers.getValue("/content/d?t=1").complete(byteArrayOf(4))
        assertArrayEquals(byteArrayOf(2), b.await())
        assertArrayEquals(byteArrayOf(4), d.await())
    }

    @Test
    fun `a failed fetch is tried again later, a copy that does not exist is not`() = runTest {
        refusal = HelpdeskError.OFFLINE
        assertNull(thumbnails.of(file("a")))
        refusal = null
        assertArrayEquals("/content/a?t=2".toByteArray(), thumbnails.of(file("a", "/content/a?t=2")))

        refusal = HelpdeskError.NOT_FOUND
        assertNull(thumbnails.of(file("b")))
        refusal = null
        assertNull(thumbnails.of(file("b", "/content/b?t=2")))

        assertEquals(listOf("/content/a?t=1", "/content/a?t=2", "/content/b?t=1"), asked)
    }

    @Test
    fun `only an answer about the file is kept, any other failure is asked again`() = runTest {
        val passing = listOf(
            HelpdeskError.LINK_EXPIRED, HelpdeskError.OFFLINE, HelpdeskError.UNAVAILABLE, HelpdeskError.RATE_LIMITED,
        )
        for (error in passing) {
            val id = error.name
            refusal = error
            (1..3).forEach { assertNull(thumbnails.of(file(id))) }
            refusal = null

            assertArrayEquals("/content/$id?t=2".toByteArray(), thumbnails.of(file(id, "/content/$id?t=2")))
        }

        refusal = HelpdeskError.INVALID
        assertNull(thumbnails.of(file("odd")))
        refusal = null
        assertNull(thumbnails.of(file("odd", "/content/odd?t=2")))
    }

    @Test
    fun `a fetch still waiting for its turn when everything is dropped is not made`() = runTest(StandardTestDispatcher()) {
        held = true
        val a = async { thumbnails.of(file("a")) }
        val b = async { thumbnails.of(file("b")) }
        val waiting = async { thumbnails.of(file("c")) }
        runCurrent()

        thumbnails.clear()
        answers.getValue("/content/a?t=1").complete(byteArrayOf(1))
        answers.getValue("/content/b?t=1").complete(byteArrayOf(2))

        assertNull(a.await())
        assertNull(b.await())
        assertNull(waiting.await())
        assertEquals(listOf("/content/a?t=1", "/content/b?t=1"), asked)
    }

    @Test
    fun `clearing drops the copies, also one still on its way`() = runTest(StandardTestDispatcher()) {
        thumbnails.of(file("a"))
        held = true
        val late = async { thumbnails.of(file("b")) }
        runCurrent()

        thumbnails.clear()
        answers.getValue("/content/b?t=1").complete(byteArrayOf(2))

        assertNull(late.await())
        held = false
        thumbnails.of(file("a"))
        thumbnails.of(file("b"))
        assertEquals(listOf("/content/a?t=1", "/content/b?t=1", "/content/a?t=1", "/content/b?t=1"), asked)
    }

    @Test
    fun `B-BR-HELP-01 sign-out and another account drop the copies`() = runTest {
        val sessions = FakeSessions()
        val drafts = HelpdeskDrafts(sessions, FakeFiles(), FakeRecorder(), StandardTestDispatcher(testScheduler), thumbnails)
        drafts.keepForCurrentAccount()
        thumbnails.of(file("a"))

        // The same account keeps them; signing out drops them.
        drafts.keepForCurrentAccount()
        thumbnails.of(file("a"))
        assertEquals(1, asked.size)
        drafts.forget()
        thumbnails.of(file("a"))
        assertEquals(2, asked.size)

        drafts.keepForCurrentAccount()
        sessions.account = "account-2"
        drafts.keepForCurrentAccount()
        thumbnails.of(file("a"))
        assertEquals(3, asked.size)
    }
}
