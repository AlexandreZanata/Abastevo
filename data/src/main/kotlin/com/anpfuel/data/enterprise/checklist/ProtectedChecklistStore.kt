package com.anpfuel.data.enterprise.checklist

import com.anpfuel.application.enterprise.EnterprisePersistenceUnavailable
import com.anpfuel.application.enterprise.checklist.EnterpriseChecklistProducers
import com.anpfuel.application.enterprise.checklist.EnterpriseChecklistSnapshot
import com.anpfuel.application.enterprise.checklist.EnterpriseChecklistStore
import com.anpfuel.application.enterprise.queue.EnterpriseQueueAttempt
import com.anpfuel.data.enterprise.ProtectedEnterprisePersistence
import com.anpfuel.data.enterprise.VaultEntry
import com.anpfuel.data.enterprise.VaultKind
import com.anpfuel.data.enterprise.VaultQueueChange
import com.anpfuel.data.enterprise.VaultSnapshot
import com.anpfuel.data.enterprise.protectedqueue.ProtectedQueueCodec
import com.anpfuel.domain.enterprise.maintenance.checklist.ChecklistBook
import com.anpfuel.domain.enterprise.maintenance.checklist.ChecklistEvidence
import com.anpfuel.domain.enterprise.attachment.AttachmentBook
import com.anpfuel.domain.enterprise.attachment.AttachmentPolicy
import com.anpfuel.domain.enterprise.attachment.EnterpriseAttachment
import com.anpfuel.domain.enterprise.document.DocumentTargetKind
import com.anpfuel.domain.enterprise.maintenance.checklist.ChecklistLocalException

/**
 * The EMP-CHECK-002 local checklist storage (EDR-283): the sealed `checklist-book` RECORD of the exact partition's
 * protected generation and the retained queue entries of its completed runs, read and written through the attempt's
 * custody, enrollment and lease checks. Answers are written without an operation in one locked read-modify-write; the
 * completion is written by the `check.run.complete` producer in the queue's own write. No plaintext table exists.
 */
class ProtectedChecklistStore(private val persistence: ProtectedEnterprisePersistence) : EnterpriseChecklistStore {
    /** The index is business evidence: an unreadable or foreign one is unavailable and never replaced (EDR-283). */
    private fun book(snapshot: VaultSnapshot, attempt: EnterpriseQueueAttempt): ChecklistBook? {
        val stored = snapshot.entries[KEY] ?: return null
        return try {
            ChecklistBook.decode(stored.bytes).requireBinding(attempt.enrollment.target.membershipId, attempt.enrollment.enrollmentId)
        } catch (_: Exception) { throw EnterprisePersistenceUnavailable() }
    }

    override suspend fun read(attempt: EnterpriseQueueAttempt): EnterpriseChecklistSnapshot = persistence.queueAccess(attempt) { snapshot ->
        val book = book(snapshot, attempt) ?: return@queueAccess VaultQueueChange(EnterpriseChecklistSnapshot(null, emptyMap()))
        val entries = book.runs.mapNotNull { it.operationId }.associateWith { id ->
            val entry = snapshot.entries["QUEUE:$id"] ?: throw EnterprisePersistenceUnavailable()
            ProtectedQueueCodec.decode(entry.bytes, snapshot, entry.id)
        }
        VaultQueueChange(EnterpriseChecklistSnapshot(book, entries))
    }

    /** Keep the bytes, reserved queue owner and answer position in one encrypted generation. */
    override suspend fun attach(attempt: EnterpriseQueueAttempt, runId: String, position: Int, file: EnterpriseAttachment,
        jpeg: ByteArray) {
        require(file.target.kind == DocumentTargetKind.CHECKLIST_ITEM && file.target.id == file.documentId)
        val copy = jpeg.copyOf()
        try {
            require(copy.size.toLong() == file.bytes && AttachmentPolicy.checkJpeg(copy) == file.sha256)
            persistence.queueAccess(attempt) { snapshot ->
                val current = book(snapshot, attempt) ?: throw EnterprisePersistenceUnavailable()
                require(snapshot.entries["QUEUE:" + file.ownerOperationId] == null)
                val photo = ChecklistEvidence(file.ownerOperationId, file.documentId, file.sha256, file.bytes)
                val next = current.withEvidence(runId, position, photo, file.capturedAt)
                val files = (snapshot.entries[FILES]?.let { AttachmentBook.decode(it.bytes) }
                    ?: AttachmentBook.empty(current.membershipId, current.enrollmentId))
                    .requireBinding(current.membershipId, current.enrollmentId).withCapture(file)
                snapshot.entries[KEY] = VaultEntry(VaultKind.RECORD, EnterpriseChecklistProducers.BOOK_RECORD_ID, "", next.canonicalBytes)
                snapshot.entries[FILES] = VaultEntry(VaultKind.RECORD, AttachmentBook.RECORD_ID, "", files.canonicalBytes)
                snapshot.entries["ATTACHMENT:" + file.documentId] = VaultEntry(VaultKind.ATTACHMENT, file.documentId, "", copy.copyOf())
                VaultQueueChange(Unit, changed = true)
            }
        } finally { copy.fill(0) }
    }

    override suspend fun update(attempt: EnterpriseQueueAttempt, change: (ChecklistBook) -> ChecklistBook): ChecklistBook {
        val member = attempt.enrollment.target.membershipId
        val enrollment = attempt.enrollment.enrollmentId
        var refusal: ChecklistLocalException? = null
        val result = persistence.queueAccess(attempt) { snapshot ->
            val current = book(snapshot, attempt) ?: ChecklistBook.empty(member, enrollment)
            // A local refusal is the caller's answer, not an outage: keep it and write nothing.
            val next = try { change(current) } catch (refused: ChecklistLocalException) {
                refusal = refused
                return@queueAccess VaultQueueChange<ChecklistBook?>(null)
            }
            next.requireBinding(member, enrollment)
            val removed = current.runs.filterNot { it.completed }.flatMap { run ->
                val retained = next.run(run.runId)?.answers.orEmpty().mapNotNull { it.evidence }.toSet()
                run.answers.mapNotNull { it.evidence }.filterNot { it in retained }
            }
            if (removed.isNotEmpty()) {
                var files = AttachmentBook.decode(requireNotNull(snapshot.entries[FILES]).bytes).requireBinding(member, enrollment)
                for (photo in removed) {
                    require(snapshot.entries["QUEUE:" + photo.ownerId] == null)
                    files = files.withoutDraft(photo.documentId, photo.ownerId)
                    snapshot.entries.remove("ATTACHMENT:" + photo.documentId)
                }
                snapshot.entries[FILES] = VaultEntry(VaultKind.RECORD, AttachmentBook.RECORD_ID, "", files.canonicalBytes)
            }
            val bytes = next.canonicalBytes
            if (snapshot.entries[KEY]?.bytes?.contentEquals(bytes) == true) VaultQueueChange(next)
            else {
                snapshot.entries[KEY] = VaultEntry(VaultKind.RECORD, EnterpriseChecklistProducers.BOOK_RECORD_ID, "", bytes)
                VaultQueueChange(next, changed = true)
            }
        }
        refusal?.let { throw it }
        return result ?: throw EnterprisePersistenceUnavailable()
    }

    override fun toString(): String = "ProtectedChecklistStore(redacted)"

    private companion object {
        const val KEY = "RECORD:" + EnterpriseChecklistProducers.BOOK_RECORD_ID
        const val FILES = "RECORD:" + AttachmentBook.RECORD_ID
    }
}
