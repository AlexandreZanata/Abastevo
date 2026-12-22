package com.anpfuel.application.enterprise.queue

import com.anpfuel.domain.enterprise.EnterprisePartition

/** What the sealed store of one company still holds for the server (B-BR-EMP-783, 785). Counts and a size, never content. */
class EnterprisePartitionWork(val partition: EnterprisePartition, val records: Int, val photos: Int, val bytes: Long,
    /** A trip that runs now and that the driver can still pause or finish on this device (B-BR-EMP-784). */
    val tripInProgress: Boolean = false) {
    init { require(records >= 0 && photos >= 0 && bytes >= 0) }
    val items: Int get() = Math.addExact(records, photos)
    override fun toString(): String = "EnterprisePartitionWork(redacted)"
}

/** The unsent work of every company of the signed-in account on this device. */
class EnterpriseDeviceWork(companies: List<EnterprisePartitionWork>,
    /** Company data that could not be read now. It is announced and never counted as zero. */
    val unchecked: Boolean = false) {
    private val values = companies.toList()
    val companies: List<EnterprisePartitionWork> get() = values.toList()
    init { require(values.map { it.partition }.distinct().size == values.size) }
    val records: Int get() = values.sumOf { it.records }
    val photos: Int get() = values.sumOf { it.photos }
    val bytes: Long get() = values.sumOf { it.bytes }
    val unsent: Boolean get() = records > 0 || photos > 0
    val tripInProgress: Boolean get() = values.any { it.tripInProgress }
    override fun toString(): String = "EnterpriseDeviceWork(redacted)"

    companion object {
        val NONE = EnterpriseDeviceWork(emptyList())
        val UNKNOWN = EnterpriseDeviceWork(emptyList(), unchecked = true)
    }
}

interface EnterpriseDeviceWorkGateway {
    /** Reads with the session of this moment. It never throws for a failed read: that is [EnterpriseDeviceWork.unchecked]. */
    suspend fun read(): EnterpriseDeviceWork
    /** One ordinary delivery run with the session that still exists. What was sent is known only from the next [read]. */
    suspend fun send()
}
