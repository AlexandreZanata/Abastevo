package com.anpfuel.domain.community

enum class DriverArea { CITY, STATE, BRAZIL }

/** A city's IBGE code, never device coordinates, determines the local ranking. */
class DriverRanking(area: DriverArea, city: FeedCity?) {
    val stateCode = if (area == DriverArea.BRAZIL) null else requireNotNull(city).state.abbreviation
    val cityCode = if (area == DriverArea.CITY) requireNotNull(city).code else null

    companion object {
        const val LIMIT = 20
    }
}

/**
 * B-BR-DRIVER-PROFILE-01: [alias] stays the route key; [publicName] is the name
 * the owner chose for the community, shown instead of it when confirmed.
 */
data class DriverProfile(
    val alias: String,
    val contributions: Long,
    val hasPhoto: Boolean,
    val publicName: String? = null,
) {
    init {
        require(alias.matches(Regex("[a-z0-9]{4}-[a-z0-9]{4}-[a-z0-9]{4}")))
        require(contributions >= 0)
        require(publicName == null || publicName.isNotBlank() && publicName.codePointCount(0, publicName.length) in 2..40)
    }

    /** What every ranking row and profile shows. */
    val shownName: String get() = publicName ?: alias
}

/** The adapter keeps the owner binding private for the whole edit. */
interface DriverOwner {
    val profile: DriverProfile
}

class DriverSessionRequired : Exception()

/** Moderation already removed this image from the account. Another image is accepted. */
class DriverPhotoRemoved : Exception()

/** Frozen reasons. A report carries no free text. */
enum class DriverPhotoReason { SEXUAL, VIOLENCE, HATE, HARASSMENT, IMPERSONATION, ILLEGAL, SPAM, OTHER }

/** A final answer. Retrying the same report changes none of them, except [LIMIT] after a day. */
enum class DriverPhotoReport { RECEIVED, REPEATED, OWN, GONE, LIMIT }

interface DriverDirectory {
    suspend fun ranking(query: DriverRanking): List<DriverProfile>
    suspend fun profile(driver: DriverProfile): DriverProfile
    suspend fun photo(driver: DriverProfile): ByteArray
    suspend fun mine(): DriverOwner
    suspend fun publish(owner: DriverOwner, photo: DriverPhoto): DriverOwner
    suspend fun remove(owner: DriverOwner): DriverOwner
    suspend fun report(driver: DriverProfile, reason: DriverPhotoReason): DriverPhotoReport
}
