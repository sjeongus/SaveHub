package dev.savehub.companion.core

import com.sun.net.httpserver.HttpServer
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.InetSocketAddress
import java.nio.charset.StandardCharsets

class PlanApplierTest {
    @Test
    fun applyExecutesInSafeOrderDeleteBeforeCreate() = runTest {
        val myId = "MYDEV11-AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG"
        val hubId = "HUB1111-AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG"
        val calls = mutableListOf<String>()

        var devicesJson = """[{"deviceID":"$myId","name":"Phone"}]"""
        val folders = linkedMapOf(
            "old-shared" to """{"id":"old-shared","label":"Old Shared","path":"/storage/emulated/0/RetroArch/saves","type":"sendreceive","paused":false,"devices":[{"deviceID":"$myId"},{"deviceID":"$hubId"}]}""",
        )

        val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        server.createContext("/") { ex ->
            val path = ex.requestURI.path
            val query = ex.requestURI.rawQuery
            val method = ex.requestMethod
            val key = ex.requestHeaders.getFirst("X-API-Key")
            val body = ex.requestBody.readBytes().toString(StandardCharsets.UTF_8)

            if (key != "st-key") {
                ex.sendResponseHeaders(403, -1)
                ex.close()
                return@createContext
            }

            calls += "$method $path${if (query != null) "?$query" else ""}"

            fun reply(code: Int, json: String) {
                val bytes = json.toByteArray(StandardCharsets.UTF_8)
                ex.responseHeaders.add("Content-Type", "application/json")
                ex.sendResponseHeaders(code, bytes.size.toLong())
                ex.responseBody.use { it.write(bytes) }
            }

            when {
                method == "GET" && path == "/rest/system/status" -> reply(200, """{"myID":"$myId"}""")
                method == "GET" && path == "/rest/system/version" -> reply(200, """{"version":"v1.28.0"}""")
                method == "GET" && path == "/rest/system/connections" -> reply(200, """{"connections":{}}""")
                method == "GET" && path == "/rest/config/devices" -> reply(200, devicesJson)
                method == "GET" && path == "/rest/config/defaults/device" -> reply(200, """{"addresses":["dynamic"],"compression":"metadata"}""")
                method == "POST" && path == "/rest/config/devices" -> {
                    assertTrue(body.contains(hubId))
                    devicesJson = """[{"deviceID":"$myId","name":"Phone"},{"deviceID":"$hubId","name":"SaveHub"}]"""
                    reply(200, "{}")
                }
                method == "GET" && path == "/rest/config/folders" -> reply(200, "[${folders.values.joinToString(",")}]")
                method == "GET" && path == "/rest/config/defaults/folder" -> reply(200, """{"id":"","path":"","rescanIntervalS":3600}""")
                method == "DELETE" && path == "/rest/config/folders/old-shared" -> {
                    folders.remove("old-shared")
                    reply(200, "{}")
                }
                method == "POST" && path == "/rest/config/folders" -> {
                    assertFalse("old-shared must be removed before creating new folder", folders.containsKey("old-shared"))
                    assertTrue(body.contains("savehub-thor-saves"))
                    folders["savehub-thor-saves"] = body
                    reply(200, "{}")
                }
                method == "POST" && path == "/rest/db/scan" -> reply(200, "{}")
                method == "GET" && path == "/rest/db/status" -> reply(200, """{"state":"idle"}""")
                else -> reply(404, """{"error":"unexpected $method $path"}""")
            }
        }
        server.start()
        try {
            val client = LocalSyncthingClient(
                hostOrUrl = "http://127.0.0.1:${server.address.port}",
                apiKey = "st-key",
                protocol = SyncthingProtocol.HTTP,
            )
            val plan = HubPlan(
                deviceId = "thor",
                deviceName = "AYN Thor",
                hubSyncthingId = hubId,
                hubName = "SaveHub",
                folders = listOf(
                    PlanFolder(
                        folderId = "savehub-thor-saves",
                        label = "SaveHub Thor Saves",
                        replacesFolderId = "old-shared",
                        suggestedPath = "/storage/emulated/0/RetroArch/saves",
                    ),
                ),
                removeFolders = listOf(
                    PlanRemove(folderId = "old-shared", label = "Old Shared", reason = "replaced"),
                ),
            )
            val initial = client.snapshot()
            val diff = PlanReconciler.reconcile(plan, initial)
            val outcome = PlanApplier.apply(diff, plan, client)

            assertTrue("Expected apply success, logs=${outcome.logs}", outcome.succeeded)
            val deleteIdx = calls.indexOf("DELETE /rest/config/folders/old-shared")
            val createIdx = calls.indexOf("POST /rest/config/folders")
            val addDevIdx = calls.indexOf("POST /rest/config/devices")
            val scanIdx = calls.indexOfFirst { it.startsWith("POST /rest/db/scan") }
            assertTrue(addDevIdx in 0 until deleteIdx)
            assertTrue(deleteIdx in 0 until createIdx)
            assertTrue(scanIdx > createIdx)
            assertEquals(listOf("savehub-thor-saves"), outcome.updatedSnapshot?.folders?.map { it.id })
        } finally {
            server.stop(0)
        }
    }

    @Test
    fun applyAbortsWithoutMutatingWhenPathMissing() = runTest {
        var mutated = false
        val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        server.createContext("/") { ex ->
            mutated = true
            ex.sendResponseHeaders(500, -1)
            ex.close()
        }
        server.start()
        try {
            val client = LocalSyncthingClient(
                hostOrUrl = "http://127.0.0.1:${server.address.port}",
                apiKey = "st-key",
                protocol = SyncthingProtocol.HTTP,
            )
            val plan = HubPlan(
                deviceId = "thor",
                deviceName = "AYN Thor",
                hubSyncthingId = "HUB1111",
                folders = listOf(PlanFolder(folderId = "need-path", label = "Need Path")),
            )
            val snap = LocalSyncthingSnapshot("MYID", "v1", emptyList(), emptyList(), emptyMap(), emptyMap())
            val diff = PlanReconciler.reconcile(plan, snap)
            val outcome = PlanApplier.apply(diff, plan, client)

            assertFalse(outcome.succeeded)
            assertFalse(mutated)
            assertTrue(outcome.error!!.contains("need-path"))
        } finally {
            server.stop(0)
        }
    }
}
