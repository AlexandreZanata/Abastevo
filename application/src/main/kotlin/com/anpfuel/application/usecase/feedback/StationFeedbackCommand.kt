package com.anpfuel.application.usecase.feedback

import java.util.UUID

/** B-BR-COM-OFFLINE-01. The revision belongs to the comment the member actually saw. */
data class StationFeedbackCommand(
    val id: String,
    val kind: Kind,
    val target: String,
    val product: String,
    val revision: Int,
    val value: String,
) {
    enum class Kind { COMMENT, VOTE, REPORT }

    init {
        for (key in listOf(id, target)) {
            val parsed = runCatching { UUID.fromString(key) }.getOrNull()
            require(parsed != null && parsed.toString() == key && parsed != UUID(0, 0))
        }
        require(value.isNotBlank())
        if (kind == Kind.COMMENT) {
            require(product.isNotBlank() && product.length <= 64 && revision == 0)
            require(value.codePointCount(0, value.length) <= 280)
        } else {
            require(product.isEmpty() && revision > 0)
            if (kind == Kind.VOTE) require(value == "VALID" || value == "INVALID")
            else require(value.codePointCount(0, value.length) <= 200)
        }
    }

    override fun toString() = "StationFeedbackCommand(redacted)"
}

fun interface StationFeedbackDelivery {
    suspend fun submit(account: String, command: StationFeedbackCommand): FeedbackWriteOutcome
}
