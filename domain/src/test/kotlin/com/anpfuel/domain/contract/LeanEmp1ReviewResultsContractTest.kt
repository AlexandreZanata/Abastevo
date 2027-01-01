package com.anpfuel.domain.contract

import com.anpfuel.domain.enterprise.sync.ReviewExpectation
import com.anpfuel.domain.enterprise.sync.ReviewResultsRequest
import com.anpfuel.domain.enterprise.sync.ReviewResultsRequestSnapshot
import com.anpfuel.domain.enterprise.sync.ReviewResultsResponse
import com.anpfuel.domain.enterprise.sync.ReviewSelector
import com.anpfuel.domain.enterprise.sync.ReviewSourceBinding
import com.anpfuel.domain.enterprise.sync.SyncBinding
import com.anpfuel.domain.enterprise.sync.SyncProtocolException
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

/** The answers to reviewed work, as the phone reads them, against contracts/lean/Abastevo/Rules/Emp1Intake.lean. */
class LeanEmp1ReviewResultsContractTest {
    private val origin = "https://api.example.invalid"
    private val marks = mapOf("LETTER" to "a", "WIDE" to "漢", "SPACE" to " ", "CONTROL" to "\n")

    private fun id(n: Long): String = "7b0e2a54-0000-4000-8000-" + n.toString().padStart(12, '0')

    private fun selector(raw: Any?): ReviewSelector {
        val value = raw as Map<*, *>
        val digest = (value["digest"] as Long).toString().padStart(64, '0')
        return ReviewSelector(id(value["operation"] as Long), "sha256:$digest")
    }

    private fun words(raw: Any?): String = (raw as List<*>).joinToString("") { run ->
        val (mark, times) = run as List<*>
        marks.getValue(mark as String).repeat((times as Long).toInt())
    }

    private fun slot(raw: Any?, reason: String): String {
        val value = raw as Map<*, *>
        val asked = selector(value["selector"])
        val decision = value["decision"] as Map<*, *>?
        val resolution = if (decision == null) {
            "null"
        } else {
            val about = selector(decision["about"])
            """{"schema_version":1,"operation_id":"${about.operationId}","payload_digest":"${about.payloadDigest}",""" +
                """"review_item_id":"${id(500 + (decision["item"] as Long))}","resolution_id":"${id(700)}",""" +
                """"review_revision":${decision["reviewRevision"]},"outcome":"${decision["outcome"]}",""" +
                """"reason":"${reason.replace("\n", "\\n")}","resolved_at":"2026-11-13T12:10:00Z",""" +
                """"entity_revision":${decision["revision"]}}"""
        }
        return """{"operation_id":"${asked.operationId}","payload_digest":"${asked.payloadDigest}",""" +
            """"resolution":$resolution}"""
    }

    /** B-BR-EMP-163, 165 and 166: one answer for each question, of the same review, or no answer at all. */
    @Test
    fun theAnswersToReviewedWork() = LeanContract.replay("emp1/review-results") { input ->
        val asked = (input["asked"] as List<*>).map { selector(it) }
        val reviews = (input["reviews"] as List<*>).map { id(500 + (it as Long)) }
        val reason = words(input["reason"])
        val request = try {
            ReviewResultsRequest.create(
                ReviewResultsRequestSnapshot(id(10), id(15), "synthetic", id(13), id(14), asked),
            )
        } catch (refused: SyncProtocolException) {
            return@replay refused.failure.name
        }
        val slots = (input["slots"] as List<*>).joinToString(",") { slot(it, reason) }
        val expected = asked.zip(reviews) { selector, review -> ReviewExpectation(selector, review) }
        val header = mapOf("request_id" to id(10), "owner_account_id" to id(11), "api_origin" to origin,
            "org_id" to id(12), "membership_id" to id(13), "enrollment_id" to id(14))
        fun read(fields: Map<String, String>, member: Long, device: Long): String {
            val top = fields.entries.joinToString(",") { "\"${it.key}\":\"${it.value}\"" }
            val raw = """{"schema_version":1,$top,"results":[$slots]}""".toByteArray()
            val source = ReviewSourceBinding(SyncBinding.of(id(11), origin, id(12)), id(member), id(device))
            return try {
                val answer = ReviewResultsResponse.parse(raw, request, source, expected)
                assertEquals(asked, answer.results.map { it.selector })
                "OK ${answer.results.size}"
            } catch (refused: SyncProtocolException) {
                refused.failure.name
            }
        }
        when {
            input["sameSource"] == false -> {
                // The answer is in order for the other source: only the question is not of it.
                val member = read(header + ("membership_id" to id(99)), 99, 14)
                assertEquals(member, read(header + ("enrollment_id" to id(99)), 13, 99))
                member
            }
            input["sameHeader"] == false -> header.keys.map { key ->
                val other = if (key == "api_origin") "https://other.example.invalid" else id(99)
                read(header + (key to other), 13, 14)
            }.distinct().single()
            else -> read(header, 13, 14)
        }
    }
}
