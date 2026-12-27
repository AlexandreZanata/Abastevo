plugins {
    alias(libs.plugins.android.library)
    alias(libs.plugins.kotlin.android)
    alias(libs.plugins.hilt)
    alias(libs.plugins.ksp)
}

android {
    namespace = "com.anpfuel.data"
    compileSdk = libs.versions.compileSdk.get().toInt()

    defaultConfig {
        buildConfigField("boolean", "STATION_FEEDBACK_OFFLINE_ENABLED", providers.gradleProperty("stationFeedbackOfflineEnabled").orElse("false").get().toBooleanStrict().toString())
        buildConfigField("boolean", "ENTERPRISE_NOTICE_COUNT_ENABLED", providers.gradleProperty("enterpriseNoticeCountEnabled").orElse("false").get().toBooleanStrict().toString())
        buildConfigField("boolean", "ENTERPRISE_RETURNS_ENABLED", providers.gradleProperty("enterpriseReturnsEnabled").orElse("false").get().toBooleanStrict().toString())
        buildConfigField("boolean", "QUALITY_CACHE_ENABLED", providers.gradleProperty("qualityCacheEnabled").orElse("true").get().toBooleanStrict().toString())
        buildConfigField("boolean", "QUALITY_OUTBOX_ENABLED", providers.gradleProperty("qualityOutboxEnabled").orElse("true").get().toBooleanStrict().toString())
        // EMP-OFFL-005 capability flag (EDR-267): attachment capture and upload stay off until real receipts are
        // legally approved (OQ-04); enterprise validation builds turn it on for synthetic JPEGs only.
        buildConfigField("boolean", "ENTERPRISE_ATTACHMENT_UPLOAD_ENABLED", providers.gradleProperty("enterpriseAttachmentUploadEnabled")
            .orElse(providers.gradleProperty("enterpriseDeviceValidation")).orElse("false").get().toBooleanStrict().toString())
        // Debug-only loopback proof origin switch. Release builds and
        // default debug builds keep the explicit staging origin.
        buildConfigField("boolean", "MAP_API_LOCAL_PROOF", providers.gradleProperty("mapApiLocalProof").orElse("false").get().toBooleanStrict().toString())
        buildConfigField("boolean", "API_LOCAL_TLS_PROOF", providers.gradleProperty("apiLocalTlsProof").orElse("false").get().toBooleanStrict().toString())
        // Map distribution origin/keys are build-time operational config;
        // empty means "not configured" (UI shows the pending state, never a
        // fake download). Keys are public verification keys only. The region
        // is an optional default: the app resolves the opened city's region
        // at runtime.
        buildConfigField("String", "MAP_DIST_BASE_URL", "\"${providers.gradleProperty("mapDistBaseUrl").orElse("").get()}\"")
        buildConfigField("boolean", "MAP_STATIC_OVERLAY_ENABLED", providers.gradleProperty("mapStaticOverlayEnabled").orElse("false").get().toBooleanStrict().toString())
        buildConfigField("String", "MAP_DIST_REGION", "\"${providers.gradleProperty("mapDistRegion").orElse("").get()}\"")
        buildConfigField("String", "MAP_DIST_KEYS", "\"${providers.gradleProperty("mapDistKeys").orElse("").get()}\"")
        minSdk = libs.versions.minSdk.get().toInt()
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
        testInstrumentationRunnerArguments["clearPackageData"] = "true"
        externalNativeBuild {
            cmake {
                cppFlags += listOf("-std=c99")
                // Keep 16 KB page alignment consistent with the MAP-14 engine gate.
                arguments += listOf("-DANDROID_SUPPORT_FLEXIBLE_PAGE_SIZES=ON")
            }
        }
    }

    externalNativeBuild {
        cmake {
            path = file("src/main/jni/CMakeLists.txt")
            version = "3.22.1"
        }
    }

    testOptions {
        execution = "ANDROIDX_TEST_ORCHESTRATOR"
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    kotlinOptions {
        jvmTarget = "17"
    }

    // BuildConfig.DEBUG feeds the location release guard (P16-T02):
    // debug injection exists only in debuggable builds.
    buildFeatures {
        buildConfig = true
    }

    sourceSets {
        getByName("main").assets.srcDir("$rootDir/backend/internal/platform/legalterms/text")
        getByName("androidTest") {
            assets.srcDir("$projectDir/schemas")
            assets.srcDir("$projectDir/samples")
            assets.srcDir("src/main/assets")
        }
        getByName("test") {
            assets.srcDir("src/main/assets")
            resources.srcDir("$projectDir/fixtures")
            resources.srcDir("$rootDir/contracts/testdata/driver-suite/http")
            resources.srcDir("$rootDir/backend/internal/platform/legalterms/text")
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

ksp {
    arg("room.schemaLocation", "$projectDir/schemas")
}

dependencies {
    implementation(project(":domain"))
    implementation(project(":application"))

    implementation(libs.room.runtime)
    implementation(libs.room.ktx)
    ksp(libs.room.compiler)

    implementation(libs.kotlinx.coroutines.android)

    implementation(libs.okhttp)
    implementation(libs.jsoup)

    // P37-PC02 dependency/license review: docs/android/ocr-image.md
    implementation("com.google.android.gms:play-services-mlkit-text-recognition:19.0.1")
    implementation("com.google.android.gms:play-services-base:18.11.0")
    implementation("androidx.exifinterface:exifinterface:1.3.7")

    // Store billing dependency review: docs/android/premium-area.md
    implementation(libs.play.billing)

    implementation(libs.hilt.android)
    ksp(libs.hilt.compiler)

    implementation(libs.datastore.preferences)

    implementation(libs.work.runtime.ktx)
    implementation(libs.hilt.work)
    ksp(libs.hilt.work.compiler)

    testImplementation(libs.junit.jupiter)
    testImplementation(libs.mockk)
    testImplementation(libs.kotlinx.coroutines.test)
    testImplementation("org.json:json:20240303")
    testImplementation(libs.kxml2)
    testImplementation(libs.poi.ooxml)
    testImplementation("com.squareup.okhttp3:mockwebserver:${libs.versions.okhttp.get()}")

    androidTestImplementation("androidx.test:core:1.6.1")
    androidTestImplementation(libs.room.testing)
    androidTestImplementation("androidx.test:runner:1.6.2")
    androidTestImplementation("androidx.test.ext:junit:1.2.1")
    androidTestImplementation("androidx.work:work-testing:${libs.versions.work.get()}")
    androidTestImplementation("com.squareup.okhttp3:mockwebserver:${libs.versions.okhttp.get()}")
    androidTestImplementation(libs.mockk)
    androidTestImplementation("io.mockk:mockk-android:${libs.versions.mockk.get()}")
    androidTestImplementation(libs.kotlinx.coroutines.test)
    androidTestImplementation(project(":application"))
    androidTestUtil("androidx.test:orchestrator:1.5.1")
}

tasks.withType<Test> {
    useJUnitPlatform()
    // RealServerAnswersTest reads what the backend recorded from its real process.
    inputs.dir(rootProject.file("backend/cmd/api/testdata")).withPropertyName("recordedAnswers")
        .withPathSensitivity(PathSensitivity.RELATIVE)
    // HelpdeskContractTest reads the shapes and examples of the contract.
    inputs.file(rootProject.file("contracts/openapi/v1.yaml")).withPropertyName("httpContract")
        .withPathSensitivity(PathSensitivity.RELATIVE)
}

afterEvaluate {
    tasks.register<Test>("parserMemoryTest") {
        description = "Runs parser memory POC with a 64MB heap"
        group = "verification"

        val unitTest = tasks.named<Test>("testDebugUnitTest").get()
        testClassesDirs = unitTest.testClassesDirs
        classpath = unitTest.classpath

        useJUnitPlatform {
            includeTags("parser-memory")
        }

        maxHeapSize = "64m"
        jvmArgs("-XX:+HeapDumpOnOutOfMemoryError")
    }
}

// Each synthetic Go harness owns a fresh TLS/database fixture. Never reuse a skipped/cached run.
tasks.withType<Test> {
    inputs.property("consentInteropFixture", System.getenv("ANPFUEL_ANDROID_CONSENT_FIXTURE").orEmpty())
}
