package com.anpfuel.app.ui.enterprise

import java.nio.file.Files
import java.nio.file.Path
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/**
 * EMP-PUB-001 (BR-TEN-004, BR-TEN-010, BR-PRIV-016): personal mode and company mode load only their own stores. Both lists are
 * closed, so a new reference in either direction fails here until somebody decides it. The stores themselves are separated by
 * the vault tests; this pins that no company source can reach a personal one and that no personal screen reads company work.
 */
class EnterprisePersonalSeparationTest {
    private val root: Path = generateSequence(Path.of("").toAbsolutePath()) { it.parent }.first { Files.exists(it.resolve("settings.gradle.kts")) }
    private val modules = listOf("domain", "application", "data", "app").map { root.resolve("$it/src/main/kotlin/com/anpfuel") }
    private val reference = Regex("""com\.anpfuel\.[A-Za-z.]+(\*)?""")

    private fun sources(): List<Path> = modules.flatMap { module ->
        assertTrue(Files.isDirectory(module), module.toString())
        Files.walk(module).use { all -> all.filter { it.toString().endsWith(".kt") }.toList() }
    }
    private fun Path.name() = root.relativize(this).toString().substringAfter("src/main/kotlin/com/anpfuel/")
    private fun Path.company() = "/enterprise/" in toString()

    /** What company sources may use from outside: session, connectivity, design system and pure helpers without a personal store. */
    private val shared = setOf(
        "com.anpfuel.app.R", "com.anpfuel.app.BuildConfig", "com.anpfuel.action.ORGANIZATION",
        "com.anpfuel.app.ui.auth.SecureAccountWindow", "com.anpfuel.app.ui.components.AnpScaffold", "com.anpfuel.app.ui.components.AnpTopAppBar",
        "com.anpfuel.app.ui.designsystem.Button", "com.anpfuel.app.ui.designsystem.OutlinedButton", "com.anpfuel.app.ui.designsystem.TextButton",
        "com.anpfuel.app.ui.designsystem.ModalBottomSheet",
        "com.anpfuel.app.ui.theme.AnpContainerDefaults", "com.anpfuel.app.ui.theme.abastevoBusinessColors",
        // The in-app map receives an address or a drawn line for this view only.
        "com.anpfuel.app.ui.map.MapRouteTarget", "com.anpfuel.domain.routing.RoadAvoidance", "com.anpfuel.domain.routing.RoutePoint",
        "com.anpfuel.application.port.NetworkConnectivityGateway",
        "com.anpfuel.application.portable.AuthAccountApi", "com.anpfuel.application.portable.AuthApiResult",
        "com.anpfuel.application.portable.AuthFlow", "com.anpfuel.application.portable.AuthSessionStore", "com.anpfuel.domain.portable.PortableAuth",
        "com.anpfuel.domain.portable.PortableMoney", "com.anpfuel.domain.premium.PremiumBounds", "com.anpfuel.domain.premium.PremiumUnit",
        "com.anpfuel.data.remote.PhotoProofTransport", "com.anpfuel.data.local.ocr.MlKitImagePriceOcr",
    )

    /** The only sources outside the company packages that may name one: wiring, workers and the entry points. */
    private val entries = setOf(
        "app/AnpFuelApplication.kt", "app/MainActivity.kt", "app/navigation/AnpNavGraph.kt", "app/ui/profile/CompanyModeEntryViewModel.kt",
        "data/di/AuthModule.kt", "data/di/EnterpriseChecklistModule.kt", "data/di/EnterpriseContextModule.kt", "data/di/EnterpriseExpenseModule.kt",
        "data/di/EnterpriseFuelingModule.kt", "data/di/EnterpriseInvitationModule.kt", "data/di/EnterpriseMissionModule.kt", "data/di/EnterpriseModule.kt",
        "data/di/EnterpriseNoticeModule.kt", "data/di/EnterpriseTrackingModule.kt", "data/local/preferences/EnterpriseMembershipHintStore.kt", "data/local/ocr/MlKitImagePriceOcr.kt",
        "data/worker/EnterpriseOperationWorker.kt", "data/worker/EnterpriseVaultMaintenanceWorker.kt",
        // B-BR-EMP-783: counts only, before the account leaves the device.
        "app/ui/auth/AuthViewModel.kt", "app/ui/auth/SignOutQuestion.kt",
    )

    @Test fun `no company source reaches a personal store, model or screen`() {
        val company = sources().filter { it.company() }
        assertTrue(company.size > 100, "the company packages were found")
        val foreign = company.flatMap { file ->
            reference.findAll(String(Files.readAllBytes(file))).map { it.value.trimEnd('.') }
                .filter { ".enterprise" !in it && it != "com.anpfuel" }
                .filter { found -> shared.none { found == it || found.startsWith("$it.") } }.map { "${file.name()}: $it" }.toList()
        }
        assertEquals(emptyList<String>(), foreign.distinct())
    }

    @Test fun `personal sources name no company type outside the wiring and the entry points`() {
        val type = Regex("""com\.anpfuel\.(domain|application|data|app\.ui)\.enterprise|(?<![A-Za-z])(Protected)?Enterprise[A-Z]\w+""")
        val found = sources().filterNot { it.company() }.filter { file ->
            Files.readAllLines(file).any { line -> line.trimStart().let { !it.startsWith("*") && !it.startsWith("/") } && type.containsMatchIn(line) }
        }.map { it.name() }.toSet()
        assertEquals(entries, found)
    }

    @Test fun `the personal database and backup hold no company table and the company database no personal one`() {
        val personal = String(Files.readAllBytes(root.resolve("data/src/main/kotlin/com/anpfuel/data/local/AnpFuelDatabase.kt")))
        assertTrue(!personal.contains("nterprise"), "the personal database declares nothing of a company")
        val databases = sources().filter { file -> Files.readAllLines(file).any { it.trimStart().startsWith("@Database(") } }.map { it.name() }
        assertTrue(databases.contains("data/local/AnpFuelDatabase.kt"), databases.toString())
        for (name in databases.filter { "/enterprise/" in it }) {
            val text = String(Files.readAllBytes(modules[2].resolve(name.removePrefix("data/").let { "data/$it" })))
            assertTrue(!text.contains("data.local.entity") && !text.contains("data.local.dao"), name)
        }
    }

    @Test fun `every company screen sits under the name of the company that owns it`() {
        val screen = String(Files.readAllBytes(root.resolve("app/src/main/kotlin/com/anpfuel/app/ui/enterprise/EnterpriseContextScreen.kt")))
        val content = screen.indexOf(") { padding ->")
        val bar = screen.substring(screen.indexOf("topBar = {"), content)
        assertTrue(bar.contains("state.selected?.let { selected -> EnterpriseOrganizationHeader(selected) }"), "the header names the selected company")
        // A panel opens only for the exact selected company and membership, so its records are never shown under another name.
        val panels = Regex("""(\w+)For\?\.partition == renderedSelected\.partition && (\w+)For\?\.membershipId == renderedSelected\.membershipId\) (\w+Panel)\(""")
            .findAll(screen).onEach { assertEquals(it.groupValues[1], it.groupValues[2]); assertTrue(it.range.first > content) }.map { it.groupValues[3] }.toSet()
        assertEquals(setOf("MyTrackingPanel", "ChecklistHomePanel", "OwnReimbursementPanel", "CompanyNoticePanel", "ExpensePanel", "FuelingPanel", "TripPanel",
            "MyAssetsPanel", "EnterpriseSyncPanel"), panels)
    }
}
