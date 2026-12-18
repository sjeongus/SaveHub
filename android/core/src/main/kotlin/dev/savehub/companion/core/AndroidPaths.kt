package dev.savehub.companion.core

import java.net.URI
import java.net.URLDecoder
import java.nio.charset.StandardCharsets

data class KnownEmulator(
    val packageName: String,
    val layoutId: String,
    val displayName: String,
    val defaultPath: String,
)

object AndroidPaths {
    val SYNCTHING_PACKAGES: List<String> = listOf(
        "com.github.catfriend1.syncthingandroid",
        "com.github.catfriend1.syncthingandroid.debug",
        "com.nutomic.syncthingandroid",
    )

    val KNOWN_EMULATORS: List<KnownEmulator> = listOf(
        KnownEmulator("com.retroarch.aarch64", "retroarch", "RetroArch (64-bit)", "/storage/emulated/0/RetroArch"),
        KnownEmulator("com.retroarch", "retroarch", "RetroArch", "/storage/emulated/0/RetroArch"),
        KnownEmulator("com.retroarch.ra32", "retroarch", "RetroArch (32-bit)", "/storage/emulated/0/RetroArch"),
        KnownEmulator("com.pokedaisy.app", "pokedaisy", "Pokedaisy", "/storage/emulated/0/Pokedaisy"),
        KnownEmulator("com.github.stenzek.duckstation", "duckstation", "DuckStation", "/storage/emulated/0/DuckStation"),
        KnownEmulator("org.ppsspp.ppsspp", "ppsspp", "PPSSPP", "/storage/emulated/0/PSP"),
        KnownEmulator("org.ppsspp.ppssppgold", "ppsspp", "PPSSPP Gold", "/storage/emulated/0/PSP"),
        KnownEmulator("org.dolphinemu.dolphinemu", "dolphin", "Dolphin", "/storage/emulated/0/Dolphin Emulator"),
        KnownEmulator("me.magnum.melonds", "melonds", "melonDS", "/storage/emulated/0/melonDS"),
        KnownEmulator("org.azahar_emu.azahar", "azahar", "Azahar", "/storage/emulated/0/Azahar"),
        KnownEmulator("io.github.lime3ds.android", "lime3ds", "Lime3DS", "/storage/emulated/0/Lime3DS"),
    )

    val EMULATOR_BY_PACKAGE: Map<String, KnownEmulator> =
        KNOWN_EMULATORS.associateBy { it.packageName }

    fun displayNameForLayout(layoutId: String): String = when (layoutId.lowercase()) {
        "retroarch" -> "RetroArch"
        "retroarch-flat" -> "RetroArch (unsorted)"
        "pokedaisy" -> "Pokedaisy"
        "onion" -> "OnionOS"
        "muos" -> "muOS"
        else -> KNOWN_EMULATORS.firstOrNull { it.layoutId == layoutId }?.displayName
            ?: layoutId.replaceFirstChar { it.uppercase() }
    }

    /**
     * Converts an Android SAF tree URI returned by OpenDocumentTree into a POSIX filesystem path
     * that Syncthing-Fork can use directly.
     *
     * Examples:
     * - content://com.android.externalstorage.documents/tree/primary%3ARetroArch%2Fsaves
     *   -> /storage/emulated/0/RetroArch/saves
     * - content://com.android.externalstorage.documents/tree/1234-5678%3AGames%2FRetroArch
     *   -> /storage/1234-5678/Games/RetroArch
     */
    fun safTreeUriToPosixPath(uriString: String): String? {
        val raw = uriString.trim()
        if (raw.isEmpty()) return null
        val uri = runCatching { URI.create(raw) }.getOrNull() ?: return null
        if (!uri.scheme.equals("content", ignoreCase = true)) return null
        if (!uri.authority.equals("com.android.externalstorage.documents", ignoreCase = true)) return null

        val rawPath = uri.rawPath ?: return null
        val treePrefix = "/tree/"
        val idx = rawPath.indexOf(treePrefix)
        if (idx < 0) return null

        val encodedTreeId = rawPath.substring(idx + treePrefix.length)
            .substringBefore("/document/")
        if (encodedTreeId.isEmpty()) return null

        val decoded = URLDecoder.decode(encodedTreeId, StandardCharsets.UTF_8.name())
        val colon = decoded.indexOf(':')
        if (colon < 0) return null

        val volume = decoded.substring(0, colon)
        val rel = decoded.substring(colon + 1)
            .trim('/')
        if (volume.isEmpty()) return null

        val base = if (volume.equals("primary", ignoreCase = true)) {
            "/storage/emulated/0"
        } else {
            "/storage/$volume"
        }
        return if (rel.isEmpty()) base else "$base/$rel"
    }
}
