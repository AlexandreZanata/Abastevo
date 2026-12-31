package com.anpfuel.domain.enterprise.maintenance.checklist

enum class ReturnCondition { PREVIOUS, NEW, CLEARED, UNKNOWN }

class ReturnDifference(val label: String, val condition: ReturnCondition) {
    override fun toString() = "ReturnDifference(redacted)"
}

object ReturnInspection {
    /** Different templates have no cross-template item ID. Never guess from position or duplicate text. */
    fun compare(departure: LocalChecklistRun?, returned: LocalChecklistRun): List<ReturnDifference> {
        require(returned.completed && returned.context == ChecklistContext.RETURN)
        if (departure != null) require(departure.completed && departure.context == ChecklistContext.DEPARTURE &&
            departure.assetId == returned.assetId && !departure.completedAt!!.isAfter(returned.startedAt))
        val before = departure?.template?.items.orEmpty().mapIndexed { i, item -> item.label to departure!!.answers[i].answer }
            .groupBy({ it.first }, { it.second })
        val after = returned.template.items
        val answers = returned.answers
        val counts = after.groupingBy { it.label }.eachCount()
        return after.mapIndexedNotNull { index, item ->
            val from = before[item.label]?.singleOrNull()?.takeIf { counts[item.label] == 1 }
            val to = answers[index].answer
            val condition = when {
                from == ChecklistAnswer.NOT_OK && to == ChecklistAnswer.NOT_OK -> ReturnCondition.PREVIOUS
                from == ChecklistAnswer.NOT_OK && to == ChecklistAnswer.OK -> ReturnCondition.CLEARED
                from == ChecklistAnswer.OK && to == ChecklistAnswer.NOT_OK -> ReturnCondition.NEW
                to == ChecklistAnswer.NOT_OK -> ReturnCondition.UNKNOWN
                else -> return@mapIndexedNotNull null
            }
            ReturnDifference(item.label, condition)
        }
    }
}
