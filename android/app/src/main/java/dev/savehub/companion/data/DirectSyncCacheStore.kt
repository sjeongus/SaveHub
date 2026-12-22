package dev.savehub.companion.data

import android.content.Context
import dev.savehub.companion.core.DirectSyncCache
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import java.io.File

/**
 * Keeps [DirectSyncCache] in a file outside DataStore: it can hold thousands
 * of hashes and changes on every run, and it's rebuilt from scratch if lost,
 * so it lives in no-backup storage.
 */
class DirectSyncCacheStore(context: Context) {
    private val file = File(context.noBackupFilesDir, "direct-sync-cache.json")
    private val json = Json { ignoreUnknownKeys = true }

    suspend fun load(): DirectSyncCache = withContext(Dispatchers.IO) {
        runCatching { json.decodeFromString(DirectSyncCache.serializer(), file.readText()) }
            .getOrElse { DirectSyncCache() }
    }

    suspend fun save(cache: DirectSyncCache) = withContext(Dispatchers.IO) {
        val tmp = File(file.parentFile, file.name + ".tmp")
        tmp.writeText(json.encodeToString(DirectSyncCache.serializer(), cache))
        if (!tmp.renameTo(file)) {
            file.delete()
            tmp.renameTo(file)
        }
        Unit
    }

    suspend fun clear() = withContext(Dispatchers.IO) {
        file.delete()
        Unit
    }
}
