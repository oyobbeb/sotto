plugins {
    id("com.android.library") version "9.0.1"
    id("org.jetbrains.kotlin.plugin.serialization") version "2.3.20"
}

android {
    namespace = "io.github.oyobbeb.sotto"
    compileSdk = 36
    defaultConfig {
        minSdk = 26
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    // The tests on a phone read the same samples as the tests on this computer
    sourceSets.getByName("androidTest").assets.srcDir("../wire")
    // ./gradlew phoneDebugAndroidTest starts this emulator, runs the tests on it and stops it
    testOptions.managedDevices.localDevices.create("phone") {
        device = "Pixel 6"
        apiLevel = 36
        systemImageSource = "aosp"
    }
}

dependencies {
    // Built by webrtc/build.sh android. An app that uses the kit has to bring the same file
    compileOnly(files("../../vendor/android/libwebrtc.aar"))
    api("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.10.2")
    api("org.jetbrains.kotlinx:kotlinx-serialization-core:1.11.0")
    testImplementation(kotlin("test-junit"))
    testImplementation("org.jetbrains.kotlinx:kotlinx-serialization-json:1.11.0")
    androidTestImplementation(files("../../vendor/android/libwebrtc.aar"))
    androidTestImplementation(kotlin("test-junit"))
    androidTestImplementation("androidx.test:runner:1.7.0")
}
