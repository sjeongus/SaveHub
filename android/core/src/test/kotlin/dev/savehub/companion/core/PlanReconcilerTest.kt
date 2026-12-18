package dev.savehub.companion.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PlanReconcilerTest {
    private val myId = "MYDEV11-AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG"
    private val hubId = "HUB1111-AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG"

    private fun baseSnapshot(
        folders: List<SyncthingFolder> = emptyList(),
        devices: List<SyncthingDevice> = emptyList(),
    ) = LocalSyncthingSnapshot(
        myId = myId,
        version = "v1.28.0",
        folders = folders,
        devices = devices,
        connections = emptyMap(),
        folderStatuses = emptyMap(),
    )

    @Test
    fun freshAddUsesSuggestedPathAndAddsHubPeer() {
        val plan = HubPlan(
            deviceId = "thor",
            deviceName = "AYN Thor",
            hubSyncthingId = hubId,
            hubName = "SaveHub",
            folders = listOf(
                PlanFolder(
                    folderId = "savehub-thor-saves",
                    label = "SaveHub Thor Saves",
                    app = "retroarch",
                    role = "saves",
                    suggestedPath = "/storage/emulated/0/RetroArch/saves",
                ),
            ),
        )
        val diff = PlanReconciler.reconcile(plan, baseSnapshot())

        assertTrue(diff.addHubDevice)
        assertTrue(diff.removals.isEmpty())
        assertEquals(1, diff.folderActions.size)
        val action = diff.folderActions.first()
        assertEquals(FolderActionKind.ADD_FOLDER, action.kind)
        assertEquals(PathSource.SUGGESTED, action.pathSource)
        assertEquals("/storage/emulated/0/RetroArch/saves", action.resolvedPath)
        assertEquals(2, diff.pendingChangeCount)
        assertTrue(diff.hasActionableChanges)
    }

    @Test
    fun migrationInheritsCustomPathFromReplacedSharedFolder() {
        val plan = HubPlan(
            deviceId = "thor",
            deviceName = "AYN Thor",
            hubSyncthingId = hubId,
            folders = listOf(
                PlanFolder(
                    folderId = "savehub-thor-saves",
                    label = "SaveHub Thor Saves",
                    app = "retroarch",
                    role = "saves",
                    suggestedPath = "/storage/emulated/0/RetroArch/saves",
                    replacesFolderId = "old-shared-saves",
                ),
            ),
            removeFolders = listOf(
                PlanRemove(
                    folderId = "old-shared-saves",
                    label = "Old Shared Saves",
                    reason = "replaced",
                ),
            ),
        )
        val snap = baseSnapshot(
            folders = listOf(
                SyncthingFolder(
                    id = "old-shared-saves",
                    label = "Old Shared Saves",
                    path = "/storage/1234-5678/Emulation/RetroArch/saves",
                    devices = listOf(SyncthingFolderDevice(myId), SyncthingFolderDevice(hubId)),
                ),
            ),
            devices = listOf(SyncthingDevice(deviceID = hubId, name = "SaveHub")),
        )

        val diff = PlanReconciler.reconcile(plan, snap)

        assertFalse(diff.addHubDevice)
        assertEquals(1, diff.removals.size)
        assertEquals("/storage/1234-5678/Emulation/RetroArch/saves", diff.removals.first().currentLocalPath)
        val action = diff.folderActions.first()
        assertEquals(FolderActionKind.MIGRATE_FROM_SHARED, action.kind)
        assertEquals(PathSource.INHERITED_FROM_SHARED, action.pathSource)
        assertEquals("/storage/1234-5678/Emulation/RetroArch/saves", action.resolvedPath)
    }

    @Test
    fun customOverrideBeatsInheritedAndSuggestedPaths() {
        val plan = HubPlan(
            deviceId = "thor",
            deviceName = "AYN Thor",
            hubSyncthingId = hubId,
            folders = listOf(
                PlanFolder(
                    folderId = "savehub-thor-daisy",
                    label = "Pokedaisy",
                    suggestedPath = "/storage/emulated/0/Pokedaisy",
                    replacesFolderId = "old-daisy",
                ),
            ),
        )
        val snap = baseSnapshot(
            folders = listOf(SyncthingFolder(id = "old-daisy", path = "/storage/emulated/0/OldDaisy")),
        )
        val diff = PlanReconciler.reconcile(
            plan,
            snap,
            pathOverrides = mapOf("savehub-thor-daisy" to "/storage/emulated/0/Games/Pokedaisy"),
        )
        val action = diff.folderActions.first()
        assertEquals(PathSource.CUSTOM, action.pathSource)
        assertEquals("/storage/emulated/0/Games/Pokedaisy", action.resolvedPath)
    }

    @Test
    fun detectsAlreadySyncedAndNeedsUpdateStates() {
        val plan = HubPlan(
            deviceId = "thor",
            deviceName = "AYN Thor",
            hubSyncthingId = hubId,
            folders = listOf(
                PlanFolder(folderId = "f-ok", label = "OK", suggestedPath = "/storage/emulated/0/RetroArch/saves"),
                PlanFolder(folderId = "f-paused", label = "Paused", suggestedPath = "/storage/emulated/0/RetroArch/states"),
                PlanFolder(folderId = "f-missing-hub", label = "No Hub", suggestedPath = "/storage/emulated/0/Pokedaisy"),
                PlanFolder(folderId = "f-no-path", label = "Unknown App", suggestedPath = ""),
            ),
        )
        val snap = baseSnapshot(
            devices = listOf(SyncthingDevice(hubId, "SaveHub")),
            folders = listOf(
                SyncthingFolder(
                    id = "f-ok",
                    path = "/storage/emulated/0/RetroArch/saves/",
                    type = "sendreceive",
                    paused = false,
                    devices = listOf(SyncthingFolderDevice(myId), SyncthingFolderDevice(hubId)),
                ),
                SyncthingFolder(
                    id = "f-paused",
                    path = "/storage/emulated/0/RetroArch/states",
                    type = "sendreceive",
                    paused = true,
                    devices = listOf(SyncthingFolderDevice(myId), SyncthingFolderDevice(hubId)),
                ),
                SyncthingFolder(
                    id = "f-missing-hub",
                    path = "/storage/emulated/0/Pokedaisy",
                    type = "receiveonly",
                    paused = false,
                    devices = listOf(SyncthingFolderDevice(myId)),
                ),
            ),
        )

        val diff = PlanReconciler.reconcile(plan, snap)
        val byId = diff.folderActions.associateBy { it.folder.folderId }

        assertEquals(FolderActionKind.ALREADY_SYNCED, byId["f-ok"]?.kind)
        assertEquals(FolderActionKind.UPDATE_FOLDER, byId["f-paused"]?.kind)
        assertEquals(FolderActionKind.UPDATE_FOLDER, byId["f-missing-hub"]?.kind)
        assertEquals(FolderActionKind.NEEDS_PATH, byId["f-no-path"]?.kind)
        assertEquals(listOf("f-no-path"), diff.missingPathFolderIds)
        assertFalse(diff.isFullySynced)
    }
}
