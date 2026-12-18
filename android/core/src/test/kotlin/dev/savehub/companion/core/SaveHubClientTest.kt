package dev.savehub.companion.core

import com.sun.net.httpserver.HttpServer
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.InetSocketAddress
import java.nio.charset.StandardCharsets

class SaveHubClientTest {
    @Test
    fun healthPairPlanReportAndErrorParsing() = runTest {
        var healthMode = "ok"
        var lastAuthHeader = ""
        var lastReportBody = ""

        val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        server.createContext("/") { ex ->
            val path = ex.requestURI.path
            val method = ex.requestMethod
            val body = ex.requestBody.readBytes().toString(StandardCharsets.UTF_8)

            fun reply(code: Int, json: String) {
                val bytes = json.toByteArray(StandardCharsets.UTF_8)
                ex.responseHeaders.add("Content-Type", "application/json")
                ex.sendResponseHeaders(code, bytes.size.toLong())
                ex.responseBody.use { it.write(bytes) }
            }

            when {
                method == "GET" && path == "/api/health" -> {
                    if (healthMode == "ok") {
                        reply(200, """{"status":"ok","sqlite":"ok","syncthing":"ok"}""")
                    } else {
                        reply(503, """{"status":"degraded","sqlite":"ok","syncthing":"not configured"}""")
                    }
                }
                method == "POST" && path == "/api/companion/pair" -> {
                    if (body.contains("000000")) {
                        reply(401, """{"error":"pairing code is invalid or expired"}""")
                    } else {
                        reply(200, """{"token":"tok-abc","device_id":"thor","device_name":"AYN Thor"}""")
                    }
                }
                method == "GET" && path == "/api/companion/plan" -> {
                    lastAuthHeader = ex.requestHeaders.getFirst("Authorization") ?: ""
                    reply(
                        200,
                        """{"device_id":"thor","device_name":"AYN Thor","hub_syncthing_id":"HUB1111","hub_name":"SaveHub","folders":[{"folder_id":"fld-1","label":"RetroArch","suggested_path":"/storage/emulated/0/RetroArch"}],"remove_folders":[],"apps":["retroarch"],"systems":["gba"],"games_count":5,"open_conflicts":1,"split_pending":false,"syncthing_ok":true}""",
                    )
                }
                method == "POST" && path == "/api/companion/report" -> {
                    lastAuthHeader = ex.requestHeaders.getFirst("Authorization") ?: ""
                    lastReportBody = body
                    reply(200, """{"ok":true}""")
                }
                else -> reply(404, """{"error":"not found"}""")
            }
        }
        server.start()
        try {
            val baseUrl = "127.0.0.1:${server.address.port}"
            val client = SaveHubClient()

            val h1 = client.checkHealth(baseUrl).getOrThrow()
            assertTrue(h1.isHealthy)
            assertTrue(h1.isReachable)

            healthMode = "degraded"
            val h2 = client.checkHealth(baseUrl).getOrThrow()
            assertFalse(h2.isHealthy)
            assertTrue(h2.isReachable)
            assertEquals("not configured", h2.syncthing)

            var err: SaveHubApiException? = null
            try {
                client.pair(baseUrl, PairRequest(code = "000000"))
            } catch (e: SaveHubApiException) {
                err = e
            }
            assertEquals(401, err?.statusCode)
            assertEquals("pairing code is invalid or expired", err?.message)

            val paired = client.pair(baseUrl, PairRequest(code = "123456", model = "AYN Thor", osVersion = "15"))
            assertEquals("tok-abc", paired.token)
            assertEquals("thor", paired.deviceId)

            val plan = client.fetchPlan(baseUrl, paired.token)
            assertEquals("Bearer tok-abc", lastAuthHeader)
            assertEquals("HUB1111", plan.hubSyncthingId)
            assertEquals(5, plan.gamesCount)
            assertEquals(1, plan.openConflicts)
            assertEquals(listOf("gba"), plan.systems)

            val reported = client.sendReport(
                baseUrl,
                paired.token,
                ReportPayload(
                    installedPackages = listOf("com.retroarch.aarch64"),
                    localFolders = listOf(LocalFolderReport(id = "fld-1", path = "/storage/emulated/0/RetroArch", state = "idle")),
                    log = listOf("Applied folder fld-1"),
                    model = "AYN Thor",
                    osVersion = "15",
                ),
            )
            assertTrue(reported)
            assertTrue(lastReportBody.contains("com.retroarch.aarch64"))
        } finally {
            server.stop(0)
        }
    }
}
