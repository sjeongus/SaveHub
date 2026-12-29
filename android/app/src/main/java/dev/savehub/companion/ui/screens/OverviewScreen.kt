package dev.savehub.companion.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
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
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Launch
import androidx.compose.material.icons.automirrored.outlined.OpenInNew
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.CloudUpload
import androidx.compose.material.icons.outlined.FolderCopy
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material.icons.outlined.Gamepad
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.SportsEsports
import androidx.compose.material.icons.outlined.Sync
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.AssistChip
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import dev.savehub.companion.core.AndroidPaths
import dev.savehub.companion.core.DirectRoots
import dev.savehub.companion.core.SyncMode
import dev.savehub.companion.data.DeviceInspector
import dev.savehub.companion.ui.CompanionUiState
import dev.savehub.companion.ui.components.ExpressiveSectionHeader
import dev.savehub.companion.ui.components.PillTone
import dev.savehub.companion.ui.components.SaveHubEmblem
import dev.savehub.companion.ui.components.StatSquircle
import dev.savehub.companion.ui.components.StatusPill
import dev.savehub.companion.ui.theme.MonoPathStyle
import dev.savehub.companion.ui.theme.semanticColors

@OptIn(ExperimentalMaterial3ExpressiveApi::class, ExperimentalLayoutApi::class)
@Composable
fun OverviewScreen(
    state: CompanionUiState,
    innerPadding: PaddingValues,
    onRefresh: () -> Unit,
    onGoToFolders: () -> Unit,
    onGoToSettings: () -> Unit,
    onSyncDirect: () -> Unit,
    onSendReport: () -> Unit,
    onShowMessage: (String) -> Unit,
) {
    val context = LocalContext.current
    val plan = state.plan
    val diff = state.reconcileDiff
    val semantics = MaterialTheme.semanticColors

    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(
            start = 16.dp,
            end = 16.dp,
            top = innerPadding.calculateTopPadding() + 12.dp,
            bottom = innerPadding.calculateBottomPadding() + 28.dp,
        ),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        // Hero Card
        item {
            val heroBrush = Brush.linearGradient(
                colors = listOf(
                    MaterialTheme.colorScheme.primaryContainer,
                    MaterialTheme.colorScheme.secondaryContainer.copy(alpha = 0.85f),
                ),
            )
            Surface(
                shape = RoundedCornerShape(28.dp),
                color = MaterialTheme.colorScheme.primaryContainer,
                modifier = Modifier.fillMaxWidth(),
            ) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(heroBrush)
                        .padding(20.dp),
                ) {
                    Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(14.dp),
                        ) {
                            SaveHubEmblem(size = 56.dp, iconSize = 26.dp)
                            Column(modifier = Modifier.weight(1f)) {
                                Text(
                                    text = plan?.deviceName ?: state.prefs.deviceName.ifBlank { state.deviceFacts.model },
                                    style = MaterialTheme.typography.headlineSmall,
                                    color = MaterialTheme.colorScheme.onPrimaryContainer,
                                )
                                Text(
                                    text = "${state.deviceFacts.model} · Android ${state.deviceFacts.osVersion}",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onPrimaryContainer.copy(alpha = 0.8f),
                                )
                            }
                            IconButton(onClick = onRefresh, enabled = !state.isRefreshingPlan) {
                                if (state.isRefreshingPlan) {
                                    CircularProgressIndicator(modifier = Modifier.size(20.dp), strokeWidth = 2.dp)
                                } else {
                                    Icon(
                                        imageVector = Icons.Outlined.Refresh,
                                        contentDescription = "Refresh",
                                        tint = MaterialTheme.colorScheme.onPrimaryContainer,
                                    )
                                }
                            }
                        }

                        FlowRow(
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            val hubOnline = state.hubHealth?.isReachable == true || plan != null
                            StatusPill(
                                text = if (hubOnline) "SaveHub online" else "SaveHub unreachable",
                                tone = if (hubOnline) PillTone.SUCCESS else PillTone.ERROR,
                            )
                            if (state.effectiveSyncMode == SyncMode.DIRECT) {
                                val uris = state.prefs.directFolderUris
                                val rootsCount = DirectRoots.active(plan?.directRoots.orEmpty(), uris).size
                                val linkedCount = DirectRoots.linked(plan?.directRoots.orEmpty(), uris).size
                                StatusPill(
                                    text = when {
                                        linkedCount > 0 && rootsCount > 0 -> "Direct sync · $linkedCount/$rootsCount linked"
                                        linkedCount > 0 -> "Direct sync · ready"
                                        else -> "Direct sync · link folders"
                                    },
                                    tone = when {
                                        linkedCount == rootsCount && rootsCount > 0 -> PillTone.SUCCESS
                                        linkedCount > 0 -> PillTone.PRIMARY
                                        else -> PillTone.WARNING
                                    },
                                )
                            } else {
                                val stConnected = state.syncthingSnapshot != null
                                StatusPill(
                                    text = when {
                                        stConnected -> "Syncthing connected"
                                        state.prefs.hasSyncthingKey -> "Syncthing offline"
                                        else -> "Syncthing key needed"
                                    },
                                    tone = when {
                                        stConnected -> PillTone.SUCCESS
                                        state.prefs.hasSyncthingKey -> PillTone.WARNING
                                        else -> PillTone.NEUTRAL
                                    },
                                )
                            }
                            (plan?.apps.orEmpty()).forEach { app ->
                                StatusPill(
                                    text = AndroidPaths.displayNameForLayout(app),
                                    tone = PillTone.PRIMARY,
                                    showDot = false,
                                )
                            }
                        }
                    }
                }
            }
        }

        if (state.planError != null) {
            item {
                Card(
                    shape = RoundedCornerShape(20.dp),
                    colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.errorContainer),
                ) {
                    Text(
                        text = state.planError,
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onErrorContainer,
                        modifier = Modifier.padding(16.dp),
                    )
                }
            }
        }

        // Stat Squircles
        item {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                val folderStatCount = if (state.effectiveSyncMode == SyncMode.DIRECT) {
                    DirectRoots.active(plan?.directRoots.orEmpty(), state.prefs.directFolderUris).size
                } else {
                    plan?.folders?.size ?: 0
                }
                StatSquircle(
                    label = "Folders",
                    value = folderStatCount.toString(),
                    icon = Icons.Outlined.FolderCopy,
                    tone = PillTone.PRIMARY,
                    onClick = onGoToFolders,
                    modifier = Modifier.weight(1f),
                )
                StatSquircle(
                    label = "Games",
                    value = (plan?.gamesCount ?: 0).toString(),
                    icon = Icons.Outlined.Gamepad,
                    tone = PillTone.NEUTRAL,
                    modifier = Modifier.weight(1f),
                )
                val conflicts = plan?.openConflicts ?: 0
                StatSquircle(
                    label = "Conflicts",
                    value = conflicts.toString(),
                    icon = Icons.Outlined.WarningAmber,
                    tone = if (conflicts > 0) PillTone.WARNING else PillTone.SUCCESS,
                    onClick = {
                        if (!DeviceInspector.openUrl(context, "${state.prefs.hubUrl}/conflicts")) {
                            onShowMessage("Could not open browser")
                        }
                    },
                    modifier = Modifier.weight(1f),
                )
            }
        }

        // Contextual Next-Step Action Card
        item {
            val directRoots = DirectRoots.active(plan?.directRoots.orEmpty(), state.prefs.directFolderUris)
            val grantedDirectCount = DirectRoots.linked(directRoots, state.prefs.directFolderUris).size
            val directPlan = state.directSyncPlan

            when {
                state.effectiveSyncMode == SyncMode.DIRECT -> {
                    when {
                        grantedDirectCount == 0 -> {
                            Card(
                                shape = RoundedCornerShape(24.dp),
                                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerHigh),
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                Column(
                                    modifier = Modifier.padding(18.dp),
                                    verticalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    Row(
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                                    ) {
                                        Icon(Icons.Outlined.FolderOpen, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
                                        Text("Next step: Grant save folder access", style = MaterialTheme.typography.titleMedium)
                                    }
                                    Text(
                                        text = "Pick where your emulator saves live on Android so SaveHub Companion can sync directly over HTTP — no Syncthing app needed.",
                                        style = MaterialTheme.typography.bodyMedium,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                    FlowRow(
                                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                                        verticalArrangement = Arrangement.spacedBy(8.dp),
                                    ) {
                                        Button(
                                            onClick = onGoToFolders,
                                            shapes = ButtonDefaults.shapes(),
                                        ) {
                                            Icon(Icons.Outlined.FolderOpen, contentDescription = null, modifier = Modifier.size(18.dp))
                                            Spacer(Modifier.width(6.dp))
                                            Text("Grant save folder access")
                                        }
                                        OutlinedButton(
                                            onClick = onGoToSettings,
                                            shapes = ButtonDefaults.shapes(),
                                        ) {
                                            Icon(Icons.Outlined.Settings, contentDescription = null, modifier = Modifier.size(16.dp))
                                            Spacer(Modifier.width(6.dp))
                                            Text("Sync mode")
                                        }
                                    }
                                }
                            }
                        }

                        state.directSyncError != null -> {
                            Card(
                                shape = RoundedCornerShape(24.dp),
                                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.7f)),
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                Column(
                                    modifier = Modifier.padding(18.dp),
                                    verticalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    Text("Direct sync needs attention", style = MaterialTheme.typography.titleMedium)
                                    Text(
                                        text = state.directSyncError,
                                        style = MaterialTheme.typography.bodyMedium,
                                        color = MaterialTheme.colorScheme.onErrorContainer,
                                    )
                                    Button(onClick = onGoToFolders, shapes = ButtonDefaults.shapes()) {
                                        Text("Open Folders")
                                    }
                                }
                            }
                        }

                        directPlan != null && directPlan.hasChanges -> {
                            Card(
                                shape = RoundedCornerShape(24.dp),
                                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.65f)),
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                Column(
                                    modifier = Modifier.padding(18.dp),
                                    verticalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    Text(
                                        text = "${directPlan.pendingCount} save transfer(s) ready",
                                        style = MaterialTheme.typography.titleMedium,
                                    )
                                    Text(
                                        text = "${directPlan.toUpload.size} upload(s) to SaveHub · ${directPlan.toDownload.size} download(s) to this handheld.",
                                        style = MaterialTheme.typography.bodyMedium,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                    FlowRow(
                                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                                        verticalArrangement = Arrangement.spacedBy(8.dp),
                                    ) {
                                        Button(
                                            onClick = onSyncDirect,
                                            enabled = !state.isDirectSyncing,
                                            shapes = ButtonDefaults.shapes(),
                                        ) {
                                            if (state.isDirectSyncing) {
                                                CircularProgressIndicator(
                                                    modifier = Modifier.size(16.dp),
                                                    strokeWidth = 2.dp,
                                                    color = MaterialTheme.colorScheme.onPrimary,
                                                )
                                                Spacer(Modifier.width(6.dp))
                                            }
                                            Text(if (state.isDirectSyncing) "Syncing..." else "Sync saves now")
                                        }
                                        OutlinedButton(onClick = onGoToFolders, shapes = ButtonDefaults.shapes()) {
                                            Text("Review folders")
                                        }
                                    }
                                }
                            }
                        }

                        directPlan != null -> {
                            Card(
                                shape = RoundedCornerShape(24.dp),
                                colors = CardDefaults.cardColors(containerColor = semantics.successContainer.copy(alpha = 0.65f)),
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                Row(
                                    modifier = Modifier.padding(18.dp),
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Icon(
                                        imageVector = Icons.Outlined.CheckCircle,
                                        contentDescription = null,
                                        tint = semantics.onSuccessContainer,
                                        modifier = Modifier.size(28.dp),
                                    )
                                    Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                        Text(
                                            text = "All synced",
                                            style = MaterialTheme.typography.titleMedium,
                                            color = semantics.onSuccessContainer,
                                        )
                                        Text(
                                            text = "${directPlan.unchangedCount} save file(s) match SaveHub via Direct Sync.",
                                            style = MaterialTheme.typography.bodySmall,
                                            color = semantics.onSuccessContainer.copy(alpha = 0.85f),
                                        )
                                    }
                                }
                            }
                        }

                        else -> {
                            Card(
                                shape = RoundedCornerShape(24.dp),
                                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerHigh),
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                Row(
                                    modifier = Modifier.padding(18.dp),
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    if (state.isScanningDirect) {
                                        CircularProgressIndicator(modifier = Modifier.size(22.dp), strokeWidth = 2.dp)
                                    } else {
                                        Icon(Icons.Outlined.Sync, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
                                    }
                                    Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                        Text(
                                            text = if (state.isScanningDirect) "Scanning local folders..." else "Ready to check saves",
                                            style = MaterialTheme.typography.titleMedium,
                                        )
                                        Text(
                                            text = "$grantedDirectCount folder(s) linked for Direct Sync.",
                                            style = MaterialTheme.typography.bodySmall,
                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        )
                                    }
                                    OutlinedButton(onClick = onGoToFolders, shapes = ButtonDefaults.shapes()) {
                                        Text("Folders")
                                    }
                                }
                            }
                        }
                    }
                }

                !state.prefs.hasSyncthingKey || state.syncthingSnapshot == null -> {
                    Card(
                        shape = RoundedCornerShape(24.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerHigh),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Column(
                            modifier = Modifier.padding(18.dp),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                Icon(Icons.Outlined.Sync, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
                                Text("Next step: Connect Syncthing-Fork", style = MaterialTheme.typography.titleMedium)
                            }
                            Text(
                                text = if (state.syncthingError != null) {
                                    state.syncthingError
                                } else {
                                    "Paste Syncthing-Fork's local API key so SaveHub Companion can inspect and configure your save folders in one tap."
                                },
                                style = MaterialTheme.typography.bodyMedium,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                Button(
                                    onClick = onGoToSettings,
                                    shapes = ButtonDefaults.shapes(),
                                ) {
                                    Icon(Icons.Outlined.Settings, contentDescription = null, modifier = Modifier.size(18.dp))
                                    Spacer(Modifier.width(6.dp))
                                    Text("Open Settings")
                                }
                                OutlinedButton(
                                    onClick = {
                                        if (!DeviceInspector.openSyncthing(context)) {
                                            onShowMessage("Syncthing-Fork is not installed")
                                        }
                                    },
                                    shapes = ButtonDefaults.shapes(),
                                ) {
                                    Icon(Icons.AutoMirrored.Outlined.Launch, contentDescription = null, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(6.dp))
                                    Text("Open Syncthing-Fork")
                                }
                            }
                        }
                    }
                }

                diff != null && diff.missingPathFolderIds.isNotEmpty() -> {
                    Card(
                        shape = RoundedCornerShape(24.dp),
                        colors = CardDefaults.cardColors(containerColor = semantics.warningContainer.copy(alpha = 0.7f)),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Column(
                            modifier = Modifier.padding(18.dp),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Text(
                                text = "Choose local folders (${diff.missingPathFolderIds.size})",
                                style = MaterialTheme.typography.titleMedium,
                                color = semantics.onWarningContainer,
                            )
                            Text(
                                text = "Pick where your saves live on this handheld before applying Syncthing changes.",
                                style = MaterialTheme.typography.bodyMedium,
                                color = semantics.onWarningContainer.copy(alpha = 0.85f),
                            )
                            Button(onClick = onGoToFolders, shapes = ButtonDefaults.shapes()) {
                                Text("Review folders")
                            }
                        }
                    }
                }

                diff != null && diff.hasActionableChanges -> {
                    Card(
                        shape = RoundedCornerShape(24.dp),
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.65f)),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Column(
                            modifier = Modifier.padding(18.dp),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Text(
                                text = "${diff.pendingChangeCount} folder setup step(s) ready",
                                style = MaterialTheme.typography.titleMedium,
                            )
                            Text(
                                text = if (diff.removals.isNotEmpty()) {
                                    "SaveHub is ready to move this device off ${diff.removals.size} shared folder(s) onto its own folders while keeping your save files intact."
                                } else {
                                    "Review the local save paths and apply them to Syncthing-Fork in one tap."
                                },
                                style = MaterialTheme.typography.bodyMedium,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                            Button(onClick = onGoToFolders, shapes = ButtonDefaults.shapes()) {
                                Text("Review & Apply")
                            }
                        }
                    }
                }

                diff != null && diff.isFullySynced -> {
                    Card(
                        shape = RoundedCornerShape(24.dp),
                        colors = CardDefaults.cardColors(containerColor = semantics.successContainer.copy(alpha = 0.65f)),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Row(
                            modifier = Modifier.padding(18.dp),
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.CheckCircle,
                                contentDescription = null,
                                tint = semantics.onSuccessContainer,
                                modifier = Modifier.size(28.dp),
                            )
                            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                Text(
                                    text = "All synced",
                                    style = MaterialTheme.typography.titleMedium,
                                    color = semantics.onSuccessContainer,
                                )
                                Text(
                                    text = "Every SaveHub folder is configured in Syncthing-Fork. Saves are safely backed up and routed.",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = semantics.onSuccessContainer.copy(alpha = 0.85f),
                                )
                            }
                        }
                    }
                }
            }
        }

        // Installed Emulators Card
        item {
            Card(
                shape = RoundedCornerShape(24.dp),
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(
                    modifier = Modifier.padding(18.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    ExpressiveSectionHeader(
                        title = "Detected emulators",
                        subtitle = "Reported to SaveHub to help configure your Apps & folders tab",
                        trailing = {
                            FilledTonalButton(
                                onClick = onSendReport,
                                enabled = !state.isReporting,
                                shapes = ButtonDefaults.shapes(),
                            ) {
                                if (state.isReporting) {
                                    CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp)
                                } else {
                                    Icon(Icons.Outlined.CloudUpload, contentDescription = null, modifier = Modifier.size(16.dp))
                                }
                                Spacer(Modifier.width(6.dp))
                                Text("Send report")
                            }
                        },
                    )

                    if (state.deviceFacts.installedEmulators.isEmpty()) {
                        Text(
                            text = "No supported emulator APKs detected. If your emulator uses a custom package name, configure its path directly under Folders.",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    } else {
                        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            state.deviceFacts.installedEmulators.forEach { emu ->
                                Surface(
                                    shape = RoundedCornerShape(16.dp),
                                    color = MaterialTheme.colorScheme.surfaceContainerLow,
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Row(
                                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                                    ) {
                                        Box(
                                            modifier = Modifier
                                                .size(36.dp)
                                                .clip(RoundedCornerShape(10.dp))
                                                .background(MaterialTheme.colorScheme.primaryContainer),
                                            contentAlignment = Alignment.Center,
                                        ) {
                                            Icon(
                                                imageVector = Icons.Outlined.SportsEsports,
                                                contentDescription = null,
                                                tint = MaterialTheme.colorScheme.onPrimaryContainer,
                                                modifier = Modifier.size(18.dp),
                                            )
                                        }
                                        Column(modifier = Modifier.weight(1f)) {
                                            Text(emu.displayName, style = MaterialTheme.typography.titleSmall)
                                            Text(
                                                text = emu.defaultPath,
                                                style = MonoPathStyle,
                                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }

                    if (!plan?.systems.isNullOrEmpty()) {
                        FlowRow(
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            plan.systems.forEach { sys ->
                                AssistChip(onClick = {}, label = { Text(sys.uppercase()) })
                            }
                        }
                    }
                }
            }
        }

        // Open Web UI shortcut
        item {
            OutlinedButton(
                onClick = {
                    val url = "${state.prefs.hubUrl}/devices/${state.prefs.deviceId}"
                    if (!DeviceInspector.openUrl(context, url)) {
                        onShowMessage("Could not open browser")
                    }
                },
                shapes = ButtonDefaults.shapes(),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Icon(Icons.AutoMirrored.Outlined.OpenInNew, contentDescription = null, modifier = Modifier.size(18.dp))
                Spacer(Modifier.width(8.dp))
                Text("Open SaveHub Web UI")
            }
            Spacer(Modifier.height(8.dp))
        }
    }
}
