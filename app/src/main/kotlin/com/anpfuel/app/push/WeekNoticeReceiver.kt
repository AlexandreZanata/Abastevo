package com.anpfuel.app.push

/**
 * B-BR-NOTIF-07 on the device: what a data message does. Only a valid notice
 * for a week newer than the local alert baseline schedules the sync; a device
 * whose notifications were turned off leaves the topic instead.
 */
class WeekNoticeReceiver(
    private val topic: WeekNoticeTopic,
    private val newestSeenEnd: suspend () -> String?,
    private val scheduleSync: suspend (delayMillis: Long) -> Unit,
    private val jitterMillis: () -> Long = { WeekNotice.jitterMillis() },
) {
    enum class Outcome { IGNORED, LEFT_TOPIC, ALREADY_HAVE, SCHEDULED }

    suspend fun onData(data: Map<String, String>): Outcome {
        val notice = WeekNotice.parse(data) ?: return Outcome.IGNORED
        if (!topic.wanted()) {
            topic.reconcile()
            return Outcome.LEFT_TOPIC
        }
        if (!notice.isNewerThan(newestSeenEnd())) return Outcome.ALREADY_HAVE
        scheduleSync(jitterMillis())
        return Outcome.SCHEDULED
    }
}
