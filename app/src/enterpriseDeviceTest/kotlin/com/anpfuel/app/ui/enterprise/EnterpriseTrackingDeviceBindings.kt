package com.anpfuel.app.ui.enterprise

import android.content.Context
import com.anpfuel.app.ui.enterprise.tracking.AndroidTrackingServiceLauncher
import com.anpfuel.application.enterprise.EnterpriseAccessBinding
import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.EnterpriseContextGateway
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.tracking.TrackingRuntime
import java.time.Instant
import com.anpfuel.application.enterprise.EnterpriseAccessResult
import com.anpfuel.application.enterprise.tracking.EnterpriseTrackingPolicyGateway
import com.anpfuel.data.di.EnterpriseTrackingModule
import dagger.Module
import dagger.Provides
import dagger.hilt.components.SingletonComponent
import dagger.hilt.testing.TestInstallIn
import javax.inject.Singleton

/** The real launcher still requires a visible gesture and a fresh simulated context in Play builds. */
internal class SimulatedGpsContext(private val selected: EnterpriseContextSummary) : EnterpriseContextGateway {
    private val binding = EnterpriseAccessBinding(selected.partition.ownerAccount, selected.partition.origin, selected.membershipId, 1)
    @Volatile var response = selected
    override fun currentBinding() = binding
    override suspend fun open() = EnterpriseAccessResult.Ok(binding)
    override suspend fun list(binding: EnterpriseAccessBinding, afterOrganizationId: String?) = error("Unexpected directory access")
    override suspend fun read(binding: EnterpriseAccessBinding, context: EnterpriseContextSummary): EnterpriseAccessResult<EnterpriseContextSummary> {
        check(binding == this.binding && context.partition == selected.partition && context.membershipId == selected.membershipId)
        return EnterpriseAccessResult.Ok(response)
    }
    override fun invalidate() = Unit
}

internal suspend fun launchSimulatedTracking(context: Context, runtime: TrackingRuntime, selected: EnterpriseContextSummary, session: String) {
    val authorized = selected.copy(fieldGpsUntil = Instant.now().plusSeconds(299))
    val launcher = AndroidTrackingServiceLauncher(context, runtime, SimulatedGpsContext(authorized))
    val launch = checkNotNull(launcher.authorized(authorized, online = true))
    launch(session)
}

/** Synthetic outcome only: no fixture credential can reach an HTTP service; the policy reads as unavailable. */
@Module
@TestInstallIn(components = [SingletonComponent::class], replaces = [EnterpriseTrackingModule::class])
object EnterpriseTrackingDeviceBindings {
    @Provides
    @Singleton
    fun trackingPolicyGateway(): EnterpriseTrackingPolicyGateway =
        EnterpriseTrackingPolicyGateway { _, _ -> EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
}
