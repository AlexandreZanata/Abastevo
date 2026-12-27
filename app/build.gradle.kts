import java.util.Properties

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.android)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.hilt)
    alias(libs.plugins.ksp)
}

fun loadSigningProperties(): Properties? {
    val signingFile = rootProject.file("signing.properties")
    if (!signingFile.exists()) {
        return null
    }
    return Properties().apply {
        signingFile.inputStream().use { load(it) }
    }
}

fun signingProperty(name: String, envVar: String): String? {
    val fromFile = loadSigningProperties()?.getProperty(name)?.takeIf { it.isNotBlank() }
    if (fromFile != null) {
        return fromFile
    }
    return System.getenv(envVar)?.takeIf { it.isNotBlank() }
}

fun hasReleaseSigningConfig(): Boolean {
    val storeFilePath = signingProperty("storeFile", "ANPFUEL_KEYSTORE_PATH")
    return storeFilePath != null
}

val automatedVersionName = providers.gradleProperty("androidReleaseVersionName").orNull
val androidDistribution = providers.gradleProperty("androidDistribution")
    .orElse(providers.environmentVariable("ANPFUEL_ANDROID_DISTRIBUTION"))
    .orElse("staging")
    .get()
    .trim()
require(androidDistribution in setOf("staging", "play")) {
    "Invalid androidDistribution: $androidDistribution (expected staging or play)"
}
val resolvedApplicationId = when (androidDistribution) {
    "play" -> "com.abastevo"
    else -> "com.anpfuel.app"
}
val googleServerClientId = providers.gradleProperty("googleServerClientId")
    .orElse(providers.environmentVariable("ANPFUEL_GOOGLE_SERVER_CLIENT_ID"))
    .orElse("")
    .get()
    .trim()
require(googleServerClientId.all { it in 'a'..'z' || it in 'A'..'Z' || it in '0'..'9' || it in "-_." }) {
    "Invalid Google server client ID"
}
// B-BR-NOTIF-07 / ADR-029: Firebase client values for the Play build. They
// identify the app to FCM and ship in every APK, so they are not secrets; the
// release workflow passes them from repository variables. All or none.
fun firebaseValue(property: String, env: String, pattern: Regex): String {
    val value = providers.gradleProperty(property).orElse(providers.environmentVariable(env)).orElse("").get().trim()
    require(value.isEmpty() || pattern.matches(value)) { "Invalid $property" }
    return value
}
val firebaseAppId = firebaseValue("firebaseAppId", "ANPFUEL_FIREBASE_APP_ID", Regex("1:[0-9]{6,20}:android:[0-9a-f]{6,40}"))
val firebaseProjectId = firebaseValue("firebaseProjectId", "ANPFUEL_FIREBASE_PROJECT_ID", Regex("[a-z][a-z0-9-]{4,28}[a-z0-9]"))
val firebaseApiKey = firebaseValue("firebaseApiKey", "ANPFUEL_FIREBASE_API_KEY", Regex("AIza[0-9A-Za-z_-]{35}"))
val firebaseSenderId = firebaseValue("firebaseSenderId", "ANPFUEL_FIREBASE_SENDER_ID", Regex("[0-9]{6,20}"))
require(listOf(firebaseAppId, firebaseProjectId, firebaseApiKey, firebaseSenderId).let { v -> v.all { it.isEmpty() } || v.none { it.isEmpty() } }) {
    "Firebase client values must be supplied together"
}
require(firebaseAppId.isEmpty() || firebaseAppId.split(":")[1] == firebaseSenderId) { "Firebase app ID and sender ID disagree" }
// B-BR-ADS-11: AdMob app and rewarded unit IDs for the Play build. They ship
// in every APK, so they are not secrets; the Play workflow passes them from
// repository variables. Both or neither; without them the ad offer is hidden.
// Debug builds use Google's public sample IDs, which serve only test ads.
fun adMobValue(property: String, env: String, pattern: Regex): String {
    val value = providers.gradleProperty(property).orElse(providers.environmentVariable(env)).orElse("").get().trim()
    require(value.isEmpty() || pattern.matches(value)) { "Invalid $property" }
    return value
}
val adMobAppId = adMobValue("admobAppId", "ANPFUEL_ADMOB_APP_ID", Regex("ca-app-pub-[0-9]{16}~[0-9]{10}"))
val adMobRewardedUnit = adMobValue("admobRewardedUnit", "ANPFUEL_ADMOB_REWARDED_UNIT", Regex("ca-app-pub-[0-9]{16}/[0-9]{10}"))
require(adMobAppId.isEmpty() == adMobRewardedUnit.isEmpty()) { "AdMob app ID and rewarded unit must be supplied together" }
require(adMobAppId.isEmpty() || adMobAppId.substringBefore("~") == adMobRewardedUnit.substringBefore("/")) {
    "AdMob app ID and rewarded unit belong to different publishers"
}
// Real ads only in the Play package the AdMob app is registered for, and
// only once its IDs exist: until then the Play release, like the GitHub APK,
// carries no ads SDK at all (src/noAds), so no ads declaration or Data
// safety rows apply. The SDK would also break the GitHub APK's 80 MiB budget.
val releaseShipsAds = androidDistribution == "play" && adMobAppId.isNotEmpty()
val releaseAdMobAppId = if (releaseShipsAds) adMobAppId else ""
val releaseAdMobRewardedUnit = if (releaseShipsAds) adMobRewardedUnit else ""
val sampleAdMobAppId = "ca-app-pub-3940256099942544~3347511713"
val sampleAdMobRewardedUnit = "ca-app-pub-3940256099942544/5224354917"
val automatedVersionCode = providers.gradleProperty("androidReleaseVersionCode").orNull
// Opt-in physical enterprise validation never installs over an existing app.
// Its Hilt runner and sources are absent from ordinary instrumentation builds.
val enterpriseDeviceValidation = providers.gradleProperty("enterpriseDeviceValidation")
    .orElse("false").get().toBooleanStrict()
require((automatedVersionName == null) == (automatedVersionCode == null)) {
    "Release version name and code must be supplied together"
}
if (automatedVersionName != null) {
    require(Regex("[0-9]+\\.[0-9]+\\.[0-9]+").matches(automatedVersionName)) { "Invalid release version name" }
    require(automatedVersionCode!!.toIntOrNull() in 5..2100000000) { "Invalid release version code" }
}
// Keep the offline dialog independent of asynchronous asset reads. The APK
// also carries the original file, which instrumentation compares verbatim.
val coMapsNoticeFile = rootProject.layout.projectDirectory.file("maps/engine/vendor/NOTICE")
val coMapsNotice = providers.fileContents(coMapsNoticeFile).asText.get()
    .also { require(it.isNotBlank()) { "The CoMaps notice is empty" } }
    .replace("\\", "\\\\").replace("\"", "\\\"")
    .replace("\r", "\\r").replace("\n", "\\n")

val prepareLicenseAssets by tasks.registering(Sync::class) {
    into(layout.buildDirectory.dir("generated/projectLicenses/licenses"))
    from(rootProject.file("LICENSE")) { rename { "Abastevo-LICENSE.txt" } }
    from(rootProject.file("LICENSES/MIT-original.txt"))
    from(rootProject.file("THIRD_PARTY_NOTICES.md"))
    from(rootProject.file("maps/engine/vendor/LICENSE")) { rename { "CoMaps-LICENSE.txt" } }
    from(coMapsNoticeFile) { rename { "CoMaps-NOTICE.txt" } }
    from(rootProject.file("release/notices/comaps/THIRD_PARTY_NOTICES.md")) { rename { "CoMaps-THIRD_PARTY_NOTICES.md" } }
}

android {
    namespace = "com.anpfuel.app"
    compileSdk = libs.versions.compileSdk.get().toInt()

    defaultConfig {
        applicationId = resolvedApplicationId
        minSdk = libs.versions.minSdk.get().toInt()
        targetSdk = libs.versions.targetSdk.get().toInt()
        versionCode = automatedVersionCode?.toInt() ?: 4
        versionName = automatedVersionName ?: "3.1.0"
        // B-BR-LOCALE-01: the languages of SupportedLocale.kt. Libraries bring about 90 more, which the app never shows,
        // and resources.arsc is stored without compression: docs/android/release.md#apk-size. zh-rTW is not offered, but
        // Android needs a resource in it to put Traditional Chinese first, which opens the app in Chinese.
        resourceConfigurations += setOf("en", "pt-rBR", "es", "fr", "de", "ja", "ru", "zh-rCN", "zh-rTW")
        buildConfigField("String", "COMAPS_NOTICE", "\"$coMapsNotice\"")
        buildConfigField("String", "GOOGLE_SERVER_CLIENT_ID", "\"$googleServerClientId\"")
        buildConfigField("boolean", "PLAY_STORE_BUILD", (androidDistribution == "play").toString())
        buildConfigField("boolean", "CRASH_REPORTS_ENABLED",
            (providers.gradleProperty("crashReportsEnabled").orNull == "true").toString())
        buildConfigField("String", "FIREBASE_APP_ID", "\"$firebaseAppId\"")
        buildConfigField("String", "FIREBASE_PROJECT_ID", "\"$firebaseProjectId\"")
        buildConfigField("String", "FIREBASE_API_KEY", "\"$firebaseApiKey\"")
        buildConfigField("String", "FIREBASE_SENDER_ID", "\"$firebaseSenderId\"")
        buildConfigField("boolean", "QUALITY_UI_ENABLED",
            providers.gradleProperty("qualityUiEnabled").orElse("true").get().toBooleanStrict().toString())
        buildConfigField("boolean", "OCCURRENCE_UI_ENABLED",
            providers.gradleProperty("occurrenceUiEnabled").orElse("true").get().toBooleanStrict().toString())
        // EMP-FLEET-013 rollback switch (EDR-226): off hides "Meus ativos"; its protected cache stays unused.
        buildConfigField("boolean", "ENTERPRISE_FLEET_UI_ENABLED",
            providers.gradleProperty("enterpriseFleetUiEnabled").orElse("true").get().toBooleanStrict().toString())
        // EMP-TRIP-005 rollback switch (EDR-242): hides the trip entry; queued trip work keeps its delivery.
        buildConfigField("boolean", "ENTERPRISE_TRIP_UI_ENABLED",
            providers.gradleProperty("enterpriseTripUiEnabled").orElse("true").get().toBooleanStrict().toString())
        // EMP-CHECK-002 rollback switch (EDR-286): hides the checklist entry and the trip start's departure line; queued runs keep their delivery.
        buildConfigField("boolean", "ENTERPRISE_CHECKLIST_UI_ENABLED",
            providers.gradleProperty("enterpriseChecklistUiEnabled").orElse("true").get().toBooleanStrict().toString())
        // EMP-DOC-004 rollback switch (EDR-293): hides receipt capture; saved photos keep their delivery.
        buildConfigField("boolean", "ENTERPRISE_RECEIPT_CAPTURE_UI_ENABLED",
            providers.gradleProperty("enterpriseReceiptCaptureUiEnabled").orElse("true").get().toBooleanStrict().toString())
        buildConfigField("boolean", "ENTERPRISE_RECEIPT_EXTRACTION_UI_ENABLED",
            providers.gradleProperty("enterpriseReceiptExtractionUiEnabled").orElse("false").get().toBooleanStrict().toString())
        // EMP-FUEL-011 rollback switch (EDR-295): hides the fueling entry; queued fuelings and receipts keep their delivery.
        buildConfigField("boolean", "ENTERPRISE_FUELING_UI_ENABLED",
            providers.gradleProperty("enterpriseFuelingUiEnabled").orElse("true").get().toBooleanStrict().toString())
        // EMP-EXP-004 rollback switch (EDR-336): hides the expense entry; queued expenses and receipts keep their delivery.
        buildConfigField("boolean", "ENTERPRISE_EXPENSE_UI_ENABLED",
            providers.gradleProperty("enterpriseExpenseUiEnabled").orElse("true").get().toBooleanStrict().toString())
        // EMP-GPS-002 rollback switch (EDR-323): hides the trip tracking card; queued session operations keep their delivery.
        buildConfigField("boolean", "ENTERPRISE_TRACKING_UI_ENABLED",
            providers.gradleProperty("enterpriseTrackingUiEnabled").orElse("true").get().toBooleanStrict().toString())
        // EMP-TRIP-021 rollback switch (EDR-344): hides the missions inbox and the pause/resume/cancel actions; queued answers
        // and commands keep their delivery.
        buildConfigField("boolean", "ENTERPRISE_MISSION_UI_ENABLED",
            providers.gradleProperty("enterpriseMissionUiEnabled").orElse("true").get().toBooleanStrict().toString())
        testInstrumentationRunner = if (enterpriseDeviceValidation) {
            "com.anpfuel.app.ui.enterprise.EnterpriseDeviceTestRunner"
        } else {
            "androidx.test.runner.AndroidJUnitRunner"
        }
        if (enterpriseDeviceValidation) testApplicationId = "${resolvedApplicationId}.enterprisevalidation.test"
        testInstrumentationRunnerArguments["clearPackageData"] = "true"
    }

    testOptions {
        execution = "ANDROIDX_TEST_ORCHESTRATOR"
    }

    signingConfigs {
        create("release") {
            val storeFilePath = signingProperty("storeFile", "ANPFUEL_KEYSTORE_PATH")
                ?: return@create
            storeFile = rootProject.file(storeFilePath)
            val explicitStoreType = signingProperty("storeType", "ANPFUEL_KEYSTORE_TYPE")
            storeType = explicitStoreType ?: if (storeFilePath.endsWith(".jks", ignoreCase = true)) "JKS" else "PKCS12"
            storePassword = signingProperty("storePassword", "ANPFUEL_KEYSTORE_PASSWORD")
            keyAlias = signingProperty("keyAlias", "ANPFUEL_KEY_ALIAS")
            keyPassword = signingProperty("keyPassword", "ANPFUEL_KEY_PASSWORD")
        }
    }

    buildTypes {
        debug {
            // Sideloaded release builds signed with the release keystore cannot be
            // upgraded in place by a debug APK (INSTALL_FAILED_UPDATE_INCOMPATIBLE).
            // The suffixed application id lets the debug build coexist with them.
            applicationIdSuffix = if (enterpriseDeviceValidation) ".enterprisevalidation" else ".debug"
            versionNameSuffix = "-debug"
            manifestPlaceholders["admobAppId"] = sampleAdMobAppId
            buildConfigField("String", "ADMOB_APP_ID", "\"$sampleAdMobAppId\"")
            buildConfigField("String", "ADMOB_REWARDED_UNIT", "\"$sampleAdMobRewardedUnit\"")
        }
        create("mapProbe") {
            initWith(getByName("debug"))
            applicationIdSuffix = ".mapprobe"
            versionNameSuffix = "-mapprobe"
            matchingFallbacks += listOf("debug")
        }
        release {
            manifestPlaceholders["admobAppId"] = releaseAdMobAppId
            buildConfigField("String", "ADMOB_APP_ID", "\"$releaseAdMobAppId\"")
            buildConfigField("String", "ADMOB_REWARDED_UNIT", "\"$releaseAdMobRewardedUnit\"")
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro",
            )
            if (hasReleaseSigningConfig()) {
                signingConfig = signingConfigs.getByName("release")
            }
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
        isCoreLibraryDesugaringEnabled = true
    }

    kotlinOptions {
        jvmTarget = "17"
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    val resolvedSdkDir = rootProject.extra["comapsSdkDirResolved"] as String
    // The production map tab always ships the accepted native engine.
    // The fallback is the versioned MAP-14 candidate; pass -PcomapsSdkDir to
    // override with a newly verified candidate.
    val engineAbis = file("$resolvedSdkDir/jni")
        .listFiles().orEmpty()
        .filter { it.isDirectory && it.resolve("liborganicmaps.so").isFile }
        .map { it.name }.toSet()
    require(engineAbis.isNotEmpty()) { "The map candidate must contain its native engine" }
    // Every advertised ABI must contain the core, including auxiliary AndroidX libs.
    defaultConfig.ndk.abiFilters += engineAbis
    sourceSets.getByName("main").assets.srcDir(layout.buildDirectory.dir("generated/projectLicenses"))
    sourceSets.getByName("debug") {
        kotlin.srcDir("src/comapsProbe/kotlin")
        kotlin.srcDir("src/ads/kotlin")
        manifest.srcFile("src/comapsProbe/AndroidManifest.xml")
    }
    sourceSets.getByName("mapProbe") {
        kotlin.srcDir("src/comapsProbe/kotlin")
        kotlin.srcDir("src/ads/kotlin")
        manifest.srcFile("src/mapProbe/AndroidManifest.xml")
    }
    sourceSets.getByName("release").kotlin.srcDir(if (releaseShipsAds) "src/ads/kotlin" else "src/noAds/kotlin")
    if (enterpriseDeviceValidation) {
        sourceSets.getByName("androidTest") {
            java.setSrcDirs(listOf("src/enterpriseDeviceTest/kotlin"))
            kotlin.setSrcDirs(listOf("src/enterpriseDeviceTest/kotlin"))
            manifest.srcFile("src/enterpriseDeviceTest/AndroidManifest.xml")
        }
    }

    androidResources {
        // The map engine reads its assets in place from the APK, so they must be stored. JSON goes by the names that the
        // engine has: the app reads its own, such as the municipality catalog, as streams, and it compresses seven times.
        noCompress += listOf("txt", "bin", "html", "png", "mwm", "ttf", "sdf", "ui", "config", "csv", "spv", "obj")
        noCompress += fileTree("$resolvedSdkDir/assets") {
            include("**/*.json")
            exclude("abastevo-map-licenses/**")
        }.map { it.name }.toSet()
    }

    // B-BR-LOCALE-01: Settings switches among all eight languages without
    // changing the system language. A per-language split would install only
    // the device language from Play, so every language stays in the base APK.
    // Guarded by scripts/android/locale_contract.py and play_bundle.py.
    bundle {
        language {
            enableSplit = false
        }
    }

    packaging {
        resources {
            excludes += setOf(
                "META-INF/LICENSE.md",
                "META-INF/LICENSE-notice.md",
            )
        }
    }
}

if (enterpriseDeviceValidation) {
    // Kotlin keeps its own default Android test root in addition to AGP's.
    // Replace both roots so legacy instrumentation is absent from this APK.
    kotlin.sourceSets.getByName("androidTest").kotlin.setSrcDirs(listOf("src/enterpriseDeviceTest/kotlin"))
}

dependencies {
    // Update notice dependency review: docs/android/update-notice.md
    implementation(libs.play.app.update)
    // Rating card dependency review: docs/android/play-rating.md
    implementation(libs.play.review)
    implementation(libs.firebase.messaging)
    implementation(libs.credentials.core)
    implementation(libs.credentials.play.services)
    implementation(project(":app:credential-google"))
    // Rewarded ads dependency review: docs/android/rewarded-ads.md. The SDK
    // ships in debug and mapProbe (Google's sample IDs) and in the Play release.
    // Where it ships, its Guava wins over CameraX's standalone ListenableFuture
    // at runtime, so the Kotlin compiler needs the same class to see CameraX's
    // and WorkManager's API, in the app and in its device tests.
    for (buildType in listOfNotNull("debug", "mapProbe", "release".takeIf { releaseShipsAds })) {
        add("${buildType}Implementation", project(":app:ads-admob"))
        addProvider("${buildType}CompileOnly", libs.guava)
    }
    androidTestCompileOnly(libs.guava)

    implementation(project(":domain"))
    implementation(project(":application"))
    implementation(project(":data"))
    implementation(project(":maps:engine"))
    coreLibraryDesugaring("com.android.tools:desugar_jdk_libs:2.1.5")

    implementation(platform(libs.compose.bom))
    implementation(libs.bundles.compose)
    implementation(libs.activity.compose)
    implementation(libs.lifecycle.runtime.compose)
    implementation(libs.lifecycle.viewmodel.compose)
    implementation(libs.navigation.compose)
    implementation(libs.hilt.navigation.compose)
    implementation(libs.compose.material.icons.extended)
    implementation(libs.compose.foundation)
    // In-app camera for live board framing; the system camera stays the fallback.
    implementation(libs.camera.core)
    implementation(libs.camera.camera2)
    implementation(libs.camera.lifecycle)
    implementation(libs.camera.view)

    debugImplementation(libs.compose.ui.tooling)
    debugImplementation(libs.compose.ui.test.manifest)

    testImplementation(libs.junit.jupiter)
    testImplementation(libs.mockk)
    testImplementation(libs.kotlinx.coroutines.test)
    testImplementation(libs.turbine)
    testImplementation(libs.okhttp)
    // Same JVM org.json artifact already used by :data tests (Android
    // framework org.json stubs throw under local JVM unit tests).
    testImplementation("org.json:json:20240303")

    androidTestImplementation(platform(libs.compose.bom))
    androidTestImplementation(libs.compose.ui.test.junit4)
    androidTestImplementation(libs.compose.material3)
    androidTestImplementation("androidx.test.ext:junit:1.2.1")
    androidTestImplementation("androidx.test:runner:1.6.2")
    androidTestImplementation("androidx.test:rules:1.6.1")
    // Reuse the existing pinned runtime HTTP client for the explicit live anonymous smoke.
    androidTestImplementation(libs.okhttp)
    androidTestImplementation(libs.kotlinx.coroutines.android)
    androidTestImplementation(libs.room.runtime)
    androidTestImplementation(libs.room.ktx)
    if (enterpriseDeviceValidation) {
        // Same pinned Apache-2.0 Hilt family, confined to isolated device tests.
        androidTestImplementation(libs.hilt.testing)
        add("kspAndroidTest", libs.hilt.compiler)
    }

    androidTestUtil("androidx.test:orchestrator:1.5.1")

    implementation(libs.hilt.android)
    ksp(libs.hilt.compiler)
    implementation(libs.hilt.work)
    ksp(libs.hilt.work.compiler)
    implementation(libs.work.runtime.ktx)
}

tasks.withType<Test> {
    useJUnitPlatform()
}

private val maxReleaseApkBytes = 80L * 1024 * 1024

tasks.register("verifyReleaseApkSize") {
    group = "verification"
    description = "Builds release APK and fails when size exceeds the 80 MiB MAP-14 budget (user-authorized; measured ~76.68 MB with both ARM ABIs)"
    dependsOn("assembleRelease")
    doLast {
        val apkDir = layout.buildDirectory.dir("outputs/apk/release").get().asFile
        val apk = apkDir.listFiles()
            ?.firstOrNull { it.isFile && it.extension == "apk" }
            ?: throw GradleException("Release APK not found in ${apkDir.absolutePath}")
        val sizeBytes = apk.length()
        val sizeMb = sizeBytes / (1024.0 * 1024.0)
        logger.lifecycle("Release APK: ${apk.name} — ${"%.2f".format(sizeMb)} MB ($sizeBytes bytes)")
        if (sizeBytes > maxReleaseApkBytes) {
            throw GradleException(
                "Release APK exceeds the 80 MiB limit: ${"%.2f".format(sizeMb)} MB",
            )
        }
    }
}

tasks.named("preBuild") { dependsOn(prepareLicenseAssets) }
