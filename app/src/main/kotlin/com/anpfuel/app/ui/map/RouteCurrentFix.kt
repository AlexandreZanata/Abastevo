package com.anpfuel.app.ui.map

import android.content.Context
import com.anpfuel.app.location.AndroidRouteOrigin
import com.anpfuel.app.location.RouteOrigin
import com.anpfuel.domain.routing.RoutePoint
import com.anpfuel.maps.engine.MapPosition

internal suspend fun findCurrentRoutePoint(
    context: Context,
    label: String,
    mapLocation: () -> MapPosition?,
): RoutePoint? = findCurrentRoutePoint(AndroidRouteOrigin(context), label, mapLocation)

internal suspend fun findCurrentRoutePoint(
    source: RouteOrigin,
    label: String,
    mapLocation: () -> MapPosition?,
): RoutePoint? = source.find(label, mapLocation)

internal fun routeLocationError(context: Context): String = AndroidRouteOrigin(context).error()
