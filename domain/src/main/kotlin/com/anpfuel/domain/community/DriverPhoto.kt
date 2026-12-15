package com.anpfuel.domain.community

/** The immutable optimized bytes are shared by the preview and the confirmed command. */
class DriverPhoto(bytes: ByteArray, val quality: Int, val score: Double) {
    init {
        require(quality in 90..100 && score in MIN_SCORE..1.0)
        require(bytes.size in 4..MAX_BYTES && bytes[0] == (-1).toByte() && bytes[1] == (-40).toByte())
    }

    private val encoded = bytes.copyOf()
    fun jpeg(): ByteArray = encoded.copyOf()

    companion object {
        const val MAX_BYTES = 512 * 1024
        const val MAX_SIDE = 512
        const val MIN_SCORE = 0.90

        /** Mean RGB SSIM on 8×8 blocks at publication resolution, using population moments. */
        fun similarity(source: IntArray, decoded: IntArray, width: Int, height: Int): Double {
            require(width in 1..MAX_SIDE && height in 1..MAX_SIDE)
            require(source.size == width * height && decoded.size == source.size)
            var sum = 0.0
            for (y in 0 until height step 8) {
                for (x in 0 until width step 8) {
                    val right = minOf(width, x + 8)
                    val bottom = minOf(height, y + 8)
                    val count = (right - x) * (bottom - y)
                    for (shift in 0..16 step 8) {
                        var a = 0.0
                        var b = 0.0
                        var aa = 0.0
                        var bb = 0.0
                        var ab = 0.0
                        for (row in y until bottom) for (col in x until right) {
                            val i = row * width + col
                            val u = (source[i] ushr shift) and 255
                            val v = (decoded[i] ushr shift) and 255
                            a += u
                            b += v
                            aa += u * u
                            bb += v * v
                            ab += u * v
                        }
                        a /= count
                        b /= count
                        // C1 = (0.01 × 255)², C2 = (0.03 × 255)².
                        val luminance = (2 * a * b + 6.5025) / (a * a + b * b + 6.5025)
                        val structure = (2 * (ab / count - a * b) + 58.5225) /
                            ((aa + bb) / count - a * a - b * b + 58.5225)
                        sum += luminance * structure * count
                    }
                }
            }
            return (sum / (3 * source.size)).coerceIn(-1.0, 1.0)
        }
    }
}
