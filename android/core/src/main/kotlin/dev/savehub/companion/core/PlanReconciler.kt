package dev.savehub.companion.core

enum class PathSource {
    CUSTOM,
    EXISTING,
    INHERITED_FROM_SHARED,
    SUGGESTED,
    MISSING,
}

enum class FolderActionKind {
    ADD_FOLDER,
    MIGRATE_FROM_SHARED,
    UPDATE_FOLDER,
    ALREADY_SYNCED,
    NEEDS_PATH,
}

data class FolderAction(
    val folder: PlanFolder,
    val resolvedPath: String,
    val pathSource: PathSource,
    val kind: FolderActionKind,
    val existingFolder: SyncthingFolder? = null,
    val reason: String = "",
) {
    val requiresChange: Boolean
        get() = kind == FolderActionKind.ADD_FOLDER ||
            kind == FolderActionKind.MIGRATE_FROM_SHARED ||
            kind == FolderActionKind.UPDATE_FOLDER
}

data class RemoveAction(
    val remove: PlanRemove,
    val currentLocalPath: String,
)

data class ReconcileDiff(
    val addHubDevice: Boolean,
    val hubDeviceId: String,
    val hubName: String,
    val removals: List<RemoveAction>,
    val folderActions: List<FolderAction>,
) {
    val missingPathFolderIds: List<String>
        get() = folderActions
            .filter { it.kind == FolderActionKind.NEEDS_PATH }
            .map { it.folder.folderId }

    val pendingChangeCount: Int
        get() = (if (addHubDevice) 1 else 0) +
            removals.size +
            folderActions.count { it.requiresChange }

    val hasActionableChanges: Boolean
        get() = pendingChangeCount > 0

    val isFullySynced: Boolean
        get() = !hasActionableChanges &&
            missingPathFolderIds.isEmpty() &&
            folderActions.isNotEmpty()
}

object PlanReconciler {
    fun reconcile(
        plan: HubPlan,
        snapshot: LocalSyncthingSnapshot,
        pathOverrides: Map<String, String> = emptyMap(),
    ): ReconcileDiff {
        val hubId = plan.hubSyncthingId.trim()
        val addHubDevice = hubId.isNotBlank() &&
            hubId != snapshot.myId &&
            snapshot.devices.none { it.deviceID == hubId }

        val foldersById = snapshot.folders.associateBy { it.id }

        val removals = plan.removeFolders.mapNotNull { rem ->
            val existing = foldersById[rem.folderId] ?: return@mapNotNull null
            RemoveAction(
                remove = rem,
                currentLocalPath = existing.path,
            )
        }

        val actions = plan.folders.map { pf ->
            val existing = foldersById[pf.folderId]
            val replaced = pf.replacesFolderId.takeIf { it.isNotBlank() }?.let { foldersById[it] }

            val overridePath = pathOverrides[pf.folderId]?.trim().orEmpty()
            val (resolvedPath, pathSource) = when {
                overridePath.isNotEmpty() -> overridePath to PathSource.CUSTOM
                existing != null && existing.path.isNotBlank() -> existing.path to PathSource.EXISTING
                replaced != null && replaced.path.isNotBlank() -> replaced.path to PathSource.INHERITED_FROM_SHARED
                pf.suggestedPath.isNotBlank() -> pf.suggestedPath to PathSource.SUGGESTED
                else -> "" to PathSource.MISSING
            }

            if (resolvedPath.isBlank()) {
                FolderAction(
                    folder = pf,
                    resolvedPath = "",
                    pathSource = PathSource.MISSING,
                    kind = FolderActionKind.NEEDS_PATH,
                    existingFolder = existing,
                    reason = "Choose where this folder lives on your device",
                )
            } else if (existing == null) {
                val isMigration = pf.replacesFolderId.isNotBlank()
                FolderAction(
                    folder = pf,
                    resolvedPath = resolvedPath,
                    pathSource = pathSource,
                    kind = if (isMigration) FolderActionKind.MIGRATE_FROM_SHARED else FolderActionKind.ADD_FOLDER,
                    existingFolder = null,
                    reason = if (isMigration) {
                        "Replaces old shared folder while keeping files in place"
                    } else {
                        "Create folder in Syncthing shared with SaveHub"
                    },
                )
            } else {
                val mismatchReasons = mutableListOf<String>()
                if (normalizePath(existing.path) != normalizePath(resolvedPath)) {
                    mismatchReasons.add("path differs")
                }
                if (existing.paused) {
                    mismatchReasons.add("folder is paused")
                }
                if (existing.type != "sendreceive" && existing.type != "sendonly") {
                    mismatchReasons.add("folder type is ${existing.type}")
                }
                if (hubId.isNotBlank() && existing.devices.none { it.deviceID == hubId }) {
                    mismatchReasons.add("not shared with SaveHub yet")
                }
                if (mismatchReasons.isEmpty()) {
                    FolderAction(
                        folder = pf,
                        resolvedPath = resolvedPath,
                        pathSource = pathSource,
                        kind = FolderActionKind.ALREADY_SYNCED,
                        existingFolder = existing,
                        reason = "Configured and ready",
                    )
                } else {
                    FolderAction(
                        folder = pf,
                        resolvedPath = resolvedPath,
                        pathSource = pathSource,
                        kind = FolderActionKind.UPDATE_FOLDER,
                        existingFolder = existing,
                        reason = mismatchReasons.joinToString(", ").replaceFirstChar { it.uppercase() },
                    )
                }
            }
        }

        return ReconcileDiff(
            addHubDevice = addHubDevice,
            hubDeviceId = hubId,
            hubName = plan.hubName.ifBlank { "SaveHub" },
            removals = removals,
            folderActions = actions,
        )
    }

    private fun normalizePath(p: String): String =
        p.trim().replace('\\', '/').trimEnd('/')
}
