package dev.savehub.companion.core

import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class DirectRootsTest {
    private val saves = DirectRoot(id = "retroarch/saves", label = "RetroArch saves", app = "retroarch", subPath = "saves")
    private val states = DirectRoot(id = "retroarch/states", label = "RetroArch save states", app = "retroarch", subPath = "states")
    private val retroarch = DirectRoot(id = "retroarch", label = "RetroArch", app = "retroarch", parts = listOf(saves, states))
    private val roots = listOf(retroarch)

    @Test
    fun aWholeFolderLinkedBeforeKeepsWorking() {
        val granted = mapOf("retroarch" to "content://ra")
        assertEquals(roots, DirectRoots.active(roots, granted))
        assertEquals(roots, DirectRoots.linked(roots, granted))
        assertTrue(DirectRoots.covers(roots, "states/mGBA/Emerald.state"))
    }

    @Test
    fun separateFoldersReplaceTheWholeOne() {
        val whole = mapOf("retroarch" to "content://ra")
        assertEquals(listOf("retroarch"), DirectRoots.replacedBy(roots, "retroarch/saves", whole))

        val split = mapOf("retroarch/saves" to "content://saves")
        assertTrue(DirectRoots.isSplit(retroarch, split))
        assertEquals(listOf(saves, states), DirectRoots.active(roots, split))
        assertEquals(listOf(saves), DirectRoots.linked(roots, split))
        assertEquals(listOf("retroarch/saves"), DirectRoots.replacedBy(roots, "retroarch", split))

        // Until the states folder is linked, states have nowhere to go.
        assertTrue(DirectRoots.covers(listOf(saves), "saves/mGBA/Emerald.srm"))
        assertFalse(DirectRoots.covers(listOf(saves), "states/mGBA/Emerald.state"))
        assertFalse(DirectRoots.covers(listOf(saves), "saves2/Emerald.srm"))
        // Everything inside a linked saves folder counts, not just its saves/ folder.
        assertFalse(DirectSyncPaths.isAppRootScopedToSaveDirs(saves))
    }

    @Test
    fun plansWithAndWithoutPartsDecode() {
        val json = Json { ignoreUnknownKeys = true }
        val old = """{"id":"retroarch","label":"RetroArch","sub_path":""}"""
        assertTrue(json.decodeFromString<DirectRoot>(old).parts.isEmpty())
        val new = """{"id":"retroarch","label":"RetroArch","sub_path":"","parts":[{"id":"retroarch/saves","label":"RetroArch saves","sub_path":"saves","suggested_path":"/storage/emulated/0/RetroArch/saves"}]}"""
        assertEquals("/storage/emulated/0/RetroArch/saves", json.decodeFromString<DirectRoot>(new).parts.single().suggestedPath)
    }
}
