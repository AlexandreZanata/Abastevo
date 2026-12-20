package com.anpfuel.app.ui.enterprise

import com.anpfuel.domain.enterprise.EnterpriseDataMode

/** B-BR-EMP-ANDROID-HOME-04. These tools only exist in an internal demonstration. */
internal class EnterpriseFieldControls private constructor(val tracking: Boolean, val capture: Boolean) {
    companion object {
        fun forContext(
            mode: EnterpriseDataMode?,
            play: Boolean,
            trackingEnabled: Boolean,
            captureEnabled: Boolean,
        ): EnterpriseFieldControls {
            val demonstration = !play && mode == EnterpriseDataMode.SYNTHETIC
            return EnterpriseFieldControls(demonstration && trackingEnabled, demonstration && captureEnabled)
        }
    }
}
