package dev.savehub.companion.data

import android.content.Context
import android.net.Uri
import android.provider.DocumentsContract
import dev.savehub.companion.core.CachedHash
import dev.savehub.companion.core.DirectFileStore
import dev.savehub.companion.core.DirectRoot
import dev.savehub.companion.core.DirectRoots
import dev.savehub.companion.core.DirectSyncPaths
import dev.savehub.companion.core.LocalSyncFile
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.FileNotFoundException
import java.io.IOException
import java.security.MessageDigest

/**
 * Direct Sync's view of the folders the user granted through Android's file picker.
 *
 * Hashes are cached by size and modification time ([hashCache] in, [hashes]
 * out), so a scan only reads files that actually changed. Downloads are
 * written to a staging file and renamed into place, so a run killed halfway
 * never leaves a half-written save behind.
 */
class SafDirectFileStore(
    private val context: Context,
    appRoots: List<DirectRoot>,
    private val grantedUris: Map<String, String>,
    hashCache: Map<String, CachedHash> = emptyMap(),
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
        val size: Long,
    ) {
        val isDir: Boolean get() = mimeType == DocumentsContract.Document.MIME_TYPE_DIR
    }

    private val roots = DirectRoots.linked(appRoots, grantedUris)

    /** Whether a linked folder holds this file; others can't be read or written. */
    fun covers(relPath: String): Boolean = DirectRoots.covers(roots, relPath)

    private val resolver = context.contentResolver
    private val previous = hashCache
    private val current = mutableMapOf<String, CachedHash>()

    /** Hashes as of the last scan and writes, to persist for the next run. */
    val hashes: Map<String, CachedHash> get() = current.toMap()

    /** Files the last scan had to read because they were new or changed. */
    var filesHashed: Int = 0
        private set

    private fun boundRoots(): List<BoundRoot> = roots.mapNotNull { r ->
        val rawUri = grantedUris[r.id]?.takeIf { it.isNotBlank() } ?: return@mapNotNull null
        val uri = runCatching { Uri.parse(rawUri) }.getOrNull() ?: return@mapNotNull null
        val docId = runCatching { DocumentsContract.getTreeDocumentId(uri) }.getOrNull() ?: return@mapNotNull null
        BoundRoot(r, uri, docId)
    }

    override suspend fun listFiles(): List<LocalSyncFile> = withContext(Dispatchers.IO) {
        val byPath = linkedMapOf<String, LocalSyncFile>()
        current.clear()
        filesHashed = 0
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
        for (child in recoverStaged(br.treeUri, queryChildren(br.treeUri, parentDocId))) {
            val childTreeRel = if (relPrefix.isEmpty()) child.name else "$relPrefix/${child.name}"
            if (child.isDir) {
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

                val cached = previous[devRel]
                val hash = if (cached != null && child.lastModifiedMs > 0L &&
                    cached.size == child.size && cached.mtimeMs == child.lastModifiedMs
                ) {
                    cached
                } else {
                    val docUri = DocumentsContract.buildDocumentUriUsingTree(br.treeUri, child.docId)
                    val (sha, byteCount) = hashDocument(docUri) ?: continue
                    filesHashed++
                    CachedHash(size = byteCount, mtimeMs = child.lastModifiedMs, sha256 = sha)
                }
                current[devRel] = hash
                out[devRel] = LocalSyncFile(
                    relPath = devRel,
                    size = hash.size,
                    mtimeSec = child.lastModifiedMs / 1000L,
                    sha256 = hash.sha256,
                )
            }
        }
    }

    /**
     * Finishes or discards staging files left by a run that was killed
     * between removing the old save and renaming the new one into place.
     */
    private fun recoverStaged(treeUri: Uri, children: List<ChildEntry>): List<ChildEntry> {
        val staged = children.filter { !it.isDir && it.name.startsWith(STAGE_PREFIX) }
        if (staged.isEmpty()) return children
        val names = children.map { it.name }.toSet()
        val recovered = mutableListOf<ChildEntry>()
        for (s in staged) {
            val target = s.name.removePrefix(STAGE_PREFIX)
            val uri = DocumentsContract.buildDocumentUriUsingTree(treeUri, s.docId)
            if (target.isNotEmpty() && target !in names) {
                val renamed = runCatching { DocumentsContract.renameDocument(resolver, uri, target) }.getOrNull()
                if (renamed != null) {
                    recovered += s.copy(docId = DocumentsContract.getDocumentId(renamed), name = target)
                    continue
                }
            }
            runCatching { DocumentsContract.deleteDocument(resolver, uri) }
        }
        return children.filter { it !in staged } + recovered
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
            val children = queryChildren(br.treeUri, currentDocId)
            val existing = children.firstOrNull { it.isDir && it.name == dirName }
                ?: children.firstOrNull { it.isDir && it.name.equals(dirName, ignoreCase = true) }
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
        val parentUri = DocumentsContract.buildDocumentUriUsingTree(br.treeUri, currentDocId)
        val children = queryChildren(br.treeUri, currentDocId)
        val existing = children.firstOrNull { !it.isDir && it.name == fileName }
        val stageName = STAGE_PREFIX + fileName
        for (stale in children.filter { it.name == stageName }) {
            runCatching {
                DocumentsContract.deleteDocument(resolver, DocumentsContract.buildDocumentUriUsingTree(br.treeUri, stale.docId))
            }
        }

        val finalUri = writeStagedThenRename(parentUri, fileName, stageName, existing?.let {
            DocumentsContract.buildDocumentUriUsingTree(br.treeUri, it.docId)
        }, data)

        // Remember the new file's hash so the next scan doesn't read it back.
        stat(finalUri)?.let { (mtimeMs, size) ->
            current[relPath] = CachedHash(size = size, mtimeMs = mtimeMs, sha256 = DirectSyncPaths.sha256Hex(data))
        }
        Unit
    }

    private fun writeStagedThenRename(
        parentUri: Uri,
        fileName: String,
        stageName: String,
        existingUri: Uri?,
        data: ByteArray,
    ): Uri {
        val stageUri = runCatching {
            DocumentsContract.createDocument(resolver, parentUri, OCTET, stageName)
        }.getOrNull()
        if (stageUri != null) {
            writeTo(stageUri, data)
            if (existingUri != null) DocumentsContract.deleteDocument(resolver, existingUri)
            val renamed = runCatching { DocumentsContract.renameDocument(resolver, stageUri, fileName) }.getOrNull()
            if (renamed != null) return renamed
            // The provider can't rename: copy the staged bytes into place instead.
            val target = DocumentsContract.createDocument(resolver, parentUri, OCTET, fileName)
                ?: throw IOException("Could not create file $fileName in granted folder")
            writeTo(target, data)
            runCatching { DocumentsContract.deleteDocument(resolver, stageUri) }
            return target
        }
        // The provider can't create the staging file: overwrite in place.
        val target = existingUri
            ?: DocumentsContract.createDocument(resolver, parentUri, OCTET, fileName)
            ?: throw IOException("Could not create file $fileName in granted folder")
        writeTo(target, data)
        return target
    }

    private fun writeTo(uri: Uri, data: ByteArray) {
        val outStream = runCatching { resolver.openOutputStream(uri, "wt") }.getOrNull()
            ?: resolver.openOutputStream(uri, "w")
            ?: throw IOException("Could not open $uri for writing")
        outStream.use { stream ->
            stream.write(data)
            stream.flush()
        }
    }

    private fun stat(uri: Uri): Pair<Long, Long>? = runCatching {
        resolver.query(
            uri,
            arrayOf(DocumentsContract.Document.COLUMN_LAST_MODIFIED, DocumentsContract.Document.COLUMN_SIZE),
            null,
            null,
            null,
        )?.use { c ->
            if (!c.moveToFirst() || c.isNull(0) || c.isNull(1)) null else c.getLong(0) to c.getLong(1)
        }
    }.getOrNull()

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
            val match = children.firstOrNull { it.name == seg && it.isDir == expectDir } ?: return null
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
            DocumentsContract.Document.COLUMN_SIZE,
        )
        val out = mutableListOf<ChildEntry>()
        resolver.query(childrenUri, projection, null, null, null)?.use { cursor ->
            val idIdx = cursor.getColumnIndex(DocumentsContract.Document.COLUMN_DOCUMENT_ID)
            val nameIdx = cursor.getColumnIndex(DocumentsContract.Document.COLUMN_DISPLAY_NAME)
            val mimeIdx = cursor.getColumnIndex(DocumentsContract.Document.COLUMN_MIME_TYPE)
            val modIdx = cursor.getColumnIndex(DocumentsContract.Document.COLUMN_LAST_MODIFIED)
            val sizeIdx = cursor.getColumnIndex(DocumentsContract.Document.COLUMN_SIZE)
            while (cursor.moveToNext()) {
                val id = if (idIdx >= 0) cursor.getString(idIdx).orEmpty() else ""
                val name = if (nameIdx >= 0) cursor.getString(nameIdx).orEmpty() else ""
                val mime = if (mimeIdx >= 0) cursor.getString(mimeIdx).orEmpty() else ""
                val mod = if (modIdx >= 0 && !cursor.isNull(modIdx)) cursor.getLong(modIdx) else 0L
                val size = if (sizeIdx >= 0 && !cursor.isNull(sizeIdx)) cursor.getLong(sizeIdx) else -1L
                if (id.isNotEmpty() && name.isNotEmpty()) {
                    out += ChildEntry(id, name, mime, mod, size)
                }
            }
        }
        return out
    }

    private fun hashDocument(docUri: Uri): Pair<String, Long>? = runCatching {
        val digest = MessageDigest.getInstance("SHA-256")
        val buf = ByteArray(64 * 1024)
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

    private companion object {
        /** Matches the prefix DirectSyncPaths ignores and the hub uses for its own staging. */
        const val STAGE_PREFIX = ".savehub-stage-"
        const val OCTET = "application/octet-stream"
    }
}
