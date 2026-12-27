package com.anpfuel.app.ui.map

import androidx.compose.ui.unit.IntRect

/**
 * All dimensions are physical pixels. In landscape the panel is beside the
 * road, so neither its header nor its footer should reduce the available height.
 */
internal fun drivingViewport(
    safe: IntRect, gap: Int, header: Int, camera: Int, footer: Int,
    zoom: Int, panel: Int, rtl: Boolean,
): IntRect? {
    if (header <= 0 || camera <= 0 || footer <= 0 || safe.width <= 0 || safe.height <= 0) return null
    val wide = panel > 0
    val occupied = if (wide) panel + gap * 5 / 2 else 0
    val top = safe.top + gap + if (wide) 0 else header
    val bottom = safe.bottom - gap - camera - if (wide) 0 else footer
    val available = bottom - top
    if (available < 100 || safe.width - occupied < 100) return null
    val lead = if (available > gap * 30) (zoom - 15).coerceIn(0, 3) * available / 30 else 0
    return IntRect(
        left = safe.left + if (rtl) 0 else occupied,
        top = top,
        right = safe.right - if (rtl) occupied else 0,
        bottom = (bottom - lead).coerceAtLeast(top + 100),
    )
}

/** A fully measured split-screen window may have no renderer-sized free strip. */
internal fun measuredDrivingViewport(
    safe: IntRect, gap: Int, header: Int, camera: Int, footer: Int,
    zoom: Int, panel: Int, rtl: Boolean,
): IntRect? {
    if (header <= 0 || camera <= 0 || footer <= 0 || safe.width < 100 || safe.height < 100) return null
    return drivingViewport(safe, gap, header, camera, footer, zoom, panel, rtl) ?: safe
}
