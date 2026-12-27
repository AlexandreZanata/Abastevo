package com.anpfuel.data.map

import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.discovery.StationLocationQuality
import com.anpfuel.domain.map.StationPinPage
import com.anpfuel.domain.map.StationPinQuery
import com.anpfuel.domain.map.StationPinSource
import java.io.File
import java.io.FileOutputStream
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import java.time.Instant
import java.time.ZoneOffset
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import okhttp3.Request
import okio.BufferedSource
import okio.HashingSource
import okio.buffer
import okio.source
import org.json.JSONObject

/** B-BR-MAP-STATIC-01. The network sees only a release name and the chosen state. */
class StaticStationPins(
    client: OkHttpClient,
    baseUrl: String,
    private val root: File,
    override val enabled: Boolean,
    private val budgetBytes: Long = 64 * MIB,
) : StationPinSource {
    private val origin = baseUrl.trimEnd('/')
    private val http = client.newBuilder()
        .followRedirects(false).followSslRedirects(false)
        .connectTimeout(4, TimeUnit.SECONDS).callTimeout(20, TimeUnit.SECONDS).build()
    private val lock = Mutex()
    private var active: Snapshot? = null

    private class Snapshot(
        val state: String,
        val generation: String,
        val date: Instant,
        val digest: String,
        val stations: List<ServerStation>,
    ) {
        var cached = false
        val loadedAt = System.nanoTime()
    }

    override suspend fun load(query: StationPinQuery): StationPinPage = withContext(Dispatchers.IO) {
        check(enabled)
        lock.withLock {
            val snapshot = active?.takeIf {
                val ttl = if (it.cached) 30L else 300L
                it.state == query.state && System.nanoTime() - it.loadedAt < TimeUnit.SECONDS.toNanos(ttl)
            } ?: refresh(query.state).also { active = it }
            StationPinPage(
                query.select(snapshot.stations),
                snapshot.date.atZone(ZoneOffset.UTC).toLocalDate(),
                snapshot.cached,
            )
        }
    }

    private suspend fun refresh(uf: String): Snapshot {
        check(root.isDirectory || root.mkdirs())
        root.listFiles().orEmpty().filter { it.name.matches(partial) }.forEach { check(it.delete()) }
        val current = File(root, "$uf.pins")
        val temporary = File(root, "$uf.part")
        try {
            val manifest = get("current/manifest.json") { source ->
                check(!source.request(MAX_MANIFEST + 1))
                JSONObject(source.readUtf8())
            }
            require(manifest.getString("format") == "abastevo.map-overlay-manifest-v1")
            require(manifest.getString("pin_format") == FORMAT)
            val release = manifest.getString("release")
            require(releaseName.matches(release))
            val generation = manifest.getString("generation")
            val date = Instant.parse(manifest.getString("activated_at"))
            val files = manifest.getJSONObject("files")
            if (!files.has(current.name)) {
                // This release withdrew the state. Do not resurrect it during an outage.
                check(!current.exists() || current.delete())
                return Snapshot(uf, generation, date, "", emptyList())
            }
            val file = files.getJSONObject(current.name)
            val digest = file.getString("sha256")
            val bytes = file.getLong("bytes")
            val count = file.getLong("assertions")
            require(hash.matches(digest) && bytes in 1..MAX_BYTES && count in 1..MAX_PINS.toLong())
            val saved = readSaved(current, uf)
            if (saved?.digest == digest && current.length() == bytes + PREFIX &&
                saved.generation == generation && saved.date == date && saved.stations.size.toLong() == count
            ) return saved

            reserve(current, bytes + PREFIX)
            get("$release/${current.name}") { source ->
                FileOutputStream(temporary).use { output ->
                    output.write("$digest\n".toByteArray())
                    val buffer = ByteArray(16 * 1024)
                    var received = 0L
                    while (true) {
                        currentCoroutineContext().ensureActive()
                        val size = source.read(buffer)
                        if (size == -1) break
                        received += size
                        require(received <= bytes)
                        output.write(buffer, 0, size)
                    }
                    require(received == bytes)
                    output.fd.sync()
                }
            }
            val fresh = parse(temporary, uf)
            require(fresh.digest == digest && fresh.generation == generation && fresh.date == date)
            require(fresh.stations.size.toLong() == count)
            currentCoroutineContext().ensureActive()
            Files.move(temporary.toPath(), current.toPath(), StandardCopyOption.ATOMIC_MOVE, StandardCopyOption.REPLACE_EXISTING)
            return fresh
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (failure: Exception) {
            return readSaved(current, uf)?.apply { cached = true } ?: throw failure
        } finally {
            temporary.delete()
        }
    }

    private suspend fun readSaved(file: File, uf: String): Snapshot? {
        if (!file.isFile) return null
        return try {
            parse(file, uf).also { file.setLastModified(System.currentTimeMillis()) }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            null
        }
    }

    private suspend fun parse(file: File, uf: String): Snapshot {
        require(file.length() in (PREFIX + 1)..(MAX_BYTES + PREFIX))
        file.source().buffer().use { raw ->
            val digest = raw.readUtf8LineStrict(64)
            require(hash.matches(digest))
            val hashing = HashingSource.sha256(raw)
            hashing.buffer().use { source ->
                val header = JSONObject(source.readUtf8LineStrict(MAX_LINE))
                require(header.getString("format") == FORMAT && header.getString("uf") == uf)
                val pins = ArrayList<ServerStation>()
                val ids = HashSet<String>()
                while (!source.exhausted()) {
                    currentCoroutineContext().ensureActive()
                    require(pins.size < MAX_PINS)
                    val row = JSONObject(source.readUtf8LineStrict(MAX_LINE))
                    val quality = StationLocationQuality.fromWire(row.getString("quality"))
                    require(quality.isPin)
                    val pin = ServerStation.create(
                        stationId = row.getString("station_id"),
                        displayName = row.getString("name"),
                        locationQuality = quality,
                        latitude = row.getDouble("latitude_deg"),
                        longitude = row.getDouble("longitude_deg"),
                        municipalityCode = row.getString("municipality_code"),
                        state = uf,
                        cnpjNormalized = null,
                        currentRevisionId = null,
                    )
                    require(ids.add(pin.stationId))
                    pins.add(pin)
                }
                require(hashing.hash.hex() == digest && pins.isNotEmpty())
                return Snapshot(
                    uf, header.getString("generation"), Instant.parse(header.getString("activated_at")), digest, pins,
                )
            }
        }
    }

    private fun reserve(current: File, incoming: Long) {
        require(current.length() + incoming <= budgetBytes)
        val states = root.listFiles().orEmpty().filter { it.name.matches(complete) }
        var total = states.sumOf { it.length() }
        for (file in states.sortedBy { it.lastModified() }) {
            if (total + incoming <= budgetBytes) break
            if (file == current) continue
            val size = file.length()
            if (file.delete()) total -= size
        }
        check(total + incoming <= budgetBytes && root.usableSpace >= incoming)
    }

    private suspend inline fun <T> get(path: String, read: (BufferedSource) -> T): T {
        val request = Request.Builder().url("$origin/dados/mapa/$path").build()
        http.newCall(request).execute().use { response ->
            check(response.code == 200)
            return read(checkNotNull(response.body).source())
        }
    }

    private companion object {
        const val FORMAT = "abastevo.station-pins-v1"
        const val MIB = 1024L * 1024
        const val MAX_BYTES = 16 * MIB
        const val MAX_MANIFEST = 64L * 1024
        const val MAX_LINE = 8L * 1024
        const val MAX_PINS = 30_000
        const val PREFIX = 65L
        val releaseName = Regex("[a-zA-Z0-9_.-]{1,80}-[0-9a-f]{8}")
        val hash = Regex("[0-9a-f]{64}")
        val partial = Regex("[A-Z]{2}\\.part")
        val complete = Regex("[A-Z]{2}\\.pins")
    }
}
