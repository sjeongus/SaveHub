package dev.savehub.companion.core

import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import java.io.File

class SyncthingDockerIntegrationTest {
    @Test
    fun migratesSharedFolderAgainstLiveSyncthingContainerWithoutTouchingFiles() = runTest {
        val url = System.getenv("SYNCTHING_TEST_URL").orEmpty()
        val apiKey = System.getenv("SYNCTHING_TEST_API_KEY").orEmpty()
        assumeTrue("SYNCTHING_TEST_URL and SYNCTHING_TEST_API_KEY not set", url.isNotBlank() && apiKey.isNotBlank())

        val st = LocalSyncthingClient(hostOrUrl = url, apiKey = apiKey, protocol = SyncthingProtocol.AUTO)
        assertTrue("Syncthing /rest/system/ping should respond pong", st.ping())

        val saveHostPath = System.getenv("SYNCTHING_TEST_HOST_SAVE_FILE").orEmpty()
        val containerFolderPath = System.getenv("SYNCTHING_TEST_FOLDER_PATH").orEmpty().ifBlank { "/var/syncthing/Sync/RetroArch/saves" }
        val hubPeerId = "Z7HPCFI-2TFLRDM-KCNAS5B-ER52XHT-B72BRSH-2EX4K4T-PPG7QBB-G6QGVQP"

        val initial = st.snapshot()
        assertTrue("Expected myID from live Syncthing", initial.myId.isNotBlank())

        // Seed an old shared folder in live Syncthing so we can verify full split migration.
        st.ensureDevice(hubPeerId, "OldPeer")
        st.upsertFolder(
            folderId = "old-shared-saves",
            label = "Old Shared Saves",
            path = containerFolderPath,
            hubDeviceId = hubPeerId,
            myDeviceId = initial.myId,
        )

        val seeded = st.snapshot()
        assertTrue(seeded.folders.any { it.id == "old-shared-saves" })

        val newHubId = "SMMYFR3-VPT7CZZ-5EOAHZY-6KMIB4W-2OSK7TL-NBG6NCS-FYKRFH6-CAPGCQQ"
        val plan = HubPlan(
            deviceId = "thor",
            deviceName = "AYN Thor",
            hubSyncthingId = newHubId,
            hubName = "SaveHub Hub",
            folders = listOf(
                PlanFolder(
                    folderId = "savehub-thor-saves",
                    label = "SaveHub Thor Saves",
                    replacesFolderId = "old-shared-saves",
                    suggestedPath = "/storage/emulated/0/RetroArch/saves",
                ),
            ),
            removeFolders = listOf(
                PlanRemove(
                    folderId = "old-shared-saves",
                    label = "Old Shared Saves",
                    reason = "replaced by this device's own SaveHub folder",
                ),
            ),
        )

        val diff = PlanReconciler.reconcile(plan, seeded)
        assertTrue(diff.addHubDevice)
        assertEquals(1, diff.removals.size)
        assertEquals(containerFolderPath, diff.folderActions.first().resolvedPath)

        val outcome = PlanApplier.apply(diff, plan, st)
        assertTrue("Apply failed: ${outcome.logs}", outcome.succeeded)

        val after = st.snapshot()
        assertTrue(after.devices.any { it.deviceID == newHubId })
        assertFalse(after.folders.any { it.id == "old-shared-saves" })
        val migrated = after.folders.first { it.id == "savehub-thor-saves" }
        assertEquals(containerFolderPath, migrated.path)
        assertTrue(migrated.devices.any { it.deviceID == newHubId })

        if (saveHostPath.isNotBlank()) {
            val f = File(saveHostPath)
            assertTrue("Save file on disk must remain untouched", f.exists())
            assertEquals("emerald-save-bytes", f.readText())
        }

        val secondDiff = PlanReconciler.reconcile(plan, after)
        assertFalse("Second reconcile must be idempotent", secondDiff.hasActionableChanges)
        assertTrue(secondDiff.isFullySynced)
    }
}
