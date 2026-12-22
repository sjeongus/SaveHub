package dev.savehub.companion.core

import com.sun.net.httpserver.HttpServer
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File
import java.net.InetSocketAddress
import java.net.URLDecoder
import java.nio.charset.StandardCharsets

private class JvmDirectoryFileStore(
    private val dir: File,
    private val roots: List<DirectRoot> = emptyList(),
) : DirectFileStore {
    override suspend fun listFiles(): List<LocalSyncFile> {
        if (!dir.exists()) return emptyList()
        val out = mutableListOf<LocalSyncFile>()
        dir.walkTopDown().forEach { f ->
            if (!f.isFile) return@forEach
            val rel = f.relativeTo(dir).path.replace('\\', '/')
            if (DirectSyncPaths.shouldIgnorePath(rel)) return@forEach
            if (roots.isNotEmpty() && roots.all { DirectSyncPaths.isAppRootScopedToSaveDirs(it) }) {
                val top = rel.substringBefore('/')
                if (top != "saves" && top != "states") return@forEach
            }
            val bytes = f.readBytes()
            out += LocalSyncFile(
                relPath = rel,
                size = bytes.size.toLong(),
                mtimeSec = f.lastModified() / 1000L,
                sha256 = DirectSyncPaths.sha256Hex(bytes),
            )
        }
        return out.sortedBy { it.relPath }
    }

    override suspend fun readBytes(relPath: String): ByteArray =
        File(dir, relPath).readBytes()

    override suspend fun writeBytes(relPath: String, data: ByteArray, mtimeSec: Long) {
        val target = File(dir, relPath)
        target.parentFile?.mkdirs()
        target.writeBytes(data)
        if (mtimeSec > 0L) {
            target.setLastModified(mtimeSec * 1000L)
        }
    }
}

class DirectSyncEngineTest {
    @get:Rule
    val tmp = TemporaryFolder()

    @Test
    fun ignoresNoiseAndScopesAppRootsToSavesAndStates() = runTest {
        val dir = tmp.newFolder("scoped")
        File(dir, "saves/mGBA/Emerald.srm").apply { parentFile.mkdirs(); writeBytes("SAVE".toByteArray()) }
        File(dir, "states/mGBA/Emerald.state1").apply { parentFile.mkdirs(); writeBytes("STATE".toByteArray()) }
        File(dir, "assets/bg.png").apply { parentFile.mkdirs(); writeBytes("IMG".toByteArray()) }
        File(dir, "roms/Emerald.gba").apply { parentFile.mkdirs(); writeBytes("ROM".toByteArray()) }
        File(dir, "pokedaisy-backups/old.sav").apply { parentFile.mkdirs(); writeBytes("BAK".toByteArray()) }
        File(dir, "saves/mGBA/Emerald.sync-conflict-20260101-120000-ABCDEFG.srm").apply { writeBytes("CONF".toByteArray()) }

        val store = JvmDirectoryFileStore(
            dir,
            roots = listOf(DirectRoot(id = "ra", label = "RetroArch", app = "retroarch", subPath = "")),
        )
        val files = store.listFiles()
        assertEquals(
            listOf("saves/mGBA/Emerald.srm", "states/mGBA/Emerald.state1"),
            files.map { it.relPath },
        )
    }

    @Test
    fun fullDirectSyncRoundtripUploadDownloadUpdateConflictAndIdempotency() = runTest {
        val deviceDir = tmp.newFolder("device")
        val hubDir = tmp.newFolder("hub")

        // Seed 1 local-only save, 1 zero-byte save, and 1 hub-only save.
        val localOnlyBytes = "LOCAL-NEW-SAVE".toByteArray()
        val hubOnlyBytes = "HUB-ONLY-SAVE".toByteArray()
        File(deviceDir, "saves/mGBA/LocalOnly.srm").apply { parentFile.mkdirs(); writeBytes(localOnlyBytes) }
        File(deviceDir, "saves/mGBA/Zero.srm").apply { parentFile.mkdirs(); writeBytes(ByteArray(0)) }
        File(hubDir, "saves/mGBA/HubOnly.srm").apply { parentFile.mkdirs(); writeBytes(hubOnlyBytes) }

        var conflictDetected = false
        var conflictUploads = 0
        val waiting = mutableMapOf<String, String>()
        var reportsConflicts = false
        val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        server.createContext("/") { ex ->
            val path = ex.requestURI.path
            val method = ex.requestMethod
            val query = ex.requestURI.rawQuery.orEmpty().split("&")
                .mapNotNull { kv ->
                    val idx = kv.indexOf('=')
                    if (idx <= 0) null
                    else URLDecoder.decode(kv.substring(0, idx), "UTF-8") to URLDecoder.decode(kv.substring(idx + 1), "UTF-8")
                }.toMap()

            fun reply(code: Int, json: String) {
                val b = json.toByteArray(StandardCharsets.UTF_8)
                ex.responseHeaders.add("Content-Type", "application/json")
                ex.sendResponseHeaders(code, b.size.toLong())
                ex.responseBody.use { it.write(b) }
            }

            when {
                method == "GET" && path == "/api/companion/files" -> {
                    val items = hubDir.walkTopDown().filter { it.isFile && !it.name.contains(".sync-conflict-") }.map { f ->
                        val rel = f.relativeTo(hubDir).path.replace('\\', '/')
                        val bytes = f.readBytes()
                        val sha = DirectSyncPaths.sha256Hex(bytes)
                        """{"rel_path":"$rel","sha256":"$sha","size":${bytes.size},"mtime":${f.lastModified() / 1000L}${if (reportsConflicts) ""","conflicts":[${waiting[rel]?.let { "\"$it\"" }.orEmpty()}]""" else ""}}"""
                    }.toList()
                    reply(200, """{"device_id":"rp5","files":[${items.joinToString(",")}]}""")
                }
                method == "GET" && path == "/api/companion/file" -> {
                    val rel = query["path"].orEmpty()
                    val f = File(hubDir, rel)
                    val bytes = f.readBytes()
                    ex.responseHeaders.add("X-SaveHub-SHA256", DirectSyncPaths.sha256Hex(bytes))
                    ex.responseHeaders.add("X-SaveHub-Mtime", (f.lastModified() / 1000L).toString())
                    ex.sendResponseHeaders(200, bytes.size.toLong())
                    ex.responseBody.use { it.write(bytes) }
                }
                method == "PUT" && path == "/api/companion/file" -> {
                    val rel = query["path"].orEmpty()
                    val base = query["base_sha256"].orEmpty()
                    val bodyBytes = ex.requestBody.readBytes()
                    val sha = DirectSyncPaths.sha256Hex(bodyBytes)
                    val target = File(hubDir, rel)
                    if (target.exists()) {
                        val existingSha = DirectSyncPaths.sha256Hex(target.readBytes())
                        if (existingSha != sha && !existingSha.equals(base, ignoreCase = true)) {
                            conflictDetected = true
                            conflictUploads++
                            waiting[rel] = sha
                            val confRel = "$rel.sync-conflict-20261218-010203-ANDROID"
                            File(hubDir, confRel).writeBytes(bodyBytes)
                            reply(409, """{"ok":false,"conflict":true,"rel_path":"$rel","conflict_path":"$confRel","sha256":"$sha","hub_sha256":"$existingSha","outcome":"conflict_copy"}""")
                            return@createContext
                        }
                    }
                    target.parentFile?.mkdirs()
                    target.writeBytes(bodyBytes)
                    reply(200, """{"ok":true,"rel_path":"$rel","sha256":"$sha","outcome":"promoted"}""")
                }
                else -> reply(404, """{"error":"unexpected"}""")
            }
        }
        server.start()
        try {
            val baseUrl = "http://127.0.0.1:${server.address.port}"
            val client = SaveHubClient()
            val store = JvmDirectoryFileStore(deviceDir)

            // Pass 1: uploads LocalOnly, downloads HubOnly, skips Zero.
            val out1 = DirectSyncEngine.sync(baseUrl, "tok", client, store, emptyMap())
            assertTrue(out1.succeeded)
            assertEquals(1, out1.uploaded)
            assertEquals(1, out1.downloaded)
            assertEquals(0, out1.conflicts)
            assertTrue(File(hubDir, "saves/mGBA/LocalOnly.srm").readBytes().contentEquals(localOnlyBytes))
            assertTrue(File(deviceDir, "saves/mGBA/HubOnly.srm").readBytes().contentEquals(hubOnlyBytes))
            assertFalse(File(hubDir, "saves/mGBA/Zero.srm").exists())

            // Pass 2 (idempotent): 0 uploads, 0 downloads, 2 unchanged.
            val out2 = DirectSyncEngine.sync(baseUrl, "tok", client, store, out1.updatedBaseline)
            assertTrue(out2.succeeded)
            assertEquals(0, out2.uploaded)
            assertEquals(0, out2.downloaded)
            assertEquals(2, out2.unchanged)

            // Pass 3: update LocalOnly cleanly when hub matches baseline.
            val localV2 = "LOCAL-V2-SAVE".toByteArray()
            File(deviceDir, "saves/mGBA/LocalOnly.srm").writeBytes(localV2)
            val out3 = DirectSyncEngine.sync(baseUrl, "tok", client, store, out2.updatedBaseline)
            assertTrue(out3.succeeded)
            assertEquals(1, out3.uploaded)
            assertEquals(0, out3.conflicts)
            assertTrue(File(hubDir, "saves/mGBA/LocalOnly.srm").readBytes().contentEquals(localV2))

            // Pass 4: offline divergence -> both device & hub edit HubOnly independently -> 409 conflict without losing either file.
            val deviceDiverged = "DEVICE-OFFLINE-EDIT".toByteArray()
            val hubDiverged = "HUB-NEWER-EDIT".toByteArray()
            File(deviceDir, "saves/mGBA/HubOnly.srm").writeBytes(deviceDiverged)
            File(hubDir, "saves/mGBA/HubOnly.srm").writeBytes(hubDiverged)

            val out4 = DirectSyncEngine.sync(baseUrl, "tok", client, store, out3.updatedBaseline)
            assertTrue(out4.succeeded)
            assertEquals(1, out4.conflicts)
            assertTrue(conflictDetected)
            assertTrue(File(hubDir, "saves/mGBA/HubOnly.srm").readBytes().contentEquals(hubDiverged))
            assertTrue(File(deviceDir, "saves/mGBA/HubOnly.srm").readBytes().contentEquals(deviceDiverged))

            // An older hub can't say when it's settled, so the phone's save is never replaced.
            val old = DirectSyncEngine.sync(baseUrl, "tok", client, store, out4.updatedBaseline)
            assertEquals(1, old.conflicts)
            assertEquals(0, old.downloaded)

            // A hub that can: the version is sent once, then left alone while it waits.
            waiting.clear()
            reportsConflicts = true
            conflictUploads = 0
            var last = DirectSyncEngine.sync(baseUrl, "tok", client, store, old.updatedBaseline)
            assertEquals(1, last.conflicts)
            repeat(2) {
                last = DirectSyncEngine.sync(baseUrl, "tok", client, store, last.updatedBaseline)
                assertEquals(1, last.waitingForChoice)
                assertEquals(0, last.downloaded)
            }
            assertEquals(1, conflictUploads)
            assertTrue(DirectSyncEngine.localUnchanged(store.listFiles().filter { it.size > 0 }, last.updatedBaseline))
            assertTrue(File(deviceDir, "saves/mGBA/HubOnly.srm").readBytes().contentEquals(deviceDiverged))

            // Playing on meanwhile sends the newer version too.
            val playedOn = "DEVICE-PLAYED-ON".toByteArray()
            File(deviceDir, "saves/mGBA/HubOnly.srm").writeBytes(playedOn)
            last = DirectSyncEngine.sync(baseUrl, "tok", client, store, last.updatedBaseline)
            assertEquals(2, conflictUploads)

            // Settled in favour of SaveHub's version: the phone gets it.
            waiting.clear()
            last = DirectSyncEngine.sync(baseUrl, "tok", client, store, last.updatedBaseline)
            assertEquals(1, last.downloaded)
            assertEquals(0, last.conflicts)
            assertTrue(File(deviceDir, "saves/mGBA/HubOnly.srm").readBytes().contentEquals(hubDiverged))
        } finally {
            server.stop(0)
        }
    }
}
