package dev.savehub.companion.core

import com.sun.net.httpserver.HttpServer
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.InetSocketAddress
import java.nio.charset.StandardCharsets
import java.util.zip.GZIPInputStream

private class MemoryStore(val files: MutableMap<String, Pair<ByteArray, Long>> = mutableMapOf()) : DirectFileStore {
    override suspend fun listFiles(): List<LocalSyncFile> = files.map { (rel, v) ->
        LocalSyncFile(rel, v.first.size.toLong(), v.second, DirectSyncPaths.sha256Hex(v.first))
    }.sortedBy { it.relPath }

    override suspend fun readBytes(relPath: String): ByteArray = files.getValue(relPath).first

    override suspend fun writeBytes(relPath: String, data: ByteArray, mtimeSec: Long) {
        files[relPath] = data to mtimeSec
    }
}

class BackgroundEfficiencyTest {
    @Test
    fun localUnchangedIgnoresZeroByteAndNeedsEveryHashToMatch() {
        val a = LocalSyncFile("saves/a.srm", 3, 0, "aa")
        val zero = LocalSyncFile("saves/z.srm", 0, 0, "")
        assertTrue(DirectSyncEngine.localUnchanged(listOf(a, zero), mapOf("saves/a.srm" to "AA")))
        assertFalse(DirectSyncEngine.localUnchanged(listOf(a), mapOf("saves/a.srm" to "bb")))
        assertFalse(DirectSyncEngine.localUnchanged(listOf(a), emptyMap()))
    }

    @Test
    fun conditionalListingGzipUploadAndDeferral() = runTest {
        val hub = mutableMapOf<String, ByteArray>()
        var listCalls = 0
        var notModified = 0
        var gzipBodies = 0
        val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        server.createContext("/") { ex ->
            fun reply(code: Int, json: String) {
                val b = json.toByteArray(StandardCharsets.UTF_8)
                ex.responseHeaders.add("Content-Type", "application/json")
                ex.sendResponseHeaders(code, if (b.isEmpty()) -1 else b.size.toLong())
                ex.responseBody.use { it.write(b) }
            }
            val path = ex.requestURI.path
            when {
                ex.requestMethod == "GET" && path == "/api/companion/files" -> {
                    listCalls++
                    val body = hub.entries.sortedBy { it.key }.joinToString(",", "{\"files\":[", "]}") { (rel, b) ->
                        """{"rel_path":"$rel","sha256":"${DirectSyncPaths.sha256Hex(b)}","size":${b.size}}"""
                    }
                    val tag = "\"" + DirectSyncPaths.sha256Hex(body.toByteArray()).take(16) + "\""
                    ex.responseHeaders.add("ETag", tag)
                    ex.responseHeaders.add("X-SaveHub-Upload-Encoding", "gzip")
                    if (ex.requestHeaders.getFirst("If-None-Match") == tag) {
                        notModified++
                        ex.sendResponseHeaders(304, -1)
                        ex.close()
                    } else {
                        reply(200, body)
                    }
                }
                ex.requestMethod == "PUT" && path == "/api/companion/file" -> {
                    val rel = java.net.URLDecoder.decode(ex.requestURI.rawQuery.substringAfter("path=").substringBefore('&'), "UTF-8")
                    val raw = ex.requestBody.readBytes()
                    val bytes = if (ex.requestHeaders.getFirst("Content-Encoding") == "gzip") {
                        gzipBodies++
                        GZIPInputStream(raw.inputStream()).readBytes()
                    } else {
                        raw
                    }
                    hub[rel] = bytes
                    reply(200, """{"ok":true,"rel_path":"$rel","sha256":"${DirectSyncPaths.sha256Hex(bytes)}"}""")
                }
                else -> reply(404, """{"error":"unexpected"}""")
            }
        }
        server.start()
        try {
            val base = "http://127.0.0.1:${server.address.port}"
            val client = SaveHubClient()

            // First listing: full body, ETag, and the gzip upload capability.
            val first = client.listFilesIfChanged(base, "tok", "")
            assertNotNull(first.value)
            assertTrue(first.gzipUploads)
            // Same ETag: 304 with no body.
            val again = client.listFilesIfChanged(base, "tok", first.etag)
            assertNull(again.value)
            assertEquals(first.etag, again.etag)
            assertEquals(1, notModified)

            // A compressible save goes up gzipped; a fresh one is held back.
            val now = 1_000_000L
            val store = MemoryStore(
                mutableMapOf(
                    "saves/big.srm" to (ByteArray(32 * 1024) { 0xFF.toByte() } to now - 120),
                    "saves/fresh.srm" to ("still writing".toByteArray() to now - 5),
                ),
            )
            val out = DirectSyncEngine.execute(
                baseUrl = base, token = "tok", client = client, store = store,
                localFiles = store.listFiles(), remoteFiles = emptyList(), baselineHashes = emptyMap(),
                deferModifiedAfterSec = now - 20, gzipUploads = true,
            )
            assertTrue(out.succeeded)
            assertEquals(1, out.uploaded)
            assertEquals(1, out.deferred)
            assertEquals(1, gzipBodies)
            assertTrue(hub.getValue("saves/big.srm").all { it == 0xFF.toByte() })
            assertFalse("saves/fresh.srm" in out.updatedBaseline)

            // The listing changed, so the old ETag now gets a full body.
            assertNotNull(client.listFilesIfChanged(base, "tok", first.etag).value)
            assertEquals(3, listCalls)
        } finally {
            server.stop(0)
        }
    }
}
