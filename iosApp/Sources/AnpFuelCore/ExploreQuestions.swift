import Foundation

// MARK: - B-BR-MEX-08–18. Only typed filters leave the device.

public enum ExploreMetric: String, CaseIterable, Hashable, Sendable {
    case station = "STATION", state = "STATE", municipality = "MUNICIPALITY"
    var kind: String { self == .station ? "OBSERVATION_PRICE" : "AREA_MEAN" }
}

public struct ExploreRankDraft: Equatable, Sendable {
    public var fuel: FuelProduct?
    public var metric: ExploreMetric?
    public var ascending: Bool?
    public var state: BrazilianState?
    public var city: Municipality?
    public var fuelChoices: [FuelProduct] = FuelProduct.allCases
    public var cityChoices: [Municipality] = []

    public init(fuel: FuelProduct? = nil, metric: ExploreMetric? = nil, ascending: Bool? = nil) {
        self.fuel = fuel
        self.metric = metric
        self.ascending = ascending
    }
}

public enum ExploreRecordKind: CaseIterable, Hashable, Sendable {
    case actions, assays, infractions
}

public enum ExploreIntent: Equatable, Sendable {
    case prices(ExploreRankDraft)
    case official(ExploreRecordKind?, BrazilianState?)
    case charging(ChargingConnector?, ChargingCurrent?, Bool)
    case energy, scenario, costChoice, componentChoice, unsupported

    private static func fold(_ value: String) -> String {
        let text = value.folding(options: [.diacriticInsensitive, .caseInsensitive], locale: Locale(identifier: "pt_BR"))
        return text.split(whereSeparator: { !$0.isLetter && !$0.isNumber }).joined(separator: " ")
    }

    public static func parse(_ text: String, catalog: MunicipalityCatalog) -> Self {
        guard text.unicodeScalars.count <= 500 else { return .unsupported }
        var phrase = fold(text)
        func has(_ words: String...) -> Bool { words.contains { (" " + phrase + " ").contains(" " + $0 + " ") } }
        guard !has("pix", "boleto", "transferencia", "criptomoeda", "bitcoin", "vale", "cupom",
                   "app", "aplicativo", "desconto", "fidelidade", "dinheiro", "a vista", "debito", "credito",
                   "cartao", "hoje", "ontem", "amanha", "agora", "comunidade", "comunitario", "atual",
                   "querosene", "arla", "ureia", "biodiesel", "aviacao", "semana", "mes", "ano") else {
            return .unsupported
        }

        let charging = has("carregar", "carregando", "recarga", "recarregar", "eletroposto", "eletropostos",
                           "carregador", "carregadores", "kwh", "conector", "chademo", "ccs", "ccs2", "tipo 2",
                           "nacs", "bateria", "autonomia", "eletrico", "eletrica", "eletromobilidade")
        let official: [ExploreRecordKind] = [has("fiscalizacao", "fiscalizacoes", "acao fiscal", "acoes fiscais") ? ExploreRecordKind.actions : nil,
                        has("infracao", "infracoes", "multa", "multas", "autuado", "autuacao") ? ExploreRecordKind.infractions : nil,
                        has("analise de qualidade", "analises", "ensaio", "ensaios", "qualidade do combustivel", "amostra") ? ExploreRecordKind.assays : nil]
            .compactMap { $0 }
        let isOfficial = !official.isEmpty || has("registros da anp", "registros oficiais", "acoes da anp")
        let fuelNamed = has("gasolina", "etanol", "alcool", "diesel", "gnv", "glp", "s10", "s500", "p13")
        if charging {
            guard !fuelNamed, !isOfficial, !has("em", "perto", "proximo", "proxima", "privado", "privada", "no", "na") else { return .unsupported }
            if has("mais barato", "mais barata", "mais rapido", "mais rapida", "mais veloz") { return .costChoice }
            if has("gratis", "gratuito", "gratuita", "de graca", "sem pagar", "sem custo") { return .componentChoice }
            if has("total", "completa", "completo", "quanto custa carregar", "incluindo", "estacionamento", "sessao") {
                return .scenario
            }
            if has("preco", "precos", "valor", "valores", "tarifa", "tarifas", "custa", "caro", "cara") { return .energy }
            let connectors: [ChargingConnector] = [
                has("ccs", "ccs2", "ccs 2") ? ChargingConnector.ccs2 : nil, has("tipo 2") ? ChargingConnector.type2 : nil,
                has("chademo") ? ChargingConnector.chademo : nil, has("nacs") ? ChargingConnector.nacs : nil
            ].compactMap { $0 }
            guard connectors.count <= 1 else { return .unsupported }
            let ac = has("ac", "lenta", "lento", "corrente alternada")
            let dc = has("rapida", "rapido", "dc", "corrente continua")
            guard !ac || !dc else { return .unsupported }
            return .charging(connectors.first, dc ? .dc : (ac ? .ac : nil), has("publico", "publica"))
        }

        var draft = ExploreRankDraft()
        // Split a trailing place before matching the intent. Never broaden an unknown city to Brazil.
        var words = phrase.split(separator: " ").map(String.init)
        if let separator = words.lastIndex(where: { ["em", "na", "no"].contains($0) }) {
            let place = Array(words.dropFirst(separator + 1))
            guard !place.isEmpty else { return .unsupported }
            let name = place.joined(separator: " ")
            let code = place.last.flatMap { BrazilianState(rawValue: $0.uppercased()) }
            if let state = BrazilianState.allCases.first(where: { fold($0.fullName) == name || $0.rawValue == name.uppercased() }) {
                draft.state = state
            } else if name != "brasil" {
                let cityName = (code == nil ? place : Array(place.dropLast())).joined(separator: " ")
                guard !cityName.isEmpty else { return .unsupported }
                let cities = catalog.search(query: cityName, state: code)
                    .filter { fold($0.name) == cityName || $0.ibgeCode == cityName }
                guard !cities.isEmpty else { return .unsupported }
                if cities.count == 1 {
                    draft.city = cities.first
                    draft.state = cities.first?.state
                } else {
                    draft.cityChoices = cities
                }
            }
            words = Array(words.prefix(separator))
        } else if let last = words.last, let state = BrazilianState(rawValue: last.uppercased()) {
            draft.state = state
            words.removeLast()
        }
        phrase = words.joined(separator: " ")
        if isOfficial {
            guard official.count <= 1, !fuelNamed, draft.city == nil, draft.cityChoices.isEmpty,
                  !has("paga", "pago", "pagas", "pagos", "pendente", "pendentes", "vencimento", "desde", "ate"),
                  !phrase.contains(where: \.isNumber) else { return .unsupported }
            return .official(official.first, draft.state)
        }

        let grammar = Set("""
        qual quais a o os as um uma e de do dos da das para por no na em brasil anp
        preco precos caro cara barato barata mais maior menor media medias ranking valor valores combustivel combustiveis
        observado observada observados observadas posto postos bomba estado estados uf ufs cidade cidades municipio municipios
        gasolina comum regular aditivada premium etanol alcool hidratado diesel s s10 s500 10 500 glp p13 p 13 kg gas natural veicular gnv
        """.split(whereSeparator: \.isWhitespace).map(String.init))
        guard words.allSatisfy(grammar.contains),
              fuelNamed || has("preco", "precos", "caro", "cara", "barato", "barata", "media", "medias", "ranking",
                               "valor", "valores", "combustivel", "combustiveis", "gas natural", "gas de 13 kg") else {
            return .unsupported
        }

        var fuels: [FuelProduct] = []
        if has("gasolina") {
            if has("comum", "regular") { fuels.append(.gasolineRegular) }
            if has("aditivada") { fuels.append(.gasolinePremium) }
            if has("premium") { fuels.append(.gasolinePremiumGrade) }
            if fuels.isEmpty { fuels += [.gasolineRegular, .gasolinePremium, .gasolinePremiumGrade] }
        }
        if has("etanol", "alcool") { fuels.append(.ethanol) }
        if has("s10", "s 10") { fuels.append(.dieselS10) }
        if has("s500", "s 500") { fuels.append(.dieselS500) }
        if has("diesel") && !has("s10", "s 10", "s500", "s 500") { fuels += [.dieselS10, .dieselS500] }
        if has("gnv", "gas natural") { fuels.append(.cng) }
        if has("glp", "p13", "p 13", "gas de 13 kg") { fuels.append(.lpgP13) }
        if fuels.count == 1 { draft.fuel = fuels.first }
        if fuels.count > 1 { draft.fuelChoices = fuels }

        let observed = has("observado", "observada", "observados", "observadas", "posto", "postos", "bomba")
        let mean = has("media", "medias")
        let stateMean = has("estado", "estados", "uf", "ufs")
        let cityMean = has("municipio", "municipios", "cidade", "cidades")
        if observed && !mean { draft.metric = .station }
        if mean && stateMean != cityMean { draft.metric = stateMean ? .state : .municipality }
        let ascending = has("menor", "barato", "barata")
        let descending = has("maior", "caro", "cara")
        if ascending != descending { draft.ascending = ascending }
        return .prices(draft)
    }
}

public struct ExploreRankQuery: Hashable, Sendable {
    public let fuel: FuelProduct
    public let metric: ExploreMetric
    public let ascending: Bool
    public let state: BrazilianState?
    public let city: Municipality?
    public let week: AnpSurveyWeekRef

    public init?(_ draft: ExploreRankDraft, week: AnpSurveyWeekRef?, catalog: MunicipalityCatalog) {
        guard let fuel = draft.fuel, let metric = draft.metric, let ascending = draft.ascending, let week,
              draft.cityChoices.isEmpty else { return nil }
        if let city = draft.city {
            guard draft.state == city.state, city == catalog.municipality(code: city.ibgeCode) else { return nil }
        }
        self.fuel = fuel
        self.metric = metric
        self.ascending = ascending
        self.state = draft.state
        self.city = draft.city
        self.week = week
    }

    /// The cheapest stations of a city, for the price radar.
    init(cheapestIn city: Municipality, fuel: FuelProduct, week: AnpSurveyWeekRef) {
        self.init(city, fuel, .station, week)
    }

    /// The average of a city, worked out by the server.
    init(averageOf city: Municipality, fuel: FuelProduct, week: AnpSurveyWeekRef) {
        self.init(city, fuel, .municipality, week)
    }

    private init(_ city: Municipality, _ fuel: FuelProduct, _ metric: ExploreMetric, _ week: AnpSurveyWeekRef) {
        self.fuel = fuel
        self.metric = metric
        ascending = true
        state = city.state
        self.city = city
        self.week = week
    }

    var geography: String { city != nil ? "MUNICIPALITY" : (state != nil ? "STATE" : "COUNTRY") }
    var sort: String { ascending ? "ASC" : "DESC" }

    func items(cursor: String?) -> [URLQueryItem] {
        QualityWire.query([
            ("source", "ANP_WEEKLY"), ("survey_week_start", week.startIso),
            ("fuel", fuel.wireCode), ("unit", fuel.unitWire), ("condition", "STANDARD"),
            ("geography", geography), ("uf", state?.rawValue), ("ibge_code", city?.ibgeCode),
            ("metric", metric.kind), ("group_by", metric.rawValue), ("sort", sort),
            ("limit", "20"), ("cursor", cursor)
        ])
    }
}

public struct ExploreRanking: Sendable {
    static let path = "/v1/prices/ranking"

    public struct Source: Decodable, Equatable, Sendable {
        let kind, surveyWeekStart, surveyWeekEnd, sourceUrl, sourceChecksum: String
        public let revisionId, publishedAt: String
    }

    public struct Coverage: Decodable, Equatable, Sendable {
        public let sourceObservations, stationsWithPrice, sourceStations: Int64
        public let municipalities, states, unlocatedObservations: Int64
        let sampled, nationalCompletenessClaimed: Bool

        var valid: Bool {
            sampled && !nationalCompletenessClaimed && (0...27).contains(states) &&
            [sourceObservations, stationsWithPrice, sourceStations, municipalities, unlocatedObservations].allSatisfy { $0 >= 0 }
        }
    }

    public struct Station: Decodable, Sendable, Identifiable {
        public var id: String { stationId }
        public let stationId, collectedOn: String
        /// Servers before the price radar did not name the station.
        public let name: String?
        public let state: BrazilianState?
        public let ibgeCode: String?
        public let amountMilliBrl: Int64
        let currency: String

        func valid(_ q: ExploreRankQuery) -> Bool {
            QualityWire.identifier(stationId) && currency == "BRL" && amountMilliBrl > 0 &&
            QualityWire.day(collectedOn) && (q.week.startIso...q.week.endIso).contains(collectedOn) &&
            (ibgeCode.map(ExploreRanking.validIBGE) ?? true) &&
            (q.state == nil || state == q.state) && (q.city == nil || q.city?.ibgeCode == ibgeCode)
        }
    }

    public struct Area: Decodable, Sendable, Identifiable {
        struct Rational: Decodable, Sendable {
            let numerator, denominator: String
        }

        public var id: String { state.rawValue + ibgeCode }
        public let state: BrazilianState
        public let ibgeCode: String
        public let minMilliBrl, maxMilliBrl, variationMilliBrl, observations: Int64
        let level, currency: String
        let mean: Rational

        public var meanMilliBrl: Decimal? {
            guard let n = Int64(mean.numerator), let d = Int64(mean.denominator), n >= 0, d > 0,
                  String(n) == mean.numerator, String(d) == mean.denominator,
                  observations > 0, observations.isMultiple(of: d),
                  Decimal(n) >= Decimal(minMilliBrl) * Decimal(d),
                  Decimal(n) <= Decimal(maxMilliBrl) * Decimal(d) else { return nil }
            return Decimal(n) / Decimal(d)
        }

        func valid(_ q: ExploreRankQuery) -> Bool {
            guard currency == "BRL", level == q.metric.rawValue, q.state == nil || q.state == state,
                  minMilliBrl > 0, maxMilliBrl >= minMilliBrl, variationMilliBrl == maxMilliBrl - minMilliBrl,
                  meanMilliBrl != nil else { return false }
            if q.metric == .state { return ibgeCode.isEmpty }
            return ExploreRanking.validIBGE(ibgeCode) && (q.city == nil || ibgeCode == q.city?.ibgeCode)
        }

        func follows(_ first: Area, ascending: Bool) -> Bool {
            guard let a = Int64(first.mean.numerator), let b = Int64(first.mean.denominator),
                  let c = Int64(mean.numerator), let d = Int64(mean.denominator) else { return false }
            // Two nonnegative Int64 factors fit Decimal's 38 significant digits.
            let lhs = Decimal(a) * Decimal(d)
            let rhs = Decimal(b) * Decimal(c)
            return lhs == rhs ? first.id < id : (ascending ? lhs < rhs : lhs > rhs)
        }
    }

    private struct Interpretation: Decodable {
        struct Batch: Decodable { let kind, surveyWeekStart: String }
        struct Product: Decodable { let fuel, unit: String }
        struct Condition: Decodable {
            let kind: String
            let qualifierId: String?
        }
        struct Geography: Decodable {
            let level, country: String
            let uf, ibgeCode: String?
        }
        struct Metric: Decodable {
            let kind, groupBy, sort: String
            let weighting: String?
        }
        let source: Batch
        let product: Product
        let condition: Condition
        let geography: Geography
        let metric: Metric
        let policyVersion: String

        func matches(_ q: ExploreRankQuery) -> Bool {
            policyVersion == "mex-exploration-v1" && source.kind == "ANP_WEEKLY" &&
            source.surveyWeekStart == q.week.startIso && product.fuel == q.fuel.wireCode &&
            product.unit == q.fuel.unitWire && condition.kind == "STANDARD" && condition.qualifierId == nil &&
            geography.level == q.geography && geography.country == "BR" &&
            geography.uf == q.state?.rawValue && geography.ibgeCode == q.city?.ibgeCode &&
            metric.kind == q.metric.kind && metric.groupBy == q.metric.rawValue && metric.sort == q.sort &&
            metric.weighting == (q.metric == .station ? nil : "ELIGIBLE_SOURCE_OBSERVATIONS")
        }
    }

    private struct Page: Decodable {
        let interpretation: Interpretation
        let source: Source
        let coverage: Coverage
        let stations: [Station]
        let areas: [Area]
        let nextCursor: String?
        let generatedAt: String
    }

    public let query: ExploreRankQuery
    public let source: Source
    public let coverage: Coverage
    public let stations: [Station]
    public let areas: [Area]
    public let cursor: String?
    public let generatedAt: String
    private let visited: Set<String>

    private static func validIBGE(_ code: String) -> Bool {
        code.utf8.count == 7 && code.utf8.allSatisfy { (48...57).contains($0) }
    }

    init(data: Data, query: ExploreRankQuery, previous: Self?) throws {
        guard let shape = try JSONSerialization.jsonObject(with: data) as? [String: Any],
              shape["next_cursor"] != nil, let observations = shape["stations"] as? [[String: Any]],
              observations.allSatisfy({ $0["state"] != nil && $0["ibge_code"] != nil }) else {
            throw HttpClientError.invalidJson
        }
        let page = try AbastevoHttpClient.publicDecoder().decode(Page.self, from: data)
        guard page.interpretation.matches(query), page.source.kind == "ANP_WEEKLY",
              page.source.surveyWeekStart == query.week.startIso, page.source.surveyWeekEnd == query.week.endIso,
              QualityWire.identifier(page.source.revisionId), !page.source.sourceChecksum.isEmpty, !page.source.sourceUrl.isEmpty,
              AbastevoHttpClient.readIsoDate(page.source.publishedAt) != nil,
              AbastevoHttpClient.readIsoDate(page.generatedAt) != nil, page.coverage.valid,
              page.stations.count + page.areas.count <= 20, query.metric == .station ? page.areas.isEmpty : page.stations.isEmpty,
              page.stations.allSatisfy({ $0.valid(query) }), page.areas.allSatisfy({ $0.valid(query) }) else {
            throw HttpClientError.invalidJson
        }
        if let previous {
            guard previous.query == query, previous.cursor != nil, previous.source == page.source,
                  previous.coverage == page.coverage else { throw HttpClientError.invalidJson }
        }

        var seen = previous?.visited ?? []
        if let cursor = page.nextCursor {
            guard !page.areas.isEmpty || !page.stations.isEmpty, seen.insert(cursor).inserted,
                  cursor.utf8.count <= 4096, QualityWire.validCursor(cursor, previous: previous?.cursor) else {
                throw HttpClientError.invalidJson
            }
        }

        var lastStation = previous?.stations.last
        var stationIds = Set(previous?.stations.map(\.id) ?? [])
        for station in page.stations {
            guard stationIds.insert(station.id).inserted else { throw HttpClientError.invalidJson }
            if let last = lastStation {
                let before = last.amountMilliBrl
                let after = station.amountMilliBrl
                guard before == after ? last.id < station.id : (query.ascending ? before < after : before > after) else {
                    throw HttpClientError.invalidJson
                }
            }
            lastStation = station
        }
        var lastArea = previous?.areas.last
        var areaIds = Set(previous?.areas.map(\.id) ?? [])
        for area in page.areas {
            guard areaIds.insert(area.id).inserted else { throw HttpClientError.invalidJson }
            if let lastArea, !area.follows(lastArea, ascending: query.ascending) { throw HttpClientError.invalidJson }
            lastArea = area
        }

        self.query = query
        self.source = page.source
        self.coverage = page.coverage
        self.generatedAt = page.generatedAt
        self.visited = seen
        self.cursor = page.nextCursor
        self.stations = (previous?.stations ?? []) + page.stations
        self.areas = (previous?.areas ?? []) + page.areas
    }
}

public extension AbastevoHttpClient {
    func explorePrices(_ query: ExploreRankQuery, previous: ExploreRanking? = nil) async throws -> ExploreRanking {
        if let previous, previous.query != query || previous.cursor == nil { throw HttpClientError.invalidRequest }
        guard let endpoint = environment.join(ExploreRanking.path),
              var components = URLComponents(url: endpoint, resolvingAgainstBaseURL: false) else {
            throw HttpClientError.invalidRequest
        }
        components.queryItems = query.items(cursor: previous?.cursor)
        components.percentEncodedQuery = components.percentEncodedQuery?.replacingOccurrences(of: "+", with: "%2B")
        guard let url = components.url else { throw HttpClientError.invalidRequest }
        var request = URLRequest(url: url)
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        request.setValue("no-store", forHTTPHeaderField: "Cache-Control")
        request.httpShouldHandleCookies = false
        let (stream, response) = try await session.bytes(for: request, delegate: RedirectRefusal())
        guard let http = response as? HTTPURLResponse, http.url == url else { throw HttpClientError.unavailable }
        var data = Data()
        for try await byte in stream {
            guard data.count < 512 * 1024 else { throw HttpClientError.oversizedResponse }
            data.append(byte)
        }
        guard http.statusCode == 200 else {
            let json = try? JSONSerialization.jsonObject(with: data) as? [String: Any]
            let error = json?["error"] as? [String: Any]
            throw HttpClientError.httpStatus(http.statusCode, error?["code"] as? String)
        }
        try Task.checkCancellation()
        return try ExploreRanking(data: data, query: query, previous: previous)
    }
}

/// Source snapshots. A proceeding can contain multiple observations. The server
/// has no UF filter for this route, so only an explicit national query is admitted.
public struct ExploreSanctions: Sendable {
    public struct Snapshot: Decodable, Identifiable, Sendable {
        public let id, proceedingRef, status: String
        public let sourceClockValue, asOf, sourcePeriod: String?
        let nativeKey, evidenceRef: String
    }

    private struct Page: Decodable {
        let lease: QualityLease
        let items: [Snapshot]
        let nextCursor: String?
        let generatedAt: String
    }

    public let items: [Snapshot]
    public let cursor: String?
    public let lease: QualityLease
    public let stale: Bool
    private let visited: Set<String>

    init(data: Data, previous: Self?, stale: Bool) throws {
        guard let json = try JSONSerialization.jsonObject(with: data) as? [String: Any],
              json["company_scope"] == nil, json["next_cursor"] != nil,
              let raw = json["items"] as? [[String: Any]],
              raw.allSatisfy({ $0["company_scope"] == nil }) else { throw QualityReadError.invalid }
        let page = try AbastevoHttpClient.publicDecoder().decode(Page.self, from: data)
        try page.lease.validate(source: "sanctions", stream: "sanction-v1", revision: previous?.lease.revisionId)
        guard page.items.count <= 20, AbastevoHttpClient.readIsoDate(page.generatedAt) != nil,
              page.lease.available || (page.items.isEmpty && page.nextCursor == nil),
              previous == nil || previous?.cursor != nil else { throw QualityReadError.invalid }

        var seen = previous?.visited ?? []
        if let cursor = page.nextCursor {
            guard !page.items.isEmpty, seen.insert(cursor).inserted,
                  QualityWire.validCursor(cursor, previous: previous?.cursor) else { throw QualityReadError.invalid }
        }
        var ids = Set(previous?.items.map(\.id) ?? [])
        for row in page.items {
            guard QualityWire.identifier(row.id), ids.insert(row.id).inserted,
                  row.asOf.map(QualityWire.day) ?? true,
                  [row.proceedingRef, row.status, row.evidenceRef, row.nativeKey, row.sourceClockValue ?? "",
                   row.sourcePeriod ?? ""].allSatisfy({ $0.utf8.count <= 8192 }) else { throw QualityReadError.invalid }
        }
        self.items = (previous?.items ?? []) + page.items
        self.lease = page.lease
        self.stale = stale || page.lease.stale || previous?.stale == true
        self.cursor = page.nextCursor
        self.visited = seen
    }
}

public extension QualityPublicReader {
    func nationalSanctions(previous: ExploreSanctions? = nil) async throws -> ExploreSanctions {
        if let previous, previous.cursor == nil || previous.lease.revisionId == nil { throw QualityReadError.invalid }
        let query = try QualityWire.query([("revision_id", previous?.lease.revisionId)])
            + QualityWire.pagedQuery(20, cursor: previous?.cursor)
        return try await read("sanctions", query: query) { try ExploreSanctions(data: $0, previous: previous, stale: $1) }
    }
}
