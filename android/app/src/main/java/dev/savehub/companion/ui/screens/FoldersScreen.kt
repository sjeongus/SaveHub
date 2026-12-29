package dev.savehub.companion.ui.screens

import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AutoAwesome
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.FolderOff
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material.icons.outlined.LinkOff
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Shield
import androidx.compose.material.icons.outlined.Sync
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import dev.savehub.companion.core.AndroidPaths
import dev.savehub.companion.core.ApplyStepProgress
import dev.savehub.companion.core.DirectRoot
import dev.savehub.companion.core.DirectRoots
import dev.savehub.companion.core.DirectSyncPaths
import dev.savehub.companion.core.DirectSyncPlan
import dev.savehub.companion.core.FolderAction
import dev.savehub.companion.core.FolderActionKind
import dev.savehub.companion.core.PathSource
import dev.savehub.companion.core.SyncMode
import dev.savehub.companion.ui.CompanionUiState
import dev.savehub.companion.ui.components.ExpressiveSectionHeader
import dev.savehub.companion.ui.components.PathPickerRow
import dev.savehub.companion.ui.components.PillTone
import dev.savehub.companion.ui.components.StatusPill
import dev.savehub.companion.ui.components.StepProgressTimeline
import dev.savehub.companion.ui.theme.MonoPathStyle
import dev.savehub.companion.ui.theme.semanticColors

@OptIn(ExperimentalMaterial3ExpressiveApi::class, ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun FoldersScreen(
    state: CompanionUiState,
    innerPadding: PaddingValues,
    onRefresh: () -> Unit,
    onPathOverride: (folderId: String, path: String) -> Unit,
    onOpenApply: () -> Unit,
    onDismissApply: () -> Unit,
    onConfirmApply: () -> Unit,
    onGrantDirectFolder: (rootId: String, uri: Uri) -> Unit,
    onRevokeDirectFolder: (rootId: String) -> Unit,
    onRunDirectSync: () -> Unit,
    onGoToSettings: () -> Unit,
    onShowMessage: (String) -> Unit,
) {
    val plan = state.plan
    val snap = state.syncthingSnapshot
    val diff = state.reconcileDiff
    val semantics = MaterialTheme.semanticColors
    var showLogs by rememberSaveable { mutableStateOf(false) }

    val directRoots = plan?.directRoots.orEmpty()
    val directUris = state.prefs.directFolderUris
    val linkedCount = DirectRoots.linked(directRoots, directUris).size
    val directHasGranted = linkedCount > 0
    val extraBottom = when {
        state.effectiveSyncMode == SyncMode.DIRECT && directHasGranted -> 104.dp
        state.effectiveSyncMode == SyncMode.SYNCTHING && diff?.hasActionableChanges == true -> 104.dp
        else -> 28.dp
    }

    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(
            start = 16.dp,
            end = 16.dp,
            top = innerPadding.calculateTopPadding() + 12.dp,
            bottom = innerPadding.calculateBottomPadding() + extraBottom,
        ),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        if (state.effectiveSyncMode == SyncMode.DIRECT) {
            // Direct Sync Status Card
            item {
                val directPlan = state.directSyncPlan
                Card(
                    shape = RoundedCornerShape(24.dp),
                    colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerHigh),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(
                        modifier = Modifier.padding(16.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                                modifier = Modifier.weight(1f),
                            ) {
                                Icon(Icons.Outlined.FolderOpen, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
                                Column {
                                    Text("Direct SaveHub Sync", style = MaterialTheme.typography.titleMedium)
                                    Text(
                                        text = when {
                                            state.isDirectSyncing -> "Syncing saves over HTTP..."
                                            state.isScanningDirect -> "Scanning local folders & SaveHub..."
                                            directRoots.isNotEmpty() -> "$linkedCount of ${DirectRoots.active(directRoots, directUris).size} folder(s) linked · No Syncthing needed"
                                            else -> "HTTP save sync using Android folder access"
                                        },
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                            }
                            IconButton(
                                onClick = onRefresh,
                                enabled = !state.isRefreshingPlan && !state.isScanningDirect && !state.isDirectSyncing,
                            ) {
                                if (state.isRefreshingPlan || state.isScanningDirect) {
                                    CircularProgressIndicator(modifier = Modifier.size(20.dp), strokeWidth = 2.dp)
                                } else {
                                    Icon(Icons.Outlined.Refresh, contentDescription = "Refresh folders")
                                }
                            }
                        }

                        FlowRow(
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            if (directPlan != null) {
                                if (!directPlan.hasChanges) {
                                    StatusPill(
                                        text = "All synced (${directPlan.unchangedCount})",
                                        tone = PillTone.SUCCESS,
                                        icon = Icons.Outlined.CheckCircle,
                                    )
                                } else {
                                    StatusPill(
                                        text = "${directPlan.toUpload.size} upload · ${directPlan.toDownload.size} download",
                                        tone = PillTone.PRIMARY,
                                    )
                                }
                                if (directPlan.skippedZeroByte.isNotEmpty()) {
                                    StatusPill(
                                        text = "${directPlan.skippedZeroByte.size} empty file(s) skipped",
                                        tone = PillTone.WARNING,
                                    )
                                }
                            } else {
                                StatusPill(
                                    text = if (directHasGranted) "Ready to scan" else "Grant folder access below",
                                    tone = if (directHasGranted) PillTone.PRIMARY else PillTone.WARNING,
                                )
                            }
                            if (directHasGranted) {
                                Button(
                                    onClick = onRunDirectSync,
                                    enabled = !state.isScanningDirect && !state.isDirectSyncing,
                                    shapes = ButtonDefaults.shapes(),
                                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 6.dp),
                                ) {
                                    Icon(Icons.Outlined.Sync, contentDescription = null, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(6.dp))
                                    Text(if (state.isDirectSyncing) "Syncing..." else "Sync now")
                                }
                            }
                            OutlinedButton(
                                onClick = onGoToSettings,
                                shapes = ButtonDefaults.shapes(),
                                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                            ) {
                                Icon(Icons.Outlined.Settings, contentDescription = null, modifier = Modifier.size(16.dp))
                                Spacer(Modifier.width(6.dp))
                                Text("Switch mode")
                            }
                        }
                    }
                }
            }

            // Live Direct Sync progress / last result card
            if (state.isDirectSyncing || state.directSyncOutcome != null || state.directSyncError != null) {
                item {
                    Card(
                        shape = RoundedCornerShape(22.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Column(
                            modifier = Modifier.padding(16.dp),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Text(
                                text = when {
                                    state.isDirectSyncing -> "Syncing with SaveHub..."
                                    state.directSyncOutcome?.succeeded == true -> "Direct sync finished"
                                    else -> "Direct sync issue"
                                },
                                style = MaterialTheme.typography.titleMedium,
                            )
                            StepProgressTimeline(
                                progress = state.directSyncProgress?.let {
                                    ApplyStepProgress(it.stepIndex, it.totalSteps, it.message, it.done)
                                },
                                logs = state.directSyncOutcome?.logs ?: emptyList(),
                                isRunning = state.isDirectSyncing,
                                error = state.directSyncError ?: state.directSyncOutcome?.error,
                            )
                        }
                    }
                }
            }

            // Safety reminder card
            item {
                Surface(
                    shape = RoundedCornerShape(20.dp),
                    color = semantics.successContainer.copy(alpha = 0.55f),
                    contentColor = semantics.onSuccessContainer,
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Row(
                        modifier = Modifier.padding(14.dp),
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                        verticalAlignment = Alignment.Top,
                    ) {
                        Icon(Icons.Outlined.Shield, contentDescription = null, modifier = Modifier.size(20.dp))
                        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                            Text("Zero-overwrite protection", style = MaterialTheme.typography.titleSmall)
                            Text(
                                text = "If both SaveHub and your handheld modified a save since your last sync, your upload is stored safely as a conflict copy for review.",
                                style = MaterialTheme.typography.bodySmall,
                            )
                        }
                    }
                }
            }

            if (plan == null) {
                item {
                    Card(
                        shape = RoundedCornerShape(22.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(
                            text = state.planError ?: "Loading SaveHub folder plan...",
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(18.dp),
                        )
                    }
                }
            } else if (directRoots.isEmpty()) {
                item {
                    Card(
                        shape = RoundedCornerShape(22.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Column(
                            modifier = Modifier.padding(18.dp),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            Text("No emulator folders configured yet", style = MaterialTheme.typography.titleMedium)
                            Text(
                                text = "Open this device in SaveHub's Web UI and add at least one app under Apps & folders, then tap Refresh.",
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
            } else {
                item {
                    ExpressiveSectionHeader(
                        title = "Emulator save folders (${directRoots.size})",
                        subtitle = "Grant Android folder permission so SaveHub Companion can read & write saves directly",
                    )
                }
                items(directRoots, key = { "direct-${it.id}" }) { root ->
                    var separate by rememberSaveable(root.id) { mutableStateOf(DirectRoots.isSplit(root, directUris)) }
                    val split = separate && root.parts.isNotEmpty()
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        for (folder in if (split) root.parts else listOf(root)) {
                            key(folder.id) {
                                DirectRootCard(
                                    root = folder,
                                    grantedUri = directUris[folder.id],
                                    onGrantAccess = { uri -> onGrantDirectFolder(folder.id, uri) },
                                    onRevokeAccess = { onRevokeDirectFolder(folder.id) },
                                )
                            }
                        }
                        if (root.parts.isNotEmpty()) {
                            TextButton(onClick = { separate = !separate }) {
                                Text(if (split) "Use one folder for saves and states" else "Use separate folders for saves and states")
                            }
                        }
                    }
                }
            }
        } else {
            // Syncthing Status Bar
            item {
                Card(
                    shape = RoundedCornerShape(24.dp),
                    colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerHigh),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(
                        modifier = Modifier.padding(16.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                                modifier = Modifier.weight(1f),
                            ) {
                                Icon(Icons.Outlined.Sync, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
                                Column {
                                    Text(
                                        text = if (snap != null) {
                                            "Syncthing ${snap.version.ifBlank { "running" }}"
                                        } else {
                                            "Local Syncthing-Fork"
                                        },
                                        style = MaterialTheme.typography.titleMedium,
                                    )
                                    Text(
                                        text = if (snap != null) {
                                            "Device ID ${snap.myId.take(7)} · ${snap.folders.size} folder(s)"
                                        } else {
                                            state.syncthingError ?: "Connect your API key in Settings or switch to Direct Sync"
                                        },
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                            }
                            IconButton(
                                onClick = onRefresh,
                                enabled = !state.isRefreshingPlan && !state.isTestingSyncthing,
                            ) {
                                if (state.isRefreshingPlan || state.isTestingSyncthing) {
                                    CircularProgressIndicator(modifier = Modifier.size(20.dp), strokeWidth = 2.dp)
                                } else {
                                    Icon(Icons.Outlined.Refresh, contentDescription = "Refresh folders")
                                }
                            }
                        }

                        FlowRow(
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            if (snap != null && plan != null) {
                                val hubId = plan.hubSyncthingId
                                val peerKnown = hubId.isNotBlank() && snap.devices.any { it.deviceID == hubId }
                                val peerOnline = snap.isDeviceConnected(hubId)
                                StatusPill(
                                    text = when {
                                        peerOnline -> "SaveHub peer connected"
                                        peerKnown -> "SaveHub peer added"
                                        else -> "Will add SaveHub peer"
                                    },
                                    tone = when {
                                        peerOnline -> PillTone.SUCCESS
                                        peerKnown -> PillTone.PRIMARY
                                        else -> PillTone.WARNING
                                    },
                                )
                                if (diff?.isFullySynced == true) {
                                    StatusPill("All folders in sync", PillTone.SUCCESS, icon = Icons.Outlined.CheckCircle)
                                }
                            } else {
                                Button(
                                    onClick = onGoToSettings,
                                    shapes = ButtonDefaults.shapes(),
                                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp),
                                ) {
                                    Icon(Icons.Outlined.Settings, contentDescription = null, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(6.dp))
                                    Text("Syncthing / Switch mode")
                                }
                            }
                        }
                    }
                }
            }

            // Safety Callout when leaving old shared folders
            if (diff?.removals?.isNotEmpty() == true || plan?.splitPending == true) {
                item {
                    Surface(
                        shape = RoundedCornerShape(22.dp),
                        color = semantics.successContainer.copy(alpha = 0.72f),
                        contentColor = semantics.onSuccessContainer,
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Row(
                            modifier = Modifier.padding(16.dp),
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                            verticalAlignment = Alignment.Top,
                        ) {
                            Icon(Icons.Outlined.Shield, contentDescription = null)
                            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                Text("Your save files are never deleted", style = MaterialTheme.typography.titleSmall)
                                Text(
                                    text = "Leaving an old shared folder only removes that Syncthing config entry. SaveHub immediately attaches your device's own folder at the same storage directory.",
                                    style = MaterialTheme.typography.bodySmall,
                                )
                            }
                        }
                    }
                }
            }

            // Main Folder Actions (or plan preview if Syncthing not yet connected)
            if (plan == null) {
                item {
                    Card(
                        shape = RoundedCornerShape(22.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(
                            text = state.planError ?: "Loading SaveHub folder plan...",
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(18.dp),
                        )
                    }
                }
            } else if (plan.folders.isEmpty()) {
                item {
                    Card(
                        shape = RoundedCornerShape(22.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Column(
                            modifier = Modifier.padding(18.dp),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            Text("No SaveHub folders assigned yet", style = MaterialTheme.typography.titleMedium)
                            Text(
                                text = "SaveHub hasn't created Syncthing folders for this device yet. Set up folders or move this device out of a shared group from the SaveHub Web UI.",
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
            } else if (diff != null) {
                item {
                    ExpressiveSectionHeader(
                        title = "SaveHub folders (${diff.folderActions.size})",
                        subtitle = "Choose where each folder lives on this handheld",
                    )
                }
                items(diff.folderActions, key = { it.folder.folderId }) { action ->
                    FolderActionCard(
                        action = action,
                        onPathOverride = { newPath -> onPathOverride(action.folder.folderId, newPath) },
                        onError = onShowMessage,
                    )
                }
            } else {
                // Preview mode when local Syncthing isn't connected yet
                item {
                    ExpressiveSectionHeader(
                        title = "Planned SaveHub folders (${plan.folders.size})",
                        subtitle = "Connect Syncthing-Fork in Settings to compare & apply",
                    )
                }
                items(plan.folders, key = { it.folderId }) { pf ->
                    val override = state.prefs.pathOverrides[pf.folderId].orEmpty()
                    val shownPath = override.ifBlank { pf.suggestedPath }
                    val source = if (override.isNotBlank()) PathSource.CUSTOM else if (pf.suggestedPath.isNotBlank()) PathSource.SUGGESTED else PathSource.MISSING
                    FolderActionCard(
                        action = FolderAction(
                            folder = pf,
                            resolvedPath = shownPath,
                            pathSource = source,
                            kind = if (shownPath.isBlank()) FolderActionKind.NEEDS_PATH else FolderActionKind.ADD_FOLDER,
                            reason = "Preview (connect Syncthing-Fork to apply)",
                        ),
                        onPathOverride = { newPath -> onPathOverride(pf.folderId, newPath) },
                        onError = onShowMessage,
                    )
                }
            }

            // Old shared folders to leave
            if (diff?.removals?.isNotEmpty() == true) {
                item {
                    ExpressiveSectionHeader(
                        title = "Old shared folders to leave (${diff.removals.size})",
                        subtitle = "Files stay untouched on disk",
                    )
                }
                items(diff.removals, key = { "rem-${it.remove.folderId}" }) { rem ->
                    Surface(
                        shape = RoundedCornerShape(20.dp),
                        color = MaterialTheme.colorScheme.surfaceContainerLow,
                        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.6f)),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Row(
                            modifier = Modifier.padding(14.dp),
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Icon(Icons.Outlined.FolderOff, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
                            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                                Text(rem.remove.label, style = MaterialTheme.typography.titleSmall)
                                if (rem.currentLocalPath.isNotBlank()) {
                                    Text(
                                        text = rem.currentLocalPath,
                                        style = MonoPathStyle,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                                Text(
                                    text = rem.remove.reason,
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            StatusPill("Files stay", PillTone.SUCCESS, showDot = false)
                        }
                    }
                }
            }
        }

        // Recent apply logs
        if (state.recentLogs.isNotEmpty()) {
            item {
                Card(
                    shape = RoundedCornerShape(20.dp),
                    colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerLow),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(modifier = Modifier.padding(14.dp)) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Text("Recent apply log (${state.recentLogs.size})", style = MaterialTheme.typography.titleSmall)
                            TextButton(onClick = { showLogs = !showLogs }) {
                                Text(if (showLogs) "Hide" else "Show")
                                Icon(
                                    imageVector = if (showLogs) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                                    contentDescription = null,
                                )
                            }
                        }
                        AnimatedVisibility(visible = showLogs) {
                            Column(
                                modifier = Modifier.padding(top = 8.dp),
                                verticalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                state.recentLogs.forEach { line ->
                                    Text(
                                        text = "• $line",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    // Confirmation & Live Apply ModalBottomSheet
    if (state.effectiveSyncMode == SyncMode.SYNCTHING && state.showApplySheet && diff != null) {
        val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
        ModalBottomSheet(
            onDismissRequest = onDismissApply,
            sheetState = sheetState,
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 20.dp, vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                Text(
                    text = when {
                        state.isApplying -> "Updating Syncthing-Fork..."
                        state.applyOutcome?.succeeded == true -> "Syncthing updated"
                        state.applyOutcome != null -> "Could not finish applying"
                        else -> "Apply ${diff.pendingChangeCount} change(s) to Syncthing?"
                    },
                    style = MaterialTheme.typography.headlineSmall,
                )

                if (!state.isApplying && state.applyOutcome == null) {
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        if (diff.addHubDevice) {
                            SheetPlanRow("Add SaveHub (${diff.hubDeviceId.take(7)}) as a trusted Syncthing peer")
                        }
                        diff.removals.forEach { rem ->
                            SheetPlanRow("Leave old shared folder '${rem.remove.label}' (files stay on disk)")
                        }
                        diff.folderActions.filter { it.requiresChange }.forEach { act ->
                            val verb = when (act.kind) {
                                FolderActionKind.MIGRATE_FROM_SHARED -> "Attach '${act.folder.label}' at ${act.resolvedPath}"
                                FolderActionKind.UPDATE_FOLDER -> "Update '${act.folder.label}' (${act.reason.lowercase()})"
                                else -> "Add '${act.folder.label}' at ${act.resolvedPath}"
                            }
                            SheetPlanRow(verb)
                        }
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        OutlinedButton(
                            onClick = onDismissApply,
                            shapes = ButtonDefaults.shapes(),
                            modifier = Modifier.weight(1f),
                        ) {
                            Text("Cancel")
                        }
                        Button(
                            onClick = onConfirmApply,
                            shapes = ButtonDefaults.shapes(),
                            modifier = Modifier.weight(1f),
                        ) {
                            Text("Apply now")
                        }
                    }
                } else {
                    StepProgressTimeline(
                        progress = state.applyProgress,
                        logs = state.applyOutcome?.logs ?: emptyList(),
                        isRunning = state.isApplying,
                        error = state.applyOutcome?.error,
                    )

                    if (!state.isApplying) {
                        Button(
                            onClick = onDismissApply,
                            shapes = ButtonDefaults.shapes(),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text(if (state.applyOutcome?.succeeded == true) "Done" else "Close")
                        }
                    }
                }

                Spacer(Modifier.height(16.dp))
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun DirectRootCard(
    root: DirectRoot,
    grantedUri: String?,
    onGrantAccess: (Uri) -> Unit,
    onRevokeAccess: () -> Unit,
) {
    val picker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.OpenDocumentTree(),
    ) { uri ->
        if (uri != null) {
            onGrantAccess(uri)
        }
    }
    val linked = !grantedUri.isNullOrBlank()
    val friendlyPath = grantedUri?.let { AndroidPaths.safTreeUriToPosixPath(it) ?: it }

    Card(
        shape = RoundedCornerShape(24.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(
            modifier = Modifier.padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.Top,
            ) {
                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(root.label, style = MaterialTheme.typography.titleMedium)
                    Text(
                        text = root.subPath.ifBlank { "(device root)" },
                        style = MonoPathStyle,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                Spacer(Modifier.width(8.dp))
                StatusPill(
                    text = if (linked) "Linked" else "Access needed",
                    tone = if (linked) PillTone.SUCCESS else PillTone.WARNING,
                )
            }

            if (root.app.isNotBlank()) {
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    StatusPill(
                        text = AndroidPaths.displayNameForLayout(root.app),
                        tone = PillTone.NEUTRAL,
                        showDot = false,
                    )
                }
            }

            Surface(
                shape = RoundedCornerShape(16.dp),
                color = MaterialTheme.colorScheme.surfaceContainerLow,
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(
                    modifier = Modifier.padding(12.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Text(
                        text = if (linked) "Granted Android folder" else "Suggested folder location",
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Text(
                        text = friendlyPath
                            ?: root.suggestedPath.ifBlank { "Pick the folder where your emulator stores saves" },
                        style = MonoPathStyle,
                        color = if (linked) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }

            if (DirectSyncPaths.isAppRootScopedToSaveDirs(root)) {
                Text(
                    text = "Only syncs saves/ and states/ inside this folder so ROMs and assets are never scanned.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (!linked) {
                    Button(
                        onClick = { picker.launch(null) },
                        shapes = ButtonDefaults.shapes(),
                        modifier = Modifier.weight(1f),
                    ) {
                        Icon(Icons.Outlined.FolderOpen, contentDescription = null, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(6.dp))
                        Text("Grant access")
                    }
                } else {
                    OutlinedButton(
                        onClick = { picker.launch(null) },
                        shapes = ButtonDefaults.shapes(),
                        modifier = Modifier.weight(1f),
                    ) {
                        Icon(Icons.Outlined.FolderOpen, contentDescription = null, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(6.dp))
                        Text("Change")
                    }
                    TextButton(
                        onClick = onRevokeAccess,
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.LinkOff,
                            contentDescription = null,
                            tint = MaterialTheme.colorScheme.error,
                            modifier = Modifier.size(16.dp),
                        )
                        Spacer(Modifier.width(4.dp))
                        Text("Unlink", color = MaterialTheme.colorScheme.error)
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun FolderActionCard(
    action: FolderAction,
    onPathOverride: (String) -> Unit,
    onError: (String) -> Unit,
) {
    val pf = action.folder
    val (statusLabel, statusTone) = when (action.kind) {
        FolderActionKind.ADD_FOLDER -> "Ready to add" to PillTone.PRIMARY
        FolderActionKind.MIGRATE_FROM_SHARED -> "Replaces shared" to PillTone.PRIMARY
        FolderActionKind.UPDATE_FOLDER -> "Needs update" to PillTone.WARNING
        FolderActionKind.ALREADY_SYNCED -> "In sync" to PillTone.SUCCESS
        FolderActionKind.NEEDS_PATH -> "Choose folder" to PillTone.WARNING
    }

    Card(
        shape = RoundedCornerShape(24.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(
            modifier = Modifier.padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.Top,
            ) {
                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(pf.label, style = MaterialTheme.typography.titleMedium)
                    Text(
                        text = pf.folderId,
                        style = MonoPathStyle,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                Spacer(Modifier.width(8.dp))
                StatusPill(text = statusLabel, tone = statusTone)
            }

            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                if (pf.app.isNotBlank()) {
                    StatusPill(
                        text = AndroidPaths.displayNameForLayout(pf.app),
                        tone = PillTone.NEUTRAL,
                        showDot = false,
                    )
                }
                if (pf.role.isNotBlank()) {
                    StatusPill(
                        text = pf.role.replaceFirstChar { it.uppercase() },
                        tone = PillTone.NEUTRAL,
                        showDot = false,
                    )
                }
                if (pf.replacesFolderId.isNotBlank()) {
                    StatusPill(
                        text = "Replaces ${pf.replacesFolderId}",
                        tone = PillTone.SUCCESS,
                        showDot = false,
                    )
                }
            }

            if (action.kind == FolderActionKind.UPDATE_FOLDER && action.reason.isNotBlank()) {
                Text(
                    text = action.reason,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }

            PathPickerRow(
                folderLabel = pf.label,
                resolvedPath = action.resolvedPath,
                pathSource = action.pathSource,
                defaultPathHint = pf.suggestedPath,
                onPathPicked = onPathOverride,
                onError = onError,
            )
        }
    }
}

@Composable
private fun SheetPlanRow(text: String) {
    Row(
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(
            imageVector = Icons.Outlined.AutoAwesome,
            contentDescription = null,
            tint = MaterialTheme.colorScheme.primary,
            modifier = Modifier.size(18.dp),
        )
        Text(text = text, style = MaterialTheme.typography.bodyMedium)
    }
}

@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
fun FloatingDirectSyncBar(
    directPlan: DirectSyncPlan?,
    isScanning: Boolean,
    isSyncing: Boolean,
    onSyncClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Surface(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 12.dp),
        shape = RoundedCornerShape(26.dp),
        color = MaterialTheme.colorScheme.surfaceContainerHighest,
        tonalElevation = 8.dp,
        shadowElevation = 8.dp,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.65f)),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = when {
                        isSyncing -> "Syncing saves..."
                        isScanning -> "Scanning local folders..."
                        directPlan == null -> "Direct Sync ready"
                        directPlan.hasChanges -> "${directPlan.pendingCount} transfer(s) ready"
                        else -> "Up to date (${directPlan.unchangedCount})"
                    },
                    style = MaterialTheme.typography.titleSmall,
                )
                Text(
                    text = when {
                        isSyncing -> "Transferring saves with SaveHub over HTTP"
                        directPlan != null && directPlan.hasChanges ->
                            "${directPlan.toUpload.size} upload · ${directPlan.toDownload.size} download"
                        directPlan != null -> "Linked folders match SaveHub"
                        else -> "Sync saves directly without Syncthing"
                    },
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Spacer(Modifier.width(12.dp))
            Button(
                onClick = onSyncClick,
                enabled = !isScanning && !isSyncing,
                shapes = ButtonDefaults.shapes(),
            ) {
                if (isSyncing) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(16.dp),
                        strokeWidth = 2.dp,
                        color = MaterialTheme.colorScheme.onPrimary,
                    )
                    Spacer(Modifier.width(6.dp))
                }
                Text(if (isSyncing) "Syncing" else "Sync now")
            }
        }
    }
}

@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
fun FloatingApplyBar(
    pendingCount: Int,
    missingPathsCount: Int,
    isApplying: Boolean,
    onApplyClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Surface(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 12.dp),
        shape = RoundedCornerShape(26.dp),
        color = MaterialTheme.colorScheme.surfaceContainerHighest,
        tonalElevation = 8.dp,
        shadowElevation = 8.dp,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.65f)),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = "$pendingCount change(s) ready",
                    style = MaterialTheme.typography.titleSmall,
                )
                Text(
                    text = if (missingPathsCount > 0) {
                        "Pick local path for $missingPathsCount folder(s) first"
                    } else {
                        "Updates Syncthing-Fork without touching save files"
                    },
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Spacer(Modifier.width(12.dp))
            Button(
                onClick = onApplyClick,
                enabled = missingPathsCount == 0 && !isApplying,
                shapes = ButtonDefaults.shapes(),
            ) {
                Text("Apply changes")
            }
        }
    }
}
