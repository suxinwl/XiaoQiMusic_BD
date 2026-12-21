import groovy.json.JsonSlurper
import java.io.File
import java.io.FileInputStream
import java.util.Properties

plugins {
    id("com.android.application")
    id("dev.flutter.flutter-gradle-plugin")
}

val keystoreProperties = Properties()
val keystorePropertiesFile = rootProject.file("key.properties")
if (keystorePropertiesFile.exists()) {
    FileInputStream(keystorePropertiesFile).use { keystoreProperties.load(it) }
}

val signingDir = System.getenv("SUXIN_ENV_DIR")?.takeIf { it.isNotBlank() }
    ?: if (File.separatorChar == '/') "${System.getProperty("user.home")}/.ENV" else "E:/.ENV"
val signingJson = File(signingDir, "xiaoqi-music-local-signing.json")
val localSigning = if (
    signingJson.isFile &&
    !keystorePropertiesFile.exists() &&
    System.getenv("ANDROID_LOCAL_KEYSTORE_PATH").isNullOrBlank() &&
    System.getenv("ANDROID_KEYSTORE_PATH").isNullOrBlank()
) {
    JsonSlurper().parse(signingJson, "UTF-8") as Map<*, *>
} else {
    emptyMap<String, String>()
}

fun localSigningValue(field: String): String? =
    (localSigning[field] as? String)?.takeIf { it.isNotBlank() }

fun signingValue(localEnv: String, fallbackEnv: String, propertyName: String): String? =
    System.getenv(localEnv)?.takeIf { it.isNotBlank() }
        ?: System.getenv(fallbackEnv)?.takeIf { it.isNotBlank() }
        ?: keystoreProperties.getProperty(propertyName)?.takeIf { it.isNotBlank() }

val releaseStoreFilePath = signingValue("ANDROID_LOCAL_KEYSTORE_PATH", "ANDROID_KEYSTORE_PATH", "storeFile")
    ?: localSigningValue("keystore_path")?.let {
        val candidate = File(it)
        if (candidate.isAbsolute) candidate.path else signingJson.parentFile.resolve(it).path
    }
val releaseStorePassword = signingValue("ANDROID_LOCAL_KEYSTORE_PASSWORD", "ANDROID_KEYSTORE_PASSWORD", "storePassword")
    ?: localSigningValue("store_password")
val releaseKeyAlias = signingValue("ANDROID_LOCAL_KEY_ALIAS", "ANDROID_KEY_ALIAS", "keyAlias")
    ?: localSigningValue("key_alias")
val releaseKeyPassword = signingValue("ANDROID_LOCAL_KEY_PASSWORD", "ANDROID_KEY_PASSWORD", "keyPassword")
    ?: localSigningValue("key_password")
val releaseSigningConfigured = listOf(
    releaseStoreFilePath,
    releaseStorePassword,
    releaseKeyAlias,
    releaseKeyPassword,
).all { !it.isNullOrBlank() }

// Strictly enforce release signing; never fall back to debug signing for release builds.
if (!releaseSigningConfigured) {
    tasks.matching { it.name.startsWith("pre") && it.name.endsWith("ReleaseBuild") }.configureEach {
        doFirst {
            throw GradleException(
                "Android release signing is missing. Configure SUXIN_ENV_DIR/xiaoqi-music-local-signing.json or ANDROID_LOCAL_KEYSTORE_* environment variables.",
            )
        }
    }
}

android {
    namespace = "com.yskj0864.oo_music"
    compileSdk = flutter.compileSdkVersion
    ndkVersion = flutter.ndkVersion

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    defaultConfig {
        applicationId = "com.xiaoqi.music"
        minSdk = maxOf(flutter.minSdkVersion, 24)
        targetSdk = flutter.targetSdkVersion
        versionCode = flutter.versionCode
        versionName = flutter.versionName
        resValue("string", "app_name", "小柒音乐·本地版")
        ndk {
            abiFilters += listOf("arm64-v8a", "armeabi-v7a", "x86_64")
        }
    }

    buildFeatures {
        resValues = true
    }

    packaging {
        jniLibs {
            useLegacyPackaging = false
        }
    }

    signingConfigs {
        if (releaseSigningConfigured) {
            create("release") {
                storeFile = file(releaseStoreFilePath!!)
                storePassword = releaseStorePassword
                keyAlias = releaseKeyAlias
                keyPassword = releaseKeyPassword
            }
        }
    }

    buildTypes {
        release {
            if (releaseSigningConfigured) {
                signingConfig = signingConfigs.getByName("release")
            }
        }
    }
}

kotlin {
    compilerOptions {
        jvmTarget = org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17
    }
}

dependencies {
    implementation("androidx.core:core-ktx:1.15.0")
}

flutter {
    source = "../.."
}
