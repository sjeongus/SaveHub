package dev.savehub.companion.core

/**
 * Which folders Direct Sync works with. An app is linked either as one folder
 * or, when it keeps saves and save states in different places, as its
 * [DirectRoot.parts]. [granted] maps folder ids to Android's folder grants.
 */
object DirectRoots {
    private fun Map<String, String>.has(root: DirectRoot) = !this[root.id].isNullOrBlank()

    /** Whether the app's saves and states folders are linked on their own. */
    fun isSplit(root: DirectRoot, granted: Map<String, String>): Boolean =
        !granted.has(root) && root.parts.any { granted.has(it) }

    /** The folders to link for the way each app is set up now. */
    fun active(roots: List<DirectRoot>, granted: Map<String, String>): List<DirectRoot> =
        roots.flatMap { if (isSplit(it, granted)) it.parts else listOf(it) }

    fun linked(roots: List<DirectRoot>, granted: Map<String, String>): List<DirectRoot> =
        active(roots, granted).filter { granted.has(it) }

    /** Grants that linking [rootId] replaces: the whole folder for its parts, and the other way around. */
    fun replacedBy(roots: List<DirectRoot>, rootId: String, granted: Map<String, String>): List<String> =
        roots.flatMap { root ->
            when {
                root.id == rootId -> root.parts
                root.parts.any { it.id == rootId } -> listOf(root)
                else -> emptyList()
            }
        }.filter { granted.has(it) }.map { it.id }

    /** Whether a file of the device belongs in one of [linked]. */
    fun covers(linked: List<DirectRoot>, relPath: String): Boolean = linked.any {
        val sub = it.subPath.trim('/')
        sub.isEmpty() || relPath.trim('/').startsWith("$sub/")
    }
}
