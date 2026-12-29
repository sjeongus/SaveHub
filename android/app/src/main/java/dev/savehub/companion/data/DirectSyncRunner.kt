package dev.savehub.companion.data

import android.content.Context
import dev.savehub.companion.core.DirectRoots
import dev.savehub.companion.core.DirectSyncCache
import dev.savehub.companion.core.DirectSyncEngine
import dev.savehub.companion.core.DirectSyncOutcome
import dev.savehub.companion.core.DirectSyncPlan
import dev.savehub.companion.core.DirectSyncProgress
import dev.savehub.companion.core.HubPlan
import dev.savehub.companion.core.RemoteSyncFile
import dev.savehub.companion.core.SaveHubClient
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

enum class SyncTrigger(val wire: String) {
    MANUAL("manual"),
    PERIODIC("periodic"),
    SAVE_CHANGED("save_changed"),
    FOLLOW_UP("follow_up");

    val background: Boolean get() = this != MANUAL

    companion object {
        fun fromWire(raw: String?): SyncTrigger = entries.firstOrNull { it.wire == raw } ?: PERIODIC
    }
}

sealed interface RunResult {
    /** Another sync was already running. */
    data object Busy : RunResult

    /** Nothing to do: not paired, no folders granted, … */
    data class Skipped(val reason: String) : RunResult

    /**
     * A sync ran. [usedNetwork] is false when a local-change trigger found
     * every save already matching the last sync.
     */
    data class Done(
        val outcome: DirectSyncOutcome,
        val usedNetwork: Boolean,
        val filesHashed: Int,
    ) : RunResult
}

/**
 * The one place Direct Sync runs, for the Sync button, the preview and
 * background work alike. A process-wide lock keeps them from overlapping.
 *
 * Background runs are built to cost almost nothing when nothing changed:
 * file hashes are cached by size and mtime, and the plan and file list are
 * fetched with ETags, so an idle check is two bodiless 304 replies.
 */
class DirectSyncRunner(private val context: Context) {
    private val prefsStore = PreferencesStore(context)
    private val cacheStore = DirectSyncCacheStore(context)
    private val client = SaveHubClient()

    companion object {
        private val lock = Mutex()

        /** Background runs hold back uploads of files touched this recently. */
        private const val SETTLE_SECONDS = 20L
    }

    suspend fun run(
        trigger: SyncTrigger,
        knownPlan: HubPlan? = null,
        onProgress: (DirectSyncProgress) -> Unit = {},
    ): RunResult {
        if (trigger.background) {
            if (!lock.tryLock()) return RunResult.Busy
        } else {
            lock.lock()
        }
        try {
            return runLocked(trigger, knownPlan, onProgress)
        } finally {
            lock.unlock()
        }
    }

    /** What a sync would do now, without transferring anything. Null if a sync is running. */
    suspend fun preview(plan: HubPlan): DirectSyncPlan? {
        if (!lock.tryLock()) return null
        try {
            val prefs = prefsStore.preferencesFlow.first()
            var cache = cacheStore.load()
            val store = SafDirectFileStore(context, plan.directRoots, prefs.directFolderUris, cache.hashes)
            val local = store.listFiles()
            val (remote, next) = remoteFiles(prefs, cache)
            cache = next.copy(hashes = store.hashes)
            cacheStore.save(cache)
            return DirectSyncEngine.plan(local, remote.filter { store.covers(it.relPath) }, prefs.directSyncBaseline)
        } finally {
            lock.unlock()
        }
    }

    suspend fun clearCache() = lock.withLock { cacheStore.clear() }

    private suspend fun runLocked(
        trigger: SyncTrigger,
        knownPlan: HubPlan?,
        onProgress: (DirectSyncProgress) -> Unit,
    ): RunResult {
        val prefs = prefsStore.preferencesFlow.first()
        if (!prefs.isPaired) return RunResult.Skipped("Not paired")
        var cache = cacheStore.load()

        // A local-change trigger first checks the disk using the cached plan,
        // and only goes online if a save actually changed.
        var plan = knownPlan ?: if (trigger == SyncTrigger.SAVE_CHANGED) cache.plan else null
        var planFresh = knownPlan != null
        if (plan == null) {
            val (p, c) = fetchPlan(prefs, cache)
            plan = p
            cache = c
            planFresh = true
        }
        if (DirectRoots.linked(plan.directRoots, prefs.directFolderUris).isEmpty()) {
            cacheStore.save(cache)
            return RunResult.Skipped("No folders granted")
        }

        onProgress(DirectSyncProgress(0, 1, "Scanning folders..."))
        var store = SafDirectFileStore(context, plan.directRoots, prefs.directFolderUris, cache.hashes)
        var local = store.listFiles()

        if (trigger == SyncTrigger.SAVE_CHANGED && DirectSyncEngine.localUnchanged(local, prefs.directSyncBaseline)) {
            cacheStore.save(cache.copy(hashes = store.hashes))
            val outcome = DirectSyncOutcome(
                succeeded = true, uploaded = 0, downloaded = 0, conflicts = 0,
                unchanged = local.size, updatedBaseline = prefs.directSyncBaseline, logs = emptyList(),
            )
            return RunResult.Done(outcome, usedNetwork = false, filesHashed = store.filesHashed)
        }

        val outcome = try {
            if (!planFresh) {
                val (p, c) = fetchPlan(prefs, cache)
                cache = c
                if (p.directRoots != plan!!.directRoots) {
                    store = SafDirectFileStore(context, p.directRoots, prefs.directFolderUris, cache.hashes)
                    local = store.listFiles()
                }
                plan = p
            }
            onProgress(DirectSyncProgress(0, 1, "Checking SaveHub..."))
            val (remote, next) = remoteFiles(prefs, cache)
            cache = next
            DirectSyncEngine.execute(
                baseUrl = prefs.hubUrl,
                token = prefs.token,
                client = client,
                store = store,
                localFiles = local,
                remoteFiles = remote.filter { store.covers(it.relPath) },
                baselineHashes = prefs.directSyncBaseline,
                deferModifiedAfterSec = if (trigger.background) System.currentTimeMillis() / 1000L - SETTLE_SECONDS else 0L,
                gzipUploads = cache.gzipUploads,
                onProgress = onProgress,
            )
        } catch (t: Throwable) {
            val msg = t.message ?: t::class.simpleName ?: "Direct sync failed"
            DirectSyncOutcome(
                succeeded = false, uploaded = 0, downloaded = 0, conflicts = 0, unchanged = 0,
                updatedBaseline = prefs.directSyncBaseline, logs = listOf("Failed: $msg"), error = msg,
            )
        }

        if (outcome.updatedBaseline != prefs.directSyncBaseline) {
            prefsStore.saveDirectSyncBaseline(outcome.updatedBaseline)
        }
        // Transfers change the hub's listing; drop it so the next run fetches it fresh.
        val transferred = outcome.uploaded + outcome.downloaded + outcome.conflicts > 0
        cacheStore.save(
            cache.copy(
                hashes = store.hashes,
                filesEtag = if (transferred) "" else cache.filesEtag,
            ),
        )
        return RunResult.Done(outcome, usedNetwork = true, filesHashed = store.filesHashed)
    }

    private suspend fun fetchPlan(prefs: CompanionPreferences, cache: DirectSyncCache): Pair<HubPlan, DirectSyncCache> {
        val etag = if (cache.plan != null) cache.planEtag else ""
        val res = client.fetchPlanIfChanged(prefs.hubUrl, prefs.token, etag)
        val plan = res.value ?: cache.plan!!
        return plan to cache.copy(plan = plan, planEtag = res.etag)
    }

    private suspend fun remoteFiles(
        prefs: CompanionPreferences,
        cache: DirectSyncCache,
    ): Pair<List<RemoteSyncFile>, DirectSyncCache> {
        val res = client.listFilesIfChanged(prefs.hubUrl, prefs.token, cache.filesEtag)
        val files = res.value?.files ?: cache.remoteFiles
        return files to cache.copy(
            remoteFiles = files,
            filesEtag = res.etag,
            gzipUploads = res.gzipUploads,
        )
    }
}
