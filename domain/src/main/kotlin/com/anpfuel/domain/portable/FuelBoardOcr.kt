package com.anpfuel.domain.portable

import com.anpfuel.domain.valueobject.FuelProduct
import kotlin.math.abs
import kotlin.math.max
import kotlin.math.tan

/** Human-review suggestions from spatial OCR. No trust, publication or minimum-price selection. */
object FuelBoardOcr {
    /** [angle] is the recognizer's text rotation in degrees (0 when unknown); the box stays axis-aligned. */
    data class Token(val text: String, val left: Int, val top: Int, val right: Int, val bottom: Int, val angle: Float = 0f) {
        val height get() = max(1, bottom - top)
        val cx get() = (left + right) / 2.0
        val cy get() = (top + bottom) / 2.0
    }
    data class Row(val product: FuelProduct, val amountMilli: Long)
    /**
     * [conflictingProducts] are fuels this reading withholds. [competingAmounts] holds, for the
     * subset that showed different prices under clearly read names, the amounts it saw.
     */
    data class Result(val rows: List<Row>, val conditional: Boolean, val unresolved: Boolean,
        val orphans: List<Long> = emptyList(), val conflictingProducts: Set<FuelProduct> = emptySet(),
        val competingAmounts: Map<FuelProduct, Set<Long>> = emptyMap()) {
        val competingProducts: Set<FuelProduct> get() = competingAmounts.keys
    }
    private val price = Regex("(?<![0-9/.-])[0-9]{1,4}[.,][0-9]{2,3}(?![0-9/])")
    private val iconPrice = Regex("^[EGDS][0-9]{1,2}[.,][0-9]{2,3}$")
    private val zeroDisplay = Regex("^(?:R\\$ ?)?0?0[.,] ?0{2,3}$")
    private val integerFragment = Regex("^[1-9][.,]?$")
    private val fractionFragment = Regex("^[0-9]{2,3}$")
    /** Glare or a panel edge beside the digits ("-389", "4,05|"). */
    private val strayMarks = Regex("""^[-–—=|:'"]+(?=\d)|(?<=\d)[|:'"]+$""")
    private val splitLastDigit = Regex("""^(\d[.,]\d) (\d)$""")
    private val numericFragment = Regex("^[0-9]{1,3}[.,]?$")
    /** Board-only price recovery (NOT part of the frozen PortablePriceOcr grammar):
     * LED boards often lose the decimal separator ("4 35", "675").
     * Spaces between digits become a comma; a bare 3-digit token becomes
     * D,DD. Only whole-token values near a fuel label survive: matching
     * still requires anchor proximity and the review screen confirms. */
    private const val MAX_ORPHANS = 5
    /** Readings of one photo that may be reconciled together. */
    const val MAX_VIEWS = 4

    /**
     * Correlated pixel views improve suggestions, never confer trust or publication.
     *
     * A fuel is suggested when two readings agree on its amount and no other
     * amount has as many readings, or when a single reading saw it and no
     * reading doubted that fuel. Two agreeing readings outweigh another
     * reading's uncertain name. They outweigh a reading that showed competing
     * prices for the fuel only when every rival price is accounted for: two
     * readings give it to a different fuel, so that reading had merely attached
     * a neighbouring row. A rival nobody else explains is a real second price
     * and the fuel stays manual, unless no fuel could cost that. Ties, lone doubted readings and implausible
     * amounts stay manual. Amounts are never averaged, edited or chosen by size.
     */
    fun reconcile(views: List<Result>): Result {
        require(views.size in 1..MAX_VIEWS)
        val rows = mutableListOf<Row>()
        val manual = views.flatMap { it.orphans }.distinct().toMutableList()
        val doubted = views.flatMap { it.conflictingProducts }.toSet()
        val competing = views.flatMap { it.competingAmounts.entries }
            .groupBy({ it.key }, { it.value }).mapValues { (_, sets) -> sets.flatten().toSet() }
        val assigned = views.flatMap { it.rows }.groupingBy { it }.eachCount()
        val conflicts = mutableSetOf<FuelProduct>()
        var unresolved = views.any { it.unresolved }
        for (fuel in (views.flatMap { it.rows }.map { it.product } + doubted).distinct()) {
            val votes = views.mapNotNull { view -> view.rows.singleOrNull { it.product == fuel }?.amountMilli }
                .groupingBy { it }.eachCount()
            val winner = votes.maxByOrNull { it.value }?.takeIf { top -> votes.count { it.value == top.value } == 1 }
            val rivals = competing[fuel].orEmpty().filter(::plausible) - setOfNotNull(winner?.key)
            val explained = rivals.all { rival ->
                assigned.any { (row, count) -> row.amountMilli == rival && row.product != fuel && count >= 2 }
            }
            val agreed = winner != null && winner.value >= 2 && explained
            val lone = winner != null && votes.size == 1 && winner.value == 1 && fuel !in doubted
            if (winner != null && (agreed || lone) && plausible(winner.key)) rows += Row(fuel, winner.key)
            else {
                unresolved = true
                conflicts += fuel
                manual += votes.keys
            }
        }
        val ambiguous = rows.filter { row -> rows.any { other ->
            row.product != other.product && row.amountMilli == other.amountMilli &&
                views.none { view -> row in view.rows && other in view.rows }
        } }
        if (ambiguous.isNotEmpty()) {
            unresolved = true
            manual += ambiguous.map { it.amountMilli }
            conflicts += ambiguous.map { it.product }
            rows.removeAll(ambiguous.toSet())
        }
        return Result(rows, views.any { it.conditional }, unresolved,
            manual.distinct().take(MAX_ORPHANS), conflicts, competing.filterKeys { it in conflicts })
    }

    /**
     * Suggestion bound, not a price rule: board prices per litre or cubic metre sit well
     * below it, so a larger reading is a merged or misread number ("17,57", "107,75") and
     * is left for the contributor, who can still type any valid price.
     */
    private fun plausible(amountMilli: Long): Boolean = amountMilli in MIN_SUGGESTED_UNIT_PRICE_MILLI until MAX_SUGGESTED_UNIT_PRICE_MILLI
    private const val MIN_SUGGESTED_UNIT_PRICE_MILLI = 2_000L
    private const val MAX_SUGGESTED_UNIT_PRICE_MILLI = 15_000L

    /**
     * True while another reading could still change the suggestions: nothing
     * is suggested yet, a fuel is withheld, or a reading does not show exactly
     * the reconciled rows. Readings that agree on every row need no further look.
     */
    fun needsAnotherView(views: List<Result>): Boolean {
        if (views.size >= MAX_VIEWS) return false
        val settled = reconcile(views)
        val rows = settled.rows.toSet()
        return rows.isEmpty() || settled.conflictingProducts.isNotEmpty() || views.any { it.rows.toSet() != rows }
    }

    private val specPrefix = Regex("""(?:DIESEL\s*)?S\s*-?""")
    private val specDigits = Regex("""[0-9]{1,3}""")
    private const val SUPERSCRIPTS = "⁰¹²³⁴⁵⁶⁷⁸⁹"
    private val superscript = Regex("""(?<=\d[.,]\d\d)[$SUPERSCRIPTS]""")
    private val twoDecimals = Regex("""(?:R\$\s*)?\d{1,2}[.,]\d{2}""")
    private val paymentHint = Regex(
        """\b(VISTA|AVISTA|DINHEIRO|CARTAO|CARTOES|CREDITO|DEBITO|PIX|APP|CLUBE|FIDELIDADE|PROMOCAO|DESCONTO|DESCONTOS|CASHBACK)\b""",
    )
    private val nonPriceHeading = Regex(
        """\b(TOTAL|VOLUME|LITROS|TEL|TELEFONE|FONE|WHATSAPP|CONTATO|DATA|VALIDADE|DESCONTOS?|ECONOMIZE|ECONOMIA|CASHBACK)\b""",
    )
    private val nonPriceNumber = Regex("""\d\s*(?:%|L(?:ITROS?)?\b)|\b\d{1,2}[./-]\d{1,2}[./-]\d{2,4}\b""")
    private val quantitySuffix = Regex("""^(?:%|L|LITROS?)$""")
    private val spacedDecimal = Regex("""(?<=\d)\s*([.,])\s*(?=\d)""")
    /** "DIESELS107,59": the specification and the price printed side by side. */
    private val gluedSpec = Regex("""(?i)(S-?(?:10|500))(\d[.,]\d{2,3})$""")
    private val perLitre = Regex("""(?i)(?<=\d)\s*/\s*L(?:ITRO)?\b""")

    /**
     * ML Kit can return a whole line, separate elements or both. Exclude a non-price
     * number before restoring dropped separators and before choosing a crop, where
     * the context that identifies it may be lost.
     */
    internal fun priceBoardTokens(input: List<Token>): List<Token> {
        val tokens = input.take(512)
            .filter { it.text.length <= 256 && it.right > it.left && it.bottom > it.top }
            .map { token ->
                val text = repairLabelWords(token.text.replace(spacedDecimal, "$1").replace(perLitre, "")
                    .replace(gluedSpec, "$1 $2"))
                    .replace(superscript) { SUPERSCRIPTS.indexOf(it.value.single()).toString() }
                if (token.text == text) token else token.copy(text = text)
            }.distinct()
        val excluded = tokens.filter { token ->
            val text = normalize(token.text)
            nonPriceHeading.containsMatchIn(text) || nonPriceNumber.containsMatchIn(text)
        }
        val headings = excluded.filterNot { it.text.any { c -> c.isDigit() } }
        val suffixes = tokens.filter { quantitySuffix.matches(normalize(it.text.trim())) }
        val fuels = if (headings.isEmpty()) emptyList() else tokens.filter { isFuelLabel(it.text) }
        fun aligned(a: Token, b: Token) = abs(a.cy - b.cy) <= max(a.height, b.height) * 0.5
        fun hasNonPriceContext(value: Token): Boolean {
            if (value.text.none { it.isDigit() }) return false
            if (excluded.any { it.left <= value.left + 2 && it.top <= value.top + 2 &&
                    it.right >= value.right - 2 && it.bottom >= value.bottom - 2 }) return true
            if (suffixes.any { it.left - value.right in 0..value.height && aligned(it, value) }) return true
            // The nearest preceding heading owns the amount until another fuel begins.
            val heading = headings.asSequence().filter { it.right <= value.left && aligned(it, value) }
                .maxByOrNull { it.right } ?: return false
            return fuels.none { it.left >= heading.right && it.right <= value.left && aligned(it, value) }
        }
        val clean = if (excluded.isEmpty() && suffixes.isEmpty()) tokens else tokens.filterNot(::hasNonPriceContext)
        // The isolated "500" in "S 500" is a diesel grade, never an LED price of 5.00.
        val prefixes = clean.filter { specPrefix.matches(normalize(it.text.trim())) }
        if (prefixes.isEmpty()) return clean
        return clean.map { token ->
            if (!specDigits.matches(token.text.trim())) return@map token
            val prefix = prefixes.filter { token.left - it.right in 0..token.height && aligned(it, token) }
                .maxByOrNull { it.right } ?: return@map token
            token.copy(text = "S" + token.text.trim(), left = prefix.left)
        }
    }

    /** Some boards print a much smaller final digit above the cents. Never infer a missing digit. */
    private fun recoverRaisedDigits(tokens: List<Token>): List<Token> {
        val digits = tokens.filter { it.text.length == 1 && it.text[0] in '0'..'9' }
        val complete = tokens.filter { price.containsMatchIn(it.text) }
        return tokens.mapNotNull { value ->
            val text = value.text.trim()
            // A complete line such as "6, 387" can also return "387" as a child element.
            // That child is never a second, separator-less price.
            if (text.length == 3 && fractionFragment.matches(text) && complete.any { parent ->
                    parent.left <= value.left + 2 && parent.top <= value.top + 2 &&
                        parent.right >= value.right - 2 && parent.bottom >= value.bottom - 2 &&
                        price.findAll(parent.text).any { it.value.takeLast(3) == text }
                }
            ) return@mapNotNull null
            if (digits.isEmpty() || !twoDecimals.matches(text)) return@mapNotNull value
            val raised = digits.singleOrNull { digit ->
                val height = value.height.toDouble()
                (digit.left - value.right) in 0..(height * 0.25).toInt() &&
                    digit.height / height in 0.3..0.7 &&
                    abs(digit.top - value.top) <= height * 0.2 && digit.bottom < value.bottom
            } ?: return@mapNotNull value
            value.copy(text = text + raised.text, right = raised.right)
        }
    }

    /** A complete line can be the only recognition of an otherwise clear board. */
    internal fun isPricedFuelLine(text: String): Boolean {
        val amount = price.findAll(text).singleOrNull()?.value ?: return false
        if (text.trim() == amount || !isFuelLabel(text)) return false
        val milli = PortablePriceOcr.parseCandidates(amount).singleOrNull()?.priceMilli ?: return false
        return plausible(milli)
    }

    /**
     * In a tilted view, a price can sit level with a different fuel. Compare centres
     * along the text baseline. Use recognizer angles first. If unavailable, two
     * independent full lines must agree through their own name and amount boxes.
     */
    private fun boardSlope(tokens: List<Token>): Double {
        val reported = tokens.map { it.angle.toDouble() }.filter {
            abs(it) in FuelBoardFraming.MIN_SKEW_DEGREES..FuelBoardFraming.MAX_SKEW_DEGREES
        }
        val angles = if (reported.size >= 2) reported else tokens.mapNotNull { line ->
            val amount = price.findAll(line.text).singleOrNull()?.value ?: return@mapNotNull null
            if (!line.text.endsWith(amount) || !isFuelLabel(line.text)) return@mapNotNull null
            fun child(token: Token) = token != line && token.left >= line.left - 2 && token.right <= line.right + 2 &&
                token.top >= line.top - 2 && token.bottom <= line.bottom + 2
            val name = tokens.filter { child(it) && line.text.startsWith(it.text) && isFuelLabel(it.text) }
                .minByOrNull { it.cx } ?: return@mapNotNull null
            val value = tokens.singleOrNull { child(it) && it.text == amount } ?: return@mapNotNull null
            if (value.left < name.right) return@mapNotNull null
            Math.toDegrees(kotlin.math.atan2(value.cy - name.cy, value.cx - name.cx))
        }
        if (angles.size < 2) return 0.0
        val median = angles.sorted()[angles.size / 2]
        if (abs(median) !in FuelBoardFraming.MIN_SKEW_DEGREES..FuelBoardFraming.MAX_SKEW_DEGREES ||
            angles.count { abs(it - median) <= FuelBoardFraming.MIN_SKEW_DEGREES } <= angles.size / 2
        ) return 0.0
        return tan(Math.toRadians(median))
    }

    fun associate(input: List<Token>): Result {
        val original = recoverRaisedDigits(priceBoardTokens(input))
        val slope = boardSlope(original)
        val recovered = recoverSplitPrices(original)
        // A three-digit fraction must not also become a standalone D,DD price.
        val tokens = original.filterNot { token ->
            recovered.any { joined -> joined.left <= token.left && joined.top <= token.top &&
                joined.right >= token.right && joined.bottom >= token.bottom } &&
                numericFragment.matches(token.text.trim())
        } + recovered + recoverBrandHeadings(original) + recoverGradeHeadings(original)
        val conditional = input.take(512).any { it.text.length <= 256 && paymentHint.containsMatchIn(normalize(it.text)) }
        fun encloses(a: Token,b: Token) = a.left <= b.left+2 && a.top <= b.top+2 && a.right >= b.right-2 && a.bottom >= b.bottom-2
        // Prefer tight element geometry over a whole line that contains both label and number.
        val labelTokens = tokens.filter { token -> labelLike(normalize(token.text)) }
            .filterNot { token -> tokens.any { child -> child != token && labelLike(normalize(child.text)) && encloses(token,child) && child.text.length < token.text.length && price.containsMatchIn(token.text) } }
        val commonCaptions = tokens.filter { normalize(it.text.trim()) == "COMUM" }
        val anchors = labelTokens.map { token ->
            var text=normalize(token.text)
            var box=token
            if (!text.contains("ADITIV") && !text.contains("S10") && !text.contains("S500")) {
                val suffix = (labelTokens + commonCaptions).filter { other ->
                    other!=token && other.top>=token.top+token.height*0.35 && other.top-token.bottom <= token.height*0.65 &&
                        abs(other.cx-token.cx)<=max(other.right-other.left,token.right-token.left)*0.7 &&
                        normalize(other.text).let { n -> n.startsWith("ADITIV") || n == "COMUM" || premiumMarker(n) || Regex("^S[ -]?(10|500)$").matches(n) }
                }.minByOrNull { it.top }
                if (suffix!=null) { text+=" "+normalize(suffix.text);box=Token(text,minOf(token.left,suffix.left),token.top,maxOf(token.right,suffix.right),suffix.bottom) }
            }
            var fuel=product(text)
            val additiveCaption = text.length in 7..10 && text.all { it in 'A'..'Z' } &&
                minOf(levenshtein(text,"ADITIVADO"),levenshtein(text,"ADITIVADA"))<=1
            if ((text.startsWith("ADITIV") || additiveCaption || text == "GRID" || premiumMarker(text)) && !text.contains("GASOLINA") && !text.contains("DIESEL") && !text.contains("ETANOL")) {
                val context=labelTokens.filter { other -> other!=token && other.top <= token.top && (!premiumMarker(text) || token.top-other.bottom <= other.height*0.65) && normalize(other.text).let { it.contains("GASOLINA") || it.contains("DIESEL") || it.contains("ETANOL") || Regex("^E ?GRID(?:\\b|$)").containsMatchIn(it) || uncertainProduct(it)!=null } && abs(other.cy-token.cy)<=max(other.height,token.height)*2.5 && abs(other.cx-token.cx)<=max(other.right-other.left,token.right-token.left)*0.7 }.minByOrNull { abs(it.cy-token.cy) }
                context?.let { parent ->
                    var parentText=normalize(parent.text)
                    if (parentText.contains("DIESEL")) {
                        val spec = labelTokens.filter { other ->
                            Regex("^S[ -]?(10|500)$").matches(normalize(other.text)) &&
                                other.top >= parent.top && other.top-parent.bottom <= parent.height*0.8 &&
                                abs(other.cx-parent.cx) <= max(other.right-other.left,parent.right-parent.left)*0.7
                        }.minByOrNull { abs(it.cy-parent.cy) }
                        spec?.let { parentText += " " + normalize(it.text) }
                    }
                    fuel=when {
                        premiumMarker(text) -> product(parentText+" "+text)
                        product(parentText)==FuelProduct.GASOLINE_PREMIUM_GRADE -> FuelProduct.GASOLINE_PREMIUM_GRADE
                        parentText.contains("GASOLINA") -> FuelProduct.GASOLINE_PREMIUM
                        else -> product(parentText)
                    }
                    if (uncertainProduct(parentText)!=null) box=box.copy(text=parentText)
                }
            }
            if (text == "PODIUM" && labelTokens.any { other -> other != token && encloses(other, token) && dieselPodium.containsMatchIn(normalize(other.text)) }) fuel = null
            if (text == "GRID" && fuel == FuelProduct.GASOLINE_PREMIUM && labelTokens.any { captionsRow(it, token) }) fuel = FuelProduct.ETHANOL
            box to fuel
        }.distinct().let { found ->
            found.filterNot { (token,fuel) -> found.any { (parent,parentFuel) -> parent!=token && parentFuel!=null && parentFuel!=fuel && encloses(parent,token) && parent.text.length>token.text.length } ||
                found.any { (parent,parentFuel) -> fuel==FuelProduct.GASOLINE_REGULAR && parentFuel==FuelProduct.GASOLINE_PREMIUM && normalize(parent.text).replace(" ", "").startsWith("GGRID") && token.height<parent.height*0.5 && token.top>=parent.top && token.top-parent.bottom<=parent.height && abs(token.left-parent.left)<=parent.height*2.5 } }
        }
        val values = tokens
            .filterNot { token -> tokens.any { child -> child!=token && encloses(token,child) && price.containsMatchIn(child.text) && child.text.length<token.text.length } }
            .map { token ->
                // A row icon read as part of the number ("E4,64"): keep the digits' own box.
                // The name usually sits between the icon and the digits, so the digits' box is
                // estimated from their own height instead of the merged width.
                if (iconPrice.matches(token.text.trim())) token.text.trim().drop(1).let { digits ->
                    token.copy(text = digits, left = max(token.left + (token.right - token.left) / (digits.length + 1),
                        token.right - (token.height * 0.5 * digits.length).toInt()))
                } else token
            }
            .flatMap { token ->
                val rawText = token.text.trim().replace(strayMarks, "").replace(splitLastDigit, "$1$2")
                val text = (if (Regex("^[0-9]{1,2} +[0-9]{2,3}$").matches(rawText))
                    rawText.replace(Regex(" +"), ",") else rawText)
                    .replace(Regex("([.,]) +(?=[0-9])"), "$1")
                val raws = price.findAll(text).map { it.value }.toMutableList()
                if (raws.isEmpty()) {
                    // Bare 3-digit whole token only ("675" -> "6,75"). Never
                    // a fragment: S500/S10 specs and years stay untouched.
                    val trimmed = text.trim()
                    if (trimmed.length == 3 && trimmed.all { it in '0'..'9' }) {
                        raws += trimmed.substring(0, 1) + "," + trimmed.substring(1)
                    }
                }
                raws.mapNotNull { raw ->
                    PortablePriceOcr.parseCandidates(raw).singleOrNull()?.let { token to it.priceMilli }
                }
            }
        val matches = mutableListOf<Row>()
        val uncertainMatches = mutableMapOf<FuelProduct, MutableList<Long>>()
        val orphans = mutableListOf<Long>()
        var unresolved = anchors.any { (_, fuel) -> fuel == null }
        fun rank(value: Token, candidates: List<Pair<Token, FuelProduct?>>) = candidates.mapNotNull { (label, fuel) ->
                val h = max(label.height, value.height).toDouble()
                val inline = label == value
                val rowOffset = abs(value.cy - label.cy - slope * (value.cx - label.cx)) / h
                // A name above large digits may end past their left edge; only a tight match is a row then.
                val sameRow = rowOffset <= (if (value.left >= label.right) 0.75 else 0.45) &&
                    value.left >= label.right - minOf(label.height, value.height)
                val below = !price.containsMatchIn(label.text) && value.top >= label.bottom - h * 0.2 && (value.top - label.bottom) / h <= 2.0 && abs(label.cx - value.cx) <= max(label.right-label.left,value.right-value.left) * 0.7 && anchors.none { (other,_) -> other!=label && other.top>label.bottom && other.top<value.cy && abs(other.cx-label.cx)<max(other.right-other.left,label.right-label.left) }
                val score = when {
                    inline -> 0.0
                    sameRow -> rowOffset + (value.left-label.right).coerceAtLeast(0) / (h*20)
                    below -> 1.0 + (value.top-label.bottom).coerceAtLeast(0) / h + abs(label.cx-value.cx)/(h*10)
                    else -> null
                }
                score?.let { Triple(fuel,it,label) }
            }.sortedBy { it.second }
        // A fuel showing 0,00 has no price today: its name must not take the next row's number.
        val soldOut = tokens.filter { zeroDisplay.matches(it.text.trim()) }
            .mapNotNull { zero -> rank(zero, anchors).firstOrNull()?.third }.toSet()
        val priced = anchors.filterNot { (label, _) -> label in soldOut }
        for ((value, amount) in values) {
            val ranked = rank(value, priced)
            val best = ranked.firstOrNull()
            if (best == null) {
                // Without a nearby label there is no reason to interpret a three-digit code as money.
                if (fractionFragment.matches(value.text.trim())) continue
                // Priced value with no recognizable label nearby (the name
                // itself was misread beyond recovery): keep it for manual
                // fuel choice instead of silently dropping it.
                unresolved = true
                if (amount !in orphans && orphans.size < MAX_ORPHANS) orphans += amount
                continue
            }
            // Ambiguous geometry never auto-assigns — but the value is
            // kept for manual choice instead of being dropped.
            if (ranked.drop(1).any { it.first != best.first && abs(it.second-best.second)<0.35 }) {
                unresolved = true
                if (amount !in orphans && orphans.size < MAX_ORPHANS) orphans += amount
                continue
            }
            val fuel=best.first
            if(fuel==null){
                unresolved=true
                uncertainProduct(normalize(best.third.text))?.let { possible ->
                    uncertainMatches.getOrPut(possible) { mutableListOf() } += amount
                }
                if (amount !in orphans && orphans.size < MAX_ORPHANS) orphans += amount
                continue
            }
            matches += Row(fuel,amount)
        }
        // A low-confidence priced label may veto another view, never create a row.
        val conflicts = uncertainMatches.keys.toMutableSet()
        val competing = mutableMapOf<FuelProduct, Set<Long>>()
        val rows = matches.groupBy { it.product }.mapNotNull { (fuel, found) ->
            found.map { it.amountMilli }.toSet().let { if (it.size > 1) competing[fuel] = it }
            val possible=uncertainMatches[fuel].orEmpty()
            val amounts=(found.map{it.amountMilli}+possible).distinct()
            if(amounts.size==1 && possible.isEmpty()) Row(fuel,amounts.single()) else {
                unresolved=true
                conflicts += fuel
                amounts.forEach { if (it !in orphans && orphans.size < MAX_ORPHANS) orphans += it }
                null
            }
        }
        return Result(rows,conditional,unresolved,orphans,conflicts,competing)
    }


    /** The small "ETANOL ADITIVADO" printed under the E icon, left of the brand, when the icon itself was not read. */
    private fun captionsRow(caption: Token, brand: Token): Boolean = normalize(caption.text).startsWith("ETANOL") &&
        !price.containsMatchIn(caption.text) && caption.right <= brand.left && brand.left - caption.right <= brand.height * 3 &&
        caption.height < brand.height * 0.7 && caption.cy in brand.cy..(brand.bottom + brand.height * 0.5)

    /** Recover separate grade elements only when the qualifying heading is unique. */
    private fun recoverGradeHeadings(tokens: List<Token>): List<Token> = tokens.mapNotNull { suffix ->
        val qualifier = normalize(suffix.text.trim())
        val diesel = standaloneSpec.matches(qualifier)
        val premium = premiumMarker(qualifier)
        if (!diesel && !premium && !qualifier.startsWith("ADITIV")) return@mapNotNull null
        if (qualifier.length > 24 || qualifier.contains("GASOLINA") || qualifier.contains("DIESEL") ||
            qualifier.contains("ETANOL") || price.containsMatchIn(qualifier)
        ) return@mapNotNull null
        val headings = tokens.filter { heading ->
            val text = normalize(heading.text.trim())
            val matches = when {
                diesel -> text == "DIESEL"
                premium -> text.startsWith("GASOLINA") && !premiumMarker(text) && !text.contains("DIESEL")
                else -> text == "GASOLINA"
            }
            matches && text.length <= 32 && !price.containsMatchIn(text) && (
                (suffix.left >= heading.right - 2 && suffix.left - heading.right <= max(heading.height, suffix.height) * (if (diesel) 6 else 2) &&
                    abs(suffix.cy - heading.cy) <= max(heading.height, suffix.height) * 0.65) ||
                    (premium && suffix.top >= heading.bottom - 2 && suffix.top - heading.bottom <= heading.height * 0.65 &&
                        abs(suffix.cx - heading.cx) <= max(suffix.right - suffix.left, heading.right - heading.left) * 0.7)
                )
        }.distinctBy { listOf(it.left, it.top, it.right, it.bottom) }
        headings.singleOrNull()?.let { heading ->
            Token(heading.text + " " + suffix.text, minOf(heading.left, suffix.left), minOf(heading.top, suffix.top),
                maxOf(heading.right, suffix.right), maxOf(heading.bottom, suffix.bottom))
        }
    }

    /** Distributor boards can place the E/G icon in a separate text element. */
    private fun recoverBrandHeadings(tokens: List<Token>): List<Token> = tokens.filter {
        normalize(it.text.trim()).let { n -> n == "GRID" || n == "PODIUM" }
    }.mapNotNull { brand ->
        val name = normalize(brand.text.trim())
        val prefixes = tokens.filter { prefix ->
            prefix.text.trim().uppercase() in setOf("E", "G", "D") && prefix.right <= brand.left &&
                brand.left-prefix.right <= max(prefix.height,brand.height)*3 &&
                abs(prefix.cy-brand.cy) <= max(prefix.height,brand.height)*0.75
        }
        if (prefixes.size != 1) null else prefixes.single().let { prefix ->
            Token(prefix.text.trim().uppercase()+" "+name,prefix.left,minOf(prefix.top,brand.top),
                brand.right,maxOf(prefix.bottom,brand.bottom))
        }
    }

    /** Some physical boards put integer and fraction in separate OCR lines. */
    private fun recoverSplitPrices(tokens: List<Token>): List<Token> {
        val labels = tokens.filter { labelLike(normalize(it.text)) && !price.containsMatchIn(it.text) }
        if (labels.isEmpty()) return emptyList()
        val integers = tokens.filter { integerFragment.matches(it.text.trim()) }
        val fractions = tokens.filter { fractionFragment.matches(it.text.trim()) }
        val completePrices = tokens.filter { price.containsMatchIn(it.text) }
        val pairs = integers.flatMap { integer ->
            fractions.mapNotNull { fraction ->
                val h = max(integer.height, fraction.height).toDouble()
                val gap = fraction.left - integer.right
                val aligned = abs(integer.cy - fraction.cy) <= h * 0.25 &&
                    minOf(integer.height, fraction.height) >= h * 0.6 && gap >= 0 && gap <= h * 1.25
                if (!aligned) return@mapNotNull null
                val labeled = labels.any { label ->
                    abs(label.cy - integer.cy) <= max(label.height, integer.height) * 0.75 &&
                        integer.left >= label.right && integer.left - label.right <= h * 4
                }
                if (!labeled) return@mapNotNull null
                val complete = completePrices.any { token ->
                    token.left <= integer.left + 2 &&
                        token.top <= minOf(integer.top, fraction.top) + 2 &&
                        token.right >= fraction.right - 2 && token.bottom >= maxOf(integer.bottom, fraction.bottom) - 2
                }
                if (!complete) integer to fraction else null
            }
        }
        return pairs.filter { (integer, fraction) ->
            pairs.count { it.first == integer } == 1 && pairs.count { it.second == fraction } == 1
        }.map { (integer, fraction) ->
            Token(integer.text.trim().take(1) + "," + fraction.text.trim(), integer.left,
                minOf(integer.top, fraction.top), fraction.right, maxOf(integer.bottom, fraction.bottom))
        }
    }

    /** Upper case without accents: stylised logos come back with arbitrary marks ("podiùři", "GRĪD"). */
    private fun normalize(text: String): String {
        val upper = text.uppercase()
        if (upper.all { it.code < 128 }) return upper
        return buildString {
            for (char in upper) if (char !in COMBINING_MARKS) append(ACCENTED.firstOrNull { char in it }?.first() ?: char)
        }
    }
    /** The brand alone or beside the board's G icon; "D PODIUM" and "DIESEL PODIUM" are not gasoline. */
    private val podiumRow = Regex("(?:G )?(?:PETROBRAS )?PODIUM(?: [0-9]{1,2}[.,][0-9]{2,3})?")
    private val dieselPodium = Regex("\\bDIESEL\\b|^D PODIUM")
    private val COMBINING_MARKS = '\u0300'..'\u036F'
    /** Base letter followed by its accented forms. */
    private val ACCENTED = listOf(
        "AÀÁÂÃÄÅĀĂĄǍǞǠǺȀȂȦḀẠẢẤẦẨẪẬẮẰẲẴẶ",
        "CÇĆĈĊČḈ",
        "DĎḊḌḎḐḒĐ",
        "EÈÉÊËĒĔĖĘĚȄȆȨḔḖḘḚḜẸẺẼẾỀỂỄỆ",
        "GĜĞĠĢǦǴḠ",
        "IÌÍÎÏĨĪĬĮİǏȈȊḬḮỈỊ",
        "LĹĻĽḶḸḺḼ",
        "MḾṀṂ",
        "NÑŃŅŇǸṄṆṈṊ",
        "OÒÓÔÕÖŌŎŐƠǑǪǬȌȎȪȬȮȰṌṎṐṒỌỎỐỒỔỖỘỚỜỞỠỢØ",
        "PṔṖ",
        "RŔŖŘȐȒṘṚṜṞ",
        "SŚŜŞŠȘṠṢṤṦṨ",
        "TŢŤȚṪṬṮṰ",
        "UÙÚÛÜŨŪŬŮŰŲƯǓǕǗǙǛȔȖṲṴṶṸṺỤỦỨỪỬỮỰ",
        "VṼṾ",
    )

    /**
     * Restores fuel words the recognizer misspelled ("Gcsoling", "Etandl", "ADTNADA", "podiuri")
     * before any geometry is read, so every later rule sees the printed word. Only words close to
     * the closed board vocabulary change; the cost of a swap depends on how alike the letters look.
     */
    internal fun repairLabelWords(text: String): String {
        if (text.none { it.isLetter() }) return text
        return text.split(' ').joinToString(" ") { word -> repairWord(word) ?: word }
    }

    private fun repairWord(word: String): String? {
        val raw = normalize(word)
        val core = raw.trim { !it.isLetterOrDigit() }
        if (core.length !in 4..11 || core in BOARD_WORDS || core.count { it.isLetter() } < core.length - 1) return null
        if (gridLogo.matches(core)) return if (core.startsWith("GG")) "GGRID" else "GRID"
        if (core.startsWith("PODI")) return "PODIUM"
        val letters = core.map { if (it.isLetter()) it else DIGIT_LETTERS[it] ?: 'I' }.joinToString("")
        val best = BOARD_WORDS.map { it to lookAlikeDistance(letters, it) / it.length }.minByOrNull { it.second } ?: return null
        return best.first.takeIf { best.second <= MAX_WORD_DISTANCE }
    }

    /** Edit distance where swapping look-alike letters, or reading two thin strokes as one letter, costs less. */
    private fun lookAlikeDistance(read: String, word: String): Double {
        val cost = Array(read.length + 1) { DoubleArray(word.length + 1) }
        for (i in 0..read.length) for (j in 0..word.length) cost[i][j] = when {
            i == 0 -> j.toDouble()
            j == 0 -> i.toDouble()
            else -> {
                val swap = if (read[i - 1] == word[j - 1]) 0.0 else if (lookAlike(read[i - 1], word[j - 1])) 0.5 else 1.0
                val merged = if (j > 1 && read[i - 1] in "UNH" && word.substring(j - 2, j) in THIN_PAIRS) cost[i - 1][j - 2] + 0.6 else Double.MAX_VALUE
                minOf(cost[i - 1][j] + 1, cost[i][j - 1] + 1, minOf(cost[i - 1][j - 1] + swap, merged))
            }
        }
        return cost[read.length][word.length]
    }

    private fun lookAlike(a: Char, b: Char): Boolean = LOOK_ALIKES.any { a in it && b in it }
    private val LOOK_ALIKES = listOf("AO", "OC", "CG", "GO", "OQ", "OD", "EC", "EF", "ILT", "IJ", "NM", "NH", "UO", "UV", "UL",
        "EA", "EO", "VY", "SG", "GE", "ST", "RF", "RI", "BD", "PR", "AU", "DA", "CE", "NR", "NU", "HM")
    private val THIN_PAIRS = setOf("LI", "TI", "II", "IT", "IV")
    private val DIGIT_LETTERS = mapOf('0' to 'O', '1' to 'I', '5' to 'S')
    private val BOARD_WORDS = listOf("GASOLINA", "ETANOL", "DIESEL", "ADITIVADA", "ADITIVADO", "COMUM", "PODIUM", "PREMIUM")
    private val gridLogo = Regex("G{1,2}R{1,2}[IL][DO]")
    /** Calibrated on real board readings: above this, ordinary words ("dourado", "ganha") start to match. */
    private const val MAX_WORD_DISTANCE = 0.27

    /** Fuel names, grades and diesel specifications as printed on boards; used to frame the board. */
    internal fun isFuelLabel(text: String): Boolean = labelLike(normalize(text))

    private fun labelLike(text: String): Boolean = product(text)!=null || uncertainProduct(text)!=null || text.contains("DIESEL") || premiumMarker(text) || text.startsWith("ADITIV") || Regex("\\bS[ -]?[0-9]+\\b").containsMatchIn(text)

    /** One step beyond assignment tolerance may withhold a conflict, never assign a fuel. */
    private fun uncertainProduct(text: String): FuelProduct? {
        val name=text.removeSuffix(" ADITIVADO")
        if (product(text)!=null || name.length !in 4..10 || name.any { it !in 'A'..'Z' }) return null
        val threshold=if(name.length<=6) 1 else 2
        val ranked=FUZZY_FUELS.map { (word,fuel) -> levenshtein(name,word) to fuel }
        val best=ranked.minOf { it.first }
        if(best!=threshold+1) return null
        return ranked.filter { it.first==best }.map { it.second }.distinct().singleOrNull()
    }

    private fun premiumMarker(text: String): Boolean =
        Regex("\\b(PODIUM|PREMIUM|OCTAPRO|RACING)\\b").containsMatchIn(text)

    /**
     * "S1O", "SIO", "S5OO": the letter/digit look-alikes O/0 and I/1 inside a diesel
     * specification are name recovery, like the single-word fuel-name recovery below.
     * Any other specification (S50, S5, S100) stays unknown and manual.
     */
    private fun repairSpec(text: String): String =
        if (!text.contains("DIESEL") && !standaloneSpec.matches(text)) text
        else text.replace(Regex("S([ -]?)5[0O][0O](?![A-Z0-9])"), "S$1500").replace(Regex("S([ -]?)[1IL][0O](?![A-Z0-9])"), "S$110")
    private val standaloneSpec = Regex("^S[ -]?(?:[1IL][0O]|5[0O][0O])$")

    private fun product(raw: String): FuelProduct? = productOf(repairSpec(raw))

    private fun productOf(text: String): FuelProduct? = when {
        text.contains("GASOLINA") && text.contains("DIESEL") -> null
        text.contains("DIESEL") || Regex("\\bS\\s*[- ]?\\s*(10|500)\\b").containsMatchIn(text) -> when {
            Regex("(?:\\b|DIESEL)S\\s*[- ]?\\s*500\\b").containsMatchIn(text) -> FuelProduct.DIESEL_S500
            Regex("(?:\\b|DIESEL)S\\s*[- ]?\\s*10\\b").containsMatchIn(text) -> FuelProduct.DIESEL_S10
            // An explicit unknown/truncated specification must not become bare Diesel.
            Regex("(?:\\b|DIESEL)S\\s*[- ]?\\s*[0-9IO][A-Z0-9]*\\b").containsMatchIn(text) -> null
            // A commercial premium name alone cannot establish the diesel specification.
            premiumMarker(text) -> null
            // Bare "Diesel" follows the existing common-S500 review contract.
            else -> FuelProduct.DIESEL_S500
        }
        text.contains("ETANOL") || text.contains("ALCOOL") || Regex("^E ?GRID(?:\\b|$)").containsMatchIn(text) -> FuelProduct.ETHANOL
        // Podium is one gasoline; the other premium brands need the word "gasolina" beside them.
        premiumMarker(text) -> if (text.contains("GASOLINA") || podiumRow.matches(text)) FuelProduct.GASOLINE_PREMIUM_GRADE else null
        text.contains("V-POWER") || Regex("\\bGRID\\b").containsMatchIn(text) ||
            Regex("^G ?GRID(?:\\b|$)").containsMatchIn(text) -> FuelProduct.GASOLINE_PREMIUM
        // The caption agrees with its fuel: "aditivado" is etanol or diesel, never gasolina on its own.
        text.contains("ADITIVADO") && !text.contains("GASOLINA") -> null
        text.contains("ADITIV") -> FuelProduct.GASOLINE_PREMIUM
        text.contains("GASOLINA") -> FuelProduct.GASOLINE_REGULAR
        Regex("\\bGNV\\b").containsMatchIn(text) || Regex("\\bGAS NATURAL\\b").containsMatchIn(text) -> FuelProduct.CNG
        else -> fuzzyProduct(text)
    }

    /**
     * Near-miss label recovery for single-word OCR misreads ("ETONOL",
     * "GOSOLINO", "DISEL"). Small edit distance against known fuel words
     * only; diesel specs are excluded (S50 is not S500) while a bare
     * "DIESEL" typo follows the common-S500 rule. Multi-word tokens keep
     * the exact contains-rules above. A merged longer anchor still
     * filters the standalone token via the enclosure rule, so this never
     * splits an already-associated row.
     */
    private fun fuzzyProduct(text: String): FuelProduct? {
        if (' ' in text || text.length !in 4..10 || text.any { it !in 'A'..'Z' }) return null
        val threshold = if (text.length <= 6) 1 else 2
        return FUZZY_FUELS.asSequence()
            .map { (word, fuel) -> levenshtein(text, word) to fuel }
            .filter { (distance, _) -> distance in 1..threshold }
            .minByOrNull { (distance, _) -> distance }?.second
    }

    private val FUZZY_FUELS = listOf(
        "ETANOL" to FuelProduct.ETHANOL,
        "ALCOOL" to FuelProduct.ETHANOL,
        "GASOLINA" to FuelProduct.GASOLINE_REGULAR,
        "ADITIVADA" to FuelProduct.GASOLINE_PREMIUM,
        "ADITIVADO" to FuelProduct.GASOLINE_PREMIUM,
        // OCR/board typo of bare Diesel, which is common S500.
        "DIESEL" to FuelProduct.DIESEL_S500,
    )

    private fun levenshtein(a: String, b: String): Int {
        if (a == b) return 0
        var prev = IntArray(b.length + 1) { it }
        var curr = IntArray(b.length + 1)
        for (i in 1..a.length) {
            curr[0] = i
            for (j in 1..b.length) {
                curr[j] = minOf(prev[j] + 1, curr[j - 1] + 1, prev[j - 1] + if (a[i - 1] == b[j - 1]) 0 else 1)
            }
            val tmp = prev; prev = curr; curr = tmp
        }
        return prev[b.length]
    }
}
