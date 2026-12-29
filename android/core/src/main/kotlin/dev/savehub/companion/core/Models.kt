package dev.savehub.companion.core

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

enum class SyncMode(val wireValue: String, val label: String) {
    SYNCTHING("syncthing", "Syncthing-Fork"),
    DIRECT("direct", "Direct Sync");

    companion object {
        fun fromWire(value: String?): SyncMode =
            entries.firstOrNull { it.wireValue.equals(value?.trim(), ignoreCase = true) } ?: SYNCTHING
    }
}

@Serializable
data class PairRequest(
    val code: String,
    @SerialName("syncthing_device_id")
    val syncthingDeviceId: String = "",
    val model: String = "",
    @SerialName("os_version")
    val osVersion: String = "",
    @SerialName("installed_packages")
    val installedPackages: List<String> = emptyList(),
    @SerialName("sync_mode")
    val syncMode: String = "",
)

@Serializable
data class PairResponse(
    val token: String,
    @SerialName("device_id")
    val deviceId: String,
    @SerialName("device_name")
    val deviceName: String,
)

@Serializable
data class HubHealth(
    val status: String = "unknown",
    val sqlite: String = "",
    val syncthing: String = "",
) {
    val isHealthy: Boolean get() = status == "ok"
    val isReachable: Boolean get() = sqlite == "ok" || status == "ok"
}

@Serializable
data class PlanFolder(
    @SerialName("folder_id")
    val folderId: String,
    val label: String,
    @SerialName("sub_path")
    val subPath: String = "",
    val app: String = "",
    val role: String = "data",
    @SerialName("suggested_path")
    val suggestedPath: String = "",
    @SerialName("replaces_folder_id")
    val replacesFolderId: String = "",
)

@Serializable
data class PlanRemove(
    @SerialName("folder_id")
    val folderId: String,
    val label: String,
    val reason: String,
)

@Serializable
data class DirectRoot(
    val id: String,
    val label: String,
    val app: String = "",
    @SerialName("sub_path")
    val subPath: String = "",
    @SerialName("suggested_path")
    val suggestedPath: String = "",
    /** The saves and states folders, which can be linked instead of the whole folder. */
    val parts: List<DirectRoot> = emptyList(),
)

@Serializable
data class HubPlan(
    @SerialName("device_id")
    val deviceId: String,
    @SerialName("device_name")
    val deviceName: String,
    @SerialName("hub_syncthing_id")
    val hubSyncthingId: String = "",
    @SerialName("hub_name")
    val hubName: String = "SaveHub",
    @SerialName("sync_mode")
    val syncMode: String = "",
    val folders: List<PlanFolder> = emptyList(),
    @SerialName("remove_folders")
    val removeFolders: List<PlanRemove> = emptyList(),
    @SerialName("direct_roots")
    val directRoots: List<DirectRoot> = emptyList(),
    val apps: List<String> = emptyList(),
    val systems: List<String> = emptyList(),
    @SerialName("games_count")
    val gamesCount: Int = 0,
    @SerialName("open_conflicts")
    val openConflicts: Int = 0,
    @SerialName("split_pending")
    val splitPending: Boolean = false,
    @SerialName("syncthing_ok")
    val syncthingOk: Boolean = false,
)

@Serializable
data class RemoteSyncFile(
    @SerialName("rel_path")
    val relPath: String,
    val sha256: String,
    val size: Long,
    val mtime: Long = 0,
    /** Hashes of versions waiting for a choice in SaveHub. Null from hubs too old to say. */
    val conflicts: List<String>? = null,
)

@Serializable
data class RemoteFilesResponse(
    @SerialName("device_id")
    val deviceId: String = "",
    val files: List<RemoteSyncFile> = emptyList(),
)

@Serializable
data class UploadFileResponse(
    val ok: Boolean = false,
    val conflict: Boolean = false,
    val unchanged: Boolean = false,
    @SerialName("rel_path")
    val relPath: String = "",
    @SerialName("conflict_path")
    val conflictPath: String = "",
    val sha256: String = "",
    @SerialName("hub_sha256")
    val hubSha256: String = "",
    val outcome: String = "",
)

@Serializable
data class LocalFolderReport(
    val id: String,
    val label: String = "",
    val path: String = "",
    val state: String = "",
    val paused: Boolean = false,
    val type: String = "",
    val devices: List<String> = emptyList(),
)

@Serializable
data class ReportPayload(
    @SerialName("installed_packages")
    val installedPackages: List<String> = emptyList(),
    @SerialName("local_folders")
    val localFolders: List<LocalFolderReport> = emptyList(),
    val log: List<String> = emptyList(),
    val model: String = "",
    @SerialName("os_version")
    val osVersion: String = "",
    @SerialName("sync_mode")
    val syncMode: String = "",
)

@Serializable
data class SyncthingFolderDevice(
    val deviceID: String,
    val introducedBy: String = "",
)

@Serializable
data class SyncthingFolder(
    val id: String,
    val label: String = "",
    val path: String = "",
    val type: String = "sendreceive",
    val paused: Boolean = false,
    val devices: List<SyncthingFolderDevice> = emptyList(),
)

@Serializable
data class SyncthingDevice(
    val deviceID: String,
    val name: String = "",
    val addresses: List<String> = emptyList(),
    val paused: Boolean = false,
)

@Serializable
data class SyncthingStatus(
    val myID: String = "",
)

@Serializable
data class SyncthingVersion(
    val version: String = "",
    val os: String = "",
    val arch: String = "",
)

@Serializable
data class SyncthingConnectionInfo(
    val connected: Boolean = false,
    val paused: Boolean = false,
    val address: String = "",
)

@Serializable
data class SyncthingConnectionsResponse(
    val connections: Map<String, SyncthingConnectionInfo> = emptyMap(),
)

@Serializable
data class SyncthingFolderStatus(
    val state: String = "",
    val needTotalItems: Int = 0,
    val errors: Int = 0,
    val globalFiles: Int = 0,
    val localFiles: Int = 0,
)

data class LocalSyncthingSnapshot(
    val myId: String,
    val version: String,
    val folders: List<SyncthingFolder>,
    val devices: List<SyncthingDevice>,
    val connections: Map<String, SyncthingConnectionInfo>,
    val folderStatuses: Map<String, SyncthingFolderStatus>,
) {
    fun isDeviceConnected(deviceId: String): Boolean {
        if (deviceId.isBlank()) return false
        return connections[deviceId]?.connected == true
    }

    fun toLocalFolderReports(): List<LocalFolderReport> = folders.map { f ->
        LocalFolderReport(
            id = f.id,
            label = f.label,
            path = f.path,
            state = folderStatuses[f.id]?.state.orEmpty().ifBlank { if (f.paused) "paused" else "unknown" },
            paused = f.paused,
            type = f.type,
            devices = f.devices.map { it.deviceID },
        )
    }
}
