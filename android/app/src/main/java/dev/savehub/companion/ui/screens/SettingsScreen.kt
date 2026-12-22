package dev.savehub.companion.ui.screens

import android.os.Build
import android.text.format.DateUtils
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Launch
import androidx.compose.material.icons.automirrored.outlined.OpenInNew
import androidx.compose.material.icons.outlined.CloudUpload
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.BatteryChargingFull
import androidx.compose.material.icons.outlined.Key
import androidx.compose.material.icons.outlined.Schedule
import androidx.compose.material.icons.outlined.LinkOff
import androidx.compose.material.icons.outlined.Palette
import androidx.compose.material.icons.outlined.Sync
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.AlertDialog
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
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.LifecycleResumeEffect
import dev.savehub.companion.data.BackgroundSyncSettings
import dev.savehub.companion.BuildConfig
import dev.savehub.companion.core.SyncMode
import dev.savehub.companion.core.SyncthingProtocol
import dev.savehub.companion.data.DeviceInspector
import dev.savehub.companion.ui.CompanionUiState
import dev.savehub.companion.ui.components.ConnectedToggleRow
import dev.savehub.companion.ui.components.PillTone
import dev.savehub.companion.ui.components.StatusPill
import dev.savehub.companion.ui.theme.MonoPathStyle
import dev.savehub.companion.ui.theme.ThemeMode

@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
fun SettingsScreen(
    state: CompanionUiState,
    innerPadding: PaddingValues,
    onTestHub: () -> Unit,
    onUnpair: () -> Unit,
    onSyncModeChange: (SyncMode) -> Unit,
    onSyncthingDraftChange: (host: String, proto: SyncthingProtocol, key: String) -> Unit,
    onSaveAndTestSyncthing: () -> Unit,
    onThemeModeChange: (ThemeMode) -> Unit,
    onDynamicColorChange: (Boolean) -> Unit,
    onSendReport: () -> Unit,
    onShowMessage: (String) -> Unit,
    onBackgroundSettingsChange: (BackgroundSyncSettings) -> Unit = {},
    onRequestUnrestricted: () -> Unit = {},
    onRefreshRestriction: () -> Unit = {},
) {
    // Coming back from the battery settings screen: re-check the exemption.
    LifecycleResumeEffect(Unit) {
        onRefreshRestriction()
        onPauseOrDispose {}
    }
    val context = LocalContext.current
    var showApiKey by rememberSaveable { mutableStateOf(false) }
    var showGuide by rememberSaveable { mutableStateOf(false) }
    var confirmUnpair by rememberSaveable { mutableStateOf(false) }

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
        // SaveHub Server Card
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
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text("SaveHub Server", style = MaterialTheme.typography.titleMedium)
                            Text(
                                text = "${state.prefs.deviceName} (${state.prefs.deviceId})",
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                        val health = state.hubHealth
                        when {
                            state.isTestingHub -> StatusPill("Checking...", PillTone.PRIMARY)
                            health?.isHealthy == true -> StatusPill("Online", PillTone.SUCCESS)
                            health?.isReachable == true -> StatusPill("Degraded", PillTone.WARNING)
                            state.hubHealthError != null -> StatusPill("Unreachable", PillTone.ERROR)
                        }
                    }

                    Surface(
                        shape = RoundedCornerShape(14.dp),
                        color = MaterialTheme.colorScheme.surfaceContainerLow,
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(
                            text = state.prefs.hubUrl,
                            style = MonoPathStyle,
                            modifier = Modifier.padding(12.dp),
                        )
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        FilledTonalButton(
                            onClick = onTestHub,
                            enabled = !state.isTestingHub,
                            shapes = ButtonDefaults.shapes(),
                            modifier = Modifier.weight(1f),
                        ) {
                            Text("Test hub")
                        }
                        OutlinedButton(
                            onClick = {
                                if (!DeviceInspector.openUrl(context, state.prefs.hubUrl)) {
                                    onShowMessage("Could not open browser")
                                }
                            },
                            shapes = ButtonDefaults.shapes(),
                            modifier = Modifier.weight(1f),
                        ) {
                            Icon(Icons.AutoMirrored.Outlined.OpenInNew, contentDescription = null, modifier = Modifier.size(16.dp))
                            Spacer(Modifier.width(6.dp))
                            Text("Web UI")
                        }
                    }

                    TextButton(
                        onClick = { confirmUnpair = true },
                        modifier = Modifier.align(Alignment.End),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.LinkOff,
                            contentDescription = null,
                            tint = MaterialTheme.colorScheme.error,
                            modifier = Modifier.size(16.dp),
                        )
                        Spacer(Modifier.width(6.dp))
                        Text("Unpair this handheld", color = MaterialTheme.colorScheme.error)
                    }
                }
            }
        }

        // Sync Method Card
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
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Icon(Icons.Outlined.Sync, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
                            Text("Sync method", style = MaterialTheme.typography.titleMedium)
                        }
                        StatusPill(
                            text = if (state.effectiveSyncMode == SyncMode.SYNCTHING) "Syncthing-Fork" else "Direct Sync",
                            tone = PillTone.PRIMARY,
                        )
                    }

                    ConnectedToggleRow(
                        options = SyncMode.entries,
                        selected = state.effectiveSyncMode,
                        labelOf = {
                            when (it) {
                                SyncMode.SYNCTHING -> "Syncthing-Fork"
                                SyncMode.DIRECT -> "Direct Sync"
                            }
                        },
                        onSelect = onSyncModeChange,
                    )

                    val syncthingInstalled = state.deviceFacts.syncthingPackage != null
                    val helperText = when {
                        state.prefs.syncModePref.isBlank() && state.effectiveSyncMode == SyncMode.SYNCTHING ->
                            "Auto-selected Syncthing-Fork because it is available on this handheld. Switch to Direct Sync anytime to skip Syncthing."
                        state.prefs.syncModePref.isBlank() && state.effectiveSyncMode == SyncMode.DIRECT ->
                            "Auto-selected Direct Sync because Syncthing-Fork was not detected. Saves transfer straight over HTTP via Android folder access."
                        state.effectiveSyncMode == SyncMode.SYNCTHING ->
                            if (syncthingInstalled) {
                                "Syncthing-Fork keeps saves synced continuously in the background while SaveHub snapshots and routes updates."
                            } else {
                                "Syncthing-Fork is selected, though the app was not detected on this device. Switch to Direct Sync if you do not run Syncthing."
                            }
                        else ->
                            "Direct Sync transfers saves straight between Android folders and SaveHub over HTTP without Syncthing."
                    }
                    Text(
                        text = helperText,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }

        // Background Sync Card (Direct Sync only; Syncthing syncs on its own)
        if (state.effectiveSyncMode == SyncMode.DIRECT) {
            item {
                BackgroundSyncCard(
                    state = state,
                    onChange = onBackgroundSettingsChange,
                    onRequestUnrestricted = onRequestUnrestricted,
                )
            }
        }

        // Local Syncthing-Fork Card
        item {
            var expandSyncthingInDirect by rememberSaveable { mutableStateOf(false) }
            val showSyncthingBody = state.effectiveSyncMode == SyncMode.SYNCTHING || expandSyncthingInDirect
            Card(
                shape = RoundedCornerShape(24.dp),
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(
                    modifier = Modifier.padding(18.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Icon(Icons.Outlined.Sync, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
                            Text("Syncthing-Fork (local API)", style = MaterialTheme.typography.titleMedium)
                        }
                        when {
                            state.syncthingSnapshot != null -> StatusPill("Connected", PillTone.SUCCESS)
                            state.effectiveSyncMode == SyncMode.DIRECT -> {
                                TextButton(onClick = { expandSyncthingInDirect = !expandSyncthingInDirect }) {
                                    Text(if (expandSyncthingInDirect) "Hide" else "Configure")
                                }
                            }
                        }
                    }

                    if (state.effectiveSyncMode == SyncMode.DIRECT && !expandSyncthingInDirect) {
                        Text(
                            text = if (state.deviceFacts.syncthingPackage != null) {
                                "Syncthing-Fork is installed on this device, though Direct Sync is currently active."
                            } else {
                                "Optional — not needed while Direct Sync is active."
                            },
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }

                    AnimatedVisibility(visible = showSyncthingBody) {
                        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {

                    OutlinedTextField(
                        value = state.syncthingHostDraft,
                        onValueChange = { onSyncthingDraftChange(it, state.syncthingProtocolDraft, state.syncthingApiKeyDraft) },
                        singleLine = true,
                        label = { Text("Host & port") },
                        placeholder = { Text("127.0.0.1:8384") },
                        textStyle = MonoPathStyle,
                        shape = RoundedCornerShape(16.dp),
                        modifier = Modifier.fillMaxWidth(),
                    )

                    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(
                            text = "Protocol",
                            style = MaterialTheme.typography.labelMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        ConnectedToggleRow(
                            options = SyncthingProtocol.entries,
                            selected = state.syncthingProtocolDraft,
                            labelOf = {
                                when (it) {
                                    SyncthingProtocol.AUTO -> "Auto"
                                    SyncthingProtocol.HTTPS -> "HTTPS"
                                    SyncthingProtocol.HTTP -> "HTTP"
                                }
                            },
                            onSelect = { proto ->
                                onSyncthingDraftChange(state.syncthingHostDraft, proto, state.syncthingApiKeyDraft)
                            },
                        )
                    }

                    OutlinedTextField(
                        value = state.syncthingApiKeyDraft,
                        onValueChange = { onSyncthingDraftChange(state.syncthingHostDraft, state.syncthingProtocolDraft, it) },
                        singleLine = true,
                        label = { Text("API Key") },
                        leadingIcon = { Icon(Icons.Outlined.Key, contentDescription = null) },
                        trailingIcon = {
                            IconButton(onClick = { showApiKey = !showApiKey }) {
                                Icon(
                                    imageVector = if (showApiKey) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility,
                                    contentDescription = "Toggle API key visibility",
                                )
                            }
                        },
                        visualTransformation = if (showApiKey) VisualTransformation.None else PasswordVisualTransformation(),
                        textStyle = MonoPathStyle,
                        shape = RoundedCornerShape(16.dp),
                        modifier = Modifier.fillMaxWidth(),
                    )

                    if (state.syncthingError != null) {
                        Text(
                            text = state.syncthingError,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.error,
                        )
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        OutlinedButton(
                            onClick = {
                                if (!DeviceInspector.openSyncthing(context)) {
                                    onShowMessage("Syncthing-Fork is not installed on this device")
                                }
                            },
                            shapes = ButtonDefaults.shapes(),
                            modifier = Modifier.weight(1f),
                        ) {
                            Icon(Icons.AutoMirrored.Outlined.Launch, contentDescription = null, modifier = Modifier.size(16.dp))
                            Spacer(Modifier.width(6.dp))
                            Text("Open Syncthing")
                        }
                        Button(
                            onClick = onSaveAndTestSyncthing,
                            enabled = !state.isTestingSyncthing,
                            shapes = ButtonDefaults.shapes(),
                            modifier = Modifier.weight(1f),
                        ) {
                            if (state.isTestingSyncthing) {
                                CircularProgressIndicator(
                                    modifier = Modifier.size(16.dp),
                                    strokeWidth = 2.dp,
                                    color = MaterialTheme.colorScheme.onPrimary,
                                )
                                Spacer(Modifier.width(6.dp))
                            }
                            Text("Save & Test")
                        }
                    }

                    Surface(
                        shape = RoundedCornerShape(16.dp),
                        color = MaterialTheme.colorScheme.surfaceContainerLow,
                        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.55f)),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Column(modifier = Modifier.padding(12.dp)) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text("Android 15 & 16 setup guide", style = MaterialTheme.typography.titleSmall)
                                TextButton(onClick = { showGuide = !showGuide }) {
                                    Text(if (showGuide) "Hide" else "Show")
                                    Icon(
                                        imageVector = if (showGuide) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                                        contentDescription = null,
                                    )
                                }
                            }
                            AnimatedVisibility(visible = showGuide) {
                                Column(
                                    modifier = Modifier.padding(top = 6.dp),
                                    verticalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    Text(
                                        "1. In Android App Settings for Syncthing-Fork, grant \"Allow management of all files\" so it can sync /storage/emulated/0/... save directories.",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                    Text(
                                        "2. Open Syncthing-Fork -> Settings -> Web GUI and copy its API Key (Syncthing-Fork enforces local HTTPS by default, which Auto detects).",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                    Text(
                                        "3. Keep Syncthing-Fork battery usage Unrestricted on Android 15/16 for reliable background syncing.",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                    Text(
                                        "4. For Pokedaisy, point its saves and states directory to shared storage (e.g. /storage/emulated/0/Pokedaisy).",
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
        }

        // Appearance Card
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
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Icon(Icons.Outlined.Palette, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
                        Text("Appearance", style = MaterialTheme.typography.titleMedium)
                    }

                    ConnectedToggleRow(
                        options = ThemeMode.entries,
                        selected = state.prefs.themeMode,
                        labelOf = { it.label },
                        onSelect = onThemeModeChange,
                    )

                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Column(modifier = Modifier.weight(1f)) {
                                Text("Dynamic wallpaper colors", style = MaterialTheme.typography.titleSmall)
                                Text(
                                    text = "Blend with Android's Material You palette instead of SaveHub Violet.",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            Spacer(Modifier.width(12.dp))
                            Switch(
                                checked = state.prefs.dynamicColor,
                                onCheckedChange = onDynamicColorChange,
                            )
                        }
                    }
                }
            }
        }

        // Diagnostics Card
        item {
            Card(
                shape = RoundedCornerShape(24.dp),
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerLow),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(
                    modifier = Modifier.padding(18.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text("Diagnostics", style = MaterialTheme.typography.titleMedium)
                    Text(
                        text = "SaveHub Companion v${BuildConfig.VERSION_NAME}",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Text(
                        text = "${state.deviceFacts.model} · Android ${state.deviceFacts.osVersion} (API ${state.deviceFacts.sdkInt})",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Text(
                        text = "Syncthing package: ${state.deviceFacts.syncthingPackage ?: "not detected"}",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    FilledTonalButton(
                        onClick = onSendReport,
                        enabled = !state.isReporting,
                        shapes = ButtonDefaults.shapes(),
                    ) {
                        Icon(Icons.Outlined.CloudUpload, contentDescription = null, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(6.dp))
                        Text("Send diagnostic report")
                    }
                }
            }
        }
    }

    if (confirmUnpair) {
        AlertDialog(
            onDismissRequest = { confirmUnpair = false },
            title = { Text("Unpair this handheld?") },
            text = {
                Text("This clears your SaveHub pairing token on this device. Your save files and Syncthing folders are not touched.")
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        confirmUnpair = false
                        onUnpair()
                    },
                ) {
                    Text("Unpair", color = MaterialTheme.colorScheme.error)
                }
            },
            dismissButton = {
                TextButton(onClick = { confirmUnpair = false }) {
                    Text("Cancel")
                }
            },
        )
    }
}

@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun BackgroundSyncCard(
    state: CompanionUiState,
    onChange: (BackgroundSyncSettings) -> Unit,
    onRequestUnrestricted: () -> Unit,
) {
    val bg = state.prefs.background
    val last = state.prefs.lastBackgroundRun
    Card(
        shape = RoundedCornerShape(24.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(
            modifier = Modifier.padding(18.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Icon(Icons.Outlined.Schedule, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
                    Text("Background sync", style = MaterialTheme.typography.titleMedium)
                }
                Switch(checked = bg.enabled, onCheckedChange = { onChange(bg.copy(enabled = it)) })
            }

            Text(
                text = if (bg.enabled) {
                    "Saves sync on their own while you play. SaveHub waits for a network connection and stays idle without one, and checks cost almost no data when nothing changed."
                } else {
                    "Saves only sync when you tap Sync."
                },
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )

            AnimatedVisibility(visible = bg.enabled) {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Text("Check SaveHub every", style = MaterialTheme.typography.titleSmall)
                    ConnectedToggleRow(
                        options = BackgroundSyncSettings.INTERVALS,
                        selected = bg.intervalMinutes.takeIf { it in BackgroundSyncSettings.INTERVALS } ?: 30,
                        labelOf = { if (it < 60) "$it min" else "${it / 60} hr" },
                        onSelect = { onChange(bg.copy(intervalMinutes = it)) },
                    )

                    SettingSwitch(
                        title = "Sync right after you save",
                        body = "Starts a sync about 30 seconds after a save changes, so other devices get it before the next check.",
                        checked = bg.onSaveChange,
                        onChange = { onChange(bg.copy(onSaveChange = it)) },
                    )
                    SettingSwitch(
                        title = "Only on Wi-Fi",
                        body = "Never use mobile data. Syncs wait until you're on Wi-Fi or another unmetered network.",
                        checked = bg.wifiOnly,
                        onChange = { onChange(bg.copy(wifiOnly = it)) },
                    )

                    Text(
                        text = when {
                            last.atMs == 0L -> "No background sync yet."
                            else -> "Last background sync " +
                                DateUtils.getRelativeTimeSpanString(last.atMs, System.currentTimeMillis(), DateUtils.MINUTE_IN_MILLIS) +
                                ": " + last.summary
                        },
                        style = MaterialTheme.typography.bodySmall,
                        color = if (last.ok) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.error,
                    )

                    if (!state.backgroundUnrestricted) {
                        Surface(
                            shape = RoundedCornerShape(16.dp),
                            color = MaterialTheme.colorScheme.surfaceContainerLow,
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Column(
                                modifier = Modifier.padding(14.dp),
                                verticalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Text("Android may delay syncs", style = MaterialTheme.typography.titleSmall)
                                Text(
                                    text = "If you rarely open this app, Android can hold background syncs back for hours. Letting SaveHub run unrestricted keeps them on schedule; it still only runs at the times above.",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                                FilledTonalButton(onClick = onRequestUnrestricted, shapes = ButtonDefaults.shapes()) {
                                    Icon(Icons.Outlined.BatteryChargingFull, contentDescription = null, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(6.dp))
                                    Text("Keep syncs on time")
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun SettingSwitch(
    title: String,
    body: String,
    checked: Boolean,
    onChange: (Boolean) -> Unit,
) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Column(modifier = Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.titleSmall)
            Text(
                text = body,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        Spacer(Modifier.width(12.dp))
        Switch(checked = checked, onCheckedChange = onChange)
    }
}
