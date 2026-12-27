package com.anpfuel.app.ui.map

internal fun guidanceOwnerReady(requested: String?, current: String): Boolean =
    !requested.isNullOrBlank() && requested == current

internal fun guidanceVisible(enabled: Boolean, importance: Int?): Boolean =
    enabled && importance != null && importance > 0
