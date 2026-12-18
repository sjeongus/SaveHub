package dev.savehub.companion.ui.theme

import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color

// SaveHub Expressive Violet + Luminous Cyan palette (aligned with SaveHub Web UI)
val VioletPrimaryLight = Color(0xFF5B35D5)
val OnVioletPrimaryLight = Color(0xFFFFFFFF)
val VioletContainerLight = Color(0xFFE7DEFF)
val OnVioletContainerLight = Color(0xFF1A0063)

val CyanSecondaryLight = Color(0xFF00677F)
val OnCyanSecondaryLight = Color(0xFFFFFFFF)
val CyanContainerLight = Color(0xFFB5EBFF)
val OnCyanContainerLight = Color(0xFF001F28)

val CoralTertiaryLight = Color(0xFF8C4368)
val OnCoralTertiaryLight = Color(0xFFFFFFFF)
val CoralContainerLight = Color(0xFFFFD8E8)
val OnCoralContainerLight = Color(0xFF390723)

val BackgroundLight = Color(0xFFFBF8FF)
val OnBackgroundLight = Color(0xFF1A1B24)
val SurfaceLight = Color(0xFFFBF8FF)
val OnSurfaceLight = Color(0xFF1A1B24)
val SurfaceVariantLight = Color(0xFFE4E0EF)
val OnSurfaceVariantLight = Color(0xFF474554)
val OutlineLight = Color(0xFF777585)
val OutlineVariantLight = Color(0xFFC8C4D4)

val SurfaceContainerLowestLight = Color(0xFFFFFFFF)
val SurfaceContainerLowLight = Color(0xFFF4F1FC)
val SurfaceContainerLight = Color(0xFFEEEAF6)
val SurfaceContainerHighLight = Color(0xFFE8E4F1)
val SurfaceContainerHighestLight = Color(0xFFE2DEEB)

val VioletPrimaryDark = Color(0xFFC8B8FF)
val OnVioletPrimaryDark = Color(0xFF2F009C)
val VioletContainerDark = Color(0xFF441DB8)
val OnVioletContainerDark = Color(0xFFE7DEFF)

val CyanSecondaryDark = Color(0xFF6CD2F2)
val OnCyanSecondaryDark = Color(0xFF003544)
val CyanContainerDark = Color(0xFF004E61)
val OnCyanContainerDark = Color(0xFFB5EBFF)

val CoralTertiaryDark = Color(0xFFF8B1D1)
val OnCoralTertiaryDark = Color(0xFF541839)
val CoralContainerDark = Color(0xFF702C50)
val OnCoralContainerDark = Color(0xFFFFD8E8)

val BackgroundDark = Color(0xFF11121B)
val OnBackgroundDark = Color(0xFFE5E1EE)
val SurfaceDark = Color(0xFF11121B)
val OnSurfaceDark = Color(0xFFE5E1EE)
val SurfaceVariantDark = Color(0xFF474554)
val OnSurfaceVariantDark = Color(0xFFC8C4D4)
val OutlineDark = Color(0xFF928FA0)
val OutlineVariantDark = Color(0xFF474554)

val SurfaceContainerLowestDark = Color(0xFF0C0D15)
val SurfaceContainerLowDark = Color(0xFF191A25)
val SurfaceContainerDark = Color(0xFF1E1F2B)
val SurfaceContainerHighDark = Color(0xFF282A37)
val SurfaceContainerHighestDark = Color(0xFF333543)

val ErrorLight = Color(0xFFBA1A1A)
val OnErrorLight = Color(0xFFFFFFFF)
val ErrorContainerLight = Color(0xFFFFDAD6)
val OnErrorContainerLight = Color(0xFF410002)

val ErrorDark = Color(0xFFFFB4AB)
val OnErrorDark = Color(0xFF690005)
val ErrorContainerDark = Color(0xFF93000A)
val OnErrorContainerDark = Color(0xFFFFDAD6)

val SaveHubLightColors = lightColorScheme(
    primary = VioletPrimaryLight,
    onPrimary = OnVioletPrimaryLight,
    primaryContainer = VioletContainerLight,
    onPrimaryContainer = OnVioletContainerLight,
    secondary = CyanSecondaryLight,
    onSecondary = OnCyanSecondaryLight,
    secondaryContainer = CyanContainerLight,
    onSecondaryContainer = OnCyanContainerLight,
    tertiary = CoralTertiaryLight,
    onTertiary = OnCoralTertiaryLight,
    tertiaryContainer = CoralContainerLight,
    onTertiaryContainer = OnCoralContainerLight,
    background = BackgroundLight,
    onBackground = OnBackgroundLight,
    surface = SurfaceLight,
    onSurface = OnSurfaceLight,
    surfaceVariant = SurfaceVariantLight,
    onSurfaceVariant = OnSurfaceVariantLight,
    outline = OutlineLight,
    outlineVariant = OutlineVariantLight,
    error = ErrorLight,
    onError = OnErrorLight,
    errorContainer = ErrorContainerLight,
    onErrorContainer = OnErrorContainerLight,
    surfaceContainerLowest = SurfaceContainerLowestLight,
    surfaceContainerLow = SurfaceContainerLowLight,
    surfaceContainer = SurfaceContainerLight,
    surfaceContainerHigh = SurfaceContainerHighLight,
    surfaceContainerHighest = SurfaceContainerHighestLight,
)

val SaveHubDarkColors = darkColorScheme(
    primary = VioletPrimaryDark,
    onPrimary = OnVioletPrimaryDark,
    primaryContainer = VioletContainerDark,
    onPrimaryContainer = OnVioletContainerDark,
    secondary = CyanSecondaryDark,
    onSecondary = OnCyanSecondaryDark,
    secondaryContainer = CyanContainerDark,
    onSecondaryContainer = OnCyanContainerDark,
    tertiary = CoralTertiaryDark,
    onTertiary = OnCoralTertiaryDark,
    tertiaryContainer = CoralContainerDark,
    onTertiaryContainer = OnCoralContainerDark,
    background = BackgroundDark,
    onBackground = OnBackgroundDark,
    surface = SurfaceDark,
    onSurface = OnSurfaceDark,
    surfaceVariant = SurfaceVariantDark,
    onSurfaceVariant = OnSurfaceVariantDark,
    outline = OutlineDark,
    outlineVariant = OutlineVariantDark,
    error = ErrorDark,
    onError = OnErrorDark,
    errorContainer = ErrorContainerDark,
    onErrorContainer = OnErrorContainerDark,
    surfaceContainerLowest = SurfaceContainerLowestDark,
    surfaceContainerLow = SurfaceContainerLowDark,
    surfaceContainer = SurfaceContainerDark,
    surfaceContainerHigh = SurfaceContainerHighDark,
    surfaceContainerHighest = SurfaceContainerHighestDark,
)

@Immutable
data class SemanticColors(
    val success: Color,
    val onSuccess: Color,
    val successContainer: Color,
    val onSuccessContainer: Color,
    val warning: Color,
    val onWarning: Color,
    val warningContainer: Color,
    val onWarningContainer: Color,
)

val LightSemanticColors = SemanticColors(
    success = Color(0xFF0E7C4B),
    onSuccess = Color(0xFFFFFFFF),
    successContainer = Color(0xFFCFF7DF),
    onSuccessContainer = Color(0xFF002112),
    warning = Color(0xFF945700),
    onWarning = Color(0xFFFFFFFF),
    warningContainer = Color(0xFFFFE1B8),
    onWarningContainer = Color(0xFF301900),
)

val DarkSemanticColors = SemanticColors(
    success = Color(0xFF5CE09E),
    onSuccess = Color(0xFF00391F),
    successContainer = Color(0xFF0D5234),
    onSuccessContainer = Color(0xFFCFF7DF),
    warning = Color(0xFFFFBA60),
    onWarning = Color(0xFF492800),
    warningContainer = Color(0xFF693C00),
    onWarningContainer = Color(0xFFFFE1B8),
)

val LocalSemanticColors = staticCompositionLocalOf { LightSemanticColors }
