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
        val competingAmounts: Map<FuelProduct, Set<Long>> = emptyMap(),
        /** Set only for an S500 suggestion inferred solely from the word Diesel in this reading. */
        val bareDieselOnly: Boolean = false,
        /** A distinct S500 heading had a zero display in this same reading. */
        val separateSoldOutS500: Boolean = false,
        /** Explicit S500 or COMUM price when a second row has only a generic Diesel heading. */
        val explicitCommonPrice: Long? = null,
        /** A crop may omit a report heading visible on the full image. */
        val nonOfferDocument: Boolean = false,
        /** An explicit third zero and a missing digit are equal in money, but not in OCR evidence. */
        val explicitThousandths: Set<Long> = emptySet(),
        /** A partial strip filled gaps but no original row survived. A skew retry is still useful. */
        val onlyPartialColumns: Boolean = false,
        /** The board says its amounts are no longer valid. They stay for manual choice in every reading. */
        val withdrawnOffers: Boolean = false,
        /** The names were read only under the prices. A lower row with unread prices looks the same. */
        val namesBelow: Boolean = false,
        /** Amounts beside a damaged Podium logo. Another reading may complete the logo, never overlook it. */
        val unreadBrands: Set<Long> = emptySet(),
        /** Amounts that the board calls the previous price. A reading that misses the notice cannot suggest them. */
        val previousAmounts: Set<Long> = emptySet(),
    ) {
        val competingProducts: Set<FuelProduct> get() = competingAmounts.keys
    }
    private val price = Regex("(?<![0-9/.-])[0-9]{1,4}[.,][0-9]{2,3}(?![0-9/])")
    private val iconPrice = Regex("^[EGDS][0-9]{1,2}[.,][0-9]{2,3}$")
    private val wholeLedLine = Regex("""(ETANOL|ALCOOL|GASOLINA|GNV) ([2-9][0-9]{2})""")
    private val dieselIconDigits = Regex("""D[2-9][0-9]{2}""")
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
    internal const val MAX_ORPHANS = 5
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
     * and the fuel stays manual, unless no fuel could cost that. A repeated price can beat a
     * tied, impossible leading-one duplicate. Other ties, lone doubted readings and implausible
     * amounts stay manual. Amounts are never averaged, edited or chosen by size.
     */
    fun reconcile(views: List<Result>): Result {
        require(views.size in 1..MAX_VIEWS)
        if (views.any { it.nonOfferDocument }) {
            return Result(emptyList(), views.any { it.conditional }, unresolved = true, nonOfferDocument = true)
        }
        if (views.any { it.withdrawnOffers }) {
            val amounts = views.flatMap { view -> view.rows.map { it.amountMilli } + view.orphans }.distinct()
            return Result(emptyList(), views.any { it.conditional }, unresolved = true,
                orphans = reviewAmounts(amounts, views, emptyMap()), withdrawnOffers = true)
        }
        val rows = mutableListOf<Row>()
        val manual = views.flatMap { it.orphans }.distinct().toMutableList()
        val doubted = views.flatMap { it.conflictingProducts }.toSet()
        val competing = views.flatMap { it.competingAmounts.entries }
            .groupBy({ it.key }, { it.value }).mapValues { (_, sets) -> sets.flatten().toSet() }
        val truncated = jointlyShortened(views)
        val assigned = views.flatMap { it.rows }.filterNot { it in truncated }.groupingBy { it }.eachCount()
        val conflicts = mutableSetOf<FuelProduct>()
        var unresolved = views.any { it.unresolved }
        for (fuel in (views.flatMap { it.rows }.map { it.product } + doubted).distinct()) {
            val votes = views.mapNotNull { view ->
                view.rows.singleOrNull { it.product == fuel && it !in truncated }?.amountMilli
            }.groupingBy { it }.eachCount()
            val winner = votes.maxByOrNull { it.value }?.takeIf { top -> votes.count { it.value == top.value } == 1 }
                ?: if (fuel !in doubted && votes.size == 2 &&
                    votes.values.all { it == 2 } && views.none { it.conditional || fuel in it.competingAmounts }
                ) {
                    // Keep an actual observed price. Never drop a digit to manufacture a candidate.
                    votes.entries.singleOrNull { (amount, _) ->
                        plausible(amount) && amount < 10_000L && amount % 10L == 0L &&
                            !plausible(amount + 10_000L) && votes.containsKey(amount + 10_000L)
                    }
                } else null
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
        // A repeated explicit COMUM caption must not lose its price to a second row whose S10
        // qualifier was lost. With no clear S10 reading require unanimity on all four views.
        if (FuelProduct.DIESEL_S500 in conflicts && FuelProduct.DIESEL_S10 !in conflicts) {
            val specific = rows.singleOrNull { it.product == FuelProduct.DIESEL_S10 }
            recoverCommonPrice(views, specific)?.let { commonPrice ->
                conflicts.remove(FuelProduct.DIESEL_S500)
                rows += Row(FuelProduct.DIESEL_S500, commonPrice)
            }
        }
        // A missing suffix can lose to repeated explicit S10 readings at the exact same price.
        // Two bare readings require additional evidence in both: another S500 row is sold out.
        // Keep the normal ambiguity rule for explicit grades and rows seen together.
        val common = rows.singleOrNull { it.product == FuelProduct.DIESEL_S500 }
        if (common != null) {
            val specific = Row(FuelProduct.DIESEL_S10, common.amountMilli)
            val sources = views.filter { common in it.rows }
            val distinctS500Row = sources.size == 2 && sources.all { it.separateSoldOutS500 }
            if ((sources.size == 1 || distinctS500Row) && sources.all { it.bareDieselOnly && specific !in it.rows } &&
                specific in rows && assigned.getOrDefault(specific, 0) >= 2 && FuelProduct.DIESEL_S500 !in doubted
            ) rows.remove(common)
        }
        val ambiguous = rows.filter { row -> rows.any { other ->
            row.product != other.product && row.amountMilli == other.amountMilli &&
                views.none { view -> row in view.rows && other in view.rows }
        } }
        // Another reading can add or miss the last digit of the same price.
        fun Row.sameAs(amounts: Set<Long>) = amounts.any { it / 10 == amountMilli / 10 }
        // A reading that gives the logo its own price has not overlooked it. Its other names are good.
        fun overlooked(row: Row) = row.product != FuelProduct.GASOLINE_PREMIUM_GRADE && views.any { row.sameAs(it.unreadBrands) } &&
            views.none { view -> row in view.rows && !row.sameAs(view.unreadBrands) &&
                (view.unreadBrands.isNotEmpty() || view.rows.any { it.product == FuelProduct.GASOLINE_PREMIUM_GRADE }) }
        val withheld = ambiguous + rows.filter { row -> overlooked(row) || views.any { row.sameAs(it.previousAmounts) } }
        if (withheld.isNotEmpty()) {
            unresolved = true
            manual += withheld.map { it.amountMilli }
            conflicts += withheld.map { it.product }
            rows.removeAll(withheld.toSet())
        }
        val disputed = competing.filterKeys { it in conflicts }
        return Result(rows, views.any { it.conditional }, unresolved,
            reviewAmounts(manual.distinct(), views, disputed), conflicts, disputed)
    }

    /** Two rows shortened in the same crop are evidence of clipping, never a vote for zero. */
    private fun jointlyShortened(views: List<Result>): Set<Row> {
        val first = views.first().rows
        if (views.size < 3 || first.size < 3 || first.map { it.product }.distinct().size != first.size ||
            first.map { it.amountMilli / 10 }.distinct().size != first.size ||
            views.any { view ->
                view.rows.size != first.size || view.conditional || view.unresolved || view.orphans.isNotEmpty() ||
                    view.competingAmounts.isNotEmpty() || view.conflictingProducts.isNotEmpty() ||
                    view.previousAmounts.isNotEmpty() || view.unreadBrands.isNotEmpty() || view.onlyPartialColumns
            }
        ) return emptySet()
        val shortened = mutableSetOf<Row>()
        var together = false
        for (view in views.drop(1)) {
            var count = 0
            for (row in first) {
                val other = view.rows.singleOrNull { it.product == row.product } ?: return emptySet()
                if (other == row) continue
                if (other.amountMilli % 10L != 0L || other.amountMilli in view.explicitThousandths ||
                    row.amountMilli !in other.amountMilli + 1..other.amountMilli + 9
                ) return emptySet()
                count++
                shortened += other
            }
            if (count >= 2) together = true
        }
        if (!together || shortened.size == first.size) return emptySet()
        val confirmed = shortened.any { short -> views.drop(1).any { view -> short !in view.rows } }
        return if (confirmed) shortened else emptySet()
    }

    /** Rank only the overflow of the manual list, after all automatic decisions are final. */
    private fun reviewAmounts(
        amounts: List<Long>,
        views: List<Result>,
        disputed: Map<FuelProduct, Set<Long>>,
    ): List<Long> {
        if (amounts.size <= MAX_ORPHANS) return amounts
        val conflicts = disputed.values.flatten().toSet()
        val labeled = views.flatMap { it.rows }.map { it.amountMilli }.toSet()
        val support = views.flatMap { view ->
            (view.orphans + view.rows.map { it.amountMilli }).distinct()
        }.groupingBy { it }.eachCount()
        return manualList(amounts.sortedWith(
            compareByDescending<Long> { it in conflicts }
                .thenByDescending { support.getOrDefault(it, 0) }
                .thenByDescending { it in labeled }
                .thenBy { it },
        ))
    }

    /** A price without its last digit never pushes another price out of the list. */
    private fun manualList(amounts: List<Long>): List<Long> = if (amounts.size <= MAX_ORPHANS) amounts else {
        amounts.sortedBy { amount -> amount % 10 == 0L && amounts.any { it in amount + 1..amount + 9 } }.take(MAX_ORPHANS)
    }

    /** A shape match and its independent strip read must agree on the same fuel and prefix. */
    private fun confirmRepeatedSixes(views: List<Result>, strip: Result, matches: Set<Long>): List<Result> {
        val accepted = strip.rows.filter { exact ->
            val amount = exact.amountMilli
            if (amount !in matches || amount % 10L != 6L || !plausible(amount)) return@filter false
            val prefix = amount - 6
            fun samePrice(row: Row) = row.amountMilli / 10 == amount / 10
            val source = views.first().rows.singleOrNull { it.product == exact.product } ?: return@filter false
            if (source.amountMilli != prefix && source.amountMilli != amount - 1) return@filter false
            (views + strip).none { view ->
                view.withdrawnOffers || prefix in view.explicitThousandths || exact.product in view.conflictingProducts ||
                    exact.product in view.competingAmounts || view.orphans.any { it / 10 == amount / 10 } ||
                    view.rows.any { row ->
                        if (row.product != exact.product) samePrice(row)
                        else row.amountMilli != prefix && row.amountMilli != amount - 1 && row != exact
                    }
            }
        }.associateBy { it.product }
        if (accepted.isEmpty()) return views
        return views.mapIndexed { index, view ->
            view.copy(rows = view.rows.mapNotNull { row ->
                val confirmed = accepted[row.product]
                when {
                    confirmed == null -> row
                    index == 0 -> confirmed
                    else -> null
                }
            })
        }
    }

    /** The same fuels must occupy both views. The strip independently supplied every full amount. */
    fun confirmedFractions(views: List<Result>, strip: Result, observed: Set<Long>): Boolean {
        if (views.size != 2 || observed.size !in 3..6 || observed.any { !plausible(it) } ||
            observed.map { it / 10 }.distinct().size != observed.size ||
            strip.rows.map { it.amountMilli }.toSet() != observed ||
            strip.rows.map { it.product }.distinct().size != observed.size
        ) return false
        return (views + strip).all { view ->
            view.rows.size == observed.size && view.explicitThousandths.all { it in observed } &&
                !view.conditional && !view.unresolved && !view.nonOfferDocument &&
                !view.withdrawnOffers && !view.bareDieselOnly && !view.separateSoldOutS500 && !view.namesBelow &&
                !view.onlyPartialColumns && view.orphans.isEmpty() && view.conflictingProducts.isEmpty() &&
                view.competingAmounts.isEmpty() && view.previousAmounts.isEmpty() && view.unreadBrands.isEmpty() &&
                strip.rows.all price@{ full ->
                    val row = view.rows.singleOrNull { it.product == full.product } ?: return@price false
                    row == full || row.amountMilli == full.amountMilli / 10 * 10
                }
        }
    }

    /**
     * The detail strip contains the original glyphs at a common baseline. It
     * may complete an amount once, never add a second vote or change its fuel.
     * Only a verified repeated 6 can retire a misread 5. Other full prices remain competing readings.
     * An observed elevated digit cannot be silently replaced by a zero.
     */
    fun completeFractions(
        original: List<Result>,
        detailed: Result,
        raisedPrefixes: Set<Long> = emptySet(),
        repeatedSixes: Set<Long> = emptySet(),
    ): List<Result> {
        require(original.size in 1 until MAX_VIEWS)
        if (detailed.nonOfferDocument || original.any { it.nonOfferDocument }) return original
        val views = if (repeatedSixes.isEmpty()) original else confirmRepeatedSixes(original, detailed, repeatedSixes)
        val first = views.first()
        val completed = mutableMapOf<Row, Row>()
        for (row in first.rows) {
            val amount = row.amountMilli
            if (amount in first.explicitThousandths || amount % 10L != 0L || !plausible(amount) ||
                row.product in detailed.conflictingProducts ||
                views.any { view -> view.rows.any { it.amountMilli == amount && it.product != row.product } }
            ) continue
            val longer = detailed.rows.singleOrNull { it.product == row.product } ?: continue
            if (longer.amountMilli in (amount + 1)..(amount + 9)) completed[row] = longer
        }
        // A later crop can read the caption of a previously unnamed amount. The elevated
        // final digit still needs an independent read. Never turn its absence into a zero.
        val gaps = first.orphans.filter { amount ->
            amount in raisedPrefixes && amount % 10 == 0L && plausible(amount) &&
                views.none { amount in it.explicitThousandths } && first.rows.none { it.amountMilli == amount }
        }.toSet()
        // Repetition of the same truncated prefix does not confirm a final zero.
        val incomplete = first.rows.map { it.amountMilli }.filter { amount ->
            amount in raisedPrefixes && amount % 10 == 0L && amount !in detailed.explicitThousandths &&
                views.none { amount in it.explicitThousandths }
        }.toSet()
        if (completed.isEmpty() && gaps.isEmpty() && incomplete.isEmpty()) return views
        for (amount in gaps) {
            val row = views.flatMap { it.rows }.filter { it.amountMilli == amount }.distinct().singleOrNull() ?: continue
            if (row.product in detailed.conflictingProducts || views.any { row.product in it.conflictingProducts }) continue
            val sameFuel = detailed.rows.singleOrNull { it.product == row.product }
            if (sameFuel != null) {
                if (sameFuel.amountMilli in (amount + 1)..(amount + 9) &&
                    detailed.rows.none { it != sameFuel && it.amountMilli == sameFuel.amountMilli }
                ) completed[row] = sameFuel
                continue
            }
            val value = detailed.orphans.singleOrNull { it in (amount + 1)..(amount + 9) && plausible(it) } ?: continue
            if (value !in first.orphans && detailed.rows.none { it.amountMilli == value }) {
                completed[row] = row.copy(amountMilli = value)
            }
        }
        val withheld = gaps + incomplete
        val emitted = mutableSetOf<Row>()
        return views.map { view ->
            view.copy(
                rows = view.rows.mapNotNull { row ->
                    when {
                        row.amountMilli in view.explicitThousandths -> row
                        row in completed -> if (emitted.add(row)) completed[row] else null
                        row.amountMilli in withheld -> null
                        else -> row
                    }
                },
                orphans = view.orphans.filterNot { it in withheld && it !in view.explicitThousandths },
                unresolved = view.unresolved || view.rows.any { it.amountMilli in withheld && it !in completed },
                explicitCommonPrice = view.explicitCommonPrice?.takeUnless { price ->
                    price in withheld || price !in view.explicitThousandths &&
                        completed.keys.any { it.product == FuelProduct.DIESEL_S500 && it.amountMilli == price }
                },
            )
        }
    }

    private fun recoverCommonPrice(views: List<Result>, specific: Row?): Long? {
        val repeated = views.filter { FuelProduct.DIESEL_S500 in it.conflictingProducts }
        if (repeated.size < 2) return null
        val common = repeated.first().explicitCommonPrice ?: return null
        val explained = repeated.first().competingAmounts[FuelProduct.DIESEL_S500] ?: return null
        if (explained.size != 2 || common !in explained || !explained.all(::plausible)) return null
        if (specific == null) {
            if (repeated.size != MAX_VIEWS || views.size != MAX_VIEWS) return null
        } else if (common == specific.amountMilli || specific.amountMilli !in explained) return null
        for (view in views) {
            if (view.conditional || FuelProduct.DIESEL_S10 in view.conflictingProducts) return null
            if (view.competingAmounts.any { (fuel, amounts) ->
                    fuel != FuelProduct.DIESEL_S500 && amounts.any { it in explained }
                }) return null
            for (row in view.rows) {
                // Both named grades in one reading can confirm the same two prices.
                if (specific != null && specific in view.rows && !view.bareDieselOnly &&
                    row.product == FuelProduct.DIESEL_S500 && row.amountMilli == common
                ) continue
                if (row != specific && (row.amountMilli in explained ||
                    row.product == FuelProduct.DIESEL_S10 || row.product == FuelProduct.DIESEL_S500)) return null
            }
        }
        return common.takeIf {
            repeated.all { view ->
                view.explicitCommonPrice == common && specific !in view.rows &&
                    view.competingAmounts[FuelProduct.DIESEL_S500] == explained
            }
        }
    }

    /**
     * Suggestion bound, not a price rule: board prices per litre or cubic metre sit well
     * below it, so a larger reading is a merged or misread number ("17,57", "107,75") and
     * is left for the contributor, who can still type any valid price.
     */
    internal fun plausible(amountMilli: Long): Boolean = amountMilli in MIN_SUGGESTED_UNIT_PRICE_MILLI until MAX_SUGGESTED_UNIT_PRICE_MILLI
    private const val MIN_SUGGESTED_UNIT_PRICE_MILLI = 2_000L
    private const val MAX_SUGGESTED_UNIT_PRICE_MILLI = 15_000L

    /**
     * True while another reading could still change the suggestions: nothing
     * is suggested yet, a fuel is withheld, or a reading does not show exactly
     * the reconciled rows. A repeated unassigned amount can justify another
     * reading even if the recognized names already agree.
     */
    fun needsAnotherView(views: List<Result>): Boolean {
        if (views.size >= MAX_VIEWS) return false
        val settled = reconcile(views)
        val rows = settled.rows.toSet()
        if (rows.isEmpty() || settled.conflictingProducts.isNotEmpty()) return true
        if (views.any { it.rows.toSet() != rows }) {
            // Three complete views can already prove the remaining differences are clipped prefixes.
            return views.size < 3 || settled.unresolved || rows != views.first().rows.toSet() ||
                jointlyShortened(views).isEmpty()
        }
        if (views.size < 3 && views.any { it.namesBelow || it.unreadBrands.isNotEmpty() }) return true
        return needsLabelDetail(views)
    }

    /** A second independent sighting of the same unlabelled price merits a closer crop. */
    fun needsLabelDetail(views: List<Result>): Boolean {
        if (views.size !in 2 until MAX_VIEWS || views.any { it.conflictingProducts.isNotEmpty() }) return false
        return views.last().orphans.any { amount ->
            plausible(amount) && (0 until views.lastIndex).any { amount in views[it].orphans } &&
                views.none { view -> view.rows.any { it.amountMilli == amount } }
        }
    }

    private val explicitGrade = Regex("^S[ -]?(10|500)$")
    private val ethanolGrid = Regex("^E ?GRID(?:\\b|$)")
    private val gasolineGrid = Regex("^G ?GRID(?:\\b|$)")
    private val gridWord = Regex("\\bGRID\\b")
    private val premiumWord = Regex("\\b(PODIUM|PREMIUM|OCTAPRO|RACING)\\b")
    private val commonSpec = Regex("(?:\\b|DIESEL)S\\s*[- ]?\\s*500\\b")
    private val lowSulfurSpec = Regex("(?:\\b|DIESEL)S\\s*[- ]?\\s*10\\b")
    private val misreadS500 = Regex("S([ -]?)5[0O][0O](?![A-Z0-9])")
    private val misreadS10 = Regex("S([ -]?)[1IL][0O](?![A-Z0-9])")
    private val ledDigits = Regex("^[0-9]{1,2} +[0-9]{2,3}$")
    private val spaces = Regex(" +")
    private val decimalGap = Regex("([.,]) +(?=[0-9])")
    private val numericSpec = Regex("\\bS[ -]?[0-9]+\\b")
    private val specPrefix = Regex("""(?:DIESEL\s*)?S\s*-?""")
    private val specDigits = Regex("""[0-9]{1,3}""")
    private const val SUPERSCRIPTS = "⁰¹²³⁴⁵⁶⁷⁸⁹"
    private val superscript = Regex("""(?<=\d[.,]\d\d)[$SUPERSCRIPTS]""")
    private val twoDecimals = Regex("""(?:R\$\s*)?\d{1,2}[.,]\d{2}""")
    private fun wordPattern(words: Set<String>) = Regex("""\b(${words.joinToString("|")})\b""")
    private val paymentHint = wordPattern(FuelBoardLabels.paymentWords)
    private val longPaymentWords = FuelBoardLabels.paymentWords.filter { it.length >= 8 }
    private val warningCandidate = Regex("""\b[A-Z]{8,10}\b""")

    // A damaged sign may still warrant a warning. Never use this tolerance to remove or reprice a row.
    private fun warnsAboutPayment(text: String): Boolean {
        if (paymentHint.containsMatchIn(text)) return true
        if (text.length < 8) return false
        return warningCandidate.findAll(text).any { match ->
            val seen = match.value
            longPaymentWords.any { word ->
                word.length == seen.length && word.indices.count { seen[it] != word[it] } == 1
            }
        }
    }

    // Require a document-level phrase that opens its line. Individual receipt lines such as ICMS,
    // quantity and total are scoped to their own amounts by filterBoardAmounts.
    private const val LINE_START = """^[^A-Z0-9]*(?:(?:TABELA|LISTA|RELATORIO)\s+DE\s+)?"""
    private val nonOfferTitle = Regex(
        LINE_START + """(?:(?:OFERTAS?|COTACAO|PROMOCAO)\s+ENCERRADAS?|PRECOS\s+(?:ANTERIORES|EM\s+REVISAO)|""" +
            """HISTORICO\s+DE\s+PRECOS|(?:PRECOS|VALORES)\s+SEM\s+VIGENCIA|PRODUTOS\s+INDISPONIVEIS|""" +
            """(?:COMPOSICAO|CARGA)\s+(?:TRIBUTARIA|DE\s+(?:IMPOSTOS|TRIBUTOS))|""" +
            """(?:LAUDO|CONTROLE)\s+DE\s+QUALIDADE|VOLUME\s+MEDIDO|MEDICAO\s+DE\s+VOLUME)\b""",
    )

    /** Said of the amounts themselves, so it counts anywhere on the board, also when the title was missed. */
    private val withdrawnNotice = Regex(LINE_START + """(?:PRECOS?\s+ANTERIOR(?:ES)?|COTACAO\s+ENCERRADA)\b|\bSEM\s+VIGENCIA\b""")

    /** A sticker, a footer or a line with its own amount says nothing about the other prices of the board. */
    private fun titlesTheBoard(title: Token, tokens: List<Token>): Boolean {
        val names = tokens.filter { isFuelLabel(it.text) && !price.containsMatchIn(it.text) }
        val first = tokens.filter { price.containsMatchIn(it.text) }.minByOrNull { it.top }
            ?: names.minByOrNull { it.top } ?: return false
        // "Carga tributária aproximada 32%" is the tax notice that a station must show.
        return !price.containsMatchIn(title.text) && '%' !in title.text && title.bottom <= first.top + first.height * 0.25 &&
            (names.isEmpty() || title.height >= names.map { it.height }.sorted()[names.size / 2] * 0.6)
    }

    private val sideCaption = Regex("""^(?:GASOLINA|ETANOL|ALCOOL|DIESEL|GNV|GAS NATURAL)\b""")
    private val priceHeading = Regex("""\bPRECOS?\b""")

    /** A stacked, two-line margin heading must refer to the table, not to an offer or a sticker. */
    private fun sideDocumentTitle(words: List<Token>): Boolean {
        val start = words.singleOrNull {
            it.text.length in 7..10 && it.text.startsWith("C", ignoreCase = true) &&
                normalize(it.text) in sideTitles
        } ?: return false
        val tax = normalize(start.text) == "COMPOSICAO"
        val second = if (tax) "TRIBUTARIA" else "ENCERRADA"
        val end = words.singleOrNull { normalize(it.text) == second } ?: return false
        if (abs(end.left - start.left) > start.height || end.top - start.bottom !in -start.height / 2..start.height ||
            end.cy <= start.cy || words.any { priceHeading.containsMatchIn(normalize(it.text)) }
        ) return false
        val rows = words.filter {
            !price.containsMatchIn(it.text) && sideCaption.containsMatchIn(normalize(it.text))
        }.sortedBy { it.cy }.fold(mutableListOf<Token>()) { list, token ->
            if (list.isEmpty() || token.cy - list.last().cy > token.height) list += token
            list
        }
        if (rows.size !in 3..7) return false
        val first = rows.first()
        val size = rows.map { it.height }.sorted()[rows.size / 2]
        if (minOf(start.height, end.height) < size * 0.55 || abs(start.cy - first.cy) > size * 1.3 ||
            end.bottom >= rows[1].top || first.left - maxOf(start.right, end.right) !in 0..size * 2 ||
            rows.any { abs(it.left - first.left) > size } || words.any {
                it.right <= first.left && (price.containsMatchIn(it.text) || '%' in it.text)
            }
        ) return false
        return rows.count { row ->
            words.any {
                it.left >= row.right && abs(it.cy - row.cy) <= size && price.containsMatchIn(it.text) &&
                    (!tax || '%' in it.text)
            } && (!tax || words.any {
                normalize(it.text) == "ICMS" && abs(it.left - row.left) <= size &&
                    row.top - it.bottom in -size / 4..size
            })
        } >= 2
    }

    private val sideTitles = setOf("COTACAO", "COTACA0", "COMPOSICAO")
    private val previousPrice = Regex("""\bPRECOS?\s+ANTERIOR(?:ES)?\b""")

    /** "PREÇO ANTERIOR 6,19" speaks only of the amounts on its line, or of the next amount when that is a separate box. */
    private fun noticeAmounts(line: Token, tokens: List<Token>): List<Token> {
        val amounts = tokens.filter { price.containsMatchIn(it.text) }
        if (line in amounts) return amounts.filter {
            it.left >= line.left - 2 && it.top >= line.top - 2 && it.right <= line.right + 2 && it.bottom <= line.bottom + 2
        }
        val next = amounts.filter { value ->
            value.left >= line.right && abs(value.cy - line.cy) <= value.height * 0.5 &&
                tokens.none { isFuelLabel(it.text) && it.left >= line.right && it.right <= value.left &&
                    abs(it.cy - line.cy) <= maxOf(it.height, value.height) * 0.75 }
        }.minByOrNull { it.left } ?: return emptyList()
        // The same amount can be a line and an element, a few pixels apart.
        return amounts.filter { next.cx.toInt() in it.left..it.right && next.cy.toInt() in it.top..it.bottom }
    }

    private val nonPriceHeading = wordPattern(FuelBoardLabels.nonPriceWords)
    private val notice = wordPattern(FuelBoardLabels.noticeWords)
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
    internal fun priceBoardTokens(input: List<Token>): List<Token> = filterBoardAmounts(prepareTokens(input))

    private fun prepareTokens(input: List<Token>): List<Token> {
        val valid = input.take(512)
            .filter { it.text.length <= 256 && it.right > it.left && it.bottom > it.top }
            .distinct()
        val words = FuelBoardLabels.join(unpackGradedLines(valid)).map { token ->
            val caption = when (normalize(token.text)) {
                "|ADITIVADA", "ADITIVADA|" -> token.text.trim('|')
                else -> token.text
            }
            val text = repairLabelWords(caption.replace(spacedDecimal, "$1").replace(perLitre, "")
                .replace(gluedSpec, "$1 $2"))
                .replace(superscript) { SUPERSCRIPTS.indexOf(it.value.single()).toString() }
            // A fuzzy brand is useful vocabulary, but cannot identify a fuel on its own.
            // Keep the price for review unless a full logo or explicit gasoline label was read.
            if (text == token.text) return@map token
            if (podiumRow.matches(normalize(text)) &&
                !podiumRow.matches(normalize(FuelBoardLabels.restore(token.text))) &&
                !gasolineIcon(token, valid)
            ) return@map token
            token.copy(text = text)
        }.distinct()
        return qualifyGasolineCaption(FuelBoardRows.wrap(words))
    }

    private fun gasolineIcon(logo: Token, words: List<Token>) = words.any { icon ->
        normalize(icon.text.trim()) == "G" && icon.height >= logo.height * 0.45 &&
            abs(icon.cy - logo.cy) < logo.height * 0.5 && logo.left - icon.right in 0..logo.height * 2
    }

    private val additiveLogo = Regex("DT ?C[LI]EAN")

    /** The small fuel name overlaps the upper edge of the logo on the same sign. */
    private fun qualifyGasolineCaption(words: List<Token>): List<Token> {
        val logos = words.filter { it.text.length in 7..8 && additiveLogo.matches(normalize(it.text)) }
        if (logos.isEmpty()) return words
        return words.map { name ->
            if (normalize(name.text) != "GASOLINA") return@map name
            val logo = logos.singleOrNull {
                name.height <= it.height * 0.5 && name.left >= it.left - 2 && name.right <= it.right + 2 &&
                    name.top <= it.top && name.bottom >= it.top && name.cy < it.cy
            } ?: return@map name
            if (words.any {
                    it != logo && it != name && it.text.any(Char::isLetter) &&
                        it.right >= logo.left - logo.height && it.left <= logo.right + logo.height &&
                        it.bottom >= name.top - name.height && it.top <= logo.bottom + logo.height
                }) return@map name
            name.copy(text = "GASOLINA ADITIVADA")
        }
    }

    private val damagedDieselLine = Regex("""^D[IL]?ESEL\s*S[IL1]?[0-9][.,][0-9]{2,3}$""")
    private val rowIcons = setOf("G", "E", "D")
    private val emptyLed = Regex("""(?:000|00O|0O0|O00)""")
    private val combinedDiesel = Regex("""DIESEL\s+(S(?:[1LI][0O]|5[0O][0O]|-(?:10|500)))([2-9][0-9]{2})""")

    private val combinedGasoline = Regex("""GASOLINA (ADITIVADA|PREMIUM) ?([2-9][.,][0-9]{2,3})""")

    /** Match the full line against its children before removing redundant boxes. */
    private fun unpackGradedLines(tokens: List<Token>): List<Token> {
        val joined = tokens.filter { it.text.length in 13..24 && it.text.last().isDigit() }
        if (joined.isEmpty()) return tokens
        val additions = mutableListOf<Token>()
        val consumed = mutableSetOf<Token>()
        for (line in joined) {
            val text = normalize(line.text)
            val match = combinedDiesel.matchEntire(text)
            val gasoline = if (match == null) combinedGasoline.matchEntire(text) ?: continue else null
            fun child(box: Token) = box != line && box.left >= line.left - 2 && box.top >= line.top - 2 &&
                box.right <= line.right + 2 && box.bottom <= line.bottom + 2
            val children = tokens.filter(::child)
            if (gasoline != null) {
                val (grade, amount) = gasoline.destructured
                val parts = children.sortedBy { it.left }
                val words = parts.map { normalize(it.text) }
                if (words != listOf("GASOLINA", grade, amount) && words != listOf("GASOLINA", grade + amount)) continue
                if (parts.any { it in consumed || abs(line.cy - it.cy) > line.height * 0.3 } ||
                    parts.zipWithNext().any { (left, right) -> right.left - left.right !in -2..line.height * 2 }
                ) continue
                // The price element has the actual right edge and cap height for a raised thousandth.
                val extra = if (twoDecimals.matches(amount)) raisedDigit(parts.last(), tokens) else null
                additions += line.copy(text = "GASOLINA $grade $amount" + extra?.text.orEmpty(),
                    right = max(line.right, extra?.right ?: line.right))
                consumed += line
                consumed += parts
                continue
            }
            if (match == null || children.size != 2) continue
            val name = children.singleOrNull { normalize(it.text) == "DIESEL" } ?: continue
            val rest = children.singleOrNull { normalize(it.text) == match.groupValues[1] + match.groupValues[2] } ?: continue
            if (rest.left - name.right !in -2..name.height || abs(rest.cy - name.cy) > line.height * 0.3 ||
                rest.right - rest.left < rest.height * 1.5 || name in consumed || rest in consumed
            ) continue
            val amount = match.groupValues[2]
            val suffix = match.groupValues[1]
            // A neighboring digit could continue the number, including a raised thousandth.
            if (tokens.any { next ->
                    next.left in rest.right - 2..rest.right + rest.height &&
                        next.top < rest.bottom && next.bottom > rest.top && next.text.any(Char::isDigit)
                }) continue
            val grade = if (suffix.replace("-", "").length == 3) "S10" else "S500"
            additions += line.copy(text = "DIESEL $grade " + amount[0] + "," + amount.drop(1))
            consumed += listOf(line, name, rest)
        }
        return if (consumed.isEmpty()) tokens else tokens.filterNot { it in consumed } + additions
    }

    private fun filterBoardAmounts(tokens: List<Token>): List<Token> {
        val excluded = tokens.filter { token ->
            val text = normalize(token.text)
            nonPriceHeading.containsMatchIn(text) || notice.containsMatchIn(text) || nonPriceNumber.containsMatchIn(text)
        }
        val headings = excluded.filterNot { it.text.any { c -> c.isDigit() } }
        val stickers = excluded.filterNot { token ->
            normalize(token.text).let { nonPriceHeading.containsMatchIn(it) || nonPriceNumber.containsMatchIn(it) }
        }.toSet()
        val suffixes = tokens.filter { quantitySuffix.matches(normalize(it.text.trim())) }
        val fuels = if (excluded.isEmpty()) emptyList() else tokens.filter { isFuelLabel(it.text) }
        val amounts = if (excluded.isEmpty()) emptyList() else tokens.filter { price.containsMatchIn(it.text) }
        fun encloses(a: Token, b: Token) =
            a.left <= b.left + 2 && a.top <= b.top + 2 && a.right >= b.right - 2 && a.bottom >= b.bottom - 2
        fun aligned(a: Token, b: Token) = abs(a.cy - b.cy) <= max(a.height, b.height) * 0.5
        // Tax or points words are only a sticker beside a price that is much larger or has its own fuel name:
        // right above, right below or before the sticker on the same row. A price on a row is not smaller than its name.
        fun named(value: Token, sticker: Token? = null) = value in fuels || fuels.any { fuel ->
            abs(fuel.cx - value.cx) < (value.right - value.left) * 0.5 &&
                maxOf(value.top - fuel.bottom, fuel.top - value.bottom) in -fuel.height / 2..value.height * 3 / 2 ||
                sticker != null && fuel.right <= sticker.left && aligned(fuel, value) && value.height >= fuel.height * 0.8 &&
                amounts.none { it.left >= fuel.right && it.right <= value.left && aligned(it, value) }
        }
        fun besideSticker(sticker: Token, value: Token) = sticker.height >= value.height * 0.5 && !named(value, sticker)
        /** The nearest preceding heading owns the amount until another fuel begins. A sticker owns only the next amount. */
        fun underHeading(value: Token): Boolean {
            val heading = headings.filter { it.right <= value.left && aligned(it, value) }.sortedByDescending { it.right }
                .firstOrNull { it !in stickers || besideSticker(it, value) } ?: return false
            fun between(token: Token) = token.left >= heading.right && token.right <= value.left && aligned(token, value)
            return fuels.none(::between) && (heading !in stickers || amounts.none(::between))
        }
        /** The recognizer returns a sticker and the price beside it as one line, also when the board is tilted. */
        fun ownedOnLine(line: Token, value: Token): Boolean {
            fun inside(words: List<Token>) = words.filter { it != line && it != value && encloses(line, it) }
            if (value == line) {
                val parts = inside(amounts)
                if (parts.isNotEmpty()) return parts.all { ownedOnLine(line, it) }
                val text = normalize(line.text)
                val before = text.substring(0, price.find(text)?.range?.first ?: text.length)
                val word = notice.findAll(before).lastOrNull() ?: return false
                return !isFuelLabel(before.substring(word.range.last + 1))
            }
            val word = inside(headings).filter { it.right <= value.left }.maxByOrNull { it.right }
                ?: return inside(headings).isEmpty() && !named(value)
            return besideSticker(word, value) && inside(fuels + amounts).none { it.left >= word.right && it.right <= value.left }
        }
        val purchaseTotals = FuelBoardRows.purchaseTotals(headings, tokens, fuels, amounts)
        fun hasNonPriceContext(value: Token): Boolean {
            if (value.text.none { it.isDigit() }) return false
            if (excluded.any { it !in stickers && encloses(it, value) }) return true
            if (suffixes.any { it.left - value.right in 0..value.height && aligned(it, value) }) return true
            // "S10" is a grade. Without it the diesel row would get the other fuel.
            if (value in fuels && !price.containsMatchIn(value.text)) return false
            // A small raised digit always follows its price. Without it 4,356 would become 4,35.
            val whole = if (value.text.length != 1) null else amounts.firstOrNull { raisedDigit(it, listOf(value)) != null }
            val amount = whole ?: value
            return stickers.any { encloses(it, amount) && ownedOnLine(it, amount) } || underHeading(amount) ||
                amount in purchaseTotals
        }
        val clean = if (excluded.isEmpty() && suffixes.isEmpty()) tokens else tokens.filterNot(::hasNonPriceContext)
        // The isolated "500" in "S 500" is a diesel grade, never an LED price of 5.00.
        val prefixes = clean.filter { specPrefix.matches(normalize(it.text.trim())) }
        if (prefixes.isEmpty()) return clean
        val completed = mutableSetOf<Token>()
        val withGrades = clean.map { token ->
            val digits = token.text.trim()
            if (!specDigits.matches(digits)) return@map token
            val prefix = prefixes.filter { token.left - it.right in 0..token.height && aligned(it, token) }
                .maxByOrNull { it.right } ?: return@map token
            // A complete "DIESEL S" prefix is no longer a damaged heading after joining the digits.
            if (normalize(prefix.text).contains("DIESEL")) {
                completed += prefix
                token.copy(text = "DIESEL S$digits", left = prefix.left, top = minOf(prefix.top, token.top),
                    bottom = maxOf(prefix.bottom, token.bottom))
            } else token.copy(text = "S$digits", left = prefix.left)
        }
        return if (completed.isEmpty()) withGrades else withGrades.filterNot { it in completed }
    }

    private fun raisedDigit(value: Token, candidates: List<Token>): Token? =
        candidates.singleOrNull { digit ->
            val height = value.height.toDouble()
            digit.text.length == 1 && digit.text[0] in '0'..'9' &&
                (digit.left - value.right) in 0..(height * 0.25).toInt() &&
                digit.height / height in 0.3..0.7 &&
                abs(digit.top - value.top) <= height * 0.2 && digit.bottom < value.bottom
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
            val raised = raisedDigit(value, digits) ?: return@mapNotNull value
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
    internal fun boardSlope(tokens: List<Token>): Double {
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

    private val explicitZero = Regex("""(?<![0-9])([1-9])[.,]([0-9]{2}0)(?![0-9])""")

    private fun explicitThousandths(tokens: List<Token>): Set<Long> = buildSet {
        for (token in tokens) {
            if ('0' !in token.text) continue
            for (match in explicitZero.findAll(token.text)) {
                add((match.groupValues[1] + match.groupValues[2]).toLong())
            }
        }
    }

    fun associate(input: List<Token>): Result {
        val prepared = prepareTokens(input)
        if (prepared.any { nonOfferTitle.containsMatchIn(normalize(it.text)) && titlesTheBoard(it, prepared) } ||
            sideDocumentTitle(prepared)
        ) {
            return Result(emptyList(), prepared.any { warnsAboutPayment(normalize(it.text)) },
                unresolved = true, nonOfferDocument = true)
        }
        val previous = mutableSetOf<Token>()
        var withdrawn = false
        for (line in prepared) {
            val text = normalize(line.text)
            val all = withdrawnNotice.containsMatchIn(text)
            if (!all && !previousPrice.containsMatchIn(text)) continue
            val own = noticeAmounts(line, prepared)
            previous += own
            if (all && own.isEmpty()) withdrawn = true
        }
        val result = associate(input, if (previous.isEmpty()) prepared else prepared.filterNot { it in previous })
        val rows = result.rows.map { it.amountMilli }.toSet()
        val old = previous.flatMap { price.findAll(it.text) }
            .mapNotNull { PortablePriceOcr.parseCandidates(it.value).singleOrNull()?.priceMilli }.toSet() - rows
        if (withdrawn) return Result(emptyList(), result.conditional, unresolved = true, withdrawnOffers = true,
            orphans = manualList((rows + result.orphans + old).toList()))
        return if (old.isEmpty()) result else result.copy(unresolved = true, previousAmounts = old,
            orphans = manualList((result.orphans + old).distinct()))
    }

    private fun associate(input: List<Token>, prepared: List<Token>): Result {
        val conditional = input.take(512).any { it.text.length <= 256 && paymentHint.containsMatchIn(normalize(it.text)) } ||
            prepared.any { warnsAboutPayment(normalize(it.text)) }
        val original = recoverRaisedDigits(filterBoardAmounts(prepared))
        val fullAmounts = explicitThousandths(original)
        val strip = FuelBoardColumns.read(original)
        if (strip != null && (strip.rows.isEmpty() || strip.manual.isEmpty())) {
            return Result(strip.rows, conditional, unresolved = strip.rows.isEmpty(),
                orphans = manualList(strip.manual), explicitThousandths = fullAmounts, namesBelow = strip.below)
        }
        val slope = boardSlope(original)
        val recovered = recoverSplitPrices(original)
        // A three-digit fraction must not also become a standalone D,DD price.
        val tokens = original.filterNot { token ->
            recovered.any { joined -> joined.left <= token.left && joined.top <= token.top &&
                joined.right >= token.right && joined.bottom >= token.bottom } &&
                numericFragment.matches(token.text.trim())
        } + recovered + recoverBrandHeadings(original) + recoverGradeHeadings(original)
        fun encloses(a: Token,b: Token) = a.left <= b.left+2 && a.top <= b.top+2 && a.right >= b.right-2 && a.bottom >= b.bottom-2
        val invalidHeadings = tokens.filter { token ->
            val text = normalize(token.text)
            (mixedFamilies(text) || invalidSpecification(repairSpec(text))) && price.findAll(text).take(2).count() <= 1
        }
        // Classify each box once. Prefer a close element over a line containing both name and price.
        val candidates = tokens.filter { isFuelLabel(it.text) }
        // A full gasoline caption already contains its premium qualifier. An OCR
        // child at the same height must not compete with that caption as a second suffix.
        val premiumCaptions = candidates.filter { normalize(it.text) == "GASOLINA PREMIUM" }
        // Small print below a complete caption can contain a distant near-match to a fuel.
        // Ignore only a weak word inside a separate, otherwise unrelated line of text.
        val additiveCaptions = candidates.filter { normalize(it.text) == "GASOLINA ADITIVADA" }
        fun smallPrint(token: Token): Boolean {
            if (additiveCaptions.isEmpty() || token.text.length !in 7..10) return false
            val word = normalize(token.text)
            if (product(word) != null || uncertainProduct(word) == null) return false
            return additiveCaptions.any { caption ->
                token.top > caption.bottom && token.top - caption.bottom <= caption.height * 3 &&
                    token.height <= caption.height && abs(caption.cx - token.cx) <= (caption.right - caption.left) * 1.5
            } && tokens.any { line ->
                ' ' in line.text && encloses(line, token) && line.text.none(Char::isDigit) &&
                    line !in candidates && line !in invalidHeadings
            }
        }
        // A wide parent line such as "ETANOL 432" would also match the next price below.
        // Remove only an exact duplicate of a name and its adjacent three-digit display.
        fun duplicateLedLine(line: Token): Boolean {
            if (' ' !in line.text) return false
            val match = wholeLedLine.matchEntire(normalize(line.text)) ?: return false
            val name = candidates.singleOrNull {
                it != line && encloses(line, it) && normalize(it.text) == match.groupValues[1]
            } ?: return false
            return tokens.any { digits ->
                digits.text == match.groupValues[2] && encloses(line, digits) &&
                    digits.left >= name.right - 2 && abs(name.cy - digits.cy) <= line.height * 0.35
            }
        }
        // The recognizer returns a logo as a line and as an element. When one of them identifies the brand
        // by its icon or fuel name, the damaged reading at the same place is not a second, unknown name.
        fun knownBrand(token: Token) = unreadBrand(normalize(token.text)) && candidates.any { other ->
            premiumMarker(normalize(other.text)) && abs(other.cy - token.cy) <= max(other.height, token.height) * 0.3 &&
                (token.cx.toInt() in other.left..other.right || other.cx.toInt() in token.left..token.right)
        }
        val labelTokens = candidates.filterNot { token ->
            smallPrint(token) || knownBrand(token) || duplicateLedLine(token) ||
            (premiumCaptions.isNotEmpty() && normalize(token.text) == "PREMIUM" &&
                premiumCaptions.any { it.top == token.top && encloses(it, token) }) ||
                invalidHeadings.any { it != token && encloses(it, token) } ||
                price.containsMatchIn(token.text) && candidates.any { child ->
                    child.text.length < token.text.length && encloses(token, child)
                }
        }
        val commonCaptions = tokens.filter { normalize(it.text.trim()) == "COMUM" }
        // A tilted full-width caption can be close enough to the next row to borrow its
        // S10 or S500 child. Bind only grades with a matching, enclosing diesel caption.
        val dieselGradeTops = labelTokens.mapNotNull { grade ->
            if (grade.text.length !in 3..5) return@mapNotNull null
            val spec = normalize(grade.text)
            if (!explicitGrade.matches(spec)) return@mapNotNull null
            val caption = original.singleOrNull { other ->
                encloses(other, grade) && normalize(other.text) == "DIESEL $spec"
            } ?: return@mapNotNull null
            grade to caption.top
        }.toMap()
        val ambiguousGrades = possibleNumericGrades(tokens, labelTokens)
        fun hasOwnPrice(label: Token) = tokens.any {
            price.containsMatchIn(it.text) && it.left >= label.right && abs(it.cy - label.cy) <= label.height * 0.5
        }
        val anchors = labelTokens.map { token ->
            var text=normalize(token.text)
            var box=token
            if (!text.contains("ADITIV") && !text.contains("S10") && !text.contains("S500") && !text.contains("COMUM")) {
                val suffix = (labelTokens + commonCaptions).filter { other ->
                    // A larger gap needs one price centered between the lines. Two separate
                    // gasoline offers can use GASOLINA and ADITIVADA as independent headings.
                    val stackedAdditive = text == "GASOLINA" && other.top - token.bottom > token.height * 0.65 &&
                        normalize(other.text) == "ADITIVADA" && abs(other.cx - token.cx) <= token.height &&
                        other.height in token.height / 2..token.height * 2 && tokens.any { value ->
                            FuelBoardRows.explicitPrice(value) && value.height >= token.height &&
                                abs(value.cy - (token.cy + other.cy) / 2 - slope * (value.cx - token.cx)) <= token.height * 0.55
                        }
                    val gap = if (stackedAdditive) 0.75 else 0.65
                    other!=token && other.top>=token.top+token.height*0.35 && other.top-token.bottom <= token.height*gap &&
                        abs(other.cx-token.cx)<=max(other.right-other.left,token.right-token.left)*0.7 &&
                        !(text.startsWith("GASOLINA") && (dieselGradeTops[other] ?: Int.MIN_VALUE) > token.bottom) &&
                        normalize(other.text).let { n ->
                            n.startsWith("ADITIV") || n == "COMUM" || premiumMarker(n) || explicitGrade.matches(n) ||
                                unreadBrand(n) && !hasOwnPrice(other)
                        }
                }.minByOrNull { it.top }
                if (suffix!=null) { text+=" "+normalize(suffix.text);box=Token(text,minOf(token.left,suffix.left),token.top,maxOf(token.right,suffix.right),suffix.bottom,token.angle) }
            }
            var fuel=product(text)
            val additiveCaption = text.length in 7..10 && text.all { it in 'A'..'Z' } &&
                minOf(levenshtein(text,"ADITIVADO"),levenshtein(text,"ADITIVADA"))<=1
            if ((text.startsWith("ADITIV") || additiveCaption || text == "GRID" || premiumMarker(text)) && !text.contains("GASOLINA") && !text.contains("DIESEL") && !text.contains("ETANOL")) {
                val context=labelTokens.filter { other -> other!=token && other.top <= token.top && (!premiumMarker(text) || token.top-other.bottom <= other.height*0.65) && normalize(other.text).let { it.contains("GASOLINA") || it.contains("DIESEL") || it.contains("ETANOL") || ethanolGrid.containsMatchIn(it) || uncertainProduct(it)!=null } && abs(other.cy-token.cy)<=max(other.height,token.height)*2.5 && abs(other.cx-token.cx)<=max(other.right-other.left,token.right-token.left)*0.7 }.minByOrNull { abs(it.cy-token.cy) }
                context?.let { parent ->
                    var parentText=normalize(parent.text)
                    if (parentText.contains("DIESEL")) {
                        val spec = labelTokens.filter { other ->
                            explicitGrade.matches(normalize(other.text)) &&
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
            if (box in ambiguousGrades) fuel = null
            box to fuel
        }.distinct().let { found ->
            found.filterNot { (token,fuel) -> found.any { (parent,parentFuel) -> parent!=token && parentFuel!=null && parentFuel!=fuel && encloses(parent,token) && parent.text.length>token.text.length } ||
                found.any { (parent,parentFuel) -> fuel==FuelProduct.GASOLINE_REGULAR && parentFuel==FuelProduct.GASOLINE_PREMIUM && normalize(parent.text).replace(" ", "").startsWith("GGRID") && token.height<parent.height*0.5 && token.top>=parent.top && token.top-parent.bottom<=parent.height && abs(token.left-parent.left)<=parent.height*2.5 } }
        }
        // An icon can touch a display that has lost its separator. D alone is not a grade:
        // require a wide box and its own explicit caption underneath the icon, never "D500".
        fun commonDieselDisplay(token: Token): Boolean {
            if (token.text.length != 4 || !dieselIconDigits.matches(token.text) || token.text == "D500" ||
                conditional || token.right - token.left < 3.0 * token.height
            ) return false
            fun sameBand(other: Token) = abs(other.cy - token.cy) <= token.height * 0.8
            if (invalidHeadings.any(::sameBand) || anchors.any { (label, fuel) ->
                    fuel != FuelProduct.DIESEL_S500 && sameBand(label)
                }) return false
            if (tokens.any { other -> other != token && sameBand(other) &&
                    (price.containsMatchIn(other.text) || numericFragment.matches(other.text) ||
                        dieselIconDigits.matches(other.text) || zeroDisplay.matches(other.text))
                }) return false
            return anchors.singleOrNull { (label, fuel) ->
                fuel == FuelProduct.DIESEL_S500 && normalize(label.text) == "DIESEL COMUM" &&
                    token.left in label.left..label.right && label.height <= token.height * 0.5 &&
                    label.top >= token.cy && label.top <= token.bottom && label.right <= token.right - token.height * 1.5
            } != null
        }
        val values = tokens
            .filterNot { it in ambiguousGrades.values }
            .filterNot { token -> tokens.any { child -> child!=token && encloses(token,child) && price.containsMatchIn(child.text) && child.text.length<token.text.length } }
            .map { token ->
                // A row icon read as part of the number ("E4,64"): keep the digits' own box.
                // The name usually sits between the icon and the digits, so the digits' box is
                // estimated from their own height instead of the merged width.
                if (iconPrice.matches(token.text.trim()) || commonDieselDisplay(token)) token.text.trim().drop(1).let { digits ->
                    token.copy(text = digits, left = max(token.left + (token.right - token.left) / (digits.length + 1),
                        token.right - (token.height * 0.5 * digits.length).toInt()))
                } else token
            }
            .flatMap { token ->
                val rawText = token.text.trim().replace(strayMarks, "").replace(splitLastDigit, "$1$2")
                val text = (if (ledDigits.matches(rawText))
                    rawText.replace(spaces, ",") else rawText)
                    .replace(decimalGap, "$1")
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
        var onlyBareDiesel = true
        val explicitCommon = mutableSetOf<Long>()
        val genericDiesel = mutableSetOf<Long>()
        val uncertainMatches = mutableMapOf<FuelProduct, MutableList<Long>>()
        val orphans = linkedSetOf<Long>()
        val brands = mutableSetOf<Long>()
        var unresolved = anchors.any { (_, fuel) -> fuel == null }
        // A separate icon and its own price belong to the next row, even when the name is unreadable.
        val markers = tokens.filter { normalize(it.text.trim()) in rowIcons }
        val damaged = invalidHeadings.filter { normalize(it.text).startsWith("DIESEL") } +
            tokens.filter { it.text.length == 5 && normalize(it.text) == "ALCOO" }
        fun separateRow(label: Token, value: Token): Boolean =
            damaged.any { other ->
                val h = maxOf(other.height, value.height)
                other.top > label.bottom && abs(other.cy - value.cy - slope * (other.cx - value.cx)) < h * 0.55 &&
                    (encloses(other, value) || maxOf(other.left - value.right, value.left - other.right) in 0..6 * h)
            } || markers.any { marker ->
                marker.top > label.bottom && marker.right <= value.left && abs(marker.cy - value.cy) < value.height * 0.5 &&
                    tokens.any { parent -> parent != value && encloses(parent, value) && encloses(parent, marker) }
            }
        // On a tilted board two side-by-side headings can appear to be on one price row.
        // Prefer the heading centered directly over the digits when both headings share the tilt.
        fun nearerHeading(label: Token, value: Token, candidates: List<Pair<Token, FuelProduct?>>): Boolean =
            abs(label.angle) >= FuelBoardFraming.MIN_SKEW_DEGREES &&
                label.right < value.left && label.bottom < value.cy && candidates.any { (other, product) ->
                    product != null && abs(other.angle) >= FuelBoardFraming.MIN_SKEW_DEGREES &&
                        other.left > label.right && abs(other.cx - value.cx) <= value.height * 0.25 &&
                        other.cy <= value.top && value.top - other.bottom in -other.height..other.height &&
                        !price.containsMatchIn(other.text) && abs(other.angle - label.angle) <= 5 &&
                        abs(other.cy - label.cy - slope * (other.cx - label.cx)) <= max(label.height, other.height) * 0.65
                }
        // Broken price strips can fall through to the row reader. A caption under the
        // previous display cannot claim the amount above another column's caption.
        fun neighboringColumn(label: Token, value: Token): Boolean =
            label.right < value.left && label.top >= value.bottom - label.height * 0.25 &&
                anchors.any { (other, product) ->
                    product != null && other.left > label.right && !price.containsMatchIn(other.text) &&
                        abs(other.cx - value.cx) <= value.height * 0.5 &&
                        other.top - value.bottom in -other.height / 3..other.height &&
                        abs(other.cy - label.cy) < max(other.height, label.height) * 0.6
                }
        val leading = leadingPrices(tokens, anchors, values, slope)
        fun rank(value: Token, candidates: List<Pair<Token, FuelProduct?>>) = candidates.mapNotNull { (label, fuel) ->
                val h = max(label.height, value.height).toDouble()
                val inline = label == value
                val rowOffset = abs(value.cy - label.cy - slope * (value.cx - label.cx)) / h
                // A name above large digits may end past their left edge; only a tight match is a row then.
                val sameRow = rowOffset <= (if (value.left >= label.right) 0.75 else 0.45) &&
                    value.left >= label.right - minOf(label.height, value.height)
                val centered = value.top >= label.cy && abs(value.cx - label.cx) <= h * 0.25
                val below = !price.containsMatchIn(label.text) && (value.top >= label.bottom - h * 0.2 || centered) &&
                    (value.top - label.bottom) / h <= 2.0 &&
                    abs(label.cx - value.cx) <= max(label.right - label.left, value.right - value.left) * 0.7 &&
                    anchors.none { (other, _) ->
                        other != label && other.top > label.bottom && other.top < value.cy &&
                            abs(other.cx - label.cx) < max(other.right - other.left, label.right - label.left)
                    }
                val score = when {
                    inline -> 0.0
                    leading[value] == label -> rowOffset
                    sameRow && !nearerHeading(label, value, candidates) && !neighboringColumn(label, value) ->
                        rowOffset + (value.left - label.right).coerceAtLeast(0) / (h * 20)
                    below && !separateRow(label, value) -> 1.0 + (value.top-label.bottom).coerceAtLeast(0) / h + abs(label.cx-value.cx)/(h*10)
                    else -> null
                }
                score?.let { Triple(fuel,it,label) }
            }.sortedBy { it.second }
        // A fuel showing 0,00 has no price today: its name must not take the next row's number.
        val zeros = tokens.filter { zeroDisplay.matches(it.text.trim()) }
        val soldOut = zeros.mapNotNull { zero -> rank(zero, anchors).firstOrNull()?.third }.toSet()
        // Three zeros without a separator are weak evidence. Only use them for the
        // separate explicit S500 heading, never to suppress a neighboring price.
        val commonUnavailable = soldOut.any { commonSpec.containsMatchIn(normalize(it.text)) } ||
            tokens.any { token ->
                emptyLed.matches(normalize(token.text.trim())) &&
                    rank(token, anchors).firstOrNull()?.third?.let { commonSpec.containsMatchIn(normalize(it.text)) } == true
            }
        val priced = anchors.filterNot { (label, _) -> label in soldOut }
        val ethanol = if (anchors.isEmpty() && invalidHeadings.isEmpty() &&
            values.all { plausible(it.second) }
        ) FuelBoardLabels.ethanolPrice(tokens, values + zeros.map { it to 0L }) else null
        for ((value, amount) in values) {
            if (amount == ethanol) {
                matches += Row(FuelProduct.ETHANOL, amount)
                continue
            }
            // A damaged diesel grade fused to digits cannot be used as an adjacent gasoline price.
            val bareOnRight = leading[value]?.let { normalize(it.text.trim()) == "DIESEL" } == true
            val ranked = if (bareOnRight || damagedDieselLine.matches(normalize(value.text.trim()))) {
                emptyList()
            } else rank(value, priced)
            val best = ranked.firstOrNull()
            if (best == null) {
                // Without a nearby label there is no reason to interpret a three-digit code as money.
                if (fractionFragment.matches(value.text.trim())) continue
                // Priced value with no recognizable label nearby (the name
                // itself was misread beyond recovery): keep it for manual
                // fuel choice instead of silently dropping it.
                unresolved = true
                orphans += amount
                continue
            }
            if (ranked.any { it.first == null && it.second - best.second < 0.35 && unreadBrand(normalize(it.third.text)) }) brands += amount
            // Ambiguous geometry never auto-assigns — but the value is
            // kept for manual choice instead of being dropped.
            if (ranked.drop(1).any { it.first != best.first && abs(it.second-best.second)<0.35 }) {
                unresolved = true
                orphans += amount
                continue
            }
            val fuel=best.first
            if(fuel==null){
                unresolved=true
                val uncertain = if (best.third in ambiguousGrades) FuelProduct.DIESEL_S500
                    else uncertainProduct(normalize(best.third.text))
                uncertain?.let { possible ->
                    uncertainMatches.getOrPut(possible) { mutableListOf() } += amount
                }
                orphans += amount
                continue
            }
            if (fuel == FuelProduct.DIESEL_S500) {
                val name = normalize(best.third.text.trim())
                if (name == "DIESEL") genericDiesel += amount
                else {
                    onlyBareDiesel = false
                    if (name == "DIESEL COMUM" || name == "DIESEL S500") explicitCommon += amount
                }
            }
            matches += Row(fuel,amount)
        }
        // A low-confidence priced label may veto another view, never create a row.
        val conflicts = uncertainMatches.keys.toMutableSet()
        val competing = mutableMapOf<FuelProduct, Set<Long>>()
        val ethanolAmount = matches.singleOrNull { it.product == FuelProduct.ETHANOL }?.amountMilli
        if (ethanolAmount != null && FuelProduct.ETHANOL !in uncertainMatches) {
            possibleEthanolRival(original, values, orphans, ethanolAmount)?.let { rival ->
                uncertainMatches[FuelProduct.ETHANOL] = mutableListOf(rival)
                competing[FuelProduct.ETHANOL] = setOf(ethanolAmount, rival)
            }
        }
        val rows = matches.groupBy { it.product }.mapNotNull { (fuel, found) ->
            found.map { it.amountMilli }.toSet().let { if (it.size > 1) competing[fuel] = it }
            val possible=uncertainMatches[fuel].orEmpty()
            val amounts=(found.map{it.amountMilli}+possible).distinct()
            if(amounts.size==1 && possible.isEmpty()) Row(fuel,amounts.single()) else {
                unresolved=true
                conflicts += fuel
                orphans.addAll(amounts)
                null
            }
        }
        val bare = onlyBareDiesel && commonCaptions.isEmpty() && rows.any { it.product == FuelProduct.DIESEL_S500 }
        // Resolve every conflict before bounding the review list. Detection order can vary by view.
        val manual = if (orphans.size <= MAX_ORPHANS) orphans.toList() else {
            val disputed = competing.values.flatten().toSet()
            manualList(values.sortedWith(compareBy({ it.second !in disputed }, { it.first.top }, { it.first.left }, { it.second }))
                .map { it.second }.filter { it in orphans }.distinct())
        }
        val result = Result(rows, conditional, unresolved, manual, conflicts, competing,
            bareDieselOnly = bare, separateSoldOutS500 = bare && commonUnavailable, explicitThousandths = fullAmounts,
            unreadBrands = brands,
            explicitCommonPrice = explicitCommon.singleOrNull()?.takeIf {
                soldOut.isEmpty() && genericDiesel.size == 1 && it !in genericDiesel && FuelProduct.DIESEL_S500 !in uncertainMatches
            })
        return if (strip == null) result else completeStrip(result, strip)
    }

    private val joinedGrade = Regex("""DIESELS[ -]?(?:10|500)""")

    /** Prices and captions can alternate sides. Require two independent rows before changing direction. */
    private fun leadingPrices(
        tokens: List<Token>,
        anchors: List<Pair<Token, FuelProduct?>>,
        values: List<Pair<Token, Long>>,
        slope: Double,
    ): Map<Token, Token> {
        if (values.size !in 2..24 || anchors.size !in 2..48) return emptyMap()
        fun aligned(a: Token, b: Token): Boolean =
            abs(b.cy - a.cy - slope * (b.cx - a.cx)) <= max(a.height, b.height) * 0.55
        val names = anchors.filter { (t, fuel) ->
            fuel != null && !price.containsMatchIn(t.text) && normalize(t.text.trim()).let {
                sideCaption.containsMatchIn(it) || joinedGrade.matches(it)
            }
        }
        if (names.size < 2 || names.maxOf { it.first.left } < values.minOf { it.first.right }) return emptyMap()
        val rows = values.mapNotNull { (value, amount) ->
            if (!plausible(amount) || !FuelBoardRows.explicitPrice(value)) return@mapNotNull null
            if (values.any { (other, _) -> other != value && aligned(value, other) }) return@mapNotNull null
            val nearby = names.filter { (label, _) -> aligned(label, value) }
            if (nearby.isEmpty() || nearby.map { it.second }.distinct().size != 1) return@mapNotNull null
            val name = nearby.maxBy { it.first.text.length }.first
            if (name.right <= value.left) return@mapNotNull value to name
            val h = max(value.height, name.height)
            if (name.left - value.right !in 0..6 * h ||
                tokens.any { token ->
                    token.cx < name.left && aligned(value, token) && normalize(token.text).let {
                        nonPriceHeading.containsMatchIn(it) || notice.containsMatchIn(it)
                    }
                }
            ) return@mapNotNull null
            value to name
        }
        return rows.filter { (value, name) ->
            name.left >= value.right && rows.any { (other, _) ->
                abs(other.cy - value.cy - slope * (other.cx - value.cx)) > max(other.height, value.height)
            }
        }.toMap()
    }

    /** Keep the vertical reading, and fill only gaps supported by an independent column heading. */
    private fun completeStrip(result: Result, strip: FuelBoardColumns.Strip): Result {
        val added = strip.rows.filter { match ->
            match.product !in result.conflictingProducts && result.rows.none {
                it.product == match.product || it.amountMilli == match.amountMilli
            } && match.amountMilli !in strip.manual
        }
        val rows = result.rows + added
        val orphans = (result.orphans + strip.manual).distinct().filter { amount -> rows.none { it.amountMilli == amount } }
        return result.copy(rows = rows, unresolved = true, orphans = manualList(orphans),
            onlyPartialColumns = result.rows.isEmpty() && added.isNotEmpty(),
            namesBelow = strip.below && added.isNotEmpty())
    }

    /** A tiny 510 can be S10. Withhold the bare diesel classification without inventing a grade. */
    private fun possibleNumericGrades(tokens: List<Token>, labels: List<Token>): Map<Token, Token> {
        val digits = tokens.filter { it.text.trim() == "510" }
        if (digits.isEmpty()) return emptyMap()
        val prices = tokens.filter { price.matches(it.text.trim().removePrefix("R$").trim()) }
        return labels.mapNotNull { label ->
            if (normalize(label.text.trim()) != "DIESEL") return@mapNotNull null
            val h = label.height.toDouble()
            val suffix = digits.singleOrNull {
                it.top - label.bottom in 0..label.height && abs(it.cx - label.cx) <= h * 0.6 &&
                    it.left >= label.left && it.right <= label.right && it.height.toDouble() in h * 0.5..h * 1.3
            } ?: return@mapNotNull null
            if (prices.none {
                    it.height >= h * 2.5 && it.left - label.right in 0..label.height * 5 &&
                        it.top < label.cy && it.bottom > suffix.cy
                }) return@mapNotNull null
            label to suffix
        }.toMap()
    }

    /**
     * Two stacked captions can survive as ETANOL / COMUM and an isolated ADITIVADO below it.
     * An unassigned, adjacent price in that layout is grounds to withhold the first suggestion.
     * It is never enough evidence to assign the second price to any fuel.
     */
    private fun possibleEthanolRival(
        tokens: List<Token>,
        values: List<Pair<Token, Long>>,
        orphans: Set<Long>,
        amount: Long,
    ): Long? {
        if (orphans.isEmpty() || !plausible(amount)) return null
        val first = values.singleOrNull { it.second == amount }?.first ?: return null
        val h = first.height.toDouble()
        fun caption(text: String, price: Token) = tokens.singleOrNull {
            it.right <= price.left && price.left - it.right <= h * 1.5 &&
                abs(it.cy - price.cy) <= h * 0.45 && normalize(it.text.trim()) == text
        }
        val ethanol = caption("ETANOL", first) ?: return null
        val common = caption("COMUM", first) ?: return null
        if (ethanol.cy >= first.cy || common.cy <= first.cy || abs(ethanol.cx - common.cx) > h * 0.5) return null
        val (next, rival) = values.singleOrNull { (other, _) ->
            other.cy - first.cy in h * 0.9..h * 1.75 && abs(other.cx - first.cx) <= h * 0.4 &&
                other.height.toDouble() in h * 0.7..h * 1.3
        } ?: return null
        if (rival == amount || rival !in orphans || !plausible(rival)) return null
        val grade = caption("ADITIVADO", next) ?: return null
        if (abs(grade.cx - common.cx) > h * 0.5) return null
        if (tokens.any { it != grade && it.left < next.left && abs(it.cy - next.cy) < h * 0.65 &&
                it.text.any(Char::isLetter) }) return null
        return rival
    }

    /** The small "ETANOL ADITIVADO" printed under the E icon, left of the brand, when the icon itself was not read. */
    private fun captionsRow(caption: Token, brand: Token): Boolean = normalize(caption.text).startsWith("ETANOL") &&
        !price.containsMatchIn(caption.text) && caption.right <= brand.left && brand.left - caption.right <= brand.height * 3 &&
        caption.height < brand.height * 0.7 && caption.cy in brand.cy..(brand.bottom + brand.height * 0.5)

    /** Recover separate grade elements only when the qualifying heading is unique. */
    private fun recoverGradeHeadings(tokens: List<Token>): List<Token> = tokens.mapNotNull { suffix ->
        val qualifier = normalize(suffix.text.trim())
        val diesel = specification.matches(qualifier)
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
            // A bold DIESEL and its explicit grade may have overlapping OCR boxes.
            // Only accept a small overlap of similar-sized text on the same baseline.
            val overlap = heading.right - suffix.left
            val touchingGrade = diesel && explicitGrade.matches(qualifier) && overlap > 2 &&
                overlap <= minOf(heading.right - heading.left, suffix.right - suffix.left) * 0.25 &&
                minOf(heading.height, suffix.height) >= max(heading.height, suffix.height) * 0.8 &&
                abs(suffix.cy - heading.cy) <= minOf(heading.height, suffix.height) * 0.2
            matches && text.length <= 32 && !price.containsMatchIn(text) && (
                touchingGrade ||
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
        val integers = tokens.filter { integerFragment.matches(it.text.trim()) }
        if (integers.isEmpty()) return emptyList()
        val labels = tokens.filter { !price.containsMatchIn(it.text) && isFuelLabel(it.text) }
        if (labels.isEmpty()) return emptyList()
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
    internal fun normalize(text: String): String {
        val upper = text.uppercase()
        if (upper.all { it.code < 128 }) return upper
        return buildString {
            for (char in upper) if (char !in COMBINING_MARKS) append(ACCENTED.firstOrNull { char in it }?.first() ?: char)
        }
    }
    /** The brand alone or beside the board's G icon; "D PODIUM" and "DIESEL PODIUM" are not gasoline. */
    private val incompleteBrand = Regex("""\bPODI(?!UM\b)[A-Z0-9]*\b""")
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
        // Kotlin/JVM and Android disagree about the Unicode separators matched by \s.
        // Normalize the label before both word and diesel-spec parsing.
        val spaced = if (text.all { it.code < 128 }) text else text.replace(unicodeSpace, " ")
        // Normalize a grade before geometry joins a separate additive caption to its lower edge.
        if (spaced.length in 3..5) {
            val grade = normalize(spaced)
            if (standaloneSpec.matches(grade)) return repairSpec(grade)
        }
        val repaired = FuelBoardLabels.restore(spaced)
        val label = spacedGrade.replace(repaired) { match ->
            "S" + match.groupValues[1].filterNot(Char::isWhitespace)
        }
        val parts = label.split(' ')
        if (parts.size == 2 && pairedAdditive(normalize(parts[0]), normalize(parts[1]))) {
            return "GASOLINA ADITIVADA"
        }
        val words = parts.map { word -> repairWord(word) ?: word }
        if (words.size == 3 && normalize(words.first()) in brandHeaders && normalize(words.last()) == "COMUM") {
            val name = normalize(words[1])
            if (name.length in 6..8 && name.startsWith("GA") && name.endsWith("NA") &&
                name.all { it in 'A'..'Z' } && levenshtein(name, "GASOLINA") <= 3
            ) return "GASOLINA COMUM"
        }
        return words.joinToString(" ")
    }

    private val unicodeSpace = Regex("""[\p{Zs}\u200B]""")
    // The final digit must not be the start of the amount or part of an unsupported longer grade.
    private val spacedGrade = Regex("""(?i)\bS\s*-?\s*([1IL]\s+[0O]|5\s*[0O]\s*[0O])\b(?![.,]\d|\s+\d\b(?![.,]))""")

    /** Treat a leading 6 as G only when both complete words support the same caption. */
    private fun pairedAdditive(name: String, grade: String): Boolean {
        if (name.length != 8 || grade.length != 9 || name.first() !in "6G" ||
            !name.endsWith("NA") || name.drop(1).any { it !in 'A'..'Z' } ||
            !grade.startsWith("AD") || !grade.endsWith('A') || grade.any { it !in 'A'..'Z' } ||
            "ITV".any { it !in grade }
        ) return false
        return levenshtein(name.drop(1), "ASOLINA") <= 1 && levenshtein(grade, "ADITIVADA") <= 4
    }

    private val brandHeaders = setOf("SHELL", "BR", "IPIRANGA", "PETROBRAS")

    private fun repairWord(word: String): String? {
        val raw = normalize(word)
        val core = raw.trim { !it.isLetterOrDigit() }
        // A trailing S belongs to a specification whose digits may be in a separate box.
        if (core == "DIESELS") return null
        if (core.length !in 4..11 || core in BOARD_WORDS || core.count { it.isLetter() } < core.length - 1) return null
        if (gridLogo.matches(core)) return if (core.startsWith("GG")) "GGRID" else "GRID"
        // Losing one of the two thin LI strokes is common in compressed uppercase lettering.
        if (core.length == 7 && core.startsWith('G') && core[1] in "AEOC" && core.all { it in 'A'..'Z' } &&
            "SOIN" in core && levenshtein(core, "GASOLINA") <= 3
        ) return "GASOLINA"
        if (core.startsWith("PODI")) {
            return "PODIUM".takeIf { core.startsWith("PODIU") && core.length in 6..8 }
        }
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

    private fun labelLike(text: String): Boolean = text.any(Char::isLetter) &&
        (text.contains("DIESEL") || text.startsWith("ADITIV") || premiumMarker(text) || unreadBrand(text) ||
            numericSpec.containsMatchIn(text) || product(text) != null || uncertainProduct(text, alreadyUnknown = true) != null)

    /** One step beyond assignment tolerance may withhold a conflict, never assign a fuel. */
    private fun uncertainProduct(text: String, alreadyUnknown: Boolean = false): FuelProduct? {
        val name=text.removeSuffix(" ADITIVADO")
        if (name.length !in 4..10 || name.any { it !in 'A'..'Z' } || !alreadyUnknown && product(text) != null) return null
        val threshold=if(name.length<=6) 1 else 2
        val ranked=FUZZY_FUELS.map { (word,fuel) -> levenshtein(name,word) to fuel }
        val best=ranked.minOf { it.first }
        if(best!=threshold+1) return null
        return ranked.filter { it.first==best }.map { it.second }.distinct().singleOrNull()
    }

    /** A damaged Podium logo is still the name of its own row, with a fuel that nobody can tell. */
    private fun unreadBrand(text: String): Boolean = text.length <= 24 && incompleteBrand.containsMatchIn(text)

    private fun premiumMarker(text: String): Boolean =
        premiumWord.containsMatchIn(text)

    /**
     * "S1O", "SIO", "S5OO": the letter/digit look-alikes O/0 and I/1 inside a diesel
     * specification are name recovery, like the single-word fuel-name recovery below.
     * Any other specification (S50, S5, S100) stays unknown and manual.
     */
    private fun repairSpec(text: String): String =
        if (!text.contains("DIESEL") && !standaloneSpec.matches(text)) text
        else text.replace(misreadS500, "S$1500").replace(misreadS10, "S$110")
    private val standaloneSpec = Regex("^S[ -]?(?:[1IL][0O]|5[0O][0O])$")

    private fun product(raw: String): FuelProduct? = productOf(repairSpec(raw))

    private val dieselMarker = Regex("""\bS\s*[- ]?\s*(10|500)\b""")

    private val specification = Regex("""(?:\b|DIESEL)S\s*[- ]?\s*([0-9ILO][A-Z0-9]*)\b""")

    private val unfinishedGrade = Regex("""\bDIESEL\s*S\s*-?\s*(?:ADITIVADO)?$""")

    private fun invalidSpecification(text: String): Boolean {
        if (unfinishedGrade.containsMatchIn(text)) return true
        if (!text.contains("DIESEL") && !dieselMarker.containsMatchIn(text)) return false
        val grades = specification.findAll(text).map { it.groupValues[1] }.toSet()
        return grades.size > 1 || grades.any { it != "10" && it != "500" }
    }

    private val gasFuel = Regex("""\b(GNV|GAS NATURAL)\b""")

    private fun mixedFamilies(text: String): Boolean {
        val gasoline = text.contains("GASOLINA")
        val ethanol = text.contains("ETANOL") || text.contains("ALCOOL")
        val diesel = text.contains("DIESEL") || dieselMarker.containsMatchIn(text)
        return gasoline && ethanol || (gasoline || ethanol) && diesel ||
            (gasoline || ethanol || diesel) && gasFuel.containsMatchIn(text)
    }

    private fun productOf(text: String): FuelProduct? = when {
        mixedFamilies(text) || invalidSpecification(text) || incompleteBrand.containsMatchIn(text) -> null
        text.contains("DIESEL") || dieselMarker.containsMatchIn(text) -> when {
            commonSpec.containsMatchIn(text) -> FuelProduct.DIESEL_S500
            lowSulfurSpec.containsMatchIn(text) -> FuelProduct.DIESEL_S10
            // A commercial premium name alone cannot establish the diesel specification.
            premiumMarker(text) -> null
            // Bare "Diesel" follows the existing common-S500 review contract.
            else -> FuelProduct.DIESEL_S500
        }
        text.contains("ETANOL") || text.contains("ALCOOL") || ethanolGrid.containsMatchIn(text) -> FuelProduct.ETHANOL
        // Podium is one gasoline; the other premium brands need the word "gasolina" beside them.
        premiumMarker(text) -> if (text.contains("GASOLINA") || podiumRow.matches(text)) FuelProduct.GASOLINE_PREMIUM_GRADE else null
        text.contains("V-POWER") || gridWord.containsMatchIn(text) ||
            gasolineGrid.containsMatchIn(text) -> FuelProduct.GASOLINE_PREMIUM
        // The caption agrees with its fuel: "aditivado" is etanol or diesel, never gasolina on its own.
        text.contains("ADITIVADO") && !text.contains("GASOLINA") -> null
        text.contains("ADITIV") -> FuelProduct.GASOLINE_PREMIUM
        text.contains("GASOLINA") -> FuelProduct.GASOLINE_REGULAR
        gasFuel.containsMatchIn(text) -> FuelProduct.CNG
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
