package com.anpfuel.app.ui.enterprise.trip

import android.os.SystemClock
import com.anpfuel.app.BuildConfig
import com.anpfuel.application.enterprise.EnterpriseContextGateway
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.EnterpriseSessionFence
import com.anpfuel.application.enterprise.queue.EnterpriseQueueSource
import com.anpfuel.application.enterprise.route.GuidedTripStop
import com.anpfuel.application.enterprise.tracking.FieldGpsLease
import com.anpfuel.application.enterprise.trip.EnterpriseTripService
import com.anpfuel.application.enterprise.trip.TripFieldReader
import com.anpfuel.domain.enterprise.EnterpriseDataMode
import com.anpfuel.domain.enterprise.route.EnterpriseRoutePlan
import javax.inject.Inject
import javax.inject.Singleton

/** A preview never arms the recording service. Navigation must independently meet the same field gates. */
@Singleton
class TripGuideFactory @Inject constructor(
    private val source: EnterpriseQueueSource,
    private val service: EnterpriseTripService,
    private val reader: TripFieldReader,
    private val fence: EnterpriseSessionFence,
    private val gateway: EnterpriseContextGateway,
) {
    private var issued: java.lang.ref.WeakReference<GuidedTripStop>? = null

    @Synchronized fun issue(
        selected: EnterpriseContextSummary,
        tripId: String,
        epoch: Long,
        plan: EnterpriseRoutePlan,
        sequence: Int,
    ): GuidedTripStop? {
        if (!BuildConfig.ENTERPRISE_TRACKING_UI_ENABLED || !selected.offersNewWork ||
            selected.dataMode != EnterpriseDataMode.SYNTHETIC || selected.employeeId == null ||
            fence.epoch != epoch) return null
        val requireRemoteLease = BuildConfig.PLAY_STORE_BUILD || !BuildConfig.DEBUG
        if (requireRemoteLease && selected.fieldGpsUntil == null) return null
        val lease = if (requireRemoteLease) FieldGpsLease(selected, gateway, SystemClock::elapsedRealtime) else null
        issued?.get()?.retire()
        return GuidedTripStop(selected, tripId, plan, sequence, epoch, fence, source, service, reader, lease) {
            BuildConfig.ENTERPRISE_TRACKING_UI_ENABLED
        }.also { issued = java.lang.ref.WeakReference(it) }
    }

    @Synchronized fun end(selected: EnterpriseContextSummary, tripId: String) {
        issued?.get()?.takeIf { it.belongsTo(selected, tripId) }?.let {
            it.retire()
            issued = null
        }
    }
}
