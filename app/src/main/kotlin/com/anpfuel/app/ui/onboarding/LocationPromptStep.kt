package com.anpfuel.app.ui.onboarding

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.material.icons.outlined.MyLocation
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.LoadingState
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.valueobject.SurveyWeek

@Composable
fun LocationPromptStep(
    isResolvingLocation: Boolean,
    onUseDeviceLocation: () -> Unit,
    onChooseManualLocation: () -> Unit,
    modifier: Modifier = Modifier,
    surveyWeek: SurveyWeek? = null,
) {
    Box(modifier = modifier, contentAlignment = Alignment.TopCenter) {
        Column(
            modifier = Modifier.widthIn(max = 560.dp).fillMaxSize()
                .verticalScroll(rememberScrollState()).padding(AbastevoSpacing.screenGutter),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.lg),
        ) {
            SetupHeader(city = true)
            if (surveyWeek != null) SetupWeekCard(surveyWeek)
            if (isResolvingLocation) {
                LoadingState(message = stringResource(R.string.onboarding_location_resolving))
            } else {
                Button(onClick = onChooseManualLocation, modifier = Modifier.fillMaxWidth()) {
                    SetupAction(stringResource(R.string.onboarding_setup_manual), Icons.AutoMirrored.Filled.ArrowForward)
                }
                OutlinedButton(onClick = onUseDeviceLocation, modifier = Modifier.fillMaxWidth()) {
                    SetupAction(stringResource(R.string.onboarding_location_use_device), Icons.Outlined.MyLocation)
                }
            }
        }
    }
}

@Preview(showBackground = true)
@Composable
private fun LocationPromptStepPreview() {
    AnpFuelTheme {
        LocationPromptStep(
            isResolvingLocation = false,
            onUseDeviceLocation = {},
            onChooseManualLocation = {},
        )
    }
}
