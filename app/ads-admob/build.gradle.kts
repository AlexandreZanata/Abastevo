// Compile the Google Mobile Ads and UMP SDKs behind a Java boundary, like
// :app:credential-google. The ads AAR carries Kotlin module metadata 2.4,
// newer than the app's pinned Kotlin compiler can read; as `implementation`
// dependencies of this Java-only module they never reach the app's Kotlin
// compile classpath. Review: docs/android/rewarded-ads.md
plugins {
    alias(libs.plugins.android.library)
}

android {
    namespace = "com.anpfuel.app.ads.admob"
    compileSdk = libs.versions.compileSdk.get().toInt()

    defaultConfig {
        minSdk = libs.versions.minSdk.get().toInt()
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

dependencies {
    implementation(libs.play.services.ads)
    implementation(libs.user.messaging.platform)
}
