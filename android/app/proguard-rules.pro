# Keep Kotlin serialization and SaveHub companion models intact if R8 is enabled later.
-keepattributes *Annotation*, InnerClasses
-dontnote kotlinx.serialization.**
-keepclassmembers class kotlinx.serialization.json.** { *; }
-keep,includedescriptorclasses class dev.savehub.companion.core.**$$serializer { *; }
-keepclassmembers class dev.savehub.companion.core.** { *** Companion; }
