package com.anpfuel.app.ui.community

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.unit.Density
import androidx.core.content.FileProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.coins.CommunityMissions
import com.anpfuel.application.usecase.community.CommunityDrivers
import com.anpfuel.data.local.media.DriverPhotoCodec
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CommunityMissionsGateway
import com.anpfuel.domain.coins.MissionQuery
import com.anpfuel.domain.coins.MonthlyDriver
import com.anpfuel.domain.coins.MonthlyRanking
import com.anpfuel.domain.community.*
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.domain.valueobject.BrazilianState
import java.io.ByteArrayOutputStream
import java.io.File
import java.time.YearMonth
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class CommunityDriversScreenTest {
    @get:Rule val compose = createComposeRule()
    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val city = FeedCity("5103403", BrazilianState.MATO_GROSSO, "Cuiabá")
    private val directory = Fixture()
    private val model = CommunityDriversViewModel(CommunityDrivers(directory), DriverPhotoCodec(context))

    private fun render(dark: Boolean = false, month: Boolean = false, model: CommunityDriversViewModel = this.model) {
        compose.setContent {
            val density = LocalDensity.current
            CompositionLocalProvider(LocalDensity provides Density(density.density, if (dark) 1.5f else 1f)) {
                AnpFuelTheme(darkTheme = dark) {
                    CommunityDriversDialog(city, onClose = {}, onNavigate = {}, month = month, viewModel = model)
                }
            }
        }
    }

    private fun label(id: Int) = hasText(context.getString(id))

    private fun click(id: Int) {
        val matcher = label(id) and hasClickAction()
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(matcher)
        compose.onNode(matcher).performClick()
    }

    private fun capture(name: String) {
        if (InstrumentationRegistry.getArguments().getString("captureDrivers") != "true") return
        val bitmap = compose.onNode(isDialog()).captureToImage().asAndroidBitmap()
        context.openFileOutput("drivers-$name.png", 0).use { bitmap.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    @Test
    fun changeScopeAndReadTheNationalProfile() {
        render()
        compose.onNodeWithText("Cuiabá, MT").assertIsDisplayed()
        // B-BR-DRIVER-PROFILE-01: the chosen name replaces the alias; no name keeps it.
        compose.onNodeWithText("Marina Souza").assertIsDisplayed().assertHasClickAction()
        compose.onNodeWithText(directory.first.alias).assertDoesNotExist()
        compose.onNodeWithText("j2vf-sx3m-94pw").assertIsDisplayed()
        capture("city")
        click(R.string.drivers_state)
        compose.onNodeWithText("Mato Grosso").assertIsDisplayed()
        assertEquals(45L, model.state.value.rows.first().contributions)
        click(R.string.drivers_brazil)
        compose.onNodeWithText("Marina Souza").assertIsDisplayed()
        assertEquals(82L, model.state.value.rows.first().contributions)
        compose.onNodeWithText("Marina Souza").performClick()
        compose.onNodeWithText("82").assertIsDisplayed()
        compose.onNodeWithText("Marina Souza").assertIsDisplayed()
        compose.onNode(label(R.string.drivers_total)).assertIsDisplayed()
        compose.onNode(label(R.string.drivers_pick)).assertDoesNotExist()
        capture("public")
    }

    /** The ranking of the month, with the tabs of the app at its end (B-BR-COIN-19). The window is as high as the
     * screen without its bars; content made for the whole screen loses its last row. */
    @Test
    fun theTabsStayInsideTheWindow() {
        val signedOut = object : AuthSessionStore {
            override fun save(session: PortableAuth.Session) = Unit
            override fun load(): PortableAuth.Session? = null
            override fun clear() = Unit
        }
        val missions = CommunityMissions(Month(), signedOut)
        render(month = true, model = CommunityDriversViewModel(CommunityDrivers(directory), DriverPhotoCodec(context), missions))
        // The podium speaks as one button for each driver.
        compose.onNodeWithContentDescription("Marina Souza", substring = true).assertIsDisplayed()
        for (tab in listOf(R.string.nav_community, R.string.nav_profile)) {
            val label = compose.onAllNodes(label(tab), useUnmergedTree = true).onLast().assertIsDisplayed().fetchSemanticsNode()
            assertEquals(label.size.height.toFloat(), label.boundsInWindow.height, 1f)
        }
    }

    @Test
    fun privatePreviewMustBeConfirmedAndOwnerCanRemovePhoto() {
        render(dark = true)
        click(R.string.drivers_mine)
        compose.onNode(label(R.string.drivers_pick)).performScrollTo().assertIsDisplayed()
        val folder = File(context.cacheDir, "capture").apply { mkdirs() }
        val file = File.createTempFile("synthetic-avatar", ".jpg", folder)
        try {
            file.writeBytes(directory.syntheticLandscape)
            val uri = FileProvider.getUriForFile(context, context.packageName + ".fileprovider", file)
            compose.runOnIdle {
                model.beginPick()
                model.picked(uri)
            }
            // B-BR-DRIVER-PHOTO-05: the pick opens the frame first.
            compose.waitUntil(8_000) {
                compose.onAllNodes(label(R.string.drivers_crop_use) and isEnabled()).fetchSemanticsNodes().isNotEmpty()
            }
            val area = compose.onNodeWithContentDescription(context.getString(R.string.drivers_crop_area))
            area.performTouchInput {
                pinch(center - Offset(40f, 0f), center - Offset(160f, 0f), center + Offset(40f, 0f), center + Offset(160f, 0f))
            }
            compose.runOnIdle { assertTrue(model.state.value.crop.zoom > 1f) }
            area.performTouchInput { swipeRight() }
            compose.runOnIdle { assertTrue(model.state.value.crop.panX < 0f) }
            capture("crop")
            compose.onNode(label(R.string.drivers_crop_rotate) and hasClickAction()).performScrollTo().performClick()
            compose.waitUntil(8_000) { model.state.value.crop == DriverPhotoCrop() && !model.state.value.busy }
            area.performTouchInput {
                pinch(center - Offset(40f, 0f), center - Offset(160f, 0f), center + Offset(40f, 0f), center + Offset(160f, 0f))
            }
            assertEquals(0, directory.writes)
            compose.onNode(label(R.string.drivers_crop_use) and hasClickAction()).performScrollTo().performClick()
            compose.waitUntil(8_000) {
                compose.onAllNodes(label(R.string.drivers_publish) and isEnabled()).fetchSemanticsNodes().isNotEmpty()
            }
            assertEquals(0, directory.writes)
            compose.onNode(label(R.string.drivers_notice)).assertExists()
            capture("preview")
            click(R.string.drivers_publish)
            compose.onNode(label(R.string.drivers_pick)).assertExists()
            assertEquals(1, directory.writes)
            capture("owner")
            click(R.string.drivers_remove)
            compose.onNode(label(R.string.drivers_remove_confirm)).assertIsDisplayed()
            assertEquals(1, directory.writes)
            click(R.string.drivers_remove)
            compose.onNode(label(R.string.drivers_pick)).assertExists()
            assertEquals(2, directory.writes)
            assertFalse(directory.mineProfile.hasPhoto)
        } finally {
            file.delete()
        }
    }

    @Test
    fun profileAndAccountOpenMyPublicProfileAndBackCloses() {
        var closed = false
        compose.setContent {
            AnpFuelTheme {
                CommunityDriversDialog(null, onClose = { closed = true }, onNavigate = {}, mine = true, viewModel = model)
            }
        }
        compose.onNode(label(R.string.drivers_pick)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("Rafa Lima").assertIsDisplayed()
        compose.onNodeWithText(directory.mineProfile.alias).assertDoesNotExist()
        compose.onNode(label(R.string.drivers_ranking)).assertDoesNotExist()
        compose.onNodeWithContentDescription(context.getString(R.string.action_back)).performClick()
        compose.runOnIdle { assertTrue(closed) }
    }

    @Test
    fun reportAnotherDriversPhotoAfterChoosingAReason() {
        render()
        compose.onNodeWithText(directory.first.shownName).performClick()
        click(R.string.drivers_report)
        capture("report")
        compose.onNode(label(R.string.safety_report_send)).performScrollTo().assertIsNotEnabled()
        click(R.string.drivers_reason_sexual)
        click(R.string.safety_report_send)
        compose.onNode(label(R.string.drivers_report_received)).assertIsDisplayed()
        assertEquals(listOf(DriverPhotoReason.SEXUAL), directory.reports)
        capture("report-received")
        compose.onNode(label(R.string.action_back) and hasClickAction() and !hasContentDescription(context.getString(R.string.action_back)))
            .performClick()
        compose.onNodeWithText("82").assertIsDisplayed()
    }

    private inner class Month : CommunityMissionsGateway {
        override suspend fun monthlyRanking(area: DriverRanking) =
            CoinsResult.Ok(MonthlyRanking(YearMonth.of(2026, 12), listOf(MonthlyDriver(1, 9, directory.first))))
        override suspend fun missions(query: MissionQuery) = off
        override suspend fun goal(city: FeedCity) = off
        override suspend fun guardian(stationId: String) = off
        override suspend fun standing(owner: String, city: FeedCity) = off
        private val off = CoinsResult.Failed(CoinsFailure.OFF)
    }

    private class Fixture : DriverDirectory {
        val first = DriverProfile("ac32-pgbr-9h6v", 82, true, publicName = "Marina Souza")
        var mineProfile = DriverProfile("rph3-qv4s-7ckw", 23, false, publicName = "Rafa Lima")
        var writes = 0
        val reports = mutableListOf<DriverPhotoReason>()
        val syntheticLandscape = ByteArrayOutputStream().use { output ->
            val bitmap = Bitmap.createBitmap(512, 512, Bitmap.Config.ARGB_8888)
            Canvas(bitmap).apply {
                val paint = Paint(Paint.ANTI_ALIAS_FLAG)
                drawColor(Color.rgb(160, 214, 229))
                paint.color = Color.rgb(255, 211, 105)
                drawCircle(340f, 160f, 78f, paint)
                paint.color = Color.rgb(43, 152, 124)
                drawCircle(130f, 585f, 370f, paint)
                paint.color = Color.rgb(25, 75, 90)
                drawCircle(435f, 655f, 360f, paint)
            }
            bitmap.compress(Bitmap.CompressFormat.JPEG, 98, output)
            bitmap.recycle()
            output.toByteArray()
        }
        private var active = syntheticLandscape

        override suspend fun ranking(query: DriverRanking) = listOf(
            first.copy(contributions = when {
                query.cityCode != null -> 31L
                query.stateCode != null -> 45L
                else -> 82L
            }),
            mineProfile,
            DriverProfile("j2vf-sx3m-94pw", 19, false),
            DriverProfile("e7av-9j6g-83dw", 11, false),
            DriverProfile("bd74-3mwd-5sxr", 7, false),
        )

        override suspend fun profile(driver: DriverProfile) = first
        override suspend fun photo(driver: DriverProfile) = if (driver.alias == first.alias) syntheticLandscape else active
        override suspend fun mine() = object : DriverOwner { override val profile = mineProfile }

        override suspend fun publish(owner: DriverOwner, photo: DriverPhoto): DriverOwner {
            writes++
            active = photo.jpeg()
            mineProfile = owner.profile.copy(hasPhoto = true)
            return mine()
        }

        override suspend fun remove(owner: DriverOwner): DriverOwner {
            writes++
            mineProfile = owner.profile.copy(hasPhoto = false)
            return mine()
        }

        override suspend fun report(driver: DriverProfile, reason: DriverPhotoReason): DriverPhotoReport {
            reports += reason
            return DriverPhotoReport.RECEIVED
        }
    }
}
