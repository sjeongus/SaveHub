package dev.savehub.companion.data

import android.content.Context
import android.net.Uri
import android.provider.DocumentsContract
import dev.savehub.companion.core.DirectFileStore
import dev.savehub.companion.core.DirectRoot
import dev.savehub.companion.core.DirectSyncPaths
import dev.savehub.companion.core.LocalSyncFile
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.FileNotFoundException
import java.io.IOException
import java.security.MessageDigest

class SafDirectFileStore(
    private val context: Context,
    private val roots: List<DirectRoot>,
    private val grantedUris: Map<String, String>,
) : DirectFileStore {

    private data class BoundRoot(
        val root: DirectRoot,
        val treeUri: Uri,
        val rootDocId: String,
    )

    private data class ChildEntry(
        val docId: String,
        val name: String,
        val mimeType: String,
        val lastModifiedMs: Long,
    )

    private val resolver = context.contentResolver

    private fun boundRoots(): List<BoundRoot> = roots.mapNotNull { r ->
        val rawUri = grantedUris[r.id]?.takeIf { it.isNotBlank() } ?: return@mapNotNull null
        val uri = runCatching { Uri.parse(rawUri) }.getOrNull() ?: return@mapNotNull null
        val docId = runCatching { DocumentsContract.getTreeDocumentId(uri) }.getOrNull() ?: return@mapNotNull null
        BoundRoot(r, uri, docId)
    }

    override suspend fun listFiles(): List<LocalSyncFile> = withContext(Dispatchers.IO) {
        val byPath = linkedMapOf<String, LocalSyncFile>()
        for (br in boundRoots()) {
            val scopedToSaves = DirectSyncPaths.isAppRootScopedToSaveDirs(br.root)
            walkDir(br, br.rootDocId, relPrefix = "", depth = 0, scopedToSaves = scopedToSaves, out = byPath)
        }
        byPath.values.sortedBy { it.relPath }
    }

    private fun walkDir(
        br: BoundRoot,
        parentDocId: String,
        relPrefix: String,
        depth: Int,
        scopedToSaves: Boolean,
        out: MutableMap<String, LocalSyncFile>,
    ) {
        for (child in queryChildren(br.treeUri, parentDocId)) {
            val childTreeRel = if (relPrefix.isEmpty()) child.name else "$relPrefix/${child.name}"
            if (child.mimeType == DocumentsContract.Document.MIME_TYPE_DIR) {
                if (depth == 0 && scopedToSaves) {
                    val lower = child.name.lowercase()
                    if (lower != "saves" && lower != "states") continue
                }
                if (DirectSyncPaths.shouldIgnorePath("$childTreeRel/placeholder")) continue
                walkDir(br, child.docId, childTreeRel, depth + 1, scopedToSaves, out)
            } else {
                val sub = br.root.subPath.trim('/')
                val devRel = if (sub.isEmpty()) childTreeRel else "$sub/$childTreeRel"
                if (DirectSyncPaths.shouldIgnorePath(devRel)) continue

                val docUri = DocumentsContract.buildDocumentUriUsingTree(br.treeUri, child.docId)
                val (sha, byteCount) = hashDocument(docUri) ?: continue
                out[devRel] = LocalSyncFile(
                    relPath = devRel,
                    size = byteCount,
                    mtimeSec = child.lastModifiedMs / 1000L,
                    sha256 = sha,
                )
            }
        }
    }

    override suspend fun readBytes(relPath: String): ByteArray = withContext(Dispatchers.IO) {
        val (br, treeRel) = resolveRootForRel(relPath)
            ?: throw FileNotFoundException("No granted Android folder covers $relPath")
        val docId = findExistingPath(br.treeUri, br.rootDocId, treeRel.split('/').filter { it.isNotEmpty() })
            ?: throw FileNotFoundException("File not found in granted folder: $relPath")
        val docUri = DocumentsContract.buildDocumentUriUsingTree(br.treeUri, docId)
        resolver.openInputStream(docUri)?.use { it.readBytes() }
            ?: throw IOException("Could not open $relPath for reading")
    }

    override suspend fun writeBytes(relPath: String, data: ByteArray, mtimeSec: Long) = withContext(Dispatchers.IO) {
        val (br, treeRel) = resolveRootForRel(relPath)
            ?: throw IOException("Grant folder access first to save $relPath")
        val segments = treeRel.split('/').filter { it.isNotEmpty() }
        if (segments.isEmpty()) throw IOException("Invalid target path: $relPath")

        var currentDocId = br.rootDocId
        for (i in 0 until segments.lastIndex) {
            val dirName = segments[i]
            val existing = queryChildren(br.treeUri, currentDocId)
                .firstOrNull { it.name.equals(dirName, ignoreCase = false) && it.mimeType == DocumentsContract.Document.MIME_TYPE_DIR }
                ?: queryChildren(br.treeUri, currentDocId)
                    .firstOrNull { it.name.equals(dirName, ignoreCase = true) && it.mimeType == DocumentsContract.Document.MIME_TYPE_DIR }
            currentDocId = if (existing != null) {
                existing.docId
            } else {
                val parentUri = DocumentsContract.buildDocumentUriUsingTree(br.treeUri, currentDocId)
                val created = DocumentsContract.createDocument(
                    resolver,
                    parentUri,
                    DocumentsContract.Document.MIME_TYPE_DIR,
                    dirName,
                ) ?: throw IOException("Could not create directory $dirName in granted folder")
                DocumentsContract.getDocumentId(created)
            }
        }

        val fileName = segments.last()
        val existingFile = queryChildren(br.treeUri, currentDocId)
            .firstOrNull { it.name == fileName && it.mimeType != DocumentsContract.Document.MIME_TYPE_DIR }
        val targetUri = if (existingFile != null) {
            DocumentsContract.buildDocumentUriUsingTree(br.treeUri, existingFile.docId)
        } else {
            val parentUri = DocumentsContract.buildDocumentUriUsingTree(br.treeUri, currentDocId)
            DocumentsContract.createDocument(resolver, parentUri, "application/octet-stream", fileName)
                ?: throw IOException("Could not create file $fileName in granted folder")
        }

        val outStream = runCatching { resolver.openOutputStream(targetUri, "wt") }.getOrNull()
            ?: resolver.openOutputStream(targetUri, "w")
            ?: throw IOException("Could not open $fileName for writing")
        outStream.use { stream ->
            stream.write(data)
            stream.flush()
        }
    }

    private fun resolveRootForRel(relPath: String): Pair<BoundRoot, String>? {
        val norm = relPath.trim().replace('\\', '/').trim('/')
        val candidates = boundRoots().sortedByDescending { it.root.subPath.trim('/').length }
        for (br in candidates) {
            val sub = br.root.subPath.trim('/')
            when {
                sub.isEmpty() -> return br to norm
                norm.startsWith("$sub/") -> return br to norm.removePrefix("$sub/")
            }
        }
        return null
    }

    private fun findExistingPath(treeUri: Uri, startDocId: String, segments: List<String>): String? {
        var cur = startDocId
        for (i in segments.indices) {
            val seg = segments[i]
            val expectDir = i < segments.lastIndex
            val children = queryChildren(treeUri, cur)
            val match = children.firstOrNull {
                it.name == seg && ((it.mimeType == DocumentsContract.Document.MIME_TYPE_DIR) == expectDir)
            } ?: return null
            cur = match.docId
        }
        return cur
    }

    private fun queryChildren(treeUri: Uri, parentDocId: String): List<ChildEntry> {
        val childrenUri = DocumentsContract.buildChildDocumentsUriUsingTree(treeUri, parentDocId)
        val projection = arrayOf(
            DocumentsContract.Document.COLUMN_DOCUMENT_ID,
            DocumentsContract.Document.COLUMN_DISPLAY_NAME,
            DocumentsContract.Document.COLUMN_MIME_TYPE,
            DocumentsContract.Document.COLUMN_LAST_MODIFIED,
        )
        val out = mutableListOf<ChildEntry>()
        resolver.query(childrenUri, projection, null, null, null)?.use { cursor ->
            val idIdx = cursor.getColumnIndex(DocumentsContract.Document.COLUMN_DOCUMENT_ID)
            val nameIdx = cursor.getColumnIndex(DocumentsContract.Document.COLUMN_DISPLAY_NAME)
            val mimeIdx = cursor.getColumnIndex(DocumentsContract.Document.COLUMN_MIME_TYPE)
            val modIdx = cursor.getColumnIndex(DocumentsContract.Document.COLUMN_LAST_MODIFIED)
            while (cursor.moveToNext()) {
                val id = if (idIdx >= 0) cursor.getString(idIdx).orEmpty() else ""
                val name = if (nameIdx >= 0) cursor.getString(nameIdx).orEmpty() else ""
                val mime = if (mimeIdx >= 0) cursor.getString(mimeIdx).orEmpty() else ""
                val mod = if (modIdx >= 0 && !cursor.isNull(modIdx)) cursor.getLong(modIdx) else 0L
                if (id.isNotEmpty() && name.isNotEmpty()) {
                    out += ChildEntry(id, name, mime, mod)
                }
            }
        }
        return out
    }

    private fun hashDocument(docUri: Uri): Pair<String, Long>? = runCatching {
        val digest = MessageDigest.getInstance("SHA-256")
        val buf = ByteArray(8192)
        var total = 0L
        resolver.openInputStream(docUri)?.use { input ->
            while (true) {
                val n = input.read(buf)
                if (n <= 0) break
                digest.update(buf, 0, n)
                total += n
            }
        } ?: return@runCatching null
        val hex = digest.digest().joinToString("") { "%02x".format(it) }
        hex to total
    }.getOrNull()
}
