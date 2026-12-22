package com.anpfuel.data.remote

import com.anpfuel.domain.valueobject.DeviceLocation

/** Keys a reverse-geocode result by the approximate grid cell sent to Nominatim (BR-021). */
object GeocodeCacheKeyFormatter {

    fun format(location: DeviceLocation): String =
        "${NominatimCoordinateGrid.snap(location.latitude)},${NominatimCoordinateGrid.snap(location.longitude)}"
}
