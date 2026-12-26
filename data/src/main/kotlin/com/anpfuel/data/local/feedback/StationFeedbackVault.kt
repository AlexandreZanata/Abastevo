package com.anpfuel.data.local.feedback

import com.anpfuel.application.usecase.feedback.StationFeedbackCommand
import com.anpfuel.data.local.media.PhotoBlobSeal
import java.io.File
import java.io.FileOutputStream
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import java.security.MessageDigest
import javax.crypto.SecretKey
import org.json.JSONArray

/** An owner is a server, account and login family. No token enters the vault. */
internal data class FeedbackOwner(val origin: String, val account: String, val family: String) {
    val user = digest(account)
    val prefix = user + "." + digest(JSONArray(listOf(origin, account, family)).toString()) + "."
    override fun toString() = "FeedbackOwner(redacted)"
}

private fun digest(value: String): String = MessageDigest.getInstance("SHA-256")
    .digest(value.toByteArray()).joinToString("") { "%02x".format(it) }

/** Private no-backup storage, one atomically installed authenticated envelope per intent. */
class StationFeedbackVault(
    private val root: File,
    private val key: (String) -> SecretKey?,
    private val removeKey: (String) -> Boolean,
    private val now: () -> Long = System::currentTimeMillis,
    private val capacity: Int = 100,
    private val remove: (File) -> Boolean = File::delete,
) {
    private val partial = File(root, "pending.part")
    private fun file(owner: FeedbackOwner, id: String) = File(root, owner.prefix + digest(id) + ".cmd")
    private fun alias(user: String) = "com.anpfuel.feedback.v1.$user"

    private fun files(): List<File> {
        check(root.isDirectory || root.mkdirs())
        check(!partial.exists() || partial.delete())
        val tick = now()
        return checkNotNull(root.listFiles()).filter { entry ->
            if (!entry.name.endsWith(".cmd")) return@filter false
            if (tick - entry.lastModified() >= TTL) {
                check(entry.delete())
                return@filter false
            }
            true
        }
    }

    @Synchronized
    internal fun freeze(owner: FeedbackOwner, command: StationFeedbackCommand) {
        val stored = files()
        val target = file(owner, command.id)
        if (target.exists()) {
            require(read(owner, target) == command)
            return
        }
        check(stored.size < capacity)
        // A corrupt head must not turn a later command into an invisible, unacknowledged write.
        stored.filter { it.name.startsWith(owner.prefix) }.minByOrNull { it.lastModified() }?.let { read(owner, it) }
        val fields = with(command) { JSONArray(listOf(1, owner.prefix, id, kind.name, this.target, product, revision, value)) }
        val tick = now()
        val sealed = checkNotNull(PhotoBlobSeal.seal(PhotoBlobSeal.Entry(tick, fields.toString().toByteArray()),
            checkNotNull(key(alias(owner.user))))).toByteArray()
        require(sealed.size <= MAX_SIZE)
        try {
            FileOutputStream(partial).use { it.write(sealed); it.fd.sync() }
            check(partial.setLastModified(tick))
            Files.move(partial.toPath(), target.toPath(), StandardCopyOption.ATOMIC_MOVE)
        } finally {
            partial.delete()
        }
    }

    @Synchronized
    internal fun first(owner: FeedbackOwner): StationFeedbackCommand? {
        val target = files().filter { it.name.startsWith(owner.prefix) }.minByOrNull { it.lastModified() } ?: return null
        return read(owner, target)
    }

    private fun read(owner: FeedbackOwner, target: File): StationFeedbackCommand {
        require(target.length() in 1..MAX_SIZE.toLong())
        val opened = checkNotNull(PhotoBlobSeal.open(target.readText(), checkNotNull(key(alias(owner.user)))))
        require(now() - opened.capturedAtMillis in 0 until TTL)
        val fields = JSONArray(opened.bytes.toString(Charsets.UTF_8))
        require(fields.length() == 8 && fields.getInt(0) == 1 && fields.getString(1) == owner.prefix)
        val command = StationFeedbackCommand(fields.getString(2), StationFeedbackCommand.Kind.valueOf(fields.getString(3)),
            fields.getString(4), fields.getString(5), fields.getInt(6), fields.getString(7))
        require(file(owner, command.id) == target)
        return command
    }

    @Synchronized
    internal fun retire(owner: FeedbackOwner, command: StationFeedbackCommand) {
        check(remove(file(owner, command.id)))
    }

    @Synchronized
    fun erase(ownerScope: String): Boolean {
        if (!ownerScope.startsWith("account:") || !root.exists()) return true
        val user = digest(ownerScope.removePrefix("account:").substringBefore(':'))
        val deleted = runCatching { removeKey(alias(user)) }.getOrDefault(false)
        val entries = root.listFiles() ?: return false
        val cleaned = entries.filter { it.name.startsWith("$user.") || it == partial }.map { it.delete() }
        return deleted && cleaned.all { it }
    }

    private companion object {
        const val TTL = 24L * 60 * 60 * 1000
        const val MAX_SIZE = 8192
    }
}
