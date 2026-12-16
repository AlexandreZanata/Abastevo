package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.portable.FuelBoardOcr.Token
import com.anpfuel.domain.valueobject.FuelProduct
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** Synthetic line and element boxes. This exercises the production association/reconciliation, not the vision model. */
class BoardDecisionTest {
    private fun token(text: String, x: Int, width: Int = 100) = Token(text, x, 0, x + width, 32)

    private fun read(tokens: List<Token>) = FuelBoardOcr.reconcile(listOf(FuelBoardOcr.associate(tokens)))

    @Test fun `exact fuel and milli price survive decimal and label splits without losing payment warnings`() {
        data class Sample(val fuel: FuelProduct, val milli: Long, val tokens: List<Token>, val conditional: Boolean = false)
        fun sample(fuel: FuelProduct, milli: Long, label: String, amount: String, condition: String? = null) =
            Sample(fuel, milli, listOfNotNull(token(label, 0, 220), token(amount, 400), condition?.let { token(it, 245) }), condition != null)
        fun split(fuel: FuelProduct, milli: Long, base: String, qualifier: String, amount: String) =
            Sample(fuel, milli, listOf(token(base, 0), token(qualifier, 110), token(amount, 400)))

        val regular = FuelProduct.GASOLINE_REGULAR
        val additive = FuelProduct.GASOLINE_PREMIUM
        val ethanol = FuelProduct.ETHANOL
        val s10 = FuelProduct.DIESEL_S10
        val s500 = FuelProduct.DIESEL_S500
        val samples = listOf(
            sample(regular, 5990, "Gasolina comum", "5,99"),
            sample(regular, 6199, "GASOLINA", "6.199", "à vista"),
            sample(regular, 5840, "Gasolina", "5,84/L"),
            sample(regular, 6190, "Gasolina", "6 , 190"),
            sample(additive, 6190, "Gasolina aditivada", "6.19"),
            sample(additive, 6159, "ADITIVADA", "6,159", "cartão"),
            split(additive, 6200, "Gasolina", "Aditivada", "6,20"),
            sample(additive, 6519, "GASOLINA ADITIVADA", "6.519/L"),
            sample(ethanol, 4321, "ETANOL", "4,321"),
            sample(ethanol, 3999, "Álcool", "3.999", "clube"),
            sample(ethanol, 4120, "Etanol", "4 ,12"),
            sample(ethanol, 4180, "Etanol", "4,18", "dinheiro"),
            sample(s10, 6690, "DIESEL S-10", "6,69"),
            sample(s10, 6659, "DIESEL S10", "6.659", "crédito"),
            split(s10, 6790, "Diesel", "S10", "6,79"),
            sample(s10, 6570, "DIESEL S10", "6,57/L"),
            sample(s500, 6500, "DIESEL S500", "6.50"),
            sample(s500, 6549, "Diesel S-500", "6,549", "PIX"),
            split(s500, 6380, "DIESEL", "S500", "6,38"),
            sample(s500, 6300, "DIESEL S500", "6 , 300"),
        )
        val results = samples.map { it to read(it.tokens) }
        val misses = results.filter { (sample, result) ->
            result.rows != listOf(Row(sample.fuel, sample.milli)) || result.orphans.isNotEmpty()
        }
        val warningErrors = results.filter { (sample, result) -> sample.conditional != result.conditional }
        assertTrue(misses.isEmpty() && warningErrors.isEmpty()) {
            "Wrong associations: ${misses.map { it.first }}. Payment warning mismatches: ${warningErrors.map { it.first }}"
        }
    }

    @Test fun `contact dates discounts and volumes yield neither fuel rows nor loose amounts`() {
        val controls = listOf(
            listOf(token("TEL 0000-0000", 200)),
            listOf(token("FONE", 130), token("5.999", 240)),
            listOf(token("WHATSAPP", 130), token("499", 240)),
            listOf(token("09/12/2026", 200)),
            listOf(token("09.12.2026", 200)),
            listOf(token("DATA", 130), token("07.10", 240)),
            listOf(token("Desconto R$ 1,50", 130, 260), token("1,50", 280)),
            listOf(token("ECONOMIZE", 130), token("2,50", 240)),
            listOf(token("4,50%", 200)),
            listOf(token("2,50", 240), token("%", 345)),
            listOf(token("5,10 L", 200)),
            listOf(token("5.455", 240), token("litros", 345)),
            listOf(token("VOLUME", 130), token("5,60", 240)),
            listOf(token("TOTAL R$ 7,20", 130, 260), token("7,20", 280)),
            listOf(token("6,9999", 200)),
        )
        val mistakes = controls.map { input -> input to read(listOf(token("Gasolina", 0)) + input) }
            .filter { (_, result) -> result.rows.isNotEmpty() || result.orphans.isNotEmpty() }
        assertTrue(mistakes.isEmpty()) { "False positives: ${mistakes.map { it.first }}" }
    }

    @Test fun `cash card and club offers remain alternatives across crops even if others only read the cheapest`() {
        val offers = listOf(token("ETANOL", 0), token("À VISTA", 120), token("3,99", 235), token("CARTÃO", 360),
            token("4.100", 475), token("CLUBE", 600), token("3,850", 710))
        val partial = FuelBoardOcr.associate(listOf(offers.first(), offers.last()))
        val result = FuelBoardOcr.reconcile(listOf(partial, FuelBoardOcr.associate(offers), partial))
        assertTrue(result.conditional && result.unresolved && result.rows.isEmpty())
        assertEquals(setOf(3990L, 4100L, 3850L), result.orphans.toSet())
    }

    @Test fun `diesel specification digits cannot turn into a price or override the grade`() {
        for ((grade, fuel) in listOf("500" to FuelProduct.DIESEL_S500, "10" to FuelProduct.DIESEL_S10)) {
            val children = listOf(token("Diesel", 0), token("S", 110, 25), token(grade, 140, 60), token("6,55", 250))
            for (input in listOf(children, children + token("Diesel S $grade", 0, 200))) {
                val result = read(input)
                assertEquals(listOf(Row(fuel, 6550L)), result.rows, grade)
                assertTrue(result.orphans.isEmpty())
            }
        }
        val unsupported = listOf(token("Diesel", 0), token("S", 110, 25), token("50", 140, 60), token("6,55", 250))
        assertTrue(read(unsupported).rows.isEmpty())
    }

    @Test fun `non-price context stops at a new fuel and cannot become a misleading crop`() {
        val discount = listOf(token("Desconto", 0), token("1,40", 110))
        val date = listOf(token("DATA", 0), token("12.11", 110)).map { it.copy(top = 80, bottom = 112) }
        assertEquals(null, FuelBoardFraming.locate(discount + date, 600, 300))
        val fuel = listOf(token("ETANOL", 240), token("4,50", 360))
        val expected = listOf(Row(FuelProduct.ETHANOL, 4500L))
        assertEquals(expected, read(discount + fuel).rows)
        assertEquals(expected, read(fuel + listOf(token("DESCONTO", 500), token("1,40", 610))).rows)
    }

    @Test fun `on a slope the next amount may line up with the previous fuel`() {
        // Two distinct full lines and their OCR elements, drawn without a reported angle.
        val board = listOf(
            Token("ETANOL 4,30", 10, 40, 480, 132),
            Token("ETANOL", 10, 89, 150, 132),
            Token("4,30", 410, 40, 480, 73),
            Token("GASOLINA 5,99", 20, 100, 490, 192),
            Token("GASOLINA", 20, 149, 160, 192),
            Token("5,99", 420, 100, 490, 133),
        )
        val expected = setOf(Row(FuelProduct.ETHANOL, 4300L), Row(FuelProduct.GASOLINE_REGULAR, 5990L))
        assertEquals(expected, read(board).rows.toSet())
        // ML Kit may return separate labels and prices, with a shared measured angle.
        val elements = board.filterNot { it.text.contains(" ") }.map { it.copy(angle = -9f) }
        assertEquals(expected, read(elements).rows.toSet())
    }

    @Test fun `keep explicit superscript thousandths and combine one adjacent raised digit only`() {
        val samples = listOf(
            listOf(token("5,99⁹", 180)) to 5999L,
            listOf(token("6.11²", 180)) to 6112L,
            listOf(token("5,98", 180), Token("7", 282, 0, 296, 19)) to 5987L,
            listOf(token("6.31", 180), Token("8", 284, 1, 300, 18)) to 6318L,
            listOf(token("6, 387", 180), token("6,", 180, 20), token("387", 210, 67)) to 6387L,
        )
        val missed = samples.filter { (parts, amount) ->
            val result = read(listOf(token("Gasolina", 0)) + parts)
            result.rows != listOf(Row(FuelProduct.GASOLINE_REGULAR, amount)) || result.orphans.isNotEmpty()
        }
        assertTrue(missed.isEmpty()) { "Wrong precision for ${missed.map { it.second }}" }
    }

    @Test fun `ordinary neighboring digits discounts and bare codes are not thousandths or prices`() {
        val price = listOf(token("Gasolina", 0), token("5,99", 180))
        for (extra in listOf(token("8", 282), Token("7", 340, 0, 360, 19), Token("5%", 282, 0, 310, 19))) {
            assertEquals(listOf(Row(FuelProduct.GASOLINE_REGULAR, 5990L)), read(price + extra).rows)
        }
        assertTrue(read(listOf(token("379", 200))).orphans.isEmpty())
    }
}
