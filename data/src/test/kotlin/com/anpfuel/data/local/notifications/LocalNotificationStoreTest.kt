package com.anpfuel.data.local.notifications

import android.content.SharedPreferences
import com.anpfuel.application.portable.AuthAccountApi
import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.AuthKeyStore
import com.anpfuel.application.portable.AuthPorts
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.portable.AuthWallClock
import com.anpfuel.application.portable.PortableNonceSource
import com.anpfuel.data.radar.RadarSessionStore
import com.anpfuel.domain.portable.PortableAuth
import io.mockk.every
import io.mockk.mockk
import kotlinx.coroutines.runBlocking
import com.anpfuel.domain.notification.NotificationOwner
import com.anpfuel.domain.notification.AppNotification
import com.anpfuel.domain.notification.AppNotificationContent
import com.anpfuel.domain.notification.AppNotificationSource
import com.anpfuel.domain.notification.FuelDrop
import com.anpfuel.domain.notification.NotificationFeedRule
import com.anpfuel.domain.radar.RadarFuelPrices
import com.anpfuel.domain.radar.ReportedPrice
import com.anpfuel.domain.radar.SurveyedPrice
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.domain.weather.WeatherAlert
import com.anpfuel.domain.weather.WeatherSeverity
import java.time.Instant
import java.time.LocalDate
import kotlinx.coroutines.test.runTest
import org.json.JSONArray
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-NOTIF-03 decoding and B-BR-NOTIF-01/04/05 device storage. */
class LocalNotificationStoreTest {

    private class MemoryPrefs : SharedPreferences {
        val map = mutableMapOf<String, String?>()
        override fun getAll(): MutableMap<String, *> = map
        override fun getString(key: String, defValue: String?): String? = map[key] ?: defValue
        override fun getStringSet(key: String, defValues: MutableSet<String>?): MutableSet<String>? = defValues
        override fun getInt(key: String, defValue: Int) = defValue
        override fun getLong(key: String, defValue: Long) = defValue
        override fun getFloat(key: String, defValue: Float) = defValue
        override fun getBoolean(key: String, defValue: Boolean) = defValue
        override fun contains(key: String) = key in map
        override fun edit(): SharedPreferences.Editor = Editor(map)
        override fun registerOnSharedPreferenceChangeListener(listener: SharedPreferences.OnSharedPreferenceChangeListener?) = Unit
        override fun unregisterOnSharedPreferenceChangeListener(listener: SharedPreferences.OnSharedPreferenceChangeListener?) = Unit
    }

    private class Editor(private val map: MutableMap<String, String?>) : SharedPreferences.Editor {
        private val pending = mutableMapOf<String, String?>()
        private val removed = mutableSetOf<String>()
        override fun putString(key: String, value: String?) = apply { pending[key] = value }
        override fun putStringSet(key: String, values: MutableSet<String>?) = this
        override fun putInt(key: String, value: Int) = this
        override fun putLong(key: String, value: Long) = this
        override fun putFloat(key: String, value: Float) = this
        override fun putBoolean(key: String, value: Boolean) = this
        override fun remove(key: String) = apply { removed += key }
        override fun clear() = apply { removed += map.keys }
        override fun commit(): Boolean { apply(); return true }
        override fun apply() { removed.forEach(map::remove); map.putAll(pending) }
    }

    private val now = 10L * 24 * 60 * 60 * 1000
    private val prefs = MemoryPrefs()
    private val owner = NotificationOwner("first")
    private var signedIn: NotificationOwner? = owner
    private var dismissals = 0
    private val store = LocalNotificationStore(prefs, { signedIn }, { dismissals++ }) { now }

    private fun local(id: String, at: Long = now, content: AppNotificationContent = AppNotificationContent.NewSurveyWeek("2026-11-22", "2026-11-28")) =
        AppNotification(id, AppNotificationSource.LOCAL, content, at, read = false)

    private fun weather(sourceUrl: String?) = AppNotificationContent.WeatherWarning(
        WeatherAlert(
            id = "54321", event = "Tempestade", severity = WeatherSeverity.DANGER,
            startsAt = Instant.ofEpochMilli(now - 1_000), endsAt = Instant.ofEpochMilli(now + 60_000),
            risks = listOf("Queda de granizo"), instructions = listOf("Ligue 199"), sourceUrl = sourceUrl,
        ),
        "CURITIBA", "PR",
    )

    private val station = "7b0e2a54-0000-4000-8000-000000000001"
    private val radarSurvey = AppNotificationContent.RadarSurveyPrices(
        "SORRISO", "MT", SurveyWeek.fromIsoDates("2026-12-13", "2026-12-19"),
        listOf(
            RadarFuelPrices(
                FuelProduct.GASOLINE_PREMIUM_GRADE, 6_990,
                listOf(SurveyedPrice(station, "Posto Alfa", 6_790, LocalDate.parse("2026-12-15"))),
            ),
            RadarFuelPrices(
                FuelProduct.LPG_P13, 120_000,
                listOf(SurveyedPrice(station, "Revenda Beta", 119_900, LocalDate.parse("2026-12-16"))),
            ),
        ),
    )
    private val radarCommunity = AppNotificationContent.RadarCommunityPrices(
        "SORRISO", "MT",
        listOf(
            RadarFuelPrices(
                FuelProduct.CNG, 4_990,
                listOf(ReportedPrice(station, "Posto Alfa", 4_890, Instant.ofEpochMilli(now - 1_000), Instant.ofEpochMilli(now + 60_000))),
            ),
        ),
    )

    @Test
    fun `every local kind survives a round trip`() = runTest {
        val kinds = listOf(
            AppNotificationContent.CityAverageDrop("SORRISO", "MT", listOf(FuelDrop(FuelProduct.GASOLINE_REGULAR, 6_470, 120))),
            AppNotificationContent.VehiclePriceDrop("Gol", "R$ 6,47"),
            AppNotificationContent.NewSurveyWeek("2026-11-22", "2026-11-28"),
            AppNotificationContent.ForumReply("7b0e2a54-0000-4000-8000-000000000001", "Topic", "Ana"),
            AppNotificationContent.ContributionDecided("Posto Vaca", FuelProduct.ETHANOL, validated = false),
            weather(sourceUrl = "https://alertas2.inmet.gov.br/54321"),
            weather(sourceUrl = null),
            radarSurvey,
            radarCommunity,
        )
        kinds.forEachIndexed { index, content -> store.add(local("n$index", now - index, content)) }

        assertEquals(kinds, store.list().sortedBy { it.id }.map { it.content })
    }

    @Test
    fun `city comparison periods survive reading and marking a stored drop`() = runTest {
        val content = AppNotificationContent.CityAverageDrop(
            "SORRISO", "MT", listOf(FuelDrop(FuelProduct.ETHANOL, 4_000, 100)),
            previousWeek = SurveyWeek.fromIsoDates("2026-11-08", "2026-11-13"),
            currentWeek = SurveyWeek.fromIsoDates("2026-11-22", "2026-11-28"),
        )
        val alert = local("drop", content = content)
        store.add(alert)
        store.markRead(setOf(alert.id))
        assertEquals(alert.copy(read = true), store.list().single())
    }

    @Test
    fun `missing malformed or overlapping periods never erase the saved city drop`() {
        val legacy = local("old", content = AppNotificationContent.CityAverageDrop(
            "SORRISO", "MT", listOf(FuelDrop(FuelProduct.ETHANOL, 4_000, 100)),
        )).copy(read = true)
        val item = JSONObject(
            """{"id":"old","source":"LOCAL","at":$now,"read":true,"content":{"k":"city_drop",
                "municipality":"SORRISO","state":"MT","drops":[{"fuel":"ETHANOL","current":4000,"drop":100}]}}""",
        )
        val content = item.getJSONObject("content")
        fun week(start: String, end: String) = JSONObject().put("start", start).put("end", end)
        assertEquals(legacy, NotificationJsonCodec.decode(item))
        content.put("current_week", week("2026-11-22", "2026-11-28"))
        assertEquals(legacy, NotificationJsonCodec.decode(item))
        for (invalid in listOf(
            JSONObject.NULL, "unknown", JSONObject().put("start", "2026-11-15"),
            week("bad", "2026-11-21"), week("2026-11-01", "2026-11-21"),
            week("2026-11-16", "2026-11-22"), week("2026-11-29", "2026-12-05"),
        )) {
            content.put("previous_week", invalid)
            assertEquals(legacy, NotificationJsonCodec.decode(item))
        }
        content.put("previous_week", week("2026-11-15", "2026-11-21"))
        content.remove("current_week")
        assertEquals(legacy, NotificationJsonCodec.decode(item))
        content.getJSONArray("drops").getJSONObject(0).put("drop", -1)
        assertNull(NotificationJsonCodec.decode(item))
    }

    @Test
    fun `a malformed radar notice is skipped`() {
        fun stored(content: AppNotificationContent) = NotificationJsonCodec.encode(local("radar", content = content))
        fun JSONObject.fuel() = getJSONObject("content").getJSONArray("fuels").getJSONObject(0)
        fun JSONObject.station() = fuel().getJSONArray("stations").getJSONObject(0)

        listOf<(JSONObject) -> Unit>(
            { it.getJSONObject("content").put("fuels", JSONArray()) },
            { it.getJSONObject("content").remove("municipality") },
            { it.fuel().put("fuel", "HYDROGEN") },
            { it.fuel().put("limit", 1) },
            { it.fuel().put("stations", JSONArray()) },
            { it.station().put("name", " ") },
            { it.station().put("price", "cheap") },
            { it.station().remove("id") },
        ).forEach { damage ->
            assertNull(NotificationJsonCodec.decode(stored(radarSurvey).also(damage)))
            assertNull(NotificationJsonCodec.decode(stored(radarCommunity).also(damage)))
        }
        assertNull(NotificationJsonCodec.decode(stored(radarSurvey).also { it.getJSONObject("content").put("start", "2026-12-01") }))
        assertNull(NotificationJsonCodec.decode(stored(radarSurvey).also { it.station().put("on", "yesterday") }))
        assertNull(NotificationJsonCodec.decode(stored(radarCommunity).also { it.station().put("at", "yesterday") }))
    }

    @Test
    fun `adding the same id replaces it and the inbox stays bounded`() = runTest {
        store.add(local("same"))
        store.add(local("same"))
        repeat(NotificationFeedRule.LOCAL_MAX_ITEMS + 5) { store.add(local("n$it", now - it - 1)) }

        val items = store.list()
        assertEquals(NotificationFeedRule.LOCAL_MAX_ITEMS, items.size)
        assertEquals(1, items.count { it.id == "same" })
    }

    @Test
    fun `removes only the given ids`() = runTest {
        listOf("a", "b", "c").forEach { store.add(local(it)) }
        store.remove(setOf("a", "c", "missing"))
        assertEquals(listOf("b"), store.list().map { it.id })
    }

    @Test
    fun `marks read by id and all`() = runTest {
        store.add(local("a"))
        store.add(local("b", now - 1))
        store.markRead(setOf("a"))
        assertEquals(setOf("a"), store.list().filter { it.read }.map { it.id }.toSet())
        store.markAllRead()
        assertTrue(store.list().all { it.read })
    }

    @Test
    fun theCacheTracksOriginAccountAndFamilyThroughRenewalAndRestart() = runTest {
        val session = PortableAuth.Session("one", "synthetic", "access", "refresh", 1_000, 2_000)
        val scope = session.notificationOwner("https://example.invalid")
        val renewal = session.copy(accessToken = "renewed", refreshToken = "another")
        assertEquals(scope, renewal.notificationOwner("https://example.invalid"))
        assertTrue("synthetic" !in scope.scope && "access" !in scope.scope && "refresh" !in scope.scope)
        assertEquals("NotificationOwner", scope.toString())
        val other = listOf(
            session.notificationOwner("https://second.invalid"),
            session.copy(accountId = "second").notificationOwner("https://example.invalid"),
            session.copy(familyId = "second").notificationOwner("https://example.invalid"),
        )
        val notice = local("one").copy(source = AppNotificationSource.ACCOUNT)
        for (next in other) {
            signedIn = scope
            store.save(scope, listOf(notice))
            store.remember(scope, listOf(notice.id))
            val reopened = LocalNotificationStore(prefs, { signedIn }, { dismissals++ }) { now }
            assertEquals(listOf(notice), reopened.load(scope))
            signedIn = next
            assertEquals(emptyList<AppNotification>(), reopened.load(next))
            assertTrue(reopened.shownIds(next).isEmpty())
            assertNull(store.save(scope, listOf(notice)))
            store.remember(scope, listOf(notice.id))
            var deliveries = 0
            store.postIfCurrent(scope) { deliveries++ }
            assertEquals(0, deliveries)
            store.postIfCurrent(next) { deliveries++ }
            assertEquals(1, deliveries)
            assertTrue(reopened.shownIds(next).isEmpty())
        }
    }

    @Test
    fun latePageAndReadResultsPreserveTheCurrentInbox() = runTest {
        val unread = local("one").copy(source = AppNotificationSource.ACCOUNT)
        val another = local("two").copy(source = AppNotificationSource.ACCOUNT)
        store.save(owner, listOf(unread))
        store.mark(owner, setOf("one"))
        assertEquals(listOf(unread.copy(read = true), another), store.save(owner, listOf(unread, another)))
        val next = NotificationOwner("second")
        signedIn = next
        store.save(next, listOf(another))
        store.mark(owner, null)
        assertEquals(listOf(another), store.load(next))
        assertEquals(1, dismissals)
    }

    @Test
    fun signOutAndDeletionRetireTheSessionCopiesAndKeepLocalAlerts() = runTest {
        val origin = "https://example.invalid"
        val session = PortableAuth.Session("family", "first", "access", "refresh", 1_000, 2_000)
        val scope = session.notificationOwner(origin)
        val delegate = object : AuthSessionStore {
            var stored: PortableAuth.Session? = null
            override fun save(session: PortableAuth.Session) { stored = session }
            override fun load() = stored
            override fun clear() { stored = null }
        }
        val inbox = LocalNotificationStore(prefs, { delegate.load()?.notificationOwner(origin) }, { dismissals++ }) { now }
        val sessions = RadarSessionStore(delegate, onInboxChange = { runBlocking { inbox.accountChanged() } }) {}
        val api = mockk<AuthAccountApi>()
        every { api.deleteAccount(any()) } returns AuthApiResult.Ok(Unit)
        every { api.revokeAll(any(), any()) } returns AuthApiResult.Ok(Unit)
        val flow = AuthFlow(AuthPorts(
            sessions, mockk<AuthKeyStore>(relaxed = true), AuthWallClock { 10 }, PortableNonceSource { "test" }, api,
        ))
        val device = local("device")
        val notice = local("account").copy(source = AppNotificationSource.ACCOUNT)
        inbox.add(device)
        for (delete in listOf(false, true)) {
            sessions.save(session)
            assertTrue(inbox.load(scope).isEmpty())
            inbox.save(scope, listOf(notice))
            inbox.remember(scope, listOf(notice.id))
            sessions.save(session.copy(accessToken = "renewed"))
            assertEquals(listOf(notice), inbox.load(scope))
            assertEquals(setOf(notice.id), inbox.shownIds(scope))
            val result = if (delete) flow.deleteAccount(session.accountId) else flow.logout(session.accountId)
            assertEquals(AuthApiResult.Ok(Unit), result)
            assertTrue(!prefs.contains("account_page") && !prefs.contains("account_shown_ids"))
            assertNull(inbox.save(scope, listOf(notice)))
            assertEquals(listOf(device), inbox.list())
        }
        assertEquals(2, dismissals)
    }

    @Test
    fun legacyPageAndPostedIdsRetireWhileLocalAlertsAndWeekRemain() = runTest {
        val notice = local("device")
        store.add(notice)
        store.setNewestWeekEnd("2026-11-28")
        prefs.edit().putString("account_page", NotificationJsonCodec.encode(listOf(local("legacy"))))
            .putString("account_shown_ids", "old").apply()
        assertTrue(store.load(owner).isEmpty())
        assertTrue(store.shownIds(owner).isEmpty())
        assertTrue(!prefs.contains("account_page") && !prefs.contains("account_shown_ids"))
        assertEquals(listOf(notice), store.list())
        assertEquals("2026-11-28", store.newestWeekEnd())
    }

    @Test
    fun `account cache and shown ids are separate and cleared together`() = runTest {
        store.save(owner, listOf(local("acc")))
        store.remember(owner, listOf("x", "y"))
        assertEquals(setOf("x", "y"), store.shownIds(owner))
        assertEquals(listOf("acc"), store.load(owner).map { it.id })

        signedIn = null
        store.accountChanged()
        assertTrue(store.load(owner).isEmpty())
        assertTrue(store.shownIds(owner).isEmpty())
    }

    @Test
    fun `shown ids keep only the most recent ones`() = runTest {
        store.remember(owner, (1..NotificationFeedRule.SHOWN_IDS_MAX + 10).map { "id$it" })
        val ids = store.shownIds(owner)
        assertEquals(NotificationFeedRule.SHOWN_IDS_MAX, ids.size)
        assertTrue("id${NotificationFeedRule.SHOWN_IDS_MAX + 10}" in ids)
    }

    @Test
    fun `remembers the newest week seen by local alerts`() = runTest {
        assertNull(store.newestWeekEnd())
        store.setNewestWeekEnd("2026-11-28")
        assertEquals("2026-11-28", store.newestWeekEnd())
    }

    @Test
    fun `corrupt storage reads as empty`() = runTest {
        prefs.map["local_inbox"] = "{not json"
        assertTrue(store.list().isEmpty())
    }

    @Test
    fun `decodes the server kinds and skips unknown or malformed items`() {
        fun item(kind: String, payload: JSONObject, id: String = "7b0e2a54-0000-4000-8000-0000000000aa") = JSONObject()
            .put("notification_id", id).put("kind", kind).put("created_at", "2026-11-28T12:00:00Z").put("read", false).put("payload", payload)

        val reply = NotificationJsonCodec.decodeServerItem(item("forum.reply", JSONObject()
            .put("topic_id", "7b0e2a54-0000-4000-8000-000000000001").put("topic_title", "Preço").put("comment_id", "7b0e2a54-0000-4000-8000-000000000002").put("author_name", "Ana")))!!
        assertEquals(AppNotificationContent.ForumReply("7b0e2a54-0000-4000-8000-000000000001", "Preço", "Ana"), reply.content)
        assertEquals(AppNotificationSource.ACCOUNT, reply.source)

        val rejected = NotificationJsonCodec.decodeServerItem(item("contribution.rejected", JSONObject()
            .put("observation_id", "7b0e2a54-0000-4000-8000-000000000003").put("station_id", "7b0e2a54-0000-4000-8000-000000000004")
            .put("station_name", "Posto Vaca").put("fuel", "ETHANOL").put("reason", "photo_unreadable")))!!
        assertEquals(false, (rejected.content as AppNotificationContent.ContributionDecided).validated)

        assertNull(NotificationJsonCodec.decodeServerItem(item("promotion.new", JSONObject())))
        assertNull(NotificationJsonCodec.decodeServerItem(item("forum.reply", JSONObject().put("topic_id", "not-a-uuid"))))
        assertNull(NotificationJsonCodec.decodeServerItem(item("forum.reply", JSONObject(), id = "bad")))
    }
}
