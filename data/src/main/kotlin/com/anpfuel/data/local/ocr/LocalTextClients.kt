package com.anpfuel.data.local.ocr

import android.content.Context
import android.os.Looper
import androidx.annotation.WorkerThread
import com.google.mlkit.common.MlKit
import com.google.mlkit.vision.text.TextRecognition
import com.google.mlkit.vision.text.TextRecognizer
import com.google.mlkit.vision.text.latin.TextRecognizerOptions

/** B-BR-PC02-INIT-01. ML Kit rejects a second initialization. Each caller owns its recognizer. */
internal class LocalTextClients(
    private val initialize: (Context) -> Unit = { context ->
        check(Looper.myLooper() !== Looper.getMainLooper()) { "ML Kit must start off the UI thread" }
        MlKit.initialize(context)
    },
    private val client: () -> TextRecognizer = { TextRecognition.getClient(TextRecognizerOptions.DEFAULT_OPTIONS) },
) {
    private var ready = false

    @Synchronized
    private fun ensureInitialized(context: Context) {
        if (ready) return
        initialize(context.applicationContext)
        ready = true
    }

    @WorkerThread
    fun open(context: Context): TextRecognizer {
        ensureInitialized(context)
        return client()
    }
}

internal val localTextClients = LocalTextClients()
