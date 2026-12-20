plugins {
    id("com.android.application")
}

android {
    namespace = "com.dlfarl2.dvrviewer"
    compileSdk = 35

    defaultConfig {
        applicationId = "com.dlfarl2.dvrviewer"
        minSdk = 29 // Android 10: saving to Downloads without storage permissions
        targetSdk = 35
        versionCode = (System.getenv("DVR_VERSION_CODE") ?: "1").toInt()
        versionName = (System.getenv("DVR_VERSION") ?: "dev")
    }

    signingConfigs {
        // A fixed development key so each new build installs over the previous one.
        // It only identifies these test builds; it isn't a secret.
        create("dev") {
            storeFile = file("dev.keystore")
            storePassword = "dvrviewer"
            keyAlias = "dvrviewer"
            keyPassword = "dvrviewer"
        }
        // Public releases: the release key, given by the release build (never in the repository).
        System.getenv("DVR_KEYSTORE")?.let { ks ->
            create("release") {
                storeFile = file(ks)
                storeType = "pkcs12"
                storePassword = System.getenv("DVR_KEYSTORE_PASS")
                keyAlias = "dvrviewer"
                keyPassword = System.getenv("DVR_KEYSTORE_PASS")
            }
        }
    }

    buildTypes {
        getByName("debug") {
            signingConfig = signingConfigs.getByName("dev")
        }
        getByName("release") {
            signingConfig = signingConfigs.findByName("release") ?: signingConfigs.getByName("dev")
            isMinifyEnabled = false
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

dependencies {
    // Built from ../../mobile by `gomobile bind` (see .github/workflows/android.yml).
    implementation(files("libs/mobile.aar"))
}
