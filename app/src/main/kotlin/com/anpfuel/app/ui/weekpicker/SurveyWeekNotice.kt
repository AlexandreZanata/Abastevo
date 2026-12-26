package com.anpfuel.app.ui.weekpicker

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CalendarMonth
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.ui.accessibility.liveRegionSemantics
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.valueobject.SurveyWeek

/** Says which week is on the screen when a newer one is not (B-BR-APP-SURVEY-04). */
@Composable
fun SurveyWeekNotice(text: String, modifier: Modifier = Modifier) {
    val color = MaterialTheme.colorScheme.surfaceContainerLow
    Surface(
        modifier = modifier.fillMaxWidth().liveRegionSemantics(),
        shape = AnpContainerDefaults.containerShape(),
        color = color,
        border = AnpContainerDefaults.borderStroke(color),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Icon(Icons.Outlined.CalendarMonth, contentDescription = null, modifier = Modifier.size(20.dp))
            Text(text = text, style = MaterialTheme.typography.bodyMedium)
        }
    }
}

@Composable
fun surveyWeekLabel(week: SurveyWeek): String =
    SurveyWeekFormatter.formatRangeCompact(week, LocalConfiguration.current.locales[0])

@Preview(showBackground = true)
@Composable
private fun SurveyWeekNoticePreview() {
    AnpFuelTheme {
        SurveyWeekNotice(surveyWeekLabel(SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")))
    }
}
