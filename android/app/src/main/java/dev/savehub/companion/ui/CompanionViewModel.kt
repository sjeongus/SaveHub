package dev.savehub.companion.ui

import android.app.Application
import android.content.Intent
import android.net.Uri
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import dev.savehub.companion.core.ApplyOutcome
import dev.savehub.companion.core.ApplyStepProgress
import dev.savehub.companion.core.DirectSyncEngine
import dev.savehub.companion.core.DirectSyncOutcome
import dev.savehub.companion.core.DirectSyncPlan
import dev.savehub.companion.core.DirectSyncProgress
import dev.savehub.companion.core.HubHealth
import dev.savehub.companion.core.HubPlan
import dev.savehub.companion.core.LocalSyncthingClient
import dev.savehub.companion.core.LocalSyncthingSnapshot
import dev.savehub.companion.core.PairRequest
import dev.savehub.companion.core.PlanApplier
import dev.savehub.companion.core.PlanReconciler
import dev.savehub.companion.core.ReconcileDiff
import dev.savehub.companion.core.ReportPayload
import dev.savehub.companion.core.SaveHubApiException
import dev.savehub.companion.core.SaveHubClient
import dev.savehub.companion.core.SyncMode
import dev.savehub.companion.core.SyncthingProtocol
import dev.savehub.companion.data.CompanionPreferences
import dev.savehub.companion.data.DeviceFacts
import dev.savehub.companion.data.DeviceInspector
import dev.savehub.companion.data.PreferencesStore
import dev.savehub.companion.data.SafDirectFileStore
import dev.savehub.companion.ui.components.CompanionTab
import dev.savehub.companion.ui.theme.ThemeMode
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

data class CompanionUiState(
    val prefsLoaded: Boolean = false,
    val prefs: CompanionPreferences = CompanionPreferences(),
    val deviceFacts: DeviceFacts,
    val effectiveSyncMode: SyncMode = SyncMode.SYNCTHING,
    val activeTab: CompanionTab = CompanionTab.OVERVIEW,

    // Pair screen / Settings drafts
    val hubUrlDraft: String = "",
    val pairingCode: String = "",
    val syncthingHostDraft: String = "127.0.0.1:8384",
    val syncthingProtocolDraft: SyncthingProtocol = SyncthingProtocol.AUTO,
    val syncthingApiKeyDraft: String = "",

    // Hub health & pairing
    val hubHealth: HubHealth? = null,
    val hubHealthError: String? = null,
    val isTestingHub: Boolean = false,
    val isPairing: Boolean = false,
    val pairError: String? = null,

    // Plan & Syncthing
    val plan: HubPlan? = null,
    val planError: String? = null,
    val isRefreshingPlan: Boolean = false,
    val syncthingSnapshot: LocalSyncthingSnapshot? = null,
    val syncthingError: String? = null,
    val isTestingSyncthing: Boolean = false,
    val reconcileDiff: ReconcileDiff? = null,

    // Direct sync (SAF fallback without Syncthing)
    val directSyncPlan: DirectSyncPlan? = null,
    val isScanningDirect: Boolean = false,
    val isDirectSyncing: Boolean = false,
    val directSyncProgress: DirectSyncProgress? = null,
    val directSyncOutcome: DirectSyncOutcome? = null,
    val directSyncError: String? = null,

    // Apply modal & logs
    val showApplySheet: Boolean = false,
    val isApplying: Boolean = false,
    val applyProgress: ApplyStepProgress? = null,
    val applyOutcome: ApplyOutcome? = null,
    val isReporting: Boolean = false,
    val lastReportOk: Boolean? = null,
    val recentLogs: List<String> = emptyList(),
    val snackbarMessage: String? = null,
)

class CompanionViewModel(application: Application) : AndroidViewModel(application) {
    private val store = PreferencesStore(application)
    private val saveHubClient = SaveHubClient()

    private val _uiState = MutableStateFlow(
        CompanionUiState(
            deviceFacts = DeviceInspector.inspect(application),
        ),
    )
    val uiState: StateFlow<CompanionUiState> = _uiState.asStateFlow()

    private var draftsInitialized = false
    private var lastPairedState = false

    init {
        viewModelScope.launch {
            store.preferencesFlow.collect { prefs ->
                _uiState.update { state ->
                    val initDrafts = !draftsInitialized
                    if (initDrafts) {
                        draftsInitialized = true
                    }
                    val next = state.copy(
                        prefsLoaded = true,
                        prefs = prefs,
                        hubUrlDraft = if (initDrafts) prefs.hubUrl else state.hubUrlDraft,
                        syncthingHostDraft = if (initDrafts) prefs.syncthingHost else state.syncthingHostDraft,
                        syncthingProtocolDraft = if (initDrafts) prefs.syncthingProtocol else state.syncthingProtocolDraft,
                        syncthingApiKeyDraft = if (initDrafts) prefs.syncthingApiKey else state.syncthingApiKeyDraft,
                    )
                    next.withReconciled()
                }

                if (prefs.isPaired && !lastPairedState) {
                    lastPairedState = true
                    refreshAll()
                } else if (!prefs.isPaired) {
                    lastPairedState = false
                }
            }
        }
    }

    fun selectTab(tab: CompanionTab) {
        _uiState.update { it.copy(activeTab = tab) }
    }

    fun refreshDeviceFacts() {
        val facts = DeviceInspector.inspect(getApplication())
        _uiState.update { it.copy(deviceFacts = facts).withReconciled() }
    }

    fun updateHubUrlDraft(url: String) {
        _uiState.update { it.copy(hubUrlDraft = url, hubHealth = null, hubHealthError = null, pairError = null) }
    }

    fun updatePairingCode(code: String) {
        _uiState.update { it.copy(pairingCode = code.filter(Char::isDigit).take(6), pairError = null) }
    }

    fun updateSyncthingDraft(
        host: String = _uiState.value.syncthingHostDraft,
        protocol: SyncthingProtocol = _uiState.value.syncthingProtocolDraft,
        apiKey: String = _uiState.value.syncthingApiKeyDraft,
    ) {
        _uiState.update {
            it.copy(
                syncthingHostDraft = host,
                syncthingProtocolDraft = protocol,
                syncthingApiKeyDraft = apiKey,
                syncthingError = null,
            )
        }
    }

    fun consumeSnackbar() {
        _uiState.update { it.copy(snackbarMessage = null) }
    }

    fun postMessage(msg: String) {
        _uiState.update { it.copy(snackbarMessage = msg) }
    }

    fun testHubHealth(urlOverride: String? = null) {
        val raw = urlOverride ?: _uiState.value.hubUrlDraft.ifBlank { _uiState.value.prefs.hubUrl }
        viewModelScope.launch {
            _uiState.update { it.copy(isTestingHub = true, hubHealthError = null) }
            val result = saveHubClient.checkHealth(raw)
            result.onSuccess { health ->
                _uiState.update {
                    it.copy(
                        isTestingHub = false,
                        hubHealth = health,
                        hubHealthError = if (!health.isReachable) "Hub reachable but database status is ${health.sqlite}" else null,
                    )
                }
            }.onFailure { err ->
                _uiState.update {
                    it.copy(
                        isTestingHub = false,
                        hubHealth = null,
                        hubHealthError = err.message ?: "Could not reach SaveHub",
                    )
                }
            }
        }
    }

    fun pairDevice() {
        val state = _uiState.value
        val hubUrl = SaveHubClient.normalizeBaseUrl(state.hubUrlDraft)
        val code = state.pairingCode.filter(Char::isDigit)
        if (hubUrl.isBlank()) {
            _uiState.update { it.copy(pairError = "Enter your SaveHub URL first") }
            return
        }
        if (code.length != 6) {
            _uiState.update { it.copy(pairError = "Enter the 6-digit pairing code shown in SaveHub") }
            return
        }

        viewModelScope.launch {
            _uiState.update { it.copy(isPairing = true, pairError = null) }
            val facts = DeviceInspector.inspect(getApplication())

            // Persist any Syncthing settings entered during pairing so we can query local Syncthing ID too.
            val stHost = state.syncthingHostDraft.trim().ifBlank { "127.0.0.1:8384" }
            val stKey = state.syncthingApiKeyDraft.trim()
            val stProto = state.syncthingProtocolDraft
            if (stKey.isNotBlank()) {
                store.saveSyncthingSettings(stHost, stProto, stKey)
            }

            var mySyncthingId = ""
            var initialSnapshot: LocalSyncthingSnapshot? = null
            if (stKey.isNotBlank()) {
                runCatching {
                    syncthingClient(stHost, stKey, stProto).snapshot()
                }.onSuccess { snap ->
                    initialSnapshot = snap
                    mySyncthingId = snap.myId
                }
            }

            try {
                val initialMode = resolveEffectiveSyncMode(
                    prefs = state.prefs.copy(syncthingApiKey = stKey),
                    facts = facts,
                )
                val res = saveHubClient.pair(
                    baseUrl = hubUrl,
                    request = PairRequest(
                        code = code,
                        syncthingDeviceId = mySyncthingId,
                        model = facts.model,
                        osVersion = facts.osVersion,
                        installedPackages = facts.installedPackageNames,
                        syncMode = initialMode.wireValue,
                    ),
                )
                store.savePairing(
                    hubUrl = hubUrl,
                    token = res.token,
                    deviceId = res.deviceId,
                    deviceName = res.deviceName,
                )
                _uiState.update {
                    it.copy(
                        isPairing = false,
                        pairingCode = "",
                        pairError = null,
                        deviceFacts = facts,
                        syncthingSnapshot = initialSnapshot ?: it.syncthingSnapshot,
                        activeTab = CompanionTab.OVERVIEW,
                        snackbarMessage = "Paired with ${res.deviceName}",
                    ).withReconciled()
                }
                refreshAll()
            } catch (e: Throwable) {
                _uiState.update {
                    it.copy(
                        isPairing = false,
                        pairError = e.message ?: "Pairing failed",
                    )
                }
            }
        }
    }

    fun saveAndTestSyncthing() {
        val state = _uiState.value
        val host = state.syncthingHostDraft.trim().ifBlank { "127.0.0.1:8384" }
        val key = state.syncthingApiKeyDraft.trim()
        val proto = state.syncthingProtocolDraft
        viewModelScope.launch {
            store.saveSyncthingSettings(host, proto, key)
            if (key.isBlank()) {
                _uiState.update {
                    it.copy(
                        syncthingSnapshot = null,
                        syncthingError = "Saved host. Enter Syncthing-Fork's API key to connect.",
                    ).withReconciled()
                }
                return@launch
            }
            fetchSyncthingSnapshot(host, key, proto, showToast = true)
        }
    }

    fun refreshAll() {
        val state = _uiState.value
        if (!state.prefs.isPaired) return
        refreshDeviceFacts()
        viewModelScope.launch {
            _uiState.update { it.copy(isRefreshingPlan = true, planError = null) }
            val healthJob = launch {
                saveHubClient.checkHealth(state.prefs.hubUrl)
                    .onSuccess { h -> _uiState.update { it.copy(hubHealth = h, hubHealthError = null) } }
                    .onFailure { e -> _uiState.update { it.copy(hubHealthError = e.message) } }
            }
            val planJob = launch {
                try {
                    val plan = saveHubClient.fetchPlan(state.prefs.hubUrl, state.prefs.token)
                    _uiState.update {
                        it.copy(
                            plan = plan,
                            planError = null,
                            isRefreshingPlan = false,
                        ).withReconciled()
                    }
                } catch (e: SaveHubApiException) {
                    _uiState.update {
                        it.copy(
                            isRefreshingPlan = false,
                            planError = if (e.statusCode == 401) "Session expired or unpaired. Pair again in Settings." else e.message,
                        )
                    }
                } catch (e: Throwable) {
                    _uiState.update {
                        it.copy(
                            isRefreshingPlan = false,
                            planError = e.message ?: "Failed to load SaveHub plan",
                        )
                    }
                }
            }
            val prefs = _uiState.value.prefs
            if (_uiState.value.effectiveSyncMode == SyncMode.SYNCTHING && prefs.hasSyncthingKey) {
                fetchSyncthingSnapshot(prefs.syncthingHost, prefs.syncthingApiKey, prefs.syncthingProtocol, showToast = false)
            } else if (prefs.hasSyncthingKey) {
                // Keep snapshot fresh in background if configured even while in direct mode.
                fetchSyncthingSnapshot(prefs.syncthingHost, prefs.syncthingApiKey, prefs.syncthingProtocol, showToast = false)
            }
            healthJob.join()
            planJob.join()
            if (_uiState.value.effectiveSyncMode == SyncMode.DIRECT && _uiState.value.plan != null) {
                refreshDirectPreviewInternal()
            }
        }
    }

    private suspend fun fetchSyncthingSnapshot(
        host: String,
        apiKey: String,
        protocol: SyncthingProtocol,
        showToast: Boolean,
    ) {
        _uiState.update { it.copy(isTestingSyncthing = true, syncthingError = null) }
        try {
            val st = syncthingClient(host, apiKey, protocol)
            st.ping()
            val snap = st.snapshot()
            _uiState.update {
                it.copy(
                    isTestingSyncthing = false,
                    syncthingSnapshot = snap,
                    syncthingError = null,
                    snackbarMessage = if (showToast) "Connected to Syncthing (${snap.folders.size} folder(s))" else it.snackbarMessage,
                ).withReconciled()
            }
        } catch (e: Throwable) {
            _uiState.update {
                it.copy(
                    isTestingSyncthing = false,
                    syncthingError = e.message ?: "Could not reach local Syncthing",
                ).withReconciled()
            }
        }
    }

    fun setPathOverride(folderId: String, path: String) {
        viewModelScope.launch {
            store.setPathOverride(folderId, path)
        }
    }

    fun openApplySheet() {
        _uiState.update {
            it.copy(
                showApplySheet = true,
                applyOutcome = null,
                applyProgress = null,
            )
        }
    }

    fun dismissApplySheet() {
        if (_uiState.value.isApplying) return
        _uiState.update { it.copy(showApplySheet = false) }
    }

    fun executeApplyPlan() {
        val state = _uiState.value
        val plan = state.plan ?: return
        val diff = state.reconcileDiff ?: return
        val prefs = state.prefs
        if (!prefs.hasSyncthingKey) {
            _uiState.update { it.copy(snackbarMessage = "Connect Syncthing-Fork's API key in Settings first") }
            return
        }

        viewModelScope.launch {
            _uiState.update {
                it.copy(
                    isApplying = true,
                    applyOutcome = null,
                    applyProgress = ApplyStepProgress(0, 1, "Preparing Syncthing changes..."),
                )
            }
            val st = syncthingClient(prefs.syncthingHost, prefs.syncthingApiKey, prefs.syncthingProtocol)
            val outcome = PlanApplier.apply(diff, plan, st) { prog ->
                _uiState.update { it.copy(applyProgress = prog) }
            }

            val updatedLogs = (outcome.logs + state.recentLogs).take(30)
            _uiState.update {
                it.copy(
                    isApplying = false,
                    applyOutcome = outcome,
                    syncthingSnapshot = outcome.updatedSnapshot ?: it.syncthingSnapshot,
                    recentLogs = updatedLogs,
                ).withReconciled()
            }

            if (outcome.succeeded) {
                sendReportInternal(explicitToast = false)
                // Re-fetch plan after apply so split_pending / removals update once SaveHub advances split.
                runCatching { saveHubClient.fetchPlan(prefs.hubUrl, prefs.token) }
                    .onSuccess { refreshed ->
                        _uiState.update { it.copy(plan = refreshed).withReconciled() }
                    }
            }
        }
    }

    fun setSyncMode(mode: SyncMode) {
        viewModelScope.launch {
            store.setSyncMode(mode)
            val state = _uiState.value
            val prefs = state.prefs
            val label = if (mode == SyncMode.DIRECT) "Direct Sync" else "Syncthing-Fork"
            _uiState.update {
                it.copy(
                    prefs = it.prefs.copy(syncModePref = mode.wireValue),
                    effectiveSyncMode = mode,
                    directSyncError = null,
                    snackbarMessage = "Sync mode set to $label",
                )
            }
            if (!prefs.isPaired) return@launch
            runCatching { saveHubClient.setSyncMode(prefs.hubUrl, prefs.token, mode) }
            runCatching { saveHubClient.fetchPlan(prefs.hubUrl, prefs.token) }
                .onSuccess { refreshed ->
                    _uiState.update { it.copy(plan = refreshed).withReconciled() }
                }
            if (mode == SyncMode.DIRECT) {
                refreshDirectPreviewInternal()
            } else if (prefs.hasSyncthingKey) {
                fetchSyncthingSnapshot(prefs.syncthingHost, prefs.syncthingApiKey, prefs.syncthingProtocol, showToast = false)
            }
            sendReportInternal(explicitToast = false)
        }
    }

    fun grantDirectFolder(rootId: String, uri: Uri) {
        val flags = Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_WRITE_URI_PERMISSION
        runCatching {
            getApplication<Application>().contentResolver.takePersistableUriPermission(uri, flags)
        }
        viewModelScope.launch {
            store.setDirectFolderUri(rootId, uri.toString())
            _uiState.update {
                it.copy(
                    prefs = it.prefs.copy(directFolderUris = it.prefs.directFolderUris + (rootId to uri.toString())),
                    directSyncError = null,
                    directSyncOutcome = null,
                    snackbarMessage = "Folder access granted",
                )
            }
            refreshDirectPreviewInternal()
        }
    }

    fun revokeDirectFolder(rootId: String) {
        viewModelScope.launch {
            val currentUris = _uiState.value.prefs.directFolderUris
            val removed = currentUris[rootId]
            store.setDirectFolderUri(rootId, "")
            if (!removed.isNullOrBlank() && currentUris.count { it.value == removed } <= 1) {
                runCatching {
                    val flags = Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_WRITE_URI_PERMISSION
                    getApplication<Application>().contentResolver.releasePersistableUriPermission(Uri.parse(removed), flags)
                }
            }
            _uiState.update {
                it.copy(
                    prefs = it.prefs.copy(directFolderUris = it.prefs.directFolderUris - rootId),
                    directSyncError = null,
                    directSyncOutcome = null,
                    snackbarMessage = "Folder unlinked",
                )
            }
            refreshDirectPreviewInternal()
        }
    }

    fun refreshDirectPreview() {
        viewModelScope.launch {
            refreshDirectPreviewInternal()
        }
    }

    private suspend fun refreshDirectPreviewInternal() {
        val state = _uiState.value
        val prefs = state.prefs
        val plan = state.plan ?: return
        if (!prefs.isPaired) return
        val hasGranted = plan.directRoots.any { !prefs.directFolderUris[it.id].isNullOrBlank() }
        if (!hasGranted) {
            _uiState.update {
                it.copy(
                    isScanningDirect = false,
                    directSyncPlan = null,
                    directSyncError = null,
                )
            }
            return
        }

        _uiState.update { it.copy(isScanningDirect = true, directSyncError = null) }
        try {
            val safStore = SafDirectFileStore(getApplication(), plan.directRoots, prefs.directFolderUris)
            val localFiles = withContext(Dispatchers.IO) { safStore.listFiles() }
            val remote = saveHubClient.listFiles(prefs.hubUrl, prefs.token)
            val preview = DirectSyncEngine.plan(localFiles, remote.files, prefs.directSyncBaseline)
            _uiState.update {
                it.copy(
                    isScanningDirect = false,
                    directSyncPlan = preview,
                    directSyncError = null,
                )
            }
        } catch (e: SaveHubApiException) {
            _uiState.update {
                it.copy(
                    isScanningDirect = false,
                    directSyncError = if (e.statusCode == 401) "Session expired or unpaired. Pair again in Settings." else e.message,
                )
            }
        } catch (e: Throwable) {
            _uiState.update {
                it.copy(
                    isScanningDirect = false,
                    directSyncError = e.message ?: "Failed to scan direct sync folders",
                )
            }
        }
    }

    fun runDirectSync() {
        val state = _uiState.value
        val prefs = state.prefs
        val plan = state.plan ?: return
        if (!prefs.isPaired || state.isDirectSyncing) return
        val hasGranted = plan.directRoots.any { !prefs.directFolderUris[it.id].isNullOrBlank() }
        if (!hasGranted) {
            _uiState.update { it.copy(snackbarMessage = "Grant access to at least one folder first") }
            return
        }

        viewModelScope.launch {
            _uiState.update {
                it.copy(
                    isDirectSyncing = true,
                    directSyncError = null,
                    directSyncOutcome = null,
                    directSyncProgress = DirectSyncProgress(0, 1, "Scanning folders and SaveHub..."),
                )
            }
            val safStore = SafDirectFileStore(getApplication(), plan.directRoots, prefs.directFolderUris)
            val outcome = DirectSyncEngine.sync(
                baseUrl = prefs.hubUrl,
                token = prefs.token,
                client = saveHubClient,
                store = safStore,
                baselineHashes = prefs.directSyncBaseline,
            ) { prog ->
                _uiState.update { it.copy(directSyncProgress = prog) }
            }

            store.saveDirectSyncBaseline(outcome.updatedBaseline)
            val updatedLogs = (outcome.logs + state.recentLogs).take(30)
            val summaryMsg = when {
                !outcome.succeeded -> outcome.error ?: "Direct sync failed"
                outcome.conflicts > 0 -> "Synced ${outcome.uploaded} up, ${outcome.downloaded} down (${outcome.conflicts} conflict copy kept)"
                outcome.uploaded == 0 && outcome.downloaded == 0 -> "Everything already up to date"
                else -> "Synced ${outcome.uploaded} up, ${outcome.downloaded} down"
            }

            _uiState.update {
                it.copy(
                    prefs = it.prefs.copy(directSyncBaseline = outcome.updatedBaseline),
                    isDirectSyncing = false,
                    directSyncOutcome = outcome,
                    directSyncError = outcome.error,
                    recentLogs = updatedLogs,
                    snackbarMessage = summaryMsg,
                )
            }

            refreshDirectPreviewInternal()
            if (outcome.succeeded) {
                sendReportInternal(explicitToast = false)
                runCatching { saveHubClient.fetchPlan(prefs.hubUrl, prefs.token) }
                    .onSuccess { refreshed ->
                        _uiState.update { it.copy(plan = refreshed).withReconciled() }
                    }
            }
        }
    }

    fun sendReportNow() {
        viewModelScope.launch {
            sendReportInternal(explicitToast = true)
        }
    }

    private suspend fun sendReportInternal(explicitToast: Boolean) {
        val state = _uiState.value
        val prefs = state.prefs
        if (!prefs.isPaired) return

        val facts = DeviceInspector.inspect(getApplication())
        _uiState.update { it.copy(isReporting = true, deviceFacts = facts) }

        val folders = state.syncthingSnapshot?.toLocalFolderReports().orEmpty()
        val payload = ReportPayload(
            installedPackages = facts.installedPackageNames,
            localFolders = folders,
            log = state.recentLogs,
            model = facts.model,
            osVersion = facts.osVersion,
            syncMode = resolveEffectiveSyncMode(prefs, facts).wireValue,
        )

        try {
            saveHubClient.sendReport(prefs.hubUrl, prefs.token, payload)
            _uiState.update {
                it.copy(
                    isReporting = false,
                    lastReportOk = true,
                    snackbarMessage = if (explicitToast) "Reported status to SaveHub" else it.snackbarMessage,
                )
            }
        } catch (e: Throwable) {
            _uiState.update {
                it.copy(
                    isReporting = false,
                    lastReportOk = false,
                    snackbarMessage = if (explicitToast) "Report failed: ${e.message}" else it.snackbarMessage,
                )
            }
        }
    }

    fun setThemeMode(mode: ThemeMode) {
        viewModelScope.launch { store.setThemeMode(mode) }
    }

    fun setDynamicColor(enabled: Boolean) {
        viewModelScope.launch { store.setDynamicColor(enabled) }
    }

    fun unpair() {
        viewModelScope.launch {
            store.clearPairing()
            _uiState.update {
                it.copy(
                    plan = null,
                    planError = null,
                    reconcileDiff = null,
                    applyOutcome = null,
                    showApplySheet = false,
                    directSyncPlan = null,
                    isScanningDirect = false,
                    isDirectSyncing = false,
                    directSyncProgress = null,
                    directSyncOutcome = null,
                    directSyncError = null,
                    pairingCode = "",
                    snackbarMessage = "Device unpaired",
                )
            }
        }
    }

    private fun syncthingClient(host: String, key: String, proto: SyncthingProtocol): LocalSyncthingClient =
        LocalSyncthingClient(hostOrUrl = host, apiKey = key, protocol = proto)

    private fun resolveEffectiveSyncMode(prefs: CompanionPreferences, facts: DeviceFacts): SyncMode =
        when (prefs.syncModePref) {
            SyncMode.DIRECT.wireValue -> SyncMode.DIRECT
            SyncMode.SYNCTHING.wireValue -> SyncMode.SYNCTHING
            else -> if (facts.syncthingPackage != null || prefs.hasSyncthingKey) {
                SyncMode.SYNCTHING
            } else {
                SyncMode.DIRECT
            }
        }

    private fun CompanionUiState.withReconciled(): CompanionUiState {
        val mode = resolveEffectiveSyncMode(prefs, deviceFacts)
        val diff = if (plan != null && syncthingSnapshot != null) {
            PlanReconciler.reconcile(plan, syncthingSnapshot, prefs.pathOverrides)
        } else {
            null
        }
        return copy(
            effectiveSyncMode = mode,
            reconcileDiff = diff,
        )
    }
}
