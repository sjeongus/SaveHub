package dev.savehub.companion.data

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.PowerManager
import android.provider.MediaStore
import android.provider.Settings
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import androidx.work.workDataOf
import dev.savehub.companion.core.SyncMode
import kotlinx.coroutines.flow.first
import java.time.Duration
import java.util.concurrent.TimeUnit

/** Which sync method this device uses: the user's pick, else Syncthing if it's set up. */
fun CompanionPreferences.effectiveSyncMode(facts: DeviceFacts): SyncMode =
    when (syncModePref) {
        SyncMode.DIRECT.wireValue -> SyncMode.DIRECT
        SyncMode.SYNCTHING.wireValue -> SyncMode.SYNCTHING
        else -> if (facts.syncthingPackage != null || hasSyncthingKey) SyncMode.SYNCTHING else SyncMode.DIRECT
    }

/**
 * Schedules Direct Sync in the background with WorkManager, which runs it
 * through JobScheduler: Android batches it with other apps' work, holds it
 * during Doze, and only starts it when its constraints are met. With no
 * network (or no Wi-Fi, if the user asked) the job doesn't start at all.
 *
 * Two jobs:
 *  - a periodic check every [BackgroundSyncSettings.intervalMinutes], which
 *    also picks up changes made on other devices;
 *  - an on-save job that fires after files on shared storage change and
 *    settle for a while. It checks the disk first and only goes online if a
 *    save really changed, so unrelated file activity costs a quick scan.
 */
object BackgroundSync {
    private const val PERIODIC = "savehub-direct-periodic"
    private const val ON_SAVE = "savehub-direct-on-save"
    private const val FOLLOW_UP = "savehub-direct-follow-up"
    internal const val KEY_TRIGGER = "trigger"

    /** Quiet time after the last file change before the on-save job runs. */
    private val SAVE_SETTLE: Duration = Duration.ofSeconds(30)

    /** The on-save job runs at most this long after the first change, even if files keep changing. */
    private val SAVE_MAX_DELAY: Duration = Duration.ofMinutes(3)

    private fun constraints(s: BackgroundSyncSettings, contentTrigger: Boolean = false): Constraints =
        Constraints.Builder()
            .setRequiredNetworkType(if (s.wifiOnly) NetworkType.UNMETERED else NetworkType.CONNECTED)
            .setRequiresBatteryNotLow(true)
            .setRequiresStorageNotLow(true)
            .apply {
                if (contentTrigger) {
                    addContentUriTrigger(MediaStore.Files.getContentUri("external"), true)
                    setTriggerContentUpdateDelay(SAVE_SETTLE)
                    setTriggerContentMaxDelay(SAVE_MAX_DELAY)
                }
            }
            .build()

    /** Whether background sync should be scheduled at all. */
    fun wanted(prefs: CompanionPreferences, mode: SyncMode): Boolean =
        prefs.isPaired && prefs.background.enabled && mode == SyncMode.DIRECT && prefs.directFolderUris.isNotEmpty()

    /**
     * Brings scheduled work in line with the settings. Pass [settingsChanged]
     * when the user changed them, so pending jobs pick up new constraints;
     * otherwise pending jobs are left alone.
     */
    fun apply(context: Context, prefs: CompanionPreferences, mode: SyncMode, settingsChanged: Boolean) {
        val wm = WorkManager.getInstance(context)
        if (!wanted(prefs, mode)) {
            wm.cancelUniqueWork(PERIODIC)
            wm.cancelUniqueWork(ON_SAVE)
            wm.cancelUniqueWork(FOLLOW_UP)
            return
        }
        val s = prefs.background
        val periodic = PeriodicWorkRequestBuilder<DirectSyncWorker>(s.intervalMinutes.toLong(), TimeUnit.MINUTES)
            .setConstraints(constraints(s))
            .setInputData(workDataOf(KEY_TRIGGER to SyncTrigger.PERIODIC.wire))
            .build()
        wm.enqueueUniquePeriodicWork(PERIODIC, ExistingPeriodicWorkPolicy.UPDATE, periodic)

        if (s.onSaveChange) {
            wm.enqueueUniqueWork(
                ON_SAVE,
                if (settingsChanged) ExistingWorkPolicy.REPLACE else ExistingWorkPolicy.KEEP,
                onSaveRequest(s),
            )
        } else {
            wm.cancelUniqueWork(ON_SAVE)
        }
    }

    private fun onSaveRequest(s: BackgroundSyncSettings) =
        OneTimeWorkRequestBuilder<DirectSyncWorker>()
            .setConstraints(constraints(s, contentTrigger = true))
            .setInputData(workDataOf(KEY_TRIGGER to SyncTrigger.SAVE_CHANGED.wire))
            .build()

    /** Content-triggered jobs fire once; queue the next one behind the running one. */
    internal fun rearmOnSave(context: Context, s: BackgroundSyncSettings) {
        WorkManager.getInstance(context)
            .enqueueUniqueWork(ON_SAVE, ExistingWorkPolicy.APPEND_OR_REPLACE, onSaveRequest(s))
    }

    /** Runs once more shortly, for uploads held back because a file was still being written. */
    internal fun scheduleFollowUp(context: Context, s: BackgroundSyncSettings) {
        val req = OneTimeWorkRequestBuilder<DirectSyncWorker>()
            .setConstraints(constraints(s))
            .setInitialDelay(Duration.ofMinutes(1))
            .setInputData(workDataOf(KEY_TRIGGER to SyncTrigger.FOLLOW_UP.wire))
            .build()
        WorkManager.getInstance(context).enqueueUniqueWork(FOLLOW_UP, ExistingWorkPolicy.REPLACE, req)
    }

    fun isUnrestricted(context: Context): Boolean {
        val pm = context.getSystemService(PowerManager::class.java) ?: return true
        return pm.isIgnoringBatteryOptimizations(context.packageName)
    }

    /** Asks Android to stop delaying SaveHub's background work. */
    fun requestUnrestricted(context: Context): Boolean {
        val direct = Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS)
            .setData(Uri.parse("package:${context.packageName}"))
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        val fallback = Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        for (intent in listOf(direct, fallback)) {
            if (runCatching { context.startActivity(intent) }.isSuccess) return true
        }
        return false
    }
}

class DirectSyncWorker(
    context: Context,
    params: WorkerParameters,
) : CoroutineWorker(context, params) {

    override suspend fun doWork(): Result {
        val trigger = SyncTrigger.fromWire(inputData.getString(BackgroundSync.KEY_TRIGGER))
        val store = PreferencesStore(applicationContext)
        val prefs = store.preferencesFlow.first()
        val mode = prefs.effectiveSyncMode(DeviceInspector.inspect(applicationContext))
        if (!BackgroundSync.wanted(prefs, mode)) {
            BackgroundSync.apply(applicationContext, prefs, mode, settingsChanged = false)
            return Result.success()
        }
        try {
            when (val res = DirectSyncRunner(applicationContext).run(trigger)) {
                is RunResult.Done -> {
                    val o = res.outcome
                    // A local-change check that found nothing new isn't worth a write.
                    if (res.usedNetwork) {
                        store.saveBackgroundRun(
                            BackgroundRunStatus(
                                atMs = System.currentTimeMillis(),
                                ok = o.succeeded,
                                summary = when {
                                    !o.succeeded -> o.error ?: "Sync failed"
                                    o.uploaded + o.downloaded + o.conflicts == 0 -> "Up to date"
                                    else -> buildString {
                                        append("${o.uploaded} up, ${o.downloaded} down")
                                        if (o.conflicts > 0) append(", ${o.conflicts} conflict")
                                    }
                                },
                            ),
                        )
                    }
                    if (o.deferred > 0) BackgroundSync.scheduleFollowUp(applicationContext, prefs.background)
                }
                RunResult.Busy, is RunResult.Skipped -> Unit
            }
        } finally {
            if (trigger == SyncTrigger.SAVE_CHANGED && !isStopped && prefs.background.onSaveChange) {
                BackgroundSync.rearmOnSave(applicationContext, prefs.background)
            }
        }
        // Failures (hub offline, away from home) aren't retried: the next
        // scheduled run tries again, so an unreachable hub can't drain battery.
        return Result.success()
    }
}
