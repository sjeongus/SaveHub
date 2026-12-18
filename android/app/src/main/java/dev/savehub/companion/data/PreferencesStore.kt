package dev.savehub.companion.data

import android.content.Context
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.booleanPreferencesKey
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import androidx.datastore.preferences.preferencesDataStore
import dev.savehub.companion.core.SyncMode
import dev.savehub.companion.core.SyncthingProtocol
import dev.savehub.companion.ui.theme.ThemeMode
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.map
import kotlinx.serialization.json.Json

private val Context.dataStore: DataStore<Preferences> by preferencesDataStore(name = "savehub_companion")

data class CompanionPreferences(
    val hubUrl: String = "",
    val token: String = "",
    val deviceId: String = "",
    val deviceName: String = "",
    val syncModePref: String = "", // "" = auto (Syncthing if installed/configured, else Direct)
    val syncthingHost: String = "127.0.0.1:8384",
    val syncthingProtocol: SyncthingProtocol = SyncthingProtocol.AUTO,
    val syncthingApiKey: String = "",
    val pathOverrides: Map<String, String> = emptyMap(),
    val directFolderUris: Map<String, String> = emptyMap(),
    val directSyncBaseline: Map<String, String> = emptyMap(),
    val themeMode: ThemeMode = ThemeMode.SYSTEM,
    val dynamicColor: Boolean = false,
) {
    val isPaired: Boolean get() = token.isNotBlank() && hubUrl.isNotBlank()
    val hasSyncthingKey: Boolean get() = syncthingApiKey.isNotBlank()
}

class PreferencesStore(private val context: Context) {
    private object Keys {
        val HUB_URL = stringPreferencesKey("hub_url")
        val TOKEN = stringPreferencesKey("token")
        val DEVICE_ID = stringPreferencesKey("device_id")
        val DEVICE_NAME = stringPreferencesKey("device_name")
        val SYNC_MODE_PREF = stringPreferencesKey("sync_mode_pref")
        val SYNCTHING_HOST = stringPreferencesKey("syncthing_host")
        val SYNCTHING_PROTOCOL = stringPreferencesKey("syncthing_protocol")
        val SYNCTHING_API_KEY = stringPreferencesKey("syncthing_api_key")
        val PATH_OVERRIDES = stringPreferencesKey("path_overrides_json")
        val DIRECT_FOLDER_URIS = stringPreferencesKey("direct_folder_uris_json")
        val DIRECT_SYNC_BASELINE = stringPreferencesKey("direct_sync_baseline_json")
        val THEME_MODE = stringPreferencesKey("theme_mode")
        val DYNAMIC_COLOR = booleanPreferencesKey("dynamic_color")
    }

    private val json = Json { ignoreUnknownKeys = true }

    private fun decodeMap(raw: String?): Map<String, String> {
        if (raw.isNullOrBlank()) return emptyMap()
        return runCatching { json.decodeFromString<Map<String, String>>(raw) }.getOrElse { emptyMap() }
    }

    val preferencesFlow: Flow<CompanionPreferences> = context.dataStore.data.map { prefs ->
        CompanionPreferences(
            hubUrl = prefs[Keys.HUB_URL].orEmpty(),
            token = prefs[Keys.TOKEN].orEmpty(),
            deviceId = prefs[Keys.DEVICE_ID].orEmpty(),
            deviceName = prefs[Keys.DEVICE_NAME].orEmpty(),
            syncModePref = prefs[Keys.SYNC_MODE_PREF].orEmpty(),
            syncthingHost = prefs[Keys.SYNCTHING_HOST].orEmpty().ifBlank { "127.0.0.1:8384" },
            syncthingProtocol = SyncthingProtocol.fromWire(prefs[Keys.SYNCTHING_PROTOCOL]),
            syncthingApiKey = prefs[Keys.SYNCTHING_API_KEY].orEmpty(),
            pathOverrides = decodeMap(prefs[Keys.PATH_OVERRIDES]),
            directFolderUris = decodeMap(prefs[Keys.DIRECT_FOLDER_URIS]),
            directSyncBaseline = decodeMap(prefs[Keys.DIRECT_SYNC_BASELINE]),
            themeMode = ThemeMode.fromWire(prefs[Keys.THEME_MODE]),
            dynamicColor = prefs[Keys.DYNAMIC_COLOR] ?: false,
        )
    }

    suspend fun savePairing(hubUrl: String, token: String, deviceId: String, deviceName: String) {
        context.dataStore.edit { prefs ->
            prefs[Keys.HUB_URL] = hubUrl
            prefs[Keys.TOKEN] = token
            prefs[Keys.DEVICE_ID] = deviceId
            prefs[Keys.DEVICE_NAME] = deviceName
        }
    }

    suspend fun clearPairing() {
        context.dataStore.edit { prefs ->
            prefs.remove(Keys.TOKEN)
            prefs.remove(Keys.DEVICE_ID)
            prefs.remove(Keys.DEVICE_NAME)
            prefs.remove(Keys.DIRECT_SYNC_BASELINE)
        }
    }

    suspend fun saveHubUrl(hubUrl: String) {
        context.dataStore.edit { prefs ->
            prefs[Keys.HUB_URL] = hubUrl
        }
    }

    suspend fun setSyncMode(mode: SyncMode) {
        context.dataStore.edit { prefs ->
            prefs[Keys.SYNC_MODE_PREF] = mode.wireValue
        }
    }

    suspend fun saveSyncthingSettings(host: String, protocol: SyncthingProtocol, apiKey: String) {
        context.dataStore.edit { prefs ->
            prefs[Keys.SYNCTHING_HOST] = host.trim().ifBlank { "127.0.0.1:8384" }
            prefs[Keys.SYNCTHING_PROTOCOL] = protocol.wireValue
            prefs[Keys.SYNCTHING_API_KEY] = apiKey.trim()
        }
    }

    suspend fun setPathOverride(folderId: String, path: String) {
        context.dataStore.edit { prefs ->
            val current = decodeMap(prefs[Keys.PATH_OVERRIDES]).toMutableMap()
            if (path.isBlank()) {
                current.remove(folderId)
            } else {
                current[folderId] = path.trim()
            }
            prefs[Keys.PATH_OVERRIDES] = json.encodeToString(current)
        }
    }

    suspend fun setDirectFolderUri(rootId: String, uri: String) {
        context.dataStore.edit { prefs ->
            val current = decodeMap(prefs[Keys.DIRECT_FOLDER_URIS]).toMutableMap()
            if (uri.isBlank()) {
                current.remove(rootId)
            } else {
                current[rootId] = uri.trim()
            }
            prefs[Keys.DIRECT_FOLDER_URIS] = json.encodeToString(current)
        }
    }

    suspend fun saveDirectSyncBaseline(baseline: Map<String, String>) {
        context.dataStore.edit { prefs ->
            prefs[Keys.DIRECT_SYNC_BASELINE] = json.encodeToString(baseline)
        }
    }

    suspend fun setThemeMode(mode: ThemeMode) {
        context.dataStore.edit { prefs ->
            prefs[Keys.THEME_MODE] = mode.wireValue
        }
    }

    suspend fun setDynamicColor(enabled: Boolean) {
        context.dataStore.edit { prefs ->
            prefs[Keys.DYNAMIC_COLOR] = enabled
        }
    }
}
