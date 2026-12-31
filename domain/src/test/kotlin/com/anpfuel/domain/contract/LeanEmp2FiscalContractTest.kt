package com.anpfuel.domain.contract

import com.anpfuel.domain.enterprise.document.fiscal.FiscalComparisonException
import com.anpfuel.domain.enterprise.document.fiscal.FiscalStructure
import com.anpfuel.domain.enterprise.document.fiscal.FiscalStructureResult
import org.junit.jupiter.api.Test

/** The model is in contracts/lean/Abastevo/Rules/Emp2Fiscal.lean: the phone checks the code before the server does. */
class LeanEmp2FiscalContractTest {
    @Test
    fun aTypedKeyHasTheAnswerOfTheServer() = LeanContract.replay("emp2/fiscal-key") { input ->
        val result = FiscalStructure.checkAccessKey(input["text"] as String)
        val key = result.accessKey
        if (key == null) {
            answer(result)
        } else {
            answer(result) + mapOf(
                "state" to key.state,
                "yearMonth" to key.yearMonth,
                "issuer" to key.issuer,
                "model" to key.model,
                "series" to key.series,
                "number" to key.number,
                "emission" to key.emissionType,
                "code" to key.numericCode,
                "digit" to key.checkDigit,
            )
        }
    }

    @Test
    fun aScannedCodeHasTheAnswerOfTheServer() = LeanContract.replay("emp2/fiscal-qr") { input ->
        val result = FiscalStructure.checkQrCode(input["text"] as String)
        buildMap<String, Any?> {
            putAll(answer(result))
            result.qrCode?.let { code ->
                put("key", code.accessKey.text)
                put("version", code.version)
                put("environment", code.environment.name)
                put("layout", code.layout.name)
                code.total?.let { total ->
                    put("total", total.text)
                    // Above the greatest amount the text stays and there are no centavos.
                    total.centavos?.let { put("centavos", it) }
                }
            }
        }
    }

    @Test
    fun onlyTwoSoundKeysAreCompared() = LeanContract.replay("emp2/fiscal-compare") { input ->
        val left = FiscalStructure.checkAccessKey(input["left"] as String)
        val right = FiscalStructure.checkAccessKey(input["right"] as String)
        try {
            val result = FiscalStructure.compare(left, right)
            result.reason?.name ?: result.outcome.name
        } catch (_: FiscalComparisonException) {
            "NOT_COMPARABLE"
        }
    }

    private fun answer(result: FiscalStructureResult): Map<String, Any?> = mapOf(
        "outcome" to result.outcome.name,
        "reason" to (result.reason?.name ?: ""),
        "checks" to result.checks.map { it.name },
        "command" to (result.structureTransition()?.to?.name ?: ""),
    )
}
