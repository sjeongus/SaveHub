package dev.savehub.companion.core

import kotlinx.serialization.Serializable
import java.security.MessageDigest

data class LocalSyncFile(
    val relPath: String,
    val size: Long,
    val mtimeSec: Long,
    val sha256: String,
)

interface DirectFileStore {
    suspend fun listFiles(): List<LocalSyncFile>
    suspend fun readBytes(relPath: String): ByteArray
    suspend fun writeBytes(relPath: String, data: ByteArray, mtimeSec: Long)
}

object DirectSyncPaths {
    private val IGNORED_DIRS = setOf(
        ".stfolder",
        ".stversions",
        ".stignore",
        "pokedaisy-backups",
        "roms",
        "playlists",
        "thumbnails",
        "overlays",
        "shaders",
        "cheats",
        "assets",
        "system",
        "autoconfig",
        "config",
        "logs",
        "screenshots",
        "cache",
    )

    private val IGNORED_EXTS = setOf(".lpl", ".cfg", ".opt", ".log", ".bak")
    private val SYNC_CONFLICT_RE = Regex("""^.*\.sync-conflict-\d{8}-\d{6}-[A-Z0-9]{7}(\.[^/.]*)?$""")
    private val SAVE_SCOPED_APPS = setOf("retroarch", "retroarch-flat", "pokedaisy")

    fun isAppRootScopedToSaveDirs(root: DirectRoot): Boolean {
        if (root.app !in SAVE_SCOPED_APPS) return false
        val leaf = root.subPath.trim('/').substringAfterLast('/').lowercase()
        return leaf != "saves" && leaf != "states"
    }

    fun shouldIgnorePath(relPath: String): Boolean {
        val norm = relPath.trim().replace('\\', '/').trim('/')
        if (norm.isEmpty()) return true
        val parts = norm.split('/')
        for (i in parts.indices) {
            val seg = parts[i]
            val lower = seg.lowercase()
            if (lower.isEmpty()) return true
            if (i < parts.lastIndex && lower in IGNORED_DIRS) return true
            if (lower == ".stfolder" || lower == ".stversions" || lower == ".stignore") return true
            if (lower.startsWith(".syncthing.") && lower.endsWith(".tmp")) return true
            if (lower.startsWith("~syncthing~") && lower.endsWith(".tmp")) return true
            if (lower.startsWith(".savehub-stage-")) return true
        }
        val file = parts.last()
        if (SYNC_CONFLICT_RE.matches(file)) return true
        val lowerFile = file.lowercase()
        if (IGNORED_EXTS.any { lowerFile.endsWith(it) }) return true
        return false
    }

    fun sha256Hex(bytes: ByteArray): String {
        val digest = MessageDigest.getInstance("SHA-256").digest(bytes)
        return digest.joinToString("") { "%02x".format(it) }
    }
}

/** A file's hash as of a given size and modification time, so unchanged files aren't re-read. */
@Serializable
data class CachedHash(
    val size: Long,
    val mtimeMs: Long,
    val sha256: String,
)

/** What the app remembers between direct syncs to keep background runs cheap. */
@Serializable
data class DirectSyncCache(
    /** Local file hashes keyed by device-relative path. */
    val hashes: Map<String, CachedHash> = emptyMap(),
    val planEtag: String = "",
    val plan: HubPlan? = null,
    val filesEtag: String = "",
    val remoteFiles: List<RemoteSyncFile> = emptyList(),
    val gzipUploads: Boolean = false,
)

data class DirectUploadCandidate(
    val local: LocalSyncFile,
    val baseSha256: String,
    val mayConflict: Boolean,
)

data class DirectDownloadCandidate(
    val remote: RemoteSyncFile,
)

data class DirectSyncPlan(
    val toUpload: List<DirectUploadCandidate>,
    val toDownload: List<DirectDownloadCandidate>,
    val unchangedCount: Int,
    val skippedZeroByte: List<String>,
    val skippedDeletedLocally: List<String>,
    val localCount: Int,
    val remoteCount: Int,
    /** Saves left alone until a version is chosen in SaveHub. */
    val waitingForChoice: Int = 0,
) {
    val pendingCount: Int get() = toUpload.size + toDownload.size
    val hasChanges: Boolean get() = pendingCount > 0
}

data class DirectSyncProgress(
    val stepIndex: Int,
    val totalSteps: Int,
    val message: String,
    val done: Boolean = false,
)

data class DirectSyncOutcome(
    val succeeded: Boolean,
    val uploaded: Int,
    val downloaded: Int,
    val conflicts: Int,
    val unchanged: Int,
    val updatedBaseline: Map<String, String>,
    val logs: List<String>,
    val error: String? = null,
    /** Uploads held back because the file was still being written. */
    val deferred: Int = 0,
    /** Saves left alone until a version is chosen in SaveHub. */
    val waitingForChoice: Int = 0,
)

object DirectSyncEngine {
    fun plan(
        localFiles: List<LocalSyncFile>,
        remoteFiles: List<RemoteSyncFile>,
        baselineHashes: Map<String, String>,
    ): DirectSyncPlan {
        val localByPath = localFiles.associateBy { it.relPath }
        val remoteByPath = remoteFiles.associateBy { it.relPath }
        val allPaths = (localByPath.keys + remoteByPath.keys).sorted()

        val toUpload = mutableListOf<DirectUploadCandidate>()
        val toDownload = mutableListOf<DirectDownloadCandidate>()
        val skippedZero = mutableListOf<String>()
        val skippedDeleted = mutableListOf<String>()
        var unchanged = 0
        var waiting = 0

        for (rel in allPaths) {
            val local = localByPath[rel]
            val remote = remoteByPath[rel]
            val base = baselineHashes[rel].orEmpty()

            when {
                local != null && local.size == 0L -> {
                    skippedZero += rel
                }
                local != null && remote != null -> {
                    when {
                        local.sha256.equals(remote.sha256, ignoreCase = true) -> {
                            unchanged++
                        }
                        remote.conflicts?.any { it.equals(local.sha256, ignoreCase = true) } == true -> {
                            // SaveHub already has this version and is waiting for a choice.
                            waiting++
                        }
                        base.isNotEmpty() && local.sha256.equals(base, ignoreCase = true) -> {
                            toDownload += DirectDownloadCandidate(remote)
                        }
                        base.isNotEmpty() && remote.sha256.equals(base, ignoreCase = true) -> {
                            toUpload += DirectUploadCandidate(local, baseSha256 = base, mayConflict = false)
                        }
                        else -> {
                            // Both modified since base, or no common baseline: upload with base so hub quarantines safely as conflict.
                            toUpload += DirectUploadCandidate(local, baseSha256 = base, mayConflict = true)
                        }
                    }
                }
                local != null && remote == null -> {
                    toUpload += DirectUploadCandidate(local, baseSha256 = "", mayConflict = false)
                }
                local == null && remote != null -> {
                    if (base.isNotEmpty() && remote.sha256.equals(base, ignoreCase = true)) {
                        // Device deleted its own local copy while remote still matches baseline; do not silently resurrect unless user resets baseline.
                        skippedDeleted += rel
                    } else {
                        toDownload += DirectDownloadCandidate(remote)
                    }
                }
            }
        }

        return DirectSyncPlan(
            toUpload = toUpload,
            toDownload = toDownload,
            unchangedCount = unchanged,
            skippedZeroByte = skippedZero,
            skippedDeletedLocally = skippedDeleted,
            localCount = localFiles.size,
            remoteCount = remoteFiles.size,
            waitingForChoice = waiting,
        )
    }

    /**
     * True when every local save still matches the last synced version, so a
     * run triggered by a local file change has nothing to upload and can skip
     * the network entirely.
     */
    fun localUnchanged(localFiles: List<LocalSyncFile>, baselineHashes: Map<String, String>): Boolean =
        localFiles.all { it.size == 0L || baselineHashes[it.relPath]?.equals(it.sha256, ignoreCase = true) == true }

    suspend fun sync(
        baseUrl: String,
        token: String,
        client: SaveHubClient,
        store: DirectFileStore,
        baselineHashes: Map<String, String>,
        onProgress: (DirectSyncProgress) -> Unit = {},
    ): DirectSyncOutcome = try {
        onProgress(DirectSyncProgress(0, 1, "Scanning local and SaveHub saves..."))
        val localFiles = store.listFiles()
        val remoteFiles = client.listFiles(baseUrl, token).files
        execute(baseUrl, token, client, store, localFiles, remoteFiles, baselineHashes, onProgress = onProgress)
    } catch (t: Throwable) {
        failed(t, baselineHashes, mutableListOf())
    }

    /**
     * Transfers what [plan] says is out of date.
     *
     * [deferModifiedAfterSec] (epoch seconds, 0 = off) holds back uploads of
     * files modified after that time: an emulator may still be writing them,
     * so they go up on the next run instead.
     */
    suspend fun execute(
        baseUrl: String,
        token: String,
        client: SaveHubClient,
        store: DirectFileStore,
        localFiles: List<LocalSyncFile>,
        remoteFiles: List<RemoteSyncFile>,
        baselineHashes: Map<String, String>,
        deferModifiedAfterSec: Long = 0L,
        gzipUploads: Boolean = false,
        onProgress: (DirectSyncProgress) -> Unit = {},
    ): DirectSyncOutcome {
        val logs = mutableListOf<String>()
        val newBaseline = baselineHashes.toMutableMap()

        return try {
            val syncPlan = plan(localFiles, remoteFiles, baselineHashes)

            // Record already-matching files in baseline.
            val remoteByPath = remoteFiles.associateBy { it.relPath }
            for (loc in localFiles) {
                val rem = remoteByPath[loc.relPath]
                if (rem != null && rem.sha256.equals(loc.sha256, ignoreCase = true)) {
                    newBaseline[loc.relPath] = rem.sha256
                }
            }
            for (zero in syncPlan.skippedZeroByte) {
                logs += "Skipped 0-byte local file: $zero"
            }

            val totalSteps = (syncPlan.toDownload.size + syncPlan.toUpload.size).coerceAtLeast(1)
            var step = 0
            var downloaded = 0
            var uploaded = 0
            var conflicts = 0
            var deferred = 0

            for (dl in syncPlan.toDownload) {
                step++
                onProgress(DirectSyncProgress(step, totalSteps, "Downloading ${dl.remote.relPath}..."))
                val (bytes, mtime) = client.downloadFile(baseUrl, token, dl.remote.relPath)
                val effectiveMtime = if (mtime > 0L) mtime else dl.remote.mtime
                store.writeBytes(dl.remote.relPath, bytes, effectiveMtime)
                newBaseline[dl.remote.relPath] = dl.remote.sha256
                downloaded++
                logs += "Downloaded ${dl.remote.relPath}"
            }

            for (up in syncPlan.toUpload) {
                step++
                if (deferModifiedAfterSec > 0L && up.local.mtimeSec > deferModifiedAfterSec) {
                    deferred++
                    logs += "Waiting for ${up.local.relPath} to finish saving; it goes up next sync"
                    continue
                }
                onProgress(DirectSyncProgress(step, totalSteps, "Uploading ${up.local.relPath}..."))
                val bytes = store.readBytes(up.local.relPath)
                if (bytes.isEmpty()) {
                    logs += "Skipped 0-byte local file: ${up.local.relPath}"
                    continue
                }
                val res = client.uploadFile(
                    baseUrl = baseUrl,
                    token = token,
                    relPath = up.local.relPath,
                    bytes = bytes,
                    mtimeSec = up.local.mtimeSec,
                    baseSha256 = up.baseSha256,
                    gzip = gzipUploads,
                )
                if (res.conflict) {
                    conflicts++
                    // SaveHub holds this version now. Counting it as synced means it isn't sent
                    // again, and that SaveHub's version is fetched once the choice is made. A hub
                    // too old to say when that is would have it fetched right away, so not there.
                    if (remoteByPath[up.local.relPath]?.conflicts != null) {
                        newBaseline[up.local.relPath] = res.sha256.ifBlank { DirectSyncPaths.sha256Hex(bytes) }
                    }
                    logs += "Conflict detected on ${up.local.relPath} (quarantined in SaveHub for review: ${res.conflictPath})"
                } else {
                    uploaded++
                    newBaseline[up.local.relPath] = res.sha256.ifBlank { up.local.sha256 }
                    logs += "Uploaded ${up.local.relPath} (${res.outcome.ifBlank { "ok" }})"
                }
            }

            onProgress(DirectSyncProgress(totalSteps, totalSteps, "Direct sync complete", done = true))
            if (syncPlan.waitingForChoice > 0) {
                logs += "${syncPlan.waitingForChoice} save(s) waiting for you to choose a version in SaveHub"
            } else if (downloaded == 0 && uploaded == 0 && conflicts == 0 && deferred == 0) {
                logs += "Everything is already in sync (${syncPlan.unchangedCount} file(s))"
            }

            DirectSyncOutcome(
                succeeded = true,
                uploaded = uploaded,
                downloaded = downloaded,
                conflicts = conflicts,
                unchanged = syncPlan.unchangedCount,
                updatedBaseline = newBaseline,
                logs = logs,
                deferred = deferred,
                waitingForChoice = syncPlan.waitingForChoice,
            )
        } catch (t: Throwable) {
            failed(t, newBaseline, logs)
        }
    }

    private fun failed(t: Throwable, baseline: Map<String, String>, logs: MutableList<String>): DirectSyncOutcome {
        val msg = t.message ?: t::class.simpleName ?: "Direct sync failed"
        logs += "Failed: $msg"
        return DirectSyncOutcome(
            succeeded = false,
            uploaded = 0,
            downloaded = 0,
            conflicts = 0,
            unchanged = 0,
            updatedBaseline = baseline,
            logs = logs,
            error = msg,
        )
    }
}
