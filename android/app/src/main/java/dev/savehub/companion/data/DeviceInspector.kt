package dev.savehub.companion.data

import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import dev.savehub.companion.core.AndroidPaths
import dev.savehub.companion.core.KnownEmulator
import dev.savehub.companion.core.SaveHubClient

data class DeviceFacts(
    val model: String,
    val osVersion: String,
    val sdkInt: Int,
    val installedEmulators: List<KnownEmulator>,
    val syncthingPackage: String?,
) {
    val installedPackageNames: List<String>
        get() = installedEmulators.map { it.packageName }

    val uniqueEmulatorNames: List<String>
        get() = installedEmulators
            .map { AndroidPaths.displayNameForLayout(it.layoutId) }
            .distinct()
}

object DeviceInspector {
    fun inspect(context: Context): DeviceFacts {
        val pm = context.packageManager
        val installed = AndroidPaths.KNOWN_EMULATORS.filter { isPackageInstalled(pm, it.packageName) }
        val syncthingPkg = AndroidPaths.SYNCTHING_PACKAGES.firstOrNull { isPackageInstalled(pm, it) }
        return DeviceFacts(
            model = formatModel(),
            osVersion = Build.VERSION.RELEASE.orEmpty(),
            sdkInt = Build.VERSION.SDK_INT,
            installedEmulators = installed,
            syncthingPackage = syncthingPkg,
        )
    }

    fun formatModel(): String {
        val manufacturer = Build.MANUFACTURER.orEmpty().trim()
        val model = Build.MODEL.orEmpty().trim()
        if (manufacturer.isEmpty()) return model.ifEmpty { "Android Handheld" }
        if (model.isEmpty()) return manufacturer
        return if (model.startsWith(manufacturer, ignoreCase = true)) {
            model
        } else {
            val prettyMfg = manufacturer.replaceFirstChar { it.uppercase() }
            "$prettyMfg $model"
        }
    }

    private fun isPackageInstalled(pm: PackageManager, pkg: String): Boolean {
        return runCatching {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                pm.getPackageInfo(pkg, PackageManager.PackageInfoFlags.of(0))
            } else {
                @Suppress("DEPRECATION")
                pm.getPackageInfo(pkg, 0)
            }
            true
        }.getOrDefault(false)
    }

    fun openSyncthing(context: Context): Boolean {
        val pm = context.packageManager
        for (pkg in AndroidPaths.SYNCTHING_PACKAGES) {
            val launch = pm.getLaunchIntentForPackage(pkg)
            if (launch != null) {
                launch.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                context.startActivity(launch)
                return true
            }
        }
        return false
    }

    fun openUrl(context: Context, rawUrl: String): Boolean {
        val normalized = SaveHubClient.normalizeBaseUrl(rawUrl)
        if (normalized.isBlank()) return false
        return runCatching {
            val intent = Intent(Intent.ACTION_VIEW, Uri.parse(normalized)).apply {
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            context.startActivity(intent)
            true
        }.getOrDefault(false)
    }
}
