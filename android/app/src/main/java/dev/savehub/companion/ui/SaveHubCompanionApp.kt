package dev.savehub.companion.ui

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.ContainedLoadingIndicator
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import dev.savehub.companion.core.DirectRoots
import dev.savehub.companion.core.SyncMode
import dev.savehub.companion.ui.components.AdaptiveCompanionScaffold
import dev.savehub.companion.ui.components.CompanionTab
import dev.savehub.companion.ui.screens.FloatingApplyBar
import dev.savehub.companion.ui.screens.FloatingDirectSyncBar
import dev.savehub.companion.ui.screens.FoldersScreen
import dev.savehub.companion.ui.screens.OverviewScreen
import dev.savehub.companion.ui.screens.PairScreen
import dev.savehub.companion.ui.screens.SettingsScreen
import dev.savehub.companion.ui.theme.SaveHubCompanionTheme

@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
fun SaveHubCompanionApp(
    viewModel: CompanionViewModel = viewModel(),
) {
    val state by viewModel.uiState.collectAsStateWithLifecycle()
    val snackbarHostState = remember { SnackbarHostState() }

    LaunchedEffect(state.snackbarMessage) {
        val msg = state.snackbarMessage
        if (msg != null) {
            snackbarHostState.showSnackbar(msg)
            viewModel.consumeSnackbar()
        }
    }

    SaveHubCompanionTheme(
        themeMode = state.prefs.themeMode,
        dynamicColor = state.prefs.dynamicColor,
    ) {
        val motion = MaterialTheme.motionScheme

        if (!state.prefsLoaded) {
            Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                ContainedLoadingIndicator()
            }
            return@SaveHubCompanionTheme
        }

        AnimatedContent(
            targetState = state.prefs.isPaired,
            transitionSpec = {
                fadeIn(motion.defaultEffectsSpec()) togetherWith fadeOut(motion.fastEffectsSpec())
            },
            label = "root_flow",
        ) { paired ->
            if (!paired) {
                PairScreen(
                    state = state,
                    snackbarHostState = snackbarHostState,
                    onHubUrlChange = viewModel::updateHubUrlDraft,
                    onTestHub = { viewModel.testHubHealth() },
                    onCodeChange = viewModel::updatePairingCode,
                    onSyncthingChange = { host, key ->
                        viewModel.updateSyncthingDraft(host = host, apiKey = key)
                    },
                    onPair = viewModel::pairDevice,
                    onShowMessage = viewModel::postMessage,
                )
            } else {
                val hasGrantedDirectFolders =
                    DirectRoots.linked(state.plan?.directRoots.orEmpty(), state.prefs.directFolderUris).isNotEmpty()
                val pendingCount = when (state.effectiveSyncMode) {
                    SyncMode.DIRECT -> state.directSyncPlan?.pendingCount ?: 0
                    SyncMode.SYNCTHING -> state.reconcileDiff?.pendingChangeCount ?: 0
                }
                val missingCount = state.reconcileDiff?.missingPathFolderIds?.size ?: 0

                AdaptiveCompanionScaffold(
                    selectedTab = state.activeTab,
                    onSelectTab = viewModel::selectTab,
                    pendingFoldersBadge = pendingCount,
                    snackbarHostState = snackbarHostState,
                    floatingActionOverlay = {
                        if (state.activeTab == CompanionTab.FOLDERS) {
                            when {
                                state.effectiveSyncMode == SyncMode.DIRECT && hasGrantedDirectFolders -> {
                                    FloatingDirectSyncBar(
                                        directPlan = state.directSyncPlan,
                                        isScanning = state.isScanningDirect,
                                        isSyncing = state.isDirectSyncing,
                                        onSyncClick = viewModel::runDirectSync,
                                    )
                                }
                                state.effectiveSyncMode == SyncMode.SYNCTHING && pendingCount > 0 -> {
                                    FloatingApplyBar(
                                        pendingCount = pendingCount,
                                        missingPathsCount = missingCount,
                                        isApplying = state.isApplying,
                                        onApplyClick = viewModel::openApplySheet,
                                    )
                                }
                            }
                        }
                    },
                ) { _, innerPadding ->
                    AnimatedContent(
                        targetState = state.activeTab,
                        transitionSpec = {
                            fadeIn(motion.fastEffectsSpec()) togetherWith fadeOut(motion.fastEffectsSpec())
                        },
                        label = "tab_content",
                    ) { tab ->
                        when (tab) {
                            CompanionTab.OVERVIEW -> OverviewScreen(
                                state = state,
                                innerPadding = innerPadding,
                                onRefresh = viewModel::refreshAll,
                                onGoToFolders = { viewModel.selectTab(CompanionTab.FOLDERS) },
                                onGoToSettings = { viewModel.selectTab(CompanionTab.SETTINGS) },
                                onSyncDirect = viewModel::runDirectSync,
                                onSendReport = viewModel::sendReportNow,
                                onShowMessage = viewModel::postMessage,
                            )
                            CompanionTab.FOLDERS -> FoldersScreen(
                                state = state,
                                innerPadding = innerPadding,
                                onRefresh = viewModel::refreshAll,
                                onPathOverride = viewModel::setPathOverride,
                                onOpenApply = viewModel::openApplySheet,
                                onDismissApply = viewModel::dismissApplySheet,
                                onConfirmApply = viewModel::executeApplyPlan,
                                onGrantDirectFolder = viewModel::grantDirectFolder,
                                onRevokeDirectFolder = viewModel::revokeDirectFolder,
                                onRunDirectSync = viewModel::runDirectSync,
                                onGoToSettings = { viewModel.selectTab(CompanionTab.SETTINGS) },
                                onShowMessage = viewModel::postMessage,
                            )
                            CompanionTab.SETTINGS -> SettingsScreen(
                                state = state,
                                innerPadding = innerPadding,
                                onTestHub = { viewModel.testHubHealth() },
                                onUnpair = viewModel::unpair,
                                onSyncModeChange = viewModel::setSyncMode,
                                onSyncthingDraftChange = viewModel::updateSyncthingDraft,
                                onSaveAndTestSyncthing = viewModel::saveAndTestSyncthing,
                                onThemeModeChange = viewModel::setThemeMode,
                                onDynamicColorChange = viewModel::setDynamicColor,
                                onSendReport = viewModel::sendReportNow,
                                onShowMessage = viewModel::postMessage,
                                onBackgroundSettingsChange = viewModel::setBackgroundSettings,
                                onRequestUnrestricted = viewModel::requestUnrestrictedBackground,
                                onRefreshRestriction = viewModel::refreshBackgroundRestriction,
                            )
                        }
                    }
                }
            }
        }
    }
}
