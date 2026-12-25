package com.anpfuel.app.ui.master

import com.anpfuel.app.R
import com.anpfuel.application.usecase.network.ObserveNetworkConnectivityUseCase
import com.anpfuel.application.usecase.ranking.GetPriceRankingUseCase
import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.domain.exploration.InterpretationState
import com.anpfuel.domain.exploration.MasterQuestions
import com.anpfuel.domain.premium.PremiumValidationException
import com.anpfuel.domain.repository.MunicipalityCatalogRepository
import com.anpfuel.domain.repository.RankingPage
import com.anpfuel.domain.repository.RankingStation
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.MunicipalityCatalogEntry
import com.anpfuel.domain.valueobject.SurveyWeek
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import java.io.File
import java.time.Instant
import javax.xml.parsers.DocumentBuilderFactory
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** The price questions repeat what they understood in the words of the driver, never in the codes of the query. */
@OptIn(ExperimentalCoroutinesApi::class)
class PriceQuestionTextTest {

    private val dispatcher = StandardTestDispatcher()
    private val ranking = mockk<GetPriceRankingUseCase>()
    private val connectivity = mockk<ObserveNetworkConnectivityUseCase>()
    private val vehicles = mockk<ListVehiclesUseCase>()
    private val catalog = mockk<MunicipalityCatalogRepository>()
    private lateinit var viewModel: MasterExploreViewModel

    /** {language folder: {name of the text: text}} */
    private val languages: Map<String, Map<String, String>> = File("src/main/res").listFiles { folder -> File(folder, "strings.xml").isFile }!!
        .associate { folder -> folder.name to folder.listFiles { file -> file.extension == "xml" }!!.fold(emptyMap()) { all, file -> all + strings(file) } }

    private val code = Regex("[A-Z0-9]+_[A-Z0-9_]+|\\b(STANDARD|COUNTRY|STATE|MUNICIPALITY|ANY|ASC|DESC|ASSAY|TYPE2|pmqc|enforcement|sanctions|missing|ocm-\\S+)\\b|^(L|M3|\\d+)$")

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
        every { connectivity.invoke() } returns flowOf(true)
        coEvery { ranking.invoke(any(), any()) } returns page()
        coEvery { vehicles.invoke() } returns emptyList()
        coEvery { catalog.findCatalogEntry(any(), any()) } returns null
        viewModel = MasterExploreViewModel(ranking, connectivity, vehicles, catalog)
    }

    @AfterEach
    fun tearDown() {
        Dispatchers.resetMain()
    }

    @Test
    fun `ranking of stations`() {
        understood("Qual o maior preço observado da gasolina comum no Brasil?", "Gasolina comum", "Brasil", "Preço observado no posto · Maior preço")
        understood("Qual o menor preço observado do diesel s10 em São Paulo?", "Diesel S10", "São Paulo", "Preço observado no posto · Menor preço")
        understood("Qual o menor preço observado da gasolina podium no Brasil?", "Gasolina Podium", "Brasil", "Preço observado no posto · Menor preço")
    }

    @Test
    fun `average by state and by city`() {
        understood("Qual a maior média de preço do etanol por estado?", "Etanol", "Brasil", "Média por estado · Maior preço")
        understood("Qual a menor média de preço do GNV por município?", "GNV", "Brasil", "Média por município · Menor preço")
    }

    @Test
    fun `a city has the name of the catalog and its state, or the typed one when the catalog cannot tell`() {
        coEvery { catalog.findCatalogEntry(BrazilianState.MATO_GROSSO, "cuiaba") } returns
            MunicipalityCatalogEntry(BrazilianState.MATO_GROSSO, "CUIABÁ", "5103403")
        for (state in listOf(BrazilianState.PIAUI, BrazilianState.GOIAS)) {
            coEvery { catalog.findCatalogEntry(state, "bom jesus") } returns MunicipalityCatalogEntry(state, "BOM JESUS")
        }
        understood("Qual o menor preço observado da gasolina em Cuiabá?", "Gasolina comum", "CUIABÁ · MT", "Preço observado no posto · Menor preço")
        understood("Qual o menor preço observado da gasolina em Bom Jesus?", "Gasolina comum", "BOM JESUS", "Preço observado no posto · Menor preço")
    }

    @Test
    fun `only a payment that is not the standard one is worth a line`() {
        understood("Qual o menor preço observado da gasolina à vista?", "Gasolina comum", "Brasil", "Preço observado no posto · Menor preço", "Pagamento em dinheiro")
    }

    @Test
    fun `inspections, quality and infractions`() {
        val note = "Registro da fonte; não comprova infração, culpa ou segurança"
        understood("Quais ações de fiscalização da ANP no Distrito Federal?", "Ações de fiscalização da ANP", "Distrito Federal", note)
        understood("Quais análises de qualidade do combustível em São Paulo?", "Análises de qualidade do combustível", "São Paulo", note)
        understood("Quais infrações informadas pela fonte no Rio de Janeiro?", "Infrações informadas pela fonte", "Rio de Janeiro", note)
    }

    @Test
    fun `charging places, price and cost`() {
        understood("Onde posso carregar com CCS2 em São Paulo?", "Recarga", "CCS 2", "São Paulo")
        understood("Onde tem recarga rápida com tipo 2?", "Recarga", "Type 2 · Corrente contínua (CC)", "Brasil")
        understood("Qual o preço de recarga por kWh em São Paulo?", "Preço da recarga", "São Paulo", "Maior preço")
        understood("Quanto custa carregar 30 kWh com estacionamento?", "Custo total da recarga", "Energia · Estacionamento", "Brasil")
    }

    @Test
    fun `choices say what makes them different`() {
        offered("Qual o menor preço?", "Gasolina comum", "Etanol", "Diesel S10")
        offered("Qual o preço da gasolina?", "Preço observado no posto", "Média por estado")
        offered("Quais registros da ANP?", "Ações de fiscalização da ANP", "Análises de qualidade do combustível", "Infrações informadas pela fonte")
        offered("Onde posso carregar meu carro?", "CCS 2", "Type 2", "CHAdeMO", "NACS")
        offered("Onde é mais barato carregar?", "Preço da recarga", "Corrente contínua (CC)")
        offered("Quanto custa carregar no total?", "Energia", "Tempo de recarga", "Estacionamento")
    }

    @Test
    fun `a question without an answer says so in words`() {
        coEvery { ranking.invoke(match { it.geography.municipality == "lugar nenhum" }, any()) } throws PremiumValidationException("unknown-municipality")
        val unsupported = "Esta consulta não está disponível. Escolha uma sugestão."
        refused("Qual a previsão do tempo?", unsupported)
        refused("Qual o preço do querosene?", unsupported)
        refused("Qual o menor preço observado da gasolina no pix?", unsupported)
        refused("Qual o menor preço observado da gasolina em lugar nenhum?", "Nenhuma cidade com esse nome.")
        // No survey has a price by payment, so there is nothing to search and the phone is not offline.
        refused("Qual o menor preço observado da gasolina à vista?", unsupported)
        coVerify(exactly = 0) { ranking.invoke(match { it.condition.kind != "STANDARD" }, any()) }
        assertFalse(viewModel.uiState.value.isOffline)
    }

    @Test
    fun `an answer that did not come says so in words`() = runTest(dispatcher) {
        val question = "Qual o maior preço observado da gasolina comum no Brasil?"
        coEvery { ranking.invoke(any(), any()) } returns page(next = "more")
        ask(question)
        coEvery { ranking.invoke(any(), any()) } throws IllegalStateException("status 503")
        viewModel.loadMore()
        advanceUntilIdle()
        said(viewModel.uiState.value.error, "Falha ao consultar o preço.", question)
        ask(question)
        said(viewModel.uiState.value.error, "Falha ao consultar o preço.", question)
        assertNull(viewModel.uiState.value.refusal)
        assertFalse(viewModel.uiState.value.empty)
    }

    @Test
    fun `the suggestions speak the language of the app and always have an answer`() {
        assertEquals(
            listOf(
                "Maior preço observado da gasolina comum", "Maior média do etanol por estado", "Menor preço observado do diesel S10",
                "Ações de fiscalização da ANP", "Análises de qualidade do combustível", "Infrações informadas pela fonte",
            ),
            FROZEN_SUGGESTIONS.map { (label, _) -> listOf(QuestionText.Label(label)).read("values-pt-rBR") },
        )
        for ((label, question) in FROZEN_SUGGESTIONS) {
            val words = languages.keys.map { listOf(QuestionText.Label(label)).read(it) }
            assertTrue(words.none { it.isBlank() } && words.toSet().size == languages.size, "$words")
            assertEquals(InterpretationState.RESOLVED, MasterQuestions.interpret(question, Instant.now()).state, question)
        }
    }

    @Test
    fun `the card has the days of the survey only when the answer names them`() = runTest(dispatcher) {
        val question = "Qual o maior preço observado da gasolina comum no Brasil?"
        coEvery { ranking.invoke(any(), any()) } returns page("2026-12-13", "2026-12-19", next = "more")
        ask(question)
        val week = SurveyWeek.fromIsoDates("2026-12-13", "2026-12-19")
        assertEquals(week, viewModel.uiState.value.interpretation!!.survey)
        viewModel.loadMore()
        advanceUntilIdle()
        assertEquals(week, viewModel.uiState.value.interpretation!!.survey)

        for (answer in listOf(page(), page("2026-12-13"), page("2026-12-19", "2026-12-13"))) {
            coEvery { ranking.invoke(any(), any()) } returns answer
            ask(question)
            assertNull(viewModel.uiState.value.interpretation!!.survey)
            assertEquals(1, viewModel.uiState.value.rows.size)
            assertNull(viewModel.uiState.value.error)
        }
    }

    private fun page(start: String? = null, end: String? = null, next: String? = null) = RankingPage(
        listOf(RankingStation("a", 5_490, "2026-12-15", "SP", "3550308", "Posto Alfa")), emptyList(), next,
        "00000000-0000-4000-8000-000000000000", "2026-12-24T00:00:00Z", start, end,
    )

    private fun understood(question: String, vararg card: String) = runTest(dispatcher) {
        ask(question)
        val view = viewModel.uiState.value.interpretation!!
        val texts = listOf(listOf(view.title)) + view.lines + listOfNotNull(view.note?.let { listOf(QuestionText.Label(it)) })
        assertEquals(card.toList(), texts.map { it.read("values-pt-rBR") }, question)
        readable(texts, question)
    }

    private fun offered(question: String, vararg choices: String) = runTest(dispatcher) {
        ask(question)
        val labels = viewModel.uiState.value.alternatives.map { it.label }
        assertEquals(choices.toList(), labels.map { it.read("values-pt-rBR") }, question)
        readable(labels, question)
    }

    private fun refused(question: String, answer: String) = runTest(dispatcher) {
        ask(question)
        said(viewModel.uiState.value.refusal, answer, question)
        assertNull(viewModel.uiState.value.error, question)
        assertFalse(viewModel.uiState.value.empty, question)
    }

    private fun said(text: Int?, words: String, question: String) {
        val line = listOf(QuestionText.Label(text!!))
        assertEquals(words, line.read("values-pt-rBR"), question)
        readable(listOf(line), question)
    }

    private fun TestScope.ask(question: String) {
        viewModel.onQuestionChanged(question)
        viewModel.ask()
        advanceUntilIdle()
    }

    private fun readable(texts: List<List<QuestionText>>, question: String) {
        assertEquals(8, languages.size)
        for (language in languages.keys) for (line in texts.map { it.read(language) }) {
            assertTrue(line.isNotBlank() && !code.containsMatchIn(line), "$language, $question: $line")
        }
    }

    private fun List<QuestionText>.read(language: String): String = joinToString(" · ") {
        when (it) {
            is QuestionText.Label -> languages.getValue(language)[R.string::class.java.fields.single { field -> field.getInt(null) == it.id }.name].orEmpty()
            is QuestionText.Name -> it.value
        }
    }

    private fun strings(file: File): Map<String, String> {
        val nodes = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(file).getElementsByTagName("string")
        return (0 until nodes.length).associate { nodes.item(it).attributes.getNamedItem("name").nodeValue to nodes.item(it).textContent }
    }
}
