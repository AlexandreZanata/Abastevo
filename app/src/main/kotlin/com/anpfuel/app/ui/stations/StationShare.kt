package com.anpfuel.app.ui.stations

import android.content.Intent
import androidx.compose.runtime.Composable
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import com.anpfuel.app.R
import com.anpfuel.app.ui.home.savingsCityLabel
import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.share.PublicWebLinks

/** B-BR-SHARE-02: the station name, then its city and UF when known, then the link line. No price. */
internal fun stationShareText(name: String, location: String, linkLine: String): String =
    listOf(name.trim(), location.trim()).filter { it.isNotEmpty() }.joinToString("\n") + "\n\n" + linkLine

/** BUC-SHARE-01: null while the station has no canonical public page to share. */
@Composable
internal fun rememberStationShare(station: ServerStation?, name: String): (() -> Unit)? {
    val link = station?.let { PublicWebLinks.station(it.stationId) } ?: return null
    val context = LocalContext.current
    val text = stationShareText(
        name.ifBlank { station.displayName },
        savingsCityLabel(station.address["municipio"], station.state),
        stringResource(R.string.station_share_link, link),
    )
    return {
        val send = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text)
        context.startActivity(Intent.createChooser(send, null))
    }
}
