package com.anpfuel.app.ui.contributors

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.util.LruCache
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import java.io.ByteArrayOutputStream
import java.net.HttpURLConnection
import java.net.URI
import java.net.URL
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

private const val MAX_AVATAR_BYTES = 512 * 1024
private const val AVATAR_TIMEOUT_MS = 5_000
private const val ALLOWED_AVATAR_HOST = "avatars.githubusercontent.com"

private object GitHubAvatarMemoryCache {
    private val cache = object : LruCache<String, Bitmap>(24) {}
    fun get(url: String): Bitmap? = cache.get(url)
    fun put(url: String, bitmap: Bitmap) {
        cache.put(url, bitmap)
    }
}

private fun isAllowedAvatarUrl(raw: String): Boolean = try {
    val uri = URI(raw)
    uri.scheme == "https" && uri.host == ALLOWED_AVATAR_HOST && uri.userInfo == null
} catch (_: Exception) {
    false
}

private suspend fun loadAvatarBitmap(url: String): Bitmap? {
    if (!isAllowedAvatarUrl(url)) return null
    GitHubAvatarMemoryCache.get(url)?.let { return it }
    return withContext(Dispatchers.IO) {
        var conn: HttpURLConnection? = null
        try {
            conn = (URL(url).openConnection() as HttpURLConnection).apply {
                connectTimeout = AVATAR_TIMEOUT_MS
                readTimeout = AVATAR_TIMEOUT_MS
                instanceFollowRedirects = false
                setRequestProperty("Accept", "image/*")
            }
            if (conn.responseCode != HttpURLConnection.HTTP_OK) return@withContext null
            conn.inputStream.use { stream ->
                val buffer = ByteArray(8192)
                val out = ByteArrayOutputStream()
                var total = 0
                while (true) {
                    val read = stream.read(buffer)
                    if (read == -1) break
                    total += read
                    if (total > MAX_AVATAR_BYTES) return@withContext null
                    out.write(buffer, 0, read)
                }
                val bytes = out.toByteArray()
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size)?.also {
                    GitHubAvatarMemoryCache.put(url, it)
                }
            }
        } catch (_: Exception) {
            null
        } finally {
            conn?.disconnect()
        }
    }
}

@Composable
internal fun GitHubAvatarCircle(
    displayName: String,
    avatarUrl: String?,
    modifier: Modifier = Modifier,
    size: Dp = 48.dp,
) {
    var bitmap by remember(avatarUrl) {
        mutableStateOf(avatarUrl?.let(GitHubAvatarMemoryCache::get))
    }
    LaunchedEffect(avatarUrl) {
        if (bitmap == null && !avatarUrl.isNullOrBlank()) {
            bitmap = loadAvatarBitmap(avatarUrl)
        }
    }
    val currentBitmap = bitmap
    if (currentBitmap != null) {
        Image(
            bitmap = currentBitmap.asImageBitmap(),
            contentDescription = null,
            contentScale = ContentScale.Crop,
            modifier = modifier
                .size(size)
                .clip(CircleShape),
        )
    } else {
        val initials = displayName.trim()
            .split(' ', '-', '_')
            .filter { it.isNotEmpty() }
            .take(2)
            .joinToString("") { it.first().uppercase() }
            .ifEmpty { "?" }
        Box(
            modifier = modifier
                .size(size)
                .clip(CircleShape)
                .background(Color(0xFF0A2E1E)),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = initials,
                style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.Bold),
                color = ContributorsHeroAccent,
            )
        }
    }
}
