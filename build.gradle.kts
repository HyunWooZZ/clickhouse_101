// Settings shared by the studio library and every level program.
subprojects {
    repositories {
        // Google's mirror of Maven Central first: Maven Central answers HTTP
        // 429 when every CI level job downloads dependencies at once.
        maven("https://maven-central.storage-download.googleapis.com/maven2/")
        mavenCentral()
    }

    pluginManager.withPlugin("java") {
        tasks.withType<JavaCompile>().configureEach {
            options.release = 25
            options.encoding = "UTF-8"
        }
    }

    pluginManager.withPlugin("application") {
        extensions.configure<JavaApplication> {
            applicationDefaultJvmArgs = listOf("-Xmx128m", "-XX:+UseSerialGC")
        }
    }
}
