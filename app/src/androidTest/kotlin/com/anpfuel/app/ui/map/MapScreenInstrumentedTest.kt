package com.anpfuel.app.ui.map

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.click
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.data.local.map.MapGenerationEntity
import com.anpfuel.data.local.map.MapPackageEntity
import com.anpfuel.data.map.MapPackageStore
import kotlinx.coroutines.flow.flowOf
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

private fun emptyStore() = object : MapPackageStore {
    override suspend fun insertGeneration(generation: MapGenerationEntity, packages: List<MapPackageEntity>) = Unit
    override suspend fun generation(generation: String): MapGenerationEntity? = null
    override suspend fun activeGeneration(): MapGenerationEntity? = null
    override suspend fun packages(generation: String) = emptyList<MapPackageEntity>()
    override suspend fun updatePackage(generation: String, packageId: String, status: String, downloadedBytes: Long, etag: String?, error: String?, updatedAtMillis: Long) = Unit
    override suspend fun activate(generation: String, activatedAtMillis: Long) = Unit
    override suspend fun deleteInactive(generation: String) = Unit
}

@RunWith(AndroidJUnit4::class)
class MapScreenInstrumentedTest {
    @get:Rule val compose = createComposeRule()

    /** B-BR-NAV-03: the shared host sits below the destination, just as in AnpNavGraph. */
    @Test fun sharedMapFailureUncoversRetryThenTerminalMessageWithoutEnablingControls() {
        val ready = androidx.compose.runtime.mutableStateOf(false)
        val failed = androidx.compose.runtime.mutableStateOf(false)
        val screen = MapScreenViewModel(emptyStore())
        val guidance = testGuidance()
        val engine = object : com.anpfuel.maps.engine.MapEngine by com.anpfuel.maps.engine.ComapsMapEngine() {
            override var canRetryStartup = true
            var attempts = 0
            lateinit var fail: () -> Unit
            override fun initialize(context: android.content.Context, onFailure: () -> Unit, onReady: () -> Unit): Boolean {
                attempts++
                fail = onFailure
                return true
            }
            override fun release() = Unit
            override fun stopMyLocation() = Unit
        }
        compose.setContent {
            Box(Modifier.fillMaxSize()) {
                com.anpfuel.maps.engine.MapHost(
                    engine = engine,
                    initErrorMessage = "Map unavailable",
                    retryLabel = "Retry",
                    onReady = { ready.value = it },
                    onStartupErrorChanged = { failed.value = it },
                )
                MapScreen(
                    guidance = guidance,
                    onOpenStation = { _, _ -> },
                    onOpenDownloads = {},
                    viewModel = screen,
                    mapContent = {},
                    mapReady = ready.value,
                    mapStartupFailed = failed.value,
                )
            }
        }
        compose.onNodeWithTag("map-skeleton").assertIsDisplayed()
        compose.runOnIdle { engine.fail() }
        compose.onNodeWithTag("map-skeleton").assertDoesNotExist()
        compose.onNodeWithTag("map-controls-toggle").assertDoesNotExist()
        compose.onNodeWithText("Map unavailable").assertIsDisplayed()
        compose.onNodeWithText("Retry").performTouchInput { click() }
        compose.onNodeWithTag("map-skeleton").assertIsDisplayed()
        compose.runOnIdle {
            assertEquals(2, engine.attempts)
            engine.canRetryStartup = false
            engine.fail()
        }
        val restart = InstrumentationRegistry.getInstrumentation().targetContext
            .getString(app.organicmaps.sdk.R.string.abastevo_restart_map)
        compose.onNodeWithTag("map-skeleton").assertDoesNotExist()
        compose.onNodeWithTag("map-controls-toggle").assertDoesNotExist()
        compose.onNodeWithText("Retry").assertDoesNotExist()
        compose.onNodeWithText(restart).assertIsDisplayed()
        compose.runOnIdle { assertTrue(failed.value && !ready.value) }
    }

    @Test fun shellShowsSourceSelectorAndFunctionalEntries() {
        compose.setContent {
            MapScreen(
                guidance = testGuidance(),
                onOpenStation = { _, _ -> },
                onOpenDownloads = {},
                viewModel = MapScreenViewModel(emptyStore()),
                mapContent = { Box(Modifier.size(10.dp)) },
            )
        }
        compose.waitForIdle()
        // The visible source chip expands the filter choices on demand.
        compose.onNodeWithTag("map-controls-toggle").assertIsDisplayed()
            .assert(hasText(fuelName(com.anpfuel.domain.valueobject.FuelProduct.GASOLINE_REGULAR) + " · ANP"))
        compose.onNodeWithTag("map-source-anp").assertDoesNotExist()
        // Only the two compact bottom actions remain; search stays in the header.
        compose.onNodeWithTag("map-list-toggle").assertDoesNotExist()
        compose.onNodeWithTag("map-open-search").assertDoesNotExist()
        compose.onNodeWithTag("map-open-saved").assertDoesNotExist()
        compose.onNodeWithTag("map-open-filters").assertIsDisplayed()
        compose.onNodeWithTag("map-search-field", useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithTag("map-search-field", useUnmergedTree = true).performTextInput("Station")
        compose.onNodeWithTag("map-search-submit", useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithTag("map-search-clear", useUnmergedTree = true).assertIsDisplayed().performClick()
        compose.onNodeWithTag("map-search-clear", useUnmergedTree = true).assertDoesNotExist()
        compose.onNodeWithText("Station", substring = false).assertDoesNotExist()
        compose.onNodeWithTag("map-open-downloads").assertIsDisplayed()
        // OSM attribution stays visible.
        compose.onNodeWithText("OpenStreetMap", substring = true, ignoreCase = true).assertExists()
    }

    @Test fun sourceSwitchUpdatesSelector() {
        val vm = MapScreenViewModel(emptyStore())
        compose.setContent {
            MapScreen(
                guidance = testGuidance(),
                onOpenStation = { _, _ -> },
                onOpenDownloads = {},
                viewModel = vm,
                mapContent = { Box(Modifier.size(10.dp)) },
            )
        }
        compose.waitForIdle()
        compose.onNodeWithTag("map-controls-toggle").performClick()
        compose.onNodeWithTag("map-source-anp").assertIsSelected()
        compose.onNodeWithTag("map-source-community").assertIsDisplayed().performClick()
        compose.onNodeWithTag("map-source-community").assertIsSelected()
        compose.runOnIdle { assertEquals(MapPriceSource.COMMUNITY, vm.ui.value.source) }
    }

    @Test fun mobileDataPromptCanBeDismissedAndOnlyConfirmationOpensTheDownload() {
        val selection = MapRegionSelection()
        val vm = MapScreenViewModel(
            emptyStore(),
            regions = object : MapRegionServices {
                override val downloadsConfigured = true
                override suspend fun regionFor(latitude: Double, longitude: Double) = "Brazil_Mato Grosso"
                override fun isDismissed(slug: String) = false
                override fun dismiss(slug: String) = Unit
                override fun select(slug: String?) = selection.select(slug)
                override fun requestDownload(slug: String, allowMobileData: Boolean) =
                    selection.requestDownload(slug, allowMobileData)
                override fun observeUsesMobileData() = flowOf(true)
                override fun canFetchManifestAutomatically() = false
                override suspend fun regionDownloadBytes(slug: String): Long = error("Unexpected prefetch")
                override suspend fun activeRegionSlug(): String? = null
            },
        )
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val title = context.getString(R.string.map_mobile_download_title)
        val region = "brazil-mato-grosso"
        val fontScale = mutableFloatStateOf(1f)
        var opened = 0
        compose.setContent {
            val density = LocalDensity.current.density
            CompositionLocalProvider(LocalDensity provides Density(density, fontScale.floatValue)) {
                com.anpfuel.app.ui.theme.AnpFuelTheme {
                    MapScreen(
                        guidance = testGuidance(),
                        onOpenStation = { _, _ -> },
                        onOpenDownloads = { opened++ },
                        viewModel = vm,
                        mapContent = { Box(Modifier.size(10.dp)) },
                    )
                }
            }
        }
        compose.runOnIdle { vm.onCityPoint(-12.545, -55.711) }

        compose.onNodeWithText(title).assertIsDisplayed()
        compose.onNodeWithText(context.getString(R.string.map_mobile_download_message, "Mato Grosso"))
            .assertIsDisplayed()
        val dialogAction = hasClickAction() and hasAnyAncestor(isDialog())
        val dismiss = compose.onNode(hasText(context.getString(R.string.map_mobile_download_dismiss)) and dialogAction)
        val confirm = compose.onNode(hasText(context.getString(R.string.map_mobile_download_confirm)) and dialogAction)
        for (scale in listOf(1f, 2f)) {
            compose.runOnIdle { fontScale.floatValue = scale }
            val dismissBounds = dismiss.assertIsDisplayed().getUnclippedBoundsInRoot()
            val confirmBounds = confirm.assertIsDisplayed().getUnclippedBoundsInRoot()
            assertEquals(
                "Action widths at font scale $scale",
                (dismissBounds.right - dismissBounds.left).value,
                (confirmBounds.right - confirmBounds.left).value,
                1f,
            )
            assertEquals(
                "Action heights at font scale $scale",
                (dismissBounds.bottom - dismissBounds.top).value,
                (confirmBounds.bottom - confirmBounds.top).value,
                0.01f,
            )
            assertEquals("Action alignment at font scale $scale", dismissBounds.top, confirmBounds.top)
            assertTrue("Action spacing at font scale $scale", dismissBounds.right < confirmBounds.left)
        }
        compose.runOnIdle { fontScale.floatValue = 1f }
        dismiss.performClick()
        compose.onNodeWithText(title).assertDoesNotExist()
        compose.runOnIdle {
            assertEquals(0, opened)
            assertNull(selection.consumeDownloadRequest(region))
        }

        compose.onNodeWithTag("map-region-suggestion-download").performClick()
        compose.onNodeWithText(title).assertIsDisplayed()
        confirm.performClick()
        compose.onNodeWithText(title).assertDoesNotExist()
        compose.runOnIdle {
            assertEquals(1, opened)
            assertEquals(MapRegionDownloadRequest(region, true), selection.consumeDownloadRequest(region))
        }
    }

    @Test fun clickingSourceSelectorAndShowCommunityButtonReloadsChargingSheet() {
        val vm = MapScreenViewModel(emptyStore())
        val charger = com.anpfuel.maps.engine.MapOverlayMarker(
            uuid = "33333333-3333-4333-8333-333333333333",
            latitude = -25.42,
            longitude = -49.27,
            title = "Eletroposto Centro",
            fuel = false,
            charging = true,
            locationQuality = com.anpfuel.maps.engine.MapStationLocationQuality.REVIEWED,
        )
        val sheetVm = MapSheetViewModel(SheetPriceSource { uuid, source, _ ->
            if (uuid == charger.uuid && source == MapPriceSource.COMMUNITY) {
                SheetPrice("CCS2", "kWh", "2.45", MapPriceSource.COMMUNITY, java.time.LocalDate.parse("2026-10-25"))
            } else {
                null
            }
        })
        var reportedProduct: String? = null
        compose.setContent {
            MapScreen(
                guidance = testGuidance(),
                onOpenStation = { _, _ -> },
                onOpenDownloads = {},
                onReportStation = { _, product -> reportedProduct = product },
                viewModel = vm,
                sheet = sheetVm,
                mapContent = { Box(Modifier.size(10.dp)) },
            )
        }
        compose.runOnIdle {
            sheetVm.select(charger, vm.ui.value.source)
        }
        compose.waitForIdle()
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        // B-BR-MAP-PANEL-01: a charging-only station opens the shared station panel.
        compose.onNodeWithTag("map-fuel-panel").assertIsDisplayed()
        compose.onNodeWithTag("map-sheet-expand").performClick()
        compose.onNodeWithTag("map-sheet-tab-source").performScrollTo().performClick()
        compose.onNodeWithTag("map-sheet-source-label")
            .assert(hasText(context.getString(R.string.charging_open_sources)))
        compose.onNodeWithText(
            context.getString(R.string.map_sheet_source_label, context.getString(R.string.map_source_anp)),
        ).assertDoesNotExist()
        compose.onNodeWithTag("map-sheet-tab-prices").performScrollTo().performClick()
        // In ANP mode, charging shows anp-no-tariff message and "Show Community" button.
        compose.onNodeWithTag("map-sheet-switch-community").assertIsDisplayed()
        compose.onNodeWithTag("map-sheet-switch-community").performClick()
        compose.waitUntil(5_000) { sheetVm.ui.value.price?.source == MapPriceSource.COMMUNITY }
        compose.waitForIdle()
        compose.onNodeWithText("CCS2", substring = true).assertIsDisplayed()
        compose.onNodeWithTag("map-sheet-price", true).assert(hasText("2.45 / kWh")).assertIsDisplayed()

        // Clicking top ANP chip switches back to ANP and shows Show Community button again.
        compose.onNodeWithTag("map-sheet-source-anp").performClick()
        compose.waitUntil(5_000) { sheetVm.ui.value.absentReason == "anp-no-tariff" }
        compose.onNodeWithTag("map-sheet-switch-community").assertIsDisplayed()

        // Clicking top Community chip reloads Community price on the same UUID.
        compose.onNodeWithTag("map-sheet-source-community").performClick()
        compose.waitUntil(5_000) { sheetVm.ui.value.price?.source == MapPriceSource.COMMUNITY }
        compose.waitForIdle()
        compose.onNodeWithText("CCS2", substring = true).assertIsDisplayed()
        compose.onNodeWithTag("map-sheet-price", true).assert(hasText("2.45 / kWh")).assertIsDisplayed()

        // Clicking Report on a charging-only station passes CHARGING (not GASOLINE_REGULAR).
        compose.onNodeWithTag("map-sheet-report").assertIsDisplayed().performClick()
        compose.waitForIdle()
        org.junit.Assert.assertEquals("CHARGING", reportedProduct)
    }

    @Test fun extendedFiltersRemainReachableAndApplyTheirSelectedValues() {
        var selectedSource: MapPriceSource? = null
        var applied: List<Any?>? = null
        compose.setContent {
            MapFiltersDialog(
                source = MapPriceSource.ANP,
                showFuel = true,
                showCharging = true,
                onSelectSource = { selectedSource = it },
                onServiceFilter = { _, _ -> },
                onDismiss = {},
                onApplyExtendedFilters = { fuel, charging, product, connector, current, access, power ->
                    applied = listOf(fuel, charging, product, connector, current, access, power)
                },
            )
        }
        compose.onNodeWithTag("map-filter-source-community").performScrollTo().performClick()
        org.junit.Assert.assertNull(selectedSource)
        compose.onNodeWithTag("map-filter-current-DC").performScrollTo().assertIsDisplayed().performClick().assertIsSelected()
        compose.onNodeWithTag("map-filter-power-150").performScrollTo().assertIsDisplayed().performClick().assertIsSelected()
        compose.onNodeWithTag("map-filter-access-PUBLIC").performScrollTo().assertIsDisplayed().performClick().assertIsSelected()
        compose.onNodeWithTag("map-filter-apply").performClick()
        org.junit.Assert.assertEquals(MapPriceSource.COMMUNITY, selectedSource)
        org.junit.Assert.assertEquals(
            listOf(
                true, true, com.anpfuel.domain.valueobject.FuelProduct.GASOLINE_REGULAR, null,
                com.anpfuel.domain.charging.ChargingCurrent.DC,
                com.anpfuel.domain.charging.ChargingAccess.PUBLIC, 150,
            ),
            applied,
        )
    }

    @Test fun citySearchOpensStandardPickerAndCancelDoesNotApplyDrafts() {
        var opened = false
        var applied = false
        var dismissed = false
        compose.setContent {
            MapFiltersDialog(
                source = MapPriceSource.ANP,
                showFuel = true,
                showCharging = true,
                onSelectSource = { applied = true },
                onServiceFilter = { _, _ -> applied = true },
                onDismiss = { dismissed = true },
                cityLabel = "Sorriso / MT",
                onOpenCity = { opened = true },
            )
        }
        compose.onNodeWithTag("map-filter-city-search").performClick()
        org.junit.Assert.assertTrue(opened)
        compose.onNodeWithTag("map-filter-source-community").performScrollTo().performClick()
        selectFuelFromSharedDialog(com.anpfuel.domain.valueobject.FuelProduct.DIESEL_S10)
        compose.onNodeWithTag("map-filter-cancel").performClick()
        org.junit.Assert.assertTrue(dismissed)
        org.junit.Assert.assertFalse(applied)
    }

    @Test fun everyFuelCanBeSelectedThroughTheSharedModalWithoutApplyingTheDraft() {
        var selected: com.anpfuel.domain.valueobject.FuelProduct? = null
        compose.setContent {
            MapFiltersDialog(
                source = MapPriceSource.ANP,
                showFuel = true,
                showCharging = true,
                onSelectSource = {},
                onServiceFilter = { _, _ -> },
                onDismiss = {},
                onApplyExtendedFilters = { _, _, product, _, _, _, _ -> selected = product },
            )
        }
        compose.onNodeWithTag("map-filter-fuel-picker").assertDoesNotExist()
        com.anpfuel.domain.valueobject.FuelProduct.entries.forEach { product ->
            selectFuelFromSharedDialog(product)
            org.junit.Assert.assertNull(selected)
        }
        compose.onNodeWithTag("map-filter-apply").performClick()
        org.junit.Assert.assertEquals(com.anpfuel.domain.valueobject.FuelProduct.entries.last(), selected)
    }

    @Test fun filterActionsAndAllFuelChoicesRemainReachableAtDoubleFontScale() {
        compose.setContent {
            val density = androidx.compose.ui.platform.LocalDensity.current
            androidx.compose.runtime.CompositionLocalProvider(
                androidx.compose.ui.platform.LocalDensity provides androidx.compose.ui.unit.Density(density.density, 2f),
            ) {
                com.anpfuel.app.ui.theme.AnpFuelTheme(darkTheme = true, dynamicColor = false) {
                    MapFiltersDialog(
                        source = MapPriceSource.ANP,
                        showFuel = true,
                        showCharging = true,
                        onSelectSource = {},
                        onServiceFilter = { _, _ -> },
                        onDismiss = {},
                    )
                }
            }
        }
        compose.onNodeWithTag("map-filter-apply").assertIsDisplayed()
        compose.onNodeWithTag("map-filter-cancel").assertIsDisplayed()
        com.anpfuel.domain.valueobject.FuelProduct.entries.forEach { product ->
            selectFuelFromSharedDialog(product)
        }
        compose.onNodeWithTag("map-filter-access-PUBLIC").performScrollTo().assertIsDisplayed()
        compose.onNodeWithTag("map-filter-apply").assertIsDisplayed()
    }

    @Test fun mapControlsStartCompactAndCanExpandWithoutReplacingMap() {
        compose.setContent {
            MapScreen(
                guidance = testGuidance(),
                onOpenStation = { _, _ -> },
                onOpenDownloads = {},
                viewModel = MapScreenViewModel(emptyStore()),
                mapContent = { Box(Modifier.size(10.dp).testTag("test-native-map")) },
            )
        }
        compose.onNodeWithTag("map-search-field").assertIsDisplayed()
        compose.onNodeWithTag("map-source-anp").assertDoesNotExist()
        compose.onNodeWithTag("map-controls-toggle").performClick()
        compose.onNodeWithTag("map-source-community").assertIsDisplayed()
        compose.onNodeWithTag("map-controls-toggle").performClick()
        compose.onNodeWithTag("map-source-community").assertDoesNotExist()
        compose.onNodeWithTag("test-native-map").assertExists()
    }

    @Test fun expandedDetailsSeparateSourceSurveyAndRouteAcrossThemesAndLargeText() {
        val mode = androidx.compose.runtime.mutableStateOf(false to 1f)
        val source = androidx.compose.runtime.mutableStateOf(MapPriceSource.ANP)
        var routes = 0
        var weeks = 0
        compose.setContent {
            val base = androidx.compose.ui.platform.LocalDensity.current
            androidx.compose.runtime.CompositionLocalProvider(
                androidx.compose.ui.platform.LocalDensity provides androidx.compose.ui.unit.Density(base.density,mode.value.second),
            ) {
                com.anpfuel.app.ui.theme.AnpFuelTheme(darkTheme=mode.value.first,dynamicColor=false) {
                    MapControlsCard(MapScreenUi(source=source.value),"Sorriso",false,false,{}, {source.value=it},
                        "",{}, {},false,null,{}, {},{routes++},
                        periodContent={ androidx.compose.material3.OutlinedButton(onClick={weeks++},modifier=Modifier.testTag("test-map-week")) {
                            androidx.compose.material3.Text("25–31 out. 2026")
                        } },modifier=Modifier.width(320.dp))
                }
            }
        }
        compose.onNodeWithTag("map-controls-toggle").performClick()
        listOf(false to 1f,true to 1f,true to 2f).forEach { presentation ->
            compose.runOnIdle {mode.value=presentation;source.value=MapPriceSource.ANP}
            compose.onNodeWithTag("map-source-anp").performScrollTo().assertIsDisplayed()
            compose.onNodeWithTag("test-map-week").performScrollTo().assertIsDisplayed().performClick()
            compose.onNodeWithTag("native-route-open").performScrollTo().assertIsDisplayed().performClick()
            compose.onNodeWithTag("map-source-community").performScrollTo().performClick()
            compose.onNodeWithTag("map-survey-period").assertDoesNotExist()
            compose.onNodeWithTag("native-route-open").performScrollTo().assertIsDisplayed()
        }
        org.junit.Assert.assertEquals(3,routes)
        org.junit.Assert.assertEquals(3,weeks)
    }

    @Test fun cityStartsAtTheLeftAndLongNamesAreVisuallyEllipsized() {
        val city = androidx.compose.runtime.mutableStateOf("Sorriso")
        compose.setContent {
            MapControlsCard(
                ui = MapScreenUi(),
                municipalityName = city.value,
                cityLocationUnknown = false,
                offlineCached = false,
                onOpenCity = {},
                onSelectSource = {},
                searchQuery = "",
                onSearchQueryChanged = {},
                onSearch = {},
                searching = false,
                searchStatus = null,
                onRetry = {},
                onOpenDownloads = {},
                onOpenRoute = null,
                periodContent = {},
                modifier = Modifier.width(320.dp),
            )
        }
        val label = compose.onNodeWithTag("map-city-label", useUnmergedTree = true)
        val cardLeft = compose.onNodeWithTag("map-controls-card").getUnclippedBoundsInRoot().left
        val chipLeft = compose.onNodeWithTag("map-city-chip").getUnclippedBoundsInRoot().left
        // Check the chip alignment separately from its location icon and padding.
        org.junit.Assert.assertTrue(chipLeft - cardLeft <= 16.dp)
        org.junit.Assert.assertTrue(label.getUnclippedBoundsInRoot().left - chipLeft <= 44.dp)
        val longCity = "Vila Bela da Santíssima Trindade — a very long municipality name"
        compose.runOnIdle { city.value = longCity }
        val layouts = mutableListOf<androidx.compose.ui.text.TextLayoutResult>()
        label.performSemanticsAction(androidx.compose.ui.semantics.SemanticsActions.GetTextLayoutResult) { action -> action(layouts) }
        org.junit.Assert.assertEquals(1, layouts.single().lineCount)
        org.junit.Assert.assertTrue(layouts.single().isLineEllipsized(0))
        label.assert(hasText(longCity))
        compose.onNodeWithTag("map-controls-toggle").assertIsDisplayed()
    }

    @Test fun fuelAndSourceShareOneLineAndMoveBelowTheCityOnANarrowScreen() {
        val product = com.anpfuel.domain.valueobject.FuelProduct.GASOLINE_PREMIUM
        compose.setContent {
            MapControlsCard(
                ui = MapScreenUi(source = MapPriceSource.COMMUNITY, selectedFuelProduct = product),
                municipalityName = "Sorriso",
                cityLocationUnknown = false,
                offlineCached = false,
                onOpenCity = {},
                onSelectSource = {},
                searchQuery = "",
                onSearchQueryChanged = {},
                onSearch = {},
                searching = false,
                searchStatus = null,
                onRetry = {},
                onOpenDownloads = {},
                onOpenRoute = null,
                periodContent = {},
                modifier = Modifier.width(320.dp),
            )
        }
        val source = androidx.test.platform.app.InstrumentationRegistry.getInstrumentation().targetContext
            .getString(R.string.map_source_community)
        val layouts = mutableListOf<androidx.compose.ui.text.TextLayoutResult>()
        compose.onNodeWithText("${fuelName(product)} · $source", useUnmergedTree = true)
            .performSemanticsAction(androidx.compose.ui.semantics.SemanticsActions.GetTextLayoutResult) { action -> action(layouts) }
        org.junit.Assert.assertEquals(1, layouts.single().lineCount)
        org.junit.Assert.assertFalse(layouts.single().isLineEllipsized(0))
        val city = compose.onNodeWithTag("map-city-chip").assertIsDisplayed().getUnclippedBoundsInRoot()
        val fuel = compose.onNodeWithTag("map-controls-toggle").assertIsDisplayed().getUnclippedBoundsInRoot()
        org.junit.Assert.assertTrue(fuel.top >= city.bottom)
    }

    @Test fun attributionIsSeparateAndStandardActionCardsWorkInBothThemesAndLargeText() {
        val presentation = androidx.compose.runtime.mutableStateOf(false to 1f)
        val calls = mutableListOf<String>()
        compose.setContent {
            val baseDensity = androidx.compose.ui.platform.LocalDensity.current
            androidx.compose.runtime.CompositionLocalProvider(
                androidx.compose.ui.platform.LocalDensity provides androidx.compose.ui.unit.Density(baseDensity.density, presentation.value.second),
            ) {
                com.anpfuel.app.ui.theme.AnpFuelTheme(darkTheme = presentation.value.first, dynamicColor = false) {
                    MapBottomControls(
                        onFilters = { calls += "filters" },
                        onDownloads = { calls += "downloads" },
                        modifier = Modifier.width(360.dp),
                    )
                }
            }
        }
        listOf(false to 1f, true to 1f, true to 2f).forEachIndexed { index, mode ->
            compose.runOnIdle { presentation.value = mode }
            val attribution = compose.onNodeWithTag("map-attribution").assertIsDisplayed().getUnclippedBoundsInRoot()
            val panel = compose.onNodeWithTag("map-action-panel").getUnclippedBoundsInRoot()
            org.junit.Assert.assertTrue(attribution.bottom <= panel.top)
            compose.onNode(hasTestTag("map-attribution") and hasAnyAncestor(hasTestTag("map-action-panel"))).assertDoesNotExist()
            listOf("filters", "downloads").forEach { action ->
                compose.onNodeWithTag("map-open-search").assertDoesNotExist()
                compose.onNodeWithTag("map-open-saved").assertDoesNotExist()
                val node = compose.onNodeWithTag("map-open-$action").performScrollTo().assertIsDisplayed()
                val bounds = node.getUnclippedBoundsInRoot()
                org.junit.Assert.assertTrue(bounds.bottom - bounds.top >= 48.dp)
                node.performClick()
                compose.onNodeWithTag("map-attribution").assertIsDisplayed()
            }
            org.junit.Assert.assertEquals(listOf("filters", "downloads"), calls)
            calls.clear()
            compose.onNodeWithTag("map-open-filters").performScrollTo()
            val context = androidx.test.platform.app.InstrumentationRegistry.getInstrumentation().targetContext
            val directory = java.io.File(context.getExternalFilesDir(null), "map-panel-ui-20261026").apply { mkdirs() }
            java.io.FileOutputStream(java.io.File(directory, "panel-$index.png")).use { output ->
                compose.onNodeWithTag("map-bottom-overlay").captureToImage().asAndroidBitmap()
                    .compress(android.graphics.Bitmap.CompressFormat.PNG, 100, output)
            }
        }
    }

    @Test fun recenterInsetTracksMeasuredBottomPanelWhenFontSizeChanges() {
        val fontScale = androidx.compose.runtime.mutableStateOf(1f)
        var measuredInset = 0.dp
        compose.setContent {
            val baseDensity = androidx.compose.ui.platform.LocalDensity.current
            androidx.compose.runtime.CompositionLocalProvider(
                androidx.compose.ui.platform.LocalDensity provides androidx.compose.ui.unit.Density(baseDensity.density, fontScale.value),
            ) {
                MapScreen(
                    modifier = Modifier.testTag("tested-map-screen"),
                    guidance = testGuidance(),
                    onOpenStation = { _, _ -> },
                    onOpenDownloads = {},
                    onBottomOverlayInsetChanged = { measuredInset = it },
                    viewModel = MapScreenViewModel(emptyStore()),
                    mapContent = { Box(Modifier.size(10.dp)) },
                )
            }
        }
        compose.waitForIdle()
        val normalInset = measuredInset
        val panel = compose.onNodeWithTag("map-action-panel").getUnclippedBoundsInRoot()
        // Recenter shares the attribution row on the opposite side, above the panel.
        // Bounds and onSizeChanged convert pixels independently; allow subpixel rounding.
        org.junit.Assert.assertEquals((panel.bottom - panel.top).value + 10f, normalInset.value, 0.01f)
        compose.onNodeWithTag("map-actions-toggle").performClick()
        compose.waitForIdle()
        org.junit.Assert.assertTrue(measuredInset < normalInset)
        compose.onNodeWithTag("map-attribution").assertIsDisplayed()
        compose.onNodeWithTag("map-actions-toggle").performClick()
        compose.waitForIdle()
        org.junit.Assert.assertEquals(normalInset, measuredInset)
        compose.runOnIdle { fontScale.value = 2f }
        compose.waitForIdle()
        org.junit.Assert.assertTrue(measuredInset > normalInset)
        val root = compose.onNodeWithTag("tested-map-screen").getUnclippedBoundsInRoot()
        val header = compose.onNodeWithTag("map-controls-card").getUnclippedBoundsInRoot()
        val recenterTop = root.bottom - measuredInset - 48.dp
        org.junit.Assert.assertTrue(recenterTop >= header.bottom + 8.dp)
        compose.onNodeWithTag("map-open-downloads").performScrollTo().assertIsDisplayed()
    }

    @Test fun minimalToggleHidesActionsAndRestoresSavedStateWithoutLosingCallbacks() {
        val restoration = StateRestorationTester(compose)
        var downloads = 0
        restoration.setContent {
            com.anpfuel.app.ui.theme.AnpFuelTheme(darkTheme = true, dynamicColor = false) {
                MapBottomControls(
                    onFilters = {},
                    onDownloads = { downloads++ },
                    modifier = Modifier.width(360.dp),
                )
            }
        }
        val context = androidx.test.platform.app.InstrumentationRegistry.getInstrumentation().targetContext
        val expanded = compose.onNodeWithTag("map-bottom-overlay").getUnclippedBoundsInRoot()
        val toggle = compose.onNodeWithTag("map-actions-toggle").assertIsDisplayed()
        val toggleBounds = toggle.getUnclippedBoundsInRoot()
        org.junit.Assert.assertTrue(toggleBounds.right - toggleBounds.left >= 48.dp)
        org.junit.Assert.assertTrue(toggleBounds.bottom - toggleBounds.top >= 48.dp)
        toggle.assert(hasContentDescription(context.getString(com.anpfuel.app.R.string.map_actions_hide))).performClick()
        compose.onNodeWithTag("map-action-panel").assertIsDisplayed()
        listOf("filters", "downloads").forEach { action ->
            compose.onNodeWithTag("map-open-$action").assertDoesNotExist()
        }
        compose.onNodeWithTag("map-attribution").assertIsDisplayed()
        val collapsed = compose.onNodeWithTag("map-bottom-overlay").getUnclippedBoundsInRoot()
        org.junit.Assert.assertTrue(collapsed.bottom - collapsed.top < expanded.bottom - expanded.top)
        restoration.emulateSavedInstanceStateRestore()
        compose.onNodeWithTag("map-action-panel").assertIsDisplayed()
        compose.onNodeWithTag("map-open-downloads").assertDoesNotExist()
        compose.onNodeWithTag("map-attribution").assertIsDisplayed()
        val directory = java.io.File(context.getExternalFilesDir(null), "map-panel-collapse-20261026").apply { mkdirs() }
        java.io.FileOutputStream(java.io.File(directory, "collapsed.png")).use { output ->
            compose.onNodeWithTag("map-bottom-overlay").captureToImage().asAndroidBitmap()
                .compress(android.graphics.Bitmap.CompressFormat.PNG, 100, output)
        }
        compose.onNodeWithTag("map-actions-toggle")
            .assert(hasContentDescription(context.getString(com.anpfuel.app.R.string.map_actions_show))).performClick()
        compose.onNodeWithTag("map-open-downloads").performScrollTo().assertIsDisplayed().performClick()
        org.junit.Assert.assertEquals(1, downloads)
    }

    private fun fuelName(product: com.anpfuel.domain.valueobject.FuelProduct) =
        androidx.test.platform.app.InstrumentationRegistry.getInstrumentation().targetContext
            .getString(com.anpfuel.app.mapper.FuelProductI18n.toStringRes(product))

    private fun selectFuelFromSharedDialog(product: com.anpfuel.domain.valueobject.FuelProduct) {
        val label = androidx.test.platform.app.InstrumentationRegistry.getInstrumentation()
            .targetContext.getString(com.anpfuel.app.mapper.FuelProductI18n.toStringRes(product))
        compose.onNodeWithTag("map-filter-fuel-selector").performScrollTo().performClick()
        compose.onNode(
            hasText(label) and hasAnyAncestor(hasTestTag("map-filter-fuel-picker")),
        ).performScrollTo().assertIsDisplayed()
        compose.onNodeWithTag("fuel-selector-icon-${product.name}", useUnmergedTree = true).assertExists()
        compose.onNode(
            hasText(label) and hasAnyAncestor(hasTestTag("map-filter-fuel-picker")),
        ).performClick()
        compose.onNodeWithTag("map-filter-fuel-picker").assertDoesNotExist()
        compose.onNodeWithTag("map-filter-fuel-selector").assert(hasText(label))
    }

    @Test fun focusedPriceFollowsItsPinThroughADragAndLeavesWithIt() {
        // B-BR-MAP-FOCUS-02: a drag used to hide the price while the green pin stayed.
        val id = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
        val row = com.anpfuel.domain.discovery.NearbyServerStation(
            com.anpfuel.domain.discovery.ServerStation.create(
                id, "Posto Alpha", com.anpfuel.domain.discovery.StationLocationQuality.REVIEWED,
                -25.4200, -49.2700, null, "4106902", "PR", null,
            ),
            10.0,
        )
        val gateway = object : com.anpfuel.domain.repository.ServerStationGateway {
            override suspend fun list(limit: Int, cursor: String?) =
                com.anpfuel.domain.discovery.ServerStationPage(emptyList(), null)
            override suspend fun listInMunicipality(municipalityCode: String, limit: Int, cursor: String?) =
                com.anpfuel.domain.discovery.ServerStationPage(emptyList(), null)
            override suspend fun search(municipalityCode: String, query: String, limit: Int, cursor: String?) =
                com.anpfuel.domain.discovery.ServerStationPage(emptyList(), null)
            override suspend fun nearby(lat: Double, lon: Double, radiusMeters: Int, limit: Int) = listOf(row)
            override suspend fun byCnpj(cnpj: String) = null
            override suspend fun detail(stationId: String) = error("not used")
        }
        // A fake camera that centres like CoMaps: the pin at the visible rectangle's middle.
        val units = 1e-5
        fun mercatorY(lat: Double) = Math.toDegrees(kotlin.math.ln(kotlin.math.tan(Math.PI / 4 + Math.toRadians(lat) / 2)))
        fun latitude(y: Double) = Math.toDegrees(2 * kotlin.math.atan(kotlin.math.exp(Math.toRadians(y))) - Math.PI / 2)
        var centerX = -49.27
        var centerY = mercatorY(-25.42)
        var touches: ((com.anpfuel.maps.engine.MapSurfaceTouch) -> Unit)? = null
        val fakeEngine = object : com.anpfuel.maps.engine.MapEngine {
            override fun initialize(context: android.content.Context, onReady: () -> Unit) = true
            override fun newMapView(context: android.content.Context): android.view.View = throw UnsupportedOperationException()
            override fun setViewport(latitude: Double, longitude: Double, zoom: Int) = Unit
            override fun currentCenter() = null
            override fun recenter() = false
            override fun isInitialized() = true
            override fun search(context: android.content.Context, query: String, onResult: (List<com.anpfuel.maps.engine.MapSearchResult>) -> Unit) = true
            override fun buildCarRoute(sLat: Double, sLon: Double, eLat: Double, eLon: Double, onResult: (com.anpfuel.maps.engine.MapRouteInfo?) -> Unit) = true
            override fun setOverlayMarkers(markers: List<com.anpfuel.maps.engine.MapOverlayMarker>) = true
            override fun overlayClusters() = emptyList<com.anpfuel.maps.engine.MapOverlayCluster>()
            override fun setOnOverlaySelected(listener: (com.anpfuel.maps.engine.MapOverlaySelection) -> Unit) = Unit
            override fun cancelSearch() = Unit
            override fun cancelRoute() = Unit
            override fun release() = Unit
            override fun setStationViewport(
                marker: com.anpfuel.maps.engine.MapOverlayMarker?,
                visible: androidx.compose.ui.unit.IntRect,
                surface: androidx.compose.ui.unit.IntSize,
            ) {
                marker ?: return
                val bounds = androidx.compose.ui.unit.IntRect(androidx.compose.ui.unit.IntOffset.Zero, surface).intersect(visible)
                centerX = marker.longitude - ((bounds.left + bounds.right) / 2.0 - surface.width / 2.0) * units
                centerY = mercatorY(marker.latitude) - (surface.height / 2.0 - (bounds.top + bounds.bottom) / 2.0) * units
            }
            override fun liveView() = com.anpfuel.maps.engine.MapLiveView(
                com.anpfuel.maps.engine.MapCenter(latitude(centerY), centerX),
                16,
            )
            override fun setSurfaceTouchObserver(observer: ((com.anpfuel.maps.engine.MapSurfaceTouch) -> Unit)?) {
                touches = observer
            }
        }
        val discoveryVm = MapDiscoveryViewModel(gateway, ChargingMarkersSource { emptyList() }, fakeEngine)
        val sheetVm = MapSheetViewModel(SheetPriceSource { uuid, _, _ ->
            if (uuid == id) SheetPrice("Gasolina comum", "L", "5.49", MapPriceSource.ANP, java.time.LocalDate.parse("2026-12-08")) else null
        })
        compose.setContent {
            MapScreen(
                guidance = testGuidance(),
                onOpenStation = { _, _ -> },
                onOpenDownloads = {},
                viewModel = MapScreenViewModel(emptyStore()),
                discovery = discoveryVm,
                sheet = sheetVm,
                mapContent = { Box(Modifier.fillMaxSize()) },
            )
        }
        compose.waitUntil(5_000) { discoveryVm.ui.value.clusters.size == 1 }
        compose.runOnIdle { discoveryVm.onSelection(id) }
        fun pill() = compose.onAllNodesWithTag("map-price-label", useUnmergedTree = true)
            .fetchSemanticsNodes().singleOrNull { it.layoutInfo.isPlaced }?.boundsInRoot
        compose.waitUntil(5_000) { sheetVm.ui.value.price != null && pill() != null }
        // The panel grows once the price loads and the engine centres again.
        compose.waitForIdle()
        val start = checkNotNull(pill())

        // The finger drags the map 120 px left and 90 px down, as the engine would.
        val now = android.os.SystemClock.uptimeMillis()
        compose.runOnIdle {
            discoveryVm.onMapInteraction()
            touches?.invoke(com.anpfuel.maps.engine.MapSurfaceTouch(com.anpfuel.maps.engine.MapSurfaceTouch.Action.DOWN, listOf(com.anpfuel.maps.engine.MapPixel(600.0, 500.0)), now))
            touches?.invoke(com.anpfuel.maps.engine.MapSurfaceTouch(com.anpfuel.maps.engine.MapSurfaceTouch.Action.MOVE, listOf(com.anpfuel.maps.engine.MapPixel(480.0, 590.0)), now + 32))
            centerX += 120 * units
            centerY += 90 * units
            touches?.invoke(com.anpfuel.maps.engine.MapSurfaceTouch(com.anpfuel.maps.engine.MapSurfaceTouch.Action.UP, listOf(com.anpfuel.maps.engine.MapPixel(480.0, 590.0)), now + 48))
        }
        compose.waitUntil(5_000) { pill()?.let { kotlin.math.abs(it.left - (start.left - 120f)) < 1.5f } == true }
        val moved = checkNotNull(pill())
        assertEquals(start.top + 90f, moved.top, 1.5f)
        assertEquals(id, discoveryVm.ui.value.selectedUuid)

        // Under the panel the pin is hidden, and so is its price.
        compose.runOnIdle { centerY += 3_000 * units }
        compose.waitUntil(5_000) { pill() == null }
        compose.runOnIdle { centerY -= 3_000 * units }
        compose.waitUntil(5_000) { pill() != null }
    }

    @Test fun discoveryRefreshKeepsPanelStableAndExplicitPickersPreserveStationActions() {
        val aId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
        val bId = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
        val cId = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
        val unpinnedId = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"

        val nearbyRows = listOf(
                com.anpfuel.domain.discovery.NearbyServerStation(
                    com.anpfuel.domain.discovery.ServerStation.create(
                        aId, "Posto Alpha", com.anpfuel.domain.discovery.StationLocationQuality.REVIEWED,
                        -25.4200, -49.2700, null, "4106902", "PR", null,
                    ),
                    10.0,
                ),
                com.anpfuel.domain.discovery.NearbyServerStation(
                    com.anpfuel.domain.discovery.ServerStation.create(
                        bId, "Posto Beta", com.anpfuel.domain.discovery.StationLocationQuality.REVIEWED,
                        -25.4201, -49.2701, null, "4106902", "PR", null,
                    ),
                    20.0,
                ),
                com.anpfuel.domain.discovery.NearbyServerStation(
                    com.anpfuel.domain.discovery.ServerStation.create(
                        cId, "Posto Gamma", com.anpfuel.domain.discovery.StationLocationQuality.REVIEWED,
                        -25.4202, -49.2702, null, "4106902", "PR", null,
                    ),
                    30.0,
                ),
                com.anpfuel.domain.discovery.NearbyServerStation(
                    com.anpfuel.domain.discovery.ServerStation.create(
                        unpinnedId, "Posto Sem Coordenada", com.anpfuel.domain.discovery.StationLocationQuality.UNKNOWN,
                        null, null, null, "4106902", "PR", null,
                    ),
                    40.0,
                ),
            )
        var resultCount = nearbyRows.size
        var refreshGate: kotlinx.coroutines.CompletableDeferred<Unit>? = null
        var selectionListener: ((com.anpfuel.maps.engine.MapOverlaySelection) -> Unit)? = null
        val gateway = object : com.anpfuel.domain.repository.ServerStationGateway {
            override suspend fun list(limit: Int, cursor: String?) =
                com.anpfuel.domain.discovery.ServerStationPage(emptyList(), null)
            override suspend fun listInMunicipality(municipalityCode: String, limit: Int, cursor: String?) =
                com.anpfuel.domain.discovery.ServerStationPage(emptyList(), null)
            override suspend fun search(municipalityCode: String, query: String, limit: Int, cursor: String?) =
                com.anpfuel.domain.discovery.ServerStationPage(nearbyRows.map { it.station }, null)
            override suspend fun nearby(lat: Double, lon: Double, radiusMeters: Int, limit: Int): List<com.anpfuel.domain.discovery.NearbyServerStation> {
                refreshGate?.await()
                return nearbyRows.take(resultCount)
            }
            override suspend fun byCnpj(cnpj: String) = null
            override suspend fun detail(stationId: String) = error("not used")
        }
        val fakeEngine = object : com.anpfuel.maps.engine.MapEngine {
            override fun initialize(context: android.content.Context, onReady: () -> Unit) = true
            override fun newMapView(context: android.content.Context): android.view.View = throw UnsupportedOperationException()
            override fun setViewport(latitude: Double, longitude: Double, zoom: Int) = Unit
            override fun currentCenter() = null
            override fun recenter() = false
            override fun isInitialized() = true
            override fun search(context: android.content.Context, query: String, onResult: (List<com.anpfuel.maps.engine.MapSearchResult>) -> Unit) = true
            override fun buildCarRoute(sLat: Double, sLon: Double, eLat: Double, eLon: Double, onResult: (com.anpfuel.maps.engine.MapRouteInfo?) -> Unit) = true
            override fun setOverlayMarkers(markers: List<com.anpfuel.maps.engine.MapOverlayMarker>) = true
            override fun overlayClusters() = emptyList<com.anpfuel.maps.engine.MapOverlayCluster>()
            override fun setOnOverlaySelected(listener: (com.anpfuel.maps.engine.MapOverlaySelection) -> Unit) {
                selectionListener = listener
            }
            override fun cancelSearch() = Unit
            override fun cancelRoute() = Unit
            override fun release() = Unit
        }
        val discoveryVm = MapDiscoveryViewModel(gateway, ChargingMarkersSource { emptyList() }, fakeEngine)
        val sheetVm = MapSheetViewModel(SheetPriceSource { _, _, _ -> null })
        var openedProfileUuid: String? = null
        // The cluster dialog owns a separate window. Exercise the panel's activity back
        // callback after disposal, independent of when the OS transfers input focus.
        lateinit var back: androidx.activity.OnBackPressedDispatcher

        compose.setContent {
            back = checkNotNull(androidx.activity.compose.LocalOnBackPressedDispatcherOwner.current).onBackPressedDispatcher
            MapScreen(
                guidance = testGuidance(),
                onOpenStation = { uuid, _ -> openedProfileUuid = uuid },
                onOpenDownloads = {},
                viewModel = MapScreenViewModel(emptyStore()),
                discovery = discoveryVm,
                sheet = sheetVm,
                mapContent = { Box(Modifier.size(10.dp)) },
            )
        }
        compose.waitUntil(5_000) { discoveryVm.ui.value.clusters.size == 1 }
        // Background empty/populated/clustered results cannot move or reopen actions.
        for (expanded in listOf(true, false)) {
            if (!expanded) compose.onNodeWithTag("map-actions-toggle").performClick()
            val before = compose.onNodeWithTag("map-bottom-overlay").getUnclippedBoundsInRoot()
            for (count in listOf(0, 1, 4)) {
                val gate = kotlinx.coroutines.CompletableDeferred<Unit>()
                compose.runOnIdle {
                    resultCount = count
                    refreshGate = gate
                    discoveryVm.onViewport(-25.42, -49.27, 10_000)
                }
                compose.waitUntil(5_000) { discoveryVm.ui.value.loading }
                org.junit.Assert.assertEquals(before, compose.onNodeWithTag("map-bottom-overlay").getUnclippedBoundsInRoot())
                compose.runOnIdle { gate.complete(Unit) }
                compose.waitUntil(5_000) { !discoveryVm.ui.value.loading }
                org.junit.Assert.assertEquals(before, compose.onNodeWithTag("map-bottom-overlay").getUnclippedBoundsInRoot())
                compose.onNodeWithTag("map-list-toggle").assertDoesNotExist()
                compose.onNodeWithTag("map-search-results").assertDoesNotExist()
                compose.onNodeWithTag("map-cluster-chooser").assertDoesNotExist()
                if (expanded) compose.onNodeWithTag("map-open-downloads").assertIsDisplayed()
                else compose.onNodeWithTag("map-open-downloads").assertDoesNotExist()
            }
        }
        compose.onNodeWithTag("map-actions-toggle").performClick()
        compose.runOnIdle {
            selectionListener?.invoke(com.anpfuel.maps.engine.MapOverlaySelection.Cluster(discoveryVm.ui.value.clusters.single().markers))
        }
        compose.waitForIdle()
        compose.onNodeWithTag("map-cluster-chooser").assertIsDisplayed()

        // Select 2nd member (Posto Beta).
        compose.onNodeWithText("Posto Beta", substring = true).performClick()
        compose.waitUntil(5_000) { sheetVm.ui.value.marker?.uuid == bId }
        compose.onNodeWithText("Posto Beta").assertIsDisplayed()
        // B-BR-MAP-FOCUS-01: a drag keeps the focused station and its panel.
        compose.runOnIdle { discoveryVm.onMapInteraction() }
        compose.runOnIdle { org.junit.Assert.assertEquals(bId, discoveryVm.ui.value.selectedUuid) }
        compose.onNodeWithTag("map-cluster-chooser").assertDoesNotExist()
        compose.onNodeWithTag("map-fuel-panel").assertIsDisplayed()
        compose.runOnIdle { back.onBackPressed() }
        compose.waitUntil(5_000) { discoveryVm.ui.value.selectedUuid == null }
        assertNull(sheetVm.ui.value.marker)
        compose.onNodeWithTag("map-fuel-panel").assertDoesNotExist()

        // Expand again and select last member (Posto Gamma).
        compose.runOnIdle {
            selectionListener?.invoke(com.anpfuel.maps.engine.MapOverlaySelection.Cluster(discoveryVm.ui.value.clusters.single().markers))
        }
        compose.waitForIdle()
        compose.onNodeWithText("Posto Gamma", substring = true).performClick()
        compose.waitUntil(5_000) { sheetVm.ui.value.marker?.uuid == cId }
        compose.onNodeWithText("Posto Gamma").assertIsDisplayed()
        compose.onNodeWithTag("map-sheet-expand").performClick()
        compose.onNodeWithTag("map-sheet-source-community").performScrollTo().performClick()
        compose.waitUntil(5_000) { sheetVm.ui.value.source == MapPriceSource.COMMUNITY }
        compose.onNodeWithTag("map-sheet-source-community").performScrollTo().assertIsSelected()
        compose.runOnIdle { back.onBackPressed() }
        compose.onNodeWithTag("map-sheet-source-community").assertDoesNotExist()
        assertEquals(cId, discoveryVm.ui.value.selectedUuid)
        compose.onNodeWithTag("map-cluster-chooser").assertDoesNotExist()
        compose.onNodeWithTag("map-fuel-panel").assertIsDisplayed()
        compose.runOnIdle { back.onBackPressed() }
        compose.waitUntil(5_000) { discoveryVm.ui.value.selectedUuid == null }
        assertNull(sheetVm.ui.value.marker)
        compose.onNodeWithTag("map-fuel-panel").assertDoesNotExist()

        // Submit the top search to reach coordinate-less results without a permanent list.
        compose.onNodeWithTag("map-search-field").performTextInput("Posto")
        compose.onNodeWithTag("map-search-submit", useUnmergedTree = true).performClick()
        compose.waitUntil(5_000) { discoveryVm.ui.value.searchResults != null }
        compose.onNodeWithTag("map-picker-list").performScrollToNode(hasText("Posto Sem Coordenada", substring = true))
        compose.onNodeWithText("Posto Sem Coordenada", substring = true).performClick()
        compose.waitUntil(5_000) { sheetVm.ui.value.marker?.uuid == unpinnedId }
        compose.onNodeWithTag("map-sheet-route-unavailable").performScrollTo().assertIsDisplayed()
        compose.onNodeWithTag("map-sheet-profile").assertIsDisplayed().performClick()
        compose.waitForIdle()
        org.junit.Assert.assertEquals(unpinnedId, openedProfileUuid)
    }
}
