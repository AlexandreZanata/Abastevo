package com.anpfuel.application.usecase.community

import com.anpfuel.domain.community.DriverDirectory
import com.anpfuel.domain.community.DriverOwner
import com.anpfuel.domain.community.DriverPhoto
import com.anpfuel.domain.community.DriverPhotoReason
import com.anpfuel.domain.community.DriverPhotoReport
import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.community.DriverRanking

class CommunityDrivers(private val directory: DriverDirectory) {
    suspend fun ranking(query: DriverRanking): List<DriverProfile> = directory.ranking(query).also { entries ->
        require(entries.size <= DriverRanking.LIMIT && entries.all { it.contributions > 0 })
        require(entries.distinctBy { it.alias }.size == entries.size)
        require(entries.zipWithNext().all { (a, b) ->
            a.contributions > b.contributions || (a.contributions == b.contributions && a.alias < b.alias)
        })
    }

    suspend fun profile(driver: DriverProfile): DriverProfile =
        directory.profile(driver).also { require(it.alias == driver.alias) }

    suspend fun photo(driver: DriverProfile): ByteArray {
        require(driver.hasPhoto)
        return directory.photo(driver).also { require(it.size in 1..DriverPhoto.MAX_BYTES) }
    }

    suspend fun mine(): DriverOwner = directory.mine()

    suspend fun publish(owner: DriverOwner, photo: DriverPhoto, confirmedPublic: Boolean): DriverOwner {
        require(confirmedPublic)
        return directory.publish(owner, photo).also {
            check(it.profile.alias == owner.profile.alias && it.profile.hasPhoto)
        }
    }

    suspend fun remove(owner: DriverOwner, confirmed: Boolean): DriverOwner {
        require(confirmed && owner.profile.hasPhoto)
        return directory.remove(owner).also {
            check(it.profile.alias == owner.profile.alias && !it.profile.hasPhoto)
        }
    }

    suspend fun report(driver: DriverProfile, reason: DriverPhotoReason): DriverPhotoReport {
        require(driver.hasPhoto)
        return directory.report(driver, reason)
    }
}
