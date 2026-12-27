package com.anpfuel.data.di

import android.content.Context
import android.content.SharedPreferences
import com.anpfuel.application.usecase.privacy.AccountArchive
import com.anpfuel.application.portable.AuthAccountApi
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.AuthKeyStore
import com.anpfuel.application.portable.AuthPorts
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.portable.AuthWallClock
import com.anpfuel.application.portable.PortableNonceSource
import com.anpfuel.application.enterprise.EnterpriseSessionFence
import com.anpfuel.application.usecase.notification.PriceRadars
import com.anpfuel.data.enterprise.EnterpriseFencedSessionStore
import com.anpfuel.data.enterprise.EnterpriseRevokingAccountApi
import com.anpfuel.data.enterprise.EnterpriseVaultErasure
import com.anpfuel.data.local.auth.AccountArchiveHttp
import com.anpfuel.data.local.notifications.LocalNotificationStore
import com.anpfuel.data.local.auth.AccountHttpApi
import com.anpfuel.data.local.auth.AndroidKeystoreKeys
import com.anpfuel.data.local.auth.KeystoreAccountKey
import com.anpfuel.data.local.auth.KeystoreSessionStore
import com.anpfuel.data.local.auth.SerializedAuthOperations
import com.anpfuel.data.local.auth.SessionKeyProvider
import com.anpfuel.data.radar.RadarSessionStore
import com.anpfuel.data.remote.ApiEnvironment
import com.anpfuel.data.remote.OkHttpClientFactory
import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.radar.PriceRadarStore
import dagger.Lazy
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import java.util.UUID
import javax.inject.Named
import javax.inject.Singleton
import kotlinx.coroutines.runBlocking

/**
 * FREE-account Hilt bindings (P13-T05B, origin shared in P34-T02).
 *
 * The shared [ApiEnvironment] origin selects the backend; preview
 * (`RFC 2606 `.invalid``, never resolves) remains available as
 * [ApiEnvironment.PREVIEW] but DI uses the explicit staging selection.
 * [AuthFlow] stays platform-free; Android owns storage
 * (Keystore), time, randomness and HTTP here. Environment changes never
 * reuse sessions without re-auth: stale/foreign blobs fail closed to
 * logged-out via [KeystoreSessionStore].
 */
@Module
@InstallIn(SingletonComponent::class)
object AuthModule {

    /** Preview API base; kept for reference, DI uses the shared origin. */
    const val PREVIEW_BASE_URL: String = "https://api.anpfuel.example.invalid"

    @Provides
    @Singleton
    @Named("auth")
    fun provideAuthPrefs(
        @ApplicationContext context: Context,
        @Named("apiOrigin") environment: ApiEnvironment,
    ): SharedPreferences {
        val scope = if (environment.origin == ApiEnvironment.STAGING.origin) {
            "anpfuel_auth" // Preserve the existing explicitly staging account.
        } else {
            "anpfuel_auth_" + java.security.MessageDigest.getInstance("SHA-256")
                .digest(environment.origin.toByteArray(Charsets.UTF_8))
                .joinToString("") { "%02x".format(it) }
        }
        return context.getSharedPreferences(scope, Context.MODE_PRIVATE)
    }

    @Provides
    @Singleton
    fun provideSessionKeys(): SessionKeyProvider = AndroidKeystoreKeys()

    fun provideSessionStore(
        prefs: SharedPreferences,
        keys: SessionKeyProvider,
        fence: EnterpriseSessionFence,
    ): AuthSessionStore = EnterpriseFencedSessionStore(KeystoreSessionStore(prefs, keys), fence)

    /** Both observers read this same session store, so resolve them only after a change. */
    @Provides
    @Singleton
    fun provideRadarSessionStore(
        @Named("auth") prefs: SharedPreferences,
        keys: SessionKeyProvider,
        fence: EnterpriseSessionFence,
        radars: Lazy<PriceRadars>,
        inbox: Lazy<LocalNotificationStore>,
    ): AuthSessionStore = RadarSessionStore(
        provideSessionStore(prefs, keys, fence),
        onInboxChange = { runBlocking { inbox.get().accountChanged() } },
        onAccountChange = { runBlocking { radars.get().accountChanged() } },
    )

    @Provides
    @Singleton
    fun provideAccountKeyStore(
        @Named("auth") prefs: SharedPreferences,
        keys: SessionKeyProvider,
    ): AuthKeyStore = KeystoreAccountKey(prefs, keys)

    @Provides
    @Singleton
    fun provideAccountApi(
        @Named("apiOrigin") environment: ApiEnvironment,
        sessions: AuthSessionStore,
        erasure: EnterpriseVaultErasure,
    ): AuthAccountApi {
        val client = OkHttpClientFactory.createForPrivateApi()
        return EnterpriseRevokingAccountApi(AccountHttpApi(client, environment.origin), sessions, environment.origin, erasure)
    }

    @Provides
    @Singleton
    fun provideAccountArchive(
        @Named("apiOrigin") environment: ApiEnvironment,
        auth: AuthFlow,
    ): AccountArchive = AccountArchive(
        AccountArchiveHttp(OkHttpClientFactory.createForPrivateApi(transferSeconds = 120), environment.origin),
        auth::currentSession,
    )

    @Provides
    @Singleton
    fun provideAuthFlow(
        store: AuthSessionStore,
        keyStore: AuthKeyStore,
        api: AuthAccountApi,
        @Named("apiOrigin") environment: ApiEnvironment,
        radars: PriceRadarStore,
    ): AuthFlow {
        val ports = AuthPorts(
            store = store,
            keys = keyStore,
            clock = AuthWallClock { System.currentTimeMillis() / 1000L },
            nonces = PortableNonceSource { UUID.randomUUID().toString() },
            api = api,
            lock = SerializedAuthOperations(),
            onAccountErased = { accountId -> radars.erase(SavedOwner(accountId, environment.origin)) },
        )
        return AuthFlow(ports)
    }
}
