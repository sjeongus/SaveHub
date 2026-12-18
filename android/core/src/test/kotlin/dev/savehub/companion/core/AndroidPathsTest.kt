package dev.savehub.companion.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AndroidPathsTest {
    @Test
    fun safTreeUriPrimaryStorage() {
        assertEquals(
            "/storage/emulated/0/RetroArch/saves",
            AndroidPaths.safTreeUriToPosixPath(
                "content://com.android.externalstorage.documents/tree/primary%3ARetroArch%2Fsaves",
            ),
        )
        assertEquals(
            "/storage/emulated/0/RetroArch/My Saves (USA)",
            AndroidPaths.safTreeUriToPosixPath(
                "content://com.android.externalstorage.documents/tree/primary%3ARetroArch%2FMy%20Saves%20%28USA%29",
            ),
        )
        assertEquals(
            "/storage/emulated/0",
            AndroidPaths.safTreeUriToPosixPath(
                "content://com.android.externalstorage.documents/tree/primary%3A",
            ),
        )
    }

    @Test
    fun safTreeUriExternalSdAndDocumentSuffix() {
        assertEquals(
            "/storage/1234-5678/Games/RetroArch",
            AndroidPaths.safTreeUriToPosixPath(
                "content://com.android.externalstorage.documents/tree/1234-5678%3AGames%2FRetroArch",
            ),
        )
        assertEquals(
            "/storage/emulated/0/Pokedaisy",
            AndroidPaths.safTreeUriToPosixPath(
                "content://com.android.externalstorage.documents/tree/primary%3APokedaisy/document/primary%3APokedaisy",
            ),
        )
    }

    @Test
    fun safTreeUriInvalidInputsReturnNull() {
        assertNull(AndroidPaths.safTreeUriToPosixPath(""))
        assertNull(AndroidPaths.safTreeUriToPosixPath("/storage/emulated/0/RetroArch"))
        assertNull(AndroidPaths.safTreeUriToPosixPath("content://com.android.providers.downloads.documents/tree/downloads"))
        assertNull(AndroidPaths.safTreeUriToPosixPath("content://com.android.externalstorage.documents/tree/nocolon"))
    }

    @Test
    fun emulatorCatalogMapsPackagesAndLayouts() {
        assertEquals("retroarch", AndroidPaths.EMULATOR_BY_PACKAGE["com.retroarch.aarch64"]?.layoutId)
        assertEquals("pokedaisy", AndroidPaths.EMULATOR_BY_PACKAGE["com.pokedaisy.app"]?.layoutId)
        assertEquals("RetroArch", AndroidPaths.displayNameForLayout("retroarch"))
        assertEquals("Pokedaisy", AndroidPaths.displayNameForLayout("pokedaisy"))
        assertTrue(AndroidPaths.SYNCTHING_PACKAGES.contains("com.github.catfriend1.syncthingandroid"))
    }
}
