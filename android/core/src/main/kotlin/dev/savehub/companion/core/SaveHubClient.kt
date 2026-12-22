package dev.savehub.companion.core

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.util.zip.GZIPOutputStream
import java.net.URLEncoder
import java.nio.charset.StandardCharsets
import java.util.concurrent.TimeUnit

class SaveHubApiException(
    val statusCode: Int,
    override val message: String,
) : IOException(message)

@Serializable
private data class ApiErrorBody(
    val error: String = "",
)

@Serializable
private data class OkBody(
    val ok: Boolean = false,
)

@Serializable
private data class SyncModeBody(
    @SerialName("sync_mode")
    val syncMode: String,
)

/** A conditional GET result: [value] is null when the hub answered 304 Not Modified. */
data class Conditional<T>(
    val value: T?,
    val etag: String,
    /** The hub accepts gzip-encoded uploads (files listing only). */
    val gzipUploads: Boolean = false,
) {
    val notModified: Boolean get() = value == null
}

class SaveHubClient(
    private val httpClient: OkHttpClient = defaultClient(),
    private val json: Json = defaultJson,
) {
    companion object {
        private val JSON_MEDIA = "application/json; charset=utf-8".toMediaType()
        private val OCTET_MEDIA = "application/octet-stream".toMediaType()

        val defaultJson: Json = Json {
            ignoreUnknownKeys = true
            encodeDefaults = true
        }

        fun defaultClient(): OkHttpClient = OkHttpClient.Builder()
            .connectTimeout(10, TimeUnit.SECONDS)
            .readTimeout(30, TimeUnit.SECONDS)
            .writeTimeout(30, TimeUnit.SECONDS)
            .build()

        fun normalizeBaseUrl(rawUrl: String): String {
            val trimmed = rawUrl.trim().trimEnd('/')
            if (trimmed.isEmpty()) return ""
            return if (trimmed.startsWith("http://", ignoreCase = true) ||
                trimmed.startsWith("https://", ignoreCase = true)
            ) {
                trimmed
            } else {
                "http://$trimmed"
            }
        }
    }

    suspend fun checkHealth(baseUrl: String): Result<HubHealth> = withContext(Dispatchers.IO) {
        runCatching {
            val root = normalizeBaseUrl(baseUrl)
            require(root.isNotEmpty()) { "Enter a SaveHub URL" }
            val req = Request.Builder()
                .url("$root/api/health")
                .get()
                .build()
            httpClient.newCall(req).execute().use { resp ->
                val body = resp.body.string()
                // /api/health returns 503 when Syncthing on the hub is degraded, while SQLite is still "ok"
                if (resp.code != 200 && resp.code != 503) {
                    throw SaveHubApiException(resp.code, parseErrorMessage(body, resp.message))
                }
                val parsed = runCatching { json.decodeFromString<HubHealth>(body) }.getOrNull()
                parsed ?: throw SaveHubApiException(
                    resp.code,
                    if (resp.code == 200) "Unexpected health response" else "HTTP ${resp.code}: ${resp.message}",
                )
            }
        }
    }

    suspend fun pair(baseUrl: String, request: PairRequest): PairResponse = withContext(Dispatchers.IO) {
        val root = normalizeBaseUrl(baseUrl)
        require(root.isNotEmpty()) { "Enter a SaveHub URL" }
        val payload = json.encodeToString(PairRequest.serializer(), request)
        val req = Request.Builder()
            .url("$root/api/companion/pair")
            .post(payload.toRequestBody(JSON_MEDIA))
            .build()
        executeJson(req) { json.decodeFromString(PairResponse.serializer(), it) }
    }

    suspend fun fetchPlan(baseUrl: String, token: String): HubPlan = withContext(Dispatchers.IO) {
        val root = normalizeBaseUrl(baseUrl)
        require(root.isNotEmpty()) { "SaveHub URL is not configured" }
        require(token.isNotBlank()) { "App is not paired" }
        val req = Request.Builder()
            .url("$root/api/companion/plan")
            .header("Authorization", "Bearer $token")
            .get()
            .build()
        executeJson(req) { json.decodeFromString(HubPlan.serializer(), it) }
    }

    suspend fun sendReport(baseUrl: String, token: String, report: ReportPayload): Boolean = withContext(Dispatchers.IO) {
        val root = normalizeBaseUrl(baseUrl)
        require(root.isNotEmpty()) { "SaveHub URL is not configured" }
        require(token.isNotBlank()) { "App is not paired" }
        val payload = json.encodeToString(ReportPayload.serializer(), report)
        val req = Request.Builder()
            .url("$root/api/companion/report")
            .header("Authorization", "Bearer $token")
            .post(payload.toRequestBody(JSON_MEDIA))
            .build()
        executeJson(req) { json.decodeFromString(OkBody.serializer(), it).ok }
    }

    suspend fun setSyncMode(baseUrl: String, token: String, mode: SyncMode): Boolean = withContext(Dispatchers.IO) {
        val root = normalizeBaseUrl(baseUrl)
        require(root.isNotEmpty()) { "SaveHub URL is not configured" }
        require(token.isNotBlank()) { "App is not paired" }
        val payload = json.encodeToString(SyncModeBody.serializer(), SyncModeBody(mode.wireValue))
        val req = Request.Builder()
            .url("$root/api/companion/mode")
            .header("Authorization", "Bearer $token")
            .put(payload.toRequestBody(JSON_MEDIA))
            .build()
        executeJson(req) { json.decodeFromString(OkBody.serializer(), it).ok }
    }

    suspend fun listFiles(baseUrl: String, token: String): RemoteFilesResponse = withContext(Dispatchers.IO) {
        val root = normalizeBaseUrl(baseUrl)
        require(root.isNotEmpty()) { "SaveHub URL is not configured" }
        require(token.isNotBlank()) { "App is not paired" }
        val req = Request.Builder()
            .url("$root/api/companion/files")
            .header("Authorization", "Bearer $token")
            .get()
            .build()
        executeJson(req) { json.decodeFromString(RemoteFilesResponse.serializer(), it) }
    }

    /**
     * Fetches the plan unless it still matches [etag]. A 304 costs a few
     * hundred bytes, which is what makes background polling cheap.
     */
    suspend fun fetchPlanIfChanged(baseUrl: String, token: String, etag: String): Conditional<HubPlan> =
        withContext(Dispatchers.IO) {
            conditionalGet(baseUrl, token, "/api/companion/plan", etag) {
                json.decodeFromString(HubPlan.serializer(), it)
            }
        }

    /** Lists the hub's copy of this device's saves unless it still matches [etag]. */
    suspend fun listFilesIfChanged(baseUrl: String, token: String, etag: String): Conditional<RemoteFilesResponse> =
        withContext(Dispatchers.IO) {
            conditionalGet(baseUrl, token, "/api/companion/files", etag) {
                json.decodeFromString(RemoteFilesResponse.serializer(), it)
            }
        }

    private fun <T> conditionalGet(
        baseUrl: String,
        token: String,
        path: String,
        etag: String,
        parse: (String) -> T,
    ): Conditional<T> {
        val root = normalizeBaseUrl(baseUrl)
        require(root.isNotEmpty()) { "SaveHub URL is not configured" }
        require(token.isNotBlank()) { "App is not paired" }
        val req = Request.Builder()
            .url("$root$path")
            .header("Authorization", "Bearer $token")
            .apply { if (etag.isNotBlank()) header("If-None-Match", etag) }
            .get()
            .build()
        httpClient.newCall(req).execute().use { resp ->
            val gzipUploads = resp.header("X-SaveHub-Upload-Encoding").orEmpty().contains("gzip", ignoreCase = true)
            if (resp.code == 304) {
                return Conditional(null, resp.header("ETag") ?: etag, gzipUploads)
            }
            val body = resp.body.string()
            if (!resp.isSuccessful) {
                throw SaveHubApiException(resp.code, parseErrorMessage(body, resp.message))
            }
            return Conditional(parse(body), resp.header("ETag").orEmpty(), gzipUploads)
        }
    }

    suspend fun downloadFile(baseUrl: String, token: String, relPath: String): Pair<ByteArray, Long> =
        withContext(Dispatchers.IO) {
            val root = normalizeBaseUrl(baseUrl)
            require(root.isNotEmpty()) { "SaveHub URL is not configured" }
            require(token.isNotBlank()) { "App is not paired" }
            val req = Request.Builder()
                .url("$root/api/companion/file?path=${encodeParam(relPath)}")
                .header("Authorization", "Bearer $token")
                .get()
                .build()
            httpClient.newCall(req).execute().use { resp ->
                if (!resp.isSuccessful) {
                    val body = resp.body.string()
                    throw SaveHubApiException(resp.code, parseErrorMessage(body, resp.message))
                }
                val bytes = resp.body.bytes()
                val expectedSha = resp.header("X-SaveHub-SHA256")?.trim().orEmpty()
                if (expectedSha.isNotEmpty()) {
                    val actualSha = DirectSyncPaths.sha256Hex(bytes)
                    if (!actualSha.equals(expectedSha, ignoreCase = true)) {
                        throw IOException("Downloaded file checksum mismatch for $relPath")
                    }
                }
                val mtime = resp.header("X-SaveHub-Mtime")?.trim()?.toLongOrNull() ?: 0L
                bytes to mtime
            }
        }

    suspend fun uploadFile(
        baseUrl: String,
        token: String,
        relPath: String,
        bytes: ByteArray,
        mtimeSec: Long = 0L,
        baseSha256: String = "",
        gzip: Boolean = false,
    ): UploadFileResponse = withContext(Dispatchers.IO) {
        val root = normalizeBaseUrl(baseUrl)
        require(root.isNotEmpty()) { "SaveHub URL is not configured" }
        require(token.isNotBlank()) { "App is not paired" }
        val qs = buildString {
            append("path=").append(encodeParam(relPath))
            if (mtimeSec > 0L) append("&mtime=").append(mtimeSec)
            if (baseSha256.isNotBlank()) append("&base_sha256=").append(encodeParam(baseSha256))
        }
        // Saves are often mostly zeros or 0xFF and shrink a lot; already-compressed
        // states don't, so only send gzip when it actually saves data.
        val packed = if (gzip && bytes.size >= 1024) gzipBytes(bytes).takeIf { it.size < bytes.size * 9 / 10 } else null
        val req = Request.Builder()
            .url("$root/api/companion/file?$qs")
            .header("Authorization", "Bearer $token")
            .apply { if (packed != null) header("Content-Encoding", "gzip") }
            .put((packed ?: bytes).toRequestBody(OCTET_MEDIA))
            .build()
        httpClient.newCall(req).execute().use { resp ->
            val body = resp.body.string()
            // 409 Conflict carries structured UploadFileResponse (conflict=true, conflict_path, hub_sha256)
            if (!resp.isSuccessful && resp.code != 409) {
                throw SaveHubApiException(resp.code, parseErrorMessage(body, resp.message))
            }
            val parsed = runCatching { json.decodeFromString(UploadFileResponse.serializer(), body) }.getOrNull()
            parsed ?: throw SaveHubApiException(resp.code, parseErrorMessage(body, resp.message))
        }
    }

    private inline fun <T> executeJson(req: Request, parser: (String) -> T): T {
        httpClient.newCall(req).execute().use { resp ->
            val body = resp.body.string()
            if (!resp.isSuccessful) {
                throw SaveHubApiException(resp.code, parseErrorMessage(body, resp.message))
            }
            return parser(body)
        }
    }

    private fun parseErrorMessage(body: String, fallback: String): String {
        val decoded = runCatching { json.decodeFromString<ApiErrorBody>(body).error }.getOrNull()
        return decoded?.takeIf { it.isNotBlank() } ?: fallback.ifBlank { "Request failed" }
    }

    private fun gzipBytes(bytes: ByteArray): ByteArray {
        val out = ByteArrayOutputStream(bytes.size / 4 + 64)
        GZIPOutputStream(out).use { it.write(bytes) }
        return out.toByteArray()
    }

    private fun encodeParam(value: String): String =
        URLEncoder.encode(value, StandardCharsets.UTF_8.name())
}
