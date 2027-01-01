package com.anpfuel.domain.enterprise.maintenance.checklist

/** One-based template positions. A photo request never proves that a photo exists. */
class Inspection internal constructor(val unanswered: List<Int>, val issues: List<Int>, val photos: List<Int>)

fun inspectAnswers(template: List<ChecklistItem>, answers: List<ChecklistSavedAnswer>): Inspection {
    require(template.size == answers.size)
    val missing = answers.indices.filter { answers[it].answer == null }.map { it + 1 }
    val defects = answers.indices.filter { answers[it].answer == ChecklistAnswer.NOT_OK }
        .sortedByDescending { template[it].critical }
    return Inspection(missing, defects.map { it + 1 }, defects.filter { template[it].photoOnNotOk && answers[it].evidence == null }.map { it + 1 })
}
