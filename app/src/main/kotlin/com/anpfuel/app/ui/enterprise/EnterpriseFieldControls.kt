package com.anpfuel.app.ui.enterprise

import com.anpfuel.domain.enterprise.EnterpriseDataMode

/** B-BR-EMP-ANDROID-HOME-04. A selected server lease can expose the GPS choice, never receipt capture. */
internal class EnterpriseFieldControls private constructor(val tracking: Boolean, val capture: Boolean) {
    companion object {
        fun forContext(
            mode: EnterpriseDataMode?,
            play: Boolean,
            trackingEnabled: Boolean,
            captureEnabled: Boolean,
            authorized: Boolean = false,
        ): EnterpriseFieldControls {
            val demonstration = !play && mode == EnterpriseDataMode.SYNTHETIC
            val gps = demonstration || authorized && mode == EnterpriseDataMode.SYNTHETIC
            return EnterpriseFieldControls(gps && trackingEnabled, demonstration && captureEnabled)
        }
    }
}
