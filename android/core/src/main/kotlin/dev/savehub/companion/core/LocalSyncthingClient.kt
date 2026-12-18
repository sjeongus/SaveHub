package dev.savehub.companion.core

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import java.io.EOFException
import java.io.IOException
import java.net.ProtocolException
import java.net.URLEncoder
import java.nio.charset.StandardCharsets
import java.security.SecureRandom
import java.security.cert.X509Certificate
import java.util.concurrent.TimeUnit
import javax.net.ssl.HostnameVerifier
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLException
import javax.net.ssl.TrustManager
import javax.net.ssl.X509TrustManager

enum class SyncthingProtocol(val wireValue: String) {
    AUTO("auto"),
    HTTPS("https"),
    HTTP("http");

    companion object {
        fun fromWire(value: String?): SyncthingProtocol =
            entries.firstOrNull { it.wireValue.equals(value, ignoreCase = true) } ?: AUTO
    }
}

class SyncthingApiException(
    val statusCode: Int,
    override val message: String,
) : IOException(message)

@Serializable
private data class PingResp(val ping: String = "")

class LocalSyncthingClient(
    hostOrUrl: String,
    private val apiKey: String,
    private val protocol: SyncthingProtocol = SyncthingProtocol.AUTO,
    private val standardHttpClient: OkHttpClient = defaultStandardClient(),
    private val loopbackTlsClient: OkHttpClient = defaultLoopbackTlsClient(),
    private val json: Json = defaultJson,
) {
    companion object {
        private val JSON_MEDIA = "application/json; charset=utf-8".toMediaType()
        private val LOOPBACK_HOSTS = setOf("127.0.0.1", "localhost", "::1", "[::1]", "10.0.2.2")

        val defaultJson: Json = Json {
            ignoreUnknownKeys = true
            encodeDefaults = true
        }

        fun defaultStandardClient(): OkHttpClient = OkHttpClient.Builder()
            .connectTimeout(6, TimeUnit.SECONDS)
            .readTimeout(15, TimeUnit.SECONDS)
            .writeTimeout(15, TimeUnit.SECONDS)
            .build()

        fun defaultLoopbackTlsClient(): OkHttpClient {
            // Syncthing-Fork on Android binds a self-signed certificate on loopback (127.0.0.1:8384).
            // Never allow self-signed bypasses for non-loopback hosts.
            val trustManager = object : X509TrustManager {
                override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) = Unit
                override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) = Unit
                override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
            }
            val ssl = SSLContext.getInstance("TLS").apply {
                init(null, arrayOf<TrustManager>(trustManager), SecureRandom())
            }
            val verifier = HostnameVerifier { hostname, _ ->
                hostname.lowercase() in LOOPBACK_HOSTS
            }
            return OkHttpClient.Builder()
                .sslSocketFactory(ssl.socketFactory, trustManager)
                .hostnameVerifier(verifier)
                .connectTimeout(6, TimeUnit.SECONDS)
                .readTimeout(15, TimeUnit.SECONDS)
                .writeTimeout(15, TimeUnit.SECONDS)
                .build()
        }

        fun isLoopbackHost(host: String): Boolean {
            val bare = host.trim().lowercase().removePrefix("[").removeSuffix("]")
            return bare in setOf("127.0.0.1", "localhost", "::1", "10.0.2.2")
        }

        private fun stripScheme(raw: String): Pair<String?, String> {
            val t = raw.trim().trimEnd('/')
            return when {
                t.startsWith("https://", ignoreCase = true) -> "https" to t.substring(8)
                t.startsWith("http://", ignoreCase = true) -> "http" to t.substring(7)
                else -> null to t
            }
        }
    }

    private val rawTarget: Pair<String?, String> = stripScheme(hostOrUrl)
    @Volatile
    private var resolvedScheme: String? = when (protocol) {
        SyncthingProtocol.HTTPS -> "https"
        SyncthingProtocol.HTTP -> "http"
        SyncthingProtocol.AUTO -> rawTarget.first
    }

    suspend fun ping(): Boolean = withContext(Dispatchers.IO) {
        val body = request("GET", "/rest/system/ping")
        val parsed = json.decodeFromString(PingResp.serializer(), body)
        parsed.ping == "pong"
    }

    suspend fun snapshot(): LocalSyncthingSnapshot = withContext(Dispatchers.IO) {
        val status = json.decodeFromString(SyncthingStatus.serializer(), request("GET", "/rest/system/status"))
        val version = runCatching {
            json.decodeFromString(SyncthingVersion.serializer(), request("GET", "/rest/system/version"))
        }.getOrElse { SyncthingVersion() }
        val connections = runCatching {
            json.decodeFromString(SyncthingConnectionsResponse.serializer(), request("GET", "/rest/system/connections")).connections
        }.getOrElse { emptyMap() }
        val folders = json.decodeFromString<List<SyncthingFolder>>(request("GET", "/rest/config/folders"))
        val devices = json.decodeFromString<List<SyncthingDevice>>(request("GET", "/rest/config/devices"))

        val folderStatuses = mutableMapOf<String, SyncthingFolderStatus>()
        for (folder in folders) {
            val enc = encodeParam(folder.id)
            runCatching {
                json.decodeFromString(
                    SyncthingFolderStatus.serializer(),
                    request("GET", "/rest/db/status?folder=$enc"),
                )
            }.onSuccess { folderStatuses[folder.id] = it }
        }

        LocalSyncthingSnapshot(
            myId = status.myID,
            version = version.version,
            folders = folders,
            devices = devices,
            connections = connections,
            folderStatuses = folderStatuses,
        )
    }

    suspend fun ensureDevice(deviceId: String, name: String): Boolean = withContext(Dispatchers.IO) {
        require(deviceId.isNotBlank()) { "Hub Syncthing device ID is blank" }
        val existing = json.decodeFromString<List<SyncthingDevice>>(request("GET", "/rest/config/devices"))
        if (existing.any { it.deviceID == deviceId }) {
            return@withContext false
        }
        val defaultsRaw = request("GET", "/rest/config/defaults/device")
        val defaultsObj = json.parseToJsonElement(defaultsRaw) as? JsonObject ?: buildJsonObject {}
        val updated = buildJsonObject {
            defaultsObj.forEach { (k, v) -> put(k, v) }
            put("deviceID", deviceId)
            put("name", name.ifBlank { "SaveHub" })
            putJsonArray("addresses") { add(JsonPrimitive("dynamic")) }
        }
        request("POST", "/rest/config/devices", updated.toString())
        true
    }

    suspend fun removeFolder(folderId: String): Unit = withContext(Dispatchers.IO) {
        val enc = encodePathSegment(folderId)
        request("DELETE", "/rest/config/folders/$enc")
    }

    suspend fun upsertFolder(
        folderId: String,
        label: String,
        path: String,
        hubDeviceId: String,
        myDeviceId: String,
    ) = withContext(Dispatchers.IO) {
        require(folderId.isNotBlank()) { "Folder ID is blank" }
        require(path.isNotBlank()) { "Local folder path for $folderId is blank" }
        require(hubDeviceId.isNotBlank()) { "Hub Syncthing device ID is blank" }

        val folders = json.decodeFromString<List<SyncthingFolder>>(request("GET", "/rest/config/folders"))
        val existing = folders.firstOrNull { it.id == folderId }

        val deviceIds = linkedSetOf<String>()
        if (myDeviceId.isNotBlank()) deviceIds.add(myDeviceId)
        if (existing != null) {
            existing.devices.forEach { if (it.deviceID.isNotBlank()) deviceIds.add(it.deviceID) }
        }
        deviceIds.add(hubDeviceId)

        val devicesJson = JsonArray(
            deviceIds.map { id -> buildJsonObject { put("deviceID", id) } },
        )

        if (existing != null) {
            val patch = buildJsonObject {
                put("label", label.ifBlank { existing.label.ifBlank { folderId } })
                put("path", path)
                put("type", "sendreceive")
                put("paused", false)
                put("devices", devicesJson)
            }
            request("PATCH", "/rest/config/folders/${encodePathSegment(folderId)}", patch.toString())
        } else {
            val defaultsRaw = request("GET", "/rest/config/defaults/folder")
            val defaultsObj = json.parseToJsonElement(defaultsRaw) as? JsonObject ?: buildJsonObject {}
            val created = buildJsonObject {
                defaultsObj.forEach { (k, v) -> put(k, v) }
                put("id", folderId)
                put("label", label.ifBlank { folderId })
                put("path", path)
                put("type", "sendreceive")
                put("paused", false)
                put("devices", devicesJson)
            }
            request("POST", "/rest/config/folders", created.toString())
        }
    }

    suspend fun rescanFolder(folderId: String): Unit = withContext(Dispatchers.IO) {
        request("POST", "/rest/db/scan?folder=${encodeParam(folderId)}", "")
    }

    private fun request(method: String, pathAndQuery: String, jsonBody: String? = null): String {
        val hostPart = rawTarget.second.trim()
        require(hostPart.isNotEmpty()) { "Enter Syncthing host and port (e.g. 127.0.0.1:8384)" }

        val currentScheme = resolvedScheme
        if (currentScheme != null) {
            return executeOnScheme(currentScheme, hostPart, method, pathAndQuery, jsonBody)
        }

        // AUTO protocol: probe HTTPS first (Syncthing-Fork's default), fall back to HTTP on TLS handshake/protocol failure.
        return try {
            val res = executeOnScheme("https", hostPart, method, pathAndQuery, jsonBody)
            resolvedScheme = "https"
            res
        } catch (ex: IOException) {
            if (isTlsHandshakeMismatch(ex)) {
                val res = executeOnScheme("http", hostPart, method, pathAndQuery, jsonBody)
                resolvedScheme = "http"
                res
            } else {
                throw ex
            }
        }
    }

    private fun isTlsHandshakeMismatch(ex: IOException): Boolean =
        ex is SSLException || ex is EOFException || ex is ProtocolException

    private fun executeOnScheme(
        scheme: String,
        hostPart: String,
        method: String,
        pathAndQuery: String,
        jsonBody: String?,
    ): String {
        val fullUrl = "$scheme://$hostPart$pathAndQuery"
        val parsedUrl = fullUrl.toHttpUrlOrNull()
            ?: throw IllegalArgumentException("Invalid Syncthing address: $hostPart")

        val client = if (scheme == "https" && isLoopbackHost(parsedUrl.host)) {
            loopbackTlsClient
        } else {
            standardHttpClient
        }

        val reqBuilder = Request.Builder()
            .url(parsedUrl)
            .header("X-API-Key", apiKey)

        when (method) {
            "GET" -> reqBuilder.get()
            "DELETE" -> reqBuilder.delete()
            "POST" -> reqBuilder.post((jsonBody ?: "").toRequestBody(JSON_MEDIA))
            "PATCH" -> reqBuilder.patch((jsonBody ?: "{}").toRequestBody(JSON_MEDIA))
            else -> error("Unsupported method $method")
        }

        client.newCall(reqBuilder.build()).execute().use { resp ->
            val body = resp.body.string()
            if (!resp.isSuccessful) {
                val msg = when (resp.code) {
                    401, 403 -> "Syncthing rejected the API key (${resp.code}). Copy the API Key from Syncthing-Fork -> Settings -> Web GUI."
                    else -> body.trim().ifBlank { resp.message.ifBlank { "HTTP ${resp.code}" } }
                }
                throw SyncthingApiException(resp.code, msg)
            }
            return body
        }
    }

    private fun encodeParam(value: String): String =
        URLEncoder.encode(value, StandardCharsets.UTF_8.name())

    private fun encodePathSegment(value: String): String =
        URLEncoder.encode(value, StandardCharsets.UTF_8.name()).replace("+", "%20")
}
