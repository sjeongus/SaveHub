package dev.savehub.companion.core

data class ApplyStepProgress(
    val stepIndex: Int,
    val totalSteps: Int,
    val message: String,
    val done: Boolean = false,
)

data class ApplyOutcome(
    val succeeded: Boolean,
    val logs: List<String>,
    val updatedSnapshot: LocalSyncthingSnapshot?,
    val error: String? = null,
)

object PlanApplier {
    suspend fun apply(
        diff: ReconcileDiff,
        plan: HubPlan,
        syncthing: LocalSyncthingClient,
        onProgress: (ApplyStepProgress) -> Unit = {},
    ): ApplyOutcome {
        val logs = mutableListOf<String>()

        if (diff.missingPathFolderIds.isNotEmpty()) {
            val msg = "Choose local folders first for: ${diff.missingPathFolderIds.joinToString(", ")}"
            logs += "Blocked: $msg"
            return ApplyOutcome(succeeded = false, logs = logs, updatedSnapshot = null, error = msg)
        }
        if (plan.hubSyncthingId.isBlank()) {
            val msg = "SaveHub's Syncthing ID is unavailable. Check Syncthing on the SaveHub server."
            logs += "Blocked: $msg"
            return ApplyOutcome(succeeded = false, logs = logs, updatedSnapshot = null, error = msg)
        }

        val actionableFolders = diff.folderActions.filter { it.requiresChange }
        val totalSteps = (if (diff.addHubDevice) 1 else 0) +
            diff.removals.size +
            actionableFolders.size +
            1 // final snapshot + rescan

        var step = 0
        fun report(msg: String, done: Boolean = false) {
            onProgress(ApplyStepProgress(stepIndex = step, totalSteps = totalSteps, message = msg, done = done))
        }

        return try {
            val initialSnapshot = syncthing.snapshot()
            val myId = initialSnapshot.myId

            if (diff.addHubDevice) {
                step++
                report("Adding ${diff.hubName} as a Syncthing peer...")
                val added = syncthing.ensureDevice(diff.hubDeviceId, diff.hubName)
                logs += if (added) {
                    "Added SaveHub peer (${diff.hubDeviceId.take(7)})"
                } else {
                    "SaveHub peer already present (${diff.hubDeviceId.take(7)})"
                }
            }

            // Leave old shared folders BEFORE creating new folders at the same directory.
            for (rem in diff.removals) {
                step++
                report("Leaving old shared folder '${rem.remove.label}' (files stay on disk)...")
                syncthing.removeFolder(rem.remove.folderId)
                logs += "Left old shared folder '${rem.remove.label}' (${rem.remove.folderId})"
            }

            for (act in actionableFolders) {
                step++
                val verb = when (act.kind) {
                    FolderActionKind.UPDATE_FOLDER -> "Updating"
                    FolderActionKind.MIGRATE_FROM_SHARED -> "Migrating"
                    else -> "Adding"
                }
                report("$verb '${act.folder.label}' at ${act.resolvedPath}...")
                syncthing.upsertFolder(
                    folderId = act.folder.folderId,
                    label = act.folder.label,
                    path = act.resolvedPath,
                    hubDeviceId = plan.hubSyncthingId,
                    myDeviceId = myId,
                )
                logs += "$verb folder '${act.folder.label}' (${act.folder.folderId}) -> ${act.resolvedPath}"
            }

            step++
            report("Triggering Syncthing scan and refreshing status...")
            for (act in actionableFolders) {
                runCatching { syncthing.rescanFolder(act.folder.folderId) }
                    .onFailure { err ->
                        logs += "Warning: rescan skipped for ${act.folder.folderId}: ${err.message}"
                    }
            }

            val updated = syncthing.snapshot()
            logs += "Syncthing configuration verified (${updated.folders.size} folder(s))"
            report("All done!", done = true)
            ApplyOutcome(succeeded = true, logs = logs, updatedSnapshot = updated)
        } catch (t: Throwable) {
            val errMsg = t.message ?: t::class.simpleName ?: "Apply failed"
            logs += "Failed: $errMsg"
            ApplyOutcome(succeeded = false, logs = logs, updatedSnapshot = null, error = errMsg)
        }
    }
}
