#if DEBUG && targetEnvironment(simulator)
import Foundation

/// Invented survey, stations, prices, vehicle and forum for the interface tests, so every screen can be reviewed
/// with content.
/// Only a debug build on a simulator contains it, and only the launch argument writes it. The origin is the
/// offline one, so nothing here is sent or mixed with real data.
public enum InterfaceTestData {
    public static let argument = "-AbastevoInterfaceTestData"
    /// Starts as a first run, whatever the tests before it left on the simulator.
    public static let firstRunArgument = "-AbastevoInterfaceTestFirstRun"
    private static let city = "5107925"

    public static func installIfRequested(arguments: [String] = ProcessInfo.processInfo.arguments, now: Date = Date()) {
        let fills = arguments.contains(argument)
        guard fills || arguments.contains(firstRunArgument) else { return }
        try? FileManager.default.removeItem(at: IosLocalStore.defaultDirectory())
        // Small choices of the pages, such as a dismissed offer, would otherwise stay from the test before.
        if let domain = Bundle.main.bundleIdentifier { UserDefaults.standard.removePersistentDomain(forName: domain) }
        guard fills else { return }
        let store = IosLocalStore()
        _ = store.acceptTerms(ticked: true, nowMillis: Int64(now.timeIntervalSince1970 * 1_000))
        var snapshot = PersistedAppSnapshot(
            termsAccepted: true, onboardingCompleted: true, selectedMunicipalityCode: city, apiEnvironment: .preview
        )
        var preferences = AnpPreferences()
        preferences.autoDownloadLatest = false
        snapshot.anpPreferences = preferences
        snapshot.vehicles = [
            VehicleRecord(name: "Carro exemplo", propulsion: .flex, primaryFuel: .gasolineRegular, tankCapacityMilliLiters: 50_000)
        ]
        if arguments.contains(vehicleRecordsArgument) { addVehicleRecords(to: &snapshot, now: now) }
        if arguments.contains("-AbastevoElectricDrive") {
            snapshot.vehicles = [
                VehicleRecord(name: "Elétrico exemplo", propulsion: .electric, primaryFuel: .gasolineRegular,
                              tankCapacityMilliLiters: 0, batteryCapacityWh: 55_000, chargeConnector: .type2)
            ]
        }
        if arguments.contains(roadCostsArgument) { snapshot.vehicles = [roadCostVehicle] }
        store.save(snapshot)
        installWeeks(now: now)
        installPlaces(now: now)
        installChargers(now: now)
        installVehicleReferences(now: now)
        installNotices(nowMillis: Int64(now.timeIntervalSince1970 * 1_000))
        let map = SavedMapStore(directory: store.savedMapDirectory)
        installTrips(in: map, nowMillis: Int64(now.timeIntervalSince1970 * 1_000))
        if arguments.contains("-AbastevoInterruptedDrive"),
           let guest = SavedMapScope(owner: SavedMapScope.guest, origin: ApiEnvironment.preview.origin),
           let plan = GuidanceRecovery(
            manualOrigin: EvRoutePoint(latitude: places[0].latitude, longitude: places[0].longitude, label: "Origem exemplo"),
            stops: [EvRoutePoint(latitude: places[1].latitude, longitude: places[1].longitude, label: "Parada exemplo")],
            destination: EvRoutePoint(latitude: places[2].latitude, longitude: places[2].longitude, label: "Destino de teste"),
            avoidsTolls: true, avoidsMotorways: false, approximateEntrance: true,
            unsupportedRoads: false, company: false
           ) {
            try? map.setGuidance(plan, in: guest)
        }
    }

    /// A cheaper week in the invented city, the newest survey on the device, a storm and a city price radar.
    private static func installNotices(nowMillis: Int64) {
        let weeks = AnpDownloadStore().manifests().map(\.week)
        guard weeks.count > 1 else { return }
        let sorriso = Municipality(ibgeCode: city, name: "Sorriso", state: .MT)
        func rows(_ week: AnpSurveyWeekRef, _ raised: Int64) -> AnpWeekRows {
            AnpWeekRows(week: week, averages: [
                average(.gasolineRegular, 6_320 + raised, 6_190, 6_490), average(.ethanol, 4_190 + raised / 2, 4_090, 4_290),
            ])
        }
        var state = PersonalInboxState()
        state.recordWeek(weeks[1], now: nowMillis)
        state.recordWeek(weeks[0], now: nowMillis - 3_600_000)
        let cheapest = places.prefix(2).map {
            RadarStation(id: $0.id, name: $0.name, amountMilli: $0.gasolineMilli, seen: .collected(on: weeks[0].endIso))
        }
        let radar = RadarNotice(city: sorriso, fuels: [.init(fuel: .gasolineRegular, limitMilli: 6_300, stations: cheapest)])
        state.recordRadar(radar, survey: weeks[0], now: nowMillis - 120_000)
        let storm = WeatherAlert(
            id: "example-1", event: "Tempestade de exemplo", severity: .danger,
            startsAt: nowMillis - 3_600_000, endsAt: nowMillis + 20 * 3_600_000,
            risks: ["Risco inventado para conferir a tela: chuva forte e ventos."],
            instructions: ["Instrução inventada: evite abrigo debaixo de árvores."], sourceUrl: URL(string: "https://alertas2.inmet.gov.br/")
        )
        state.recordWeather([storm].compactMap { $0 }, city: sorriso, now: nowMillis - 60_000)
        // Oldest first: a record drops what is newer than its own time.
        state.recordCity(sorriso, current: rows(weeks[0], 0), previous: rows(weeks[1], 120), now: nowMillis)
        try? PersonalInboxStore().save(state, origin: ApiEnvironment.preview.origin, scope: nil, now: nowMillis)
    }

    /// A saved route with one stop and a recorded trip between the invented stations.
    private static func installTrips(in store: SavedMapStore, nowMillis: Int64) {
        guard let guest = SavedMapScope(owner: SavedMapScope.guest, origin: ApiEnvironment.preview.origin) else { return }
        let points = places.compactMap { try? SavedGeoPoint(latitude: $0.latitude, longitude: $0.longitude) }
        _ = try? store.beginRecording(name: "Trajeto exemplo", nowMillis: nowMillis, in: guest)
        for point in points {
            if let kept = try? SavedMapTripPoint(point: point, timeMillis: nowMillis) { try? store.appendRecording(kept, in: guest) }
        }
        _ = try? store.finishRecording(save: true, in: guest)
        _ = try? store.addRoutePlan(name: "Rota exemplo", points: points, avoid: ["TOLL"], nowMillis: nowMillis, in: guest)
    }

    struct StationPlace {
        let number: Int
        let name: String
        let brand: String
        let address: String
        let latitude: Double
        let longitude: Double
        let gasolineMilli: Int64
        let ethanolMilli: Int64

        var id: String { "00000000-0000-4000-8000-00000000000\(number)" }
        /// Invented, with valid check digits: the station page looks up a survey station by them.
        var cnpj: String { ["11222333000181", "11222333000262", "11222333000343"][number - 1] }
    }

    static func place(_ id: String) -> StationPlace? { places.first { $0.id == id } }
    static func place(cnpj: String) -> StationPlace? { places.first { $0.cnpj == cnpj } }

    private static let places = [
        StationPlace(number: 1, name: "POSTO EXEMPLO CENTRO", brand: "BRANCA", address: "AVENIDA MODELO, 100",
              latitude: -12.5440, longitude: -55.7130, gasolineMilli: 6_190, ethanolMilli: 4_090),
        StationPlace(number: 2, name: "POSTO EXEMPLO NORTE", brand: "BRANCA", address: "AVENIDA MODELO, 2200",
              latitude: -12.5290, longitude: -55.7220, gasolineMilli: 6_290, ethanolMilli: 4_190),
        StationPlace(number: 3, name: "POSTO EXEMPLO SUL", brand: "BRANCA", address: "RUA FICTÍCIA, 45",
              latitude: -12.5580, longitude: -55.7060, gasolineMilli: 6_490, ethanolMilli: 4_290),
    ]

    private static func installWeeks(now: Date) {
        var calendar = Calendar(identifier: .gregorian)
        guard let zone = TimeZone(secondsFromGMT: 0) else { return }
        calendar.timeZone = zone
        let sinceSaturday = calendar.component(.weekday, from: now) % 7
        let store = AnpDownloadStore()
        for age in 0..<4 {
            guard let end = calendar.date(byAdding: .day, value: -(sinceSaturday + 7 * age), to: now),
                  let start = calendar.date(byAdding: .day, value: -6, to: end),
                  let week = AnpSurveyWeekRef(startIso: AnpCalendar.isoDay(start), endIso: AnpCalendar.isoDay(end)) else { continue }
            let step = Int64(age) * 40
            let averages = [
                average(.gasolineRegular, 6_320 - step, 6_190 - step, 6_490 - step),
                average(.gasolinePremium, 6_520 - step, 6_390 - step, 6_690 - step),
                average(.ethanol, 4_190 - step, 4_090 - step, 4_290 - step),
                average(.dieselS10, 6_590 - step, 6_390 - step, 6_790 - step),
            ]
            let rows = places.flatMap { place in
                [(FuelProduct.gasolineRegular, place.gasolineMilli), (.ethanol, place.ethanolMilli)].map { product, price in
                    AnpStationWeekPrice(
                        cnpj: place.cnpj, tradeName: place.name, legalName: nil, brand: place.brand, address: place.address,
                        municipality: "SORRISO", state: .MT, product: product, priceMilli: price - step,
                        collectedOnIso: week.startIso
                    )
                }
            }
            let digest = AnpSourceFileDigest(url: AnpEndpoints.listingPageUrl, sha256: String(repeating: "0", count: 64), bytes: 1_024)
            _ = try? store.save(
                entry: AnpSurveyCatalogEntry(
                    week: week, summaryUrl: "", stationUrl: "", publishedOnIso: week.endIso,
                    operationalNote: age == 0 ? "Aviso de exemplo: nem todas as cidades foram pesquisadas." : nil
                ),
                summary: AnpSummaryImport(week: week, averages: averages, quarantinedRows: 0), summarySource: digest,
                stations: AnpStationImport(stations: rows, quarantinedRows: 0), stationSource: digest, scope: .MT, now: now
            )
        }
    }

    /// Two invented charging places in the same city, one with a single-unit group.
    private static func installChargers(now: Date) {
        let chargers: [(name: String, latitude: Double, longitude: Double, powerW: Int64)] = [
            ("ELETROPOSTO EXEMPLO CENTRO", -12.5455, -55.7110, 50_000), ("ELETROPOSTO EXEMPLO SUL", -12.5601, -55.7045, 22_000),
        ]
        let places = chargers.enumerated().map { index, charger in
            let source = ChargingSourceAttribution(
                source: "OSM", externalId: "example/\(index + 1)", revision: "1", providerId: nil,
                license: "ODbL-1.0", attribution: "Fonte de exemplo"
            )
            let group = ChargingConnectionGroup(
                id: "00000000-0000-4000-8000-00000000041\(index + 1)", entityKey: String(repeating: "\(index + 1)", count: 64),
                externalId: "example/\(index + 1)/1", connector: index == 0 ? .ccs2 : .type2,
                rawConnectorCode: index == 0 ? "CCS2" : "TYPE2", current: index == 0 ? .dc : .ac, powerW: charger.powerW,
                reportedQuantity: 1, sourceKey: source.sourceKey
            )
            return ChargingPlace(
                id: "00000000-0000-4000-8000-00000000040\(index + 1)", entityKey: String(repeating: "\(index + 3)", count: 64),
                externalId: source.externalId, name: charger.name, latitude: "\(charger.latitude)",
                longitude: "\(charger.longitude)",
                publicAccess: .publicAccess, reportedPoints: 1, groups: [group], sources: [source], confidence: .singleSource,
                uf: "MT", linkedStationId: nil, operatorName: "Operadora Exemplo",
                addressLine: "Avenida Modelo, \(300 + index) – Centro, Sorriso/MT", municipality: "Sorriso"
            )
        }
        try? EvCatalogStore().save(EvCatalogSnapshot(
            profile: EvCatalogService.nationalProfile, sourceRevision: String(repeating: "0", count: 64),
            origin: ApiEnvironment.preview.origin, license: EvCatalogService.nationalLicense, generatedAt: time(1),
            savedAtEpochSeconds: Int64(now.timeIntervalSince1970), places: places
        ))
    }

    private static func average(_ product: FuelProduct, _ mean: Int64, _ low: Int64, _ high: Int64) -> AnpMunicipalityAverage {
        AnpMunicipalityAverage(
            state: .MT, municipality: "SORRISO", product: product, stationCount: 8, unit: "R$/l",
            averageMilli: mean, minimumMilli: low, maximumMilli: high
        )
    }

    private static func installPlaces(now: Date) {
        let cache = PublicReadCache()
        let origin = ApiEnvironment.preview.origin
        let seconds = Int64(now.timeIntervalSince1970)
        cache.saveDirectory(origin: origin, municipalityCode: city, stations: places.map { place in
            StationRecord(
                id: place.id, cnpj: place.cnpj, name: place.name, brand: place.brand, address: place.address,
                neighborhood: "CENTRO", municipalityCode: city, latitude: place.latitude, longitude: place.longitude,
                pinTier: .reviewed, officialPricesMilli: [:], officialDateLabel: "", communityObservations: []
            )
        }, now: now)
        let items = places.prefix(2).enumerated().map { index, place in
            let observed = seconds - Int64(index + 1) * 3_600
            return CachedCommunityItem(
                observation: CommunityPriceObservation(
                    id: "00000000-0000-4000-8000-00000000010\(index)", stationId: place.id, stationName: place.name,
                    municipalityCode: city, product: .gasolineRegular, amountMilli: place.gasolineMilli - 100,
                    condition: .standard, confirmations: 2 - index, disputes: 0, helpfulCount: 0, notHelpfulCount: 0,
                    observedAtLabel: ISO8601DateFormatter().string(from: Date(timeIntervalSince1970: Double(observed))),
                    observedEpochSeconds: observed, hasPhotoEvidence: false,
                    contribution: CommunityContributionReference(
                        observationId: "00000000-0000-4000-8000-00000000010\(index)", decisionSequence: 1
                    ),
                    ratingsAverage: index == 0 ? 4.5 : nil,
                    ratingsCount: index == 0 ? 8 : nil, stationLegalName: index == 0 ? "COMÉRCIO EXEMPLO LTDA" : nil
                ),
                expiresAtEpochSeconds: seconds + 82_800
            )
        }
        for sort in FeedSortOrder.allCases {
            cache.saveCommunityFeed(
                origin: origin, municipalityCode: city, fuel: .gasolineRegular, sort: sort, items: items, now: now
            )
        }
    }

    // MARK: - Forum

    public static var isActive: Bool { ProcessInfo.processInfo.arguments.contains(argument) }

    /// Invented price of the Premium card, which otherwise needs the App Store.
    public static let premiumPrice = "R$ 12,34"

    /// The invented answer to a public read; every other route stays unavailable.
    static func reply(to url: URL) throws -> Data {
        let path = url.path
        let body: [String: Any]
        if path.hasSuffix("/v1/forum/categories") {
            body = ["items": [
                ["code": "prices", "name": "Preços"], ["code": "maintenance", "name": "Manutenção"],
                ["code": "electric", "name": "Veículos elétricos"],
            ]]
        } else if path.hasSuffix("/v1/forum/posts") {
            body = ["items": posts(), "snapshot": "example", "fetched_at": time(0)]
        } else if path.contains("/v1/forum/posts/"), path.hasSuffix("/comments") {
            body = ["items": comments()]
        } else if let credits = credits(path: path) {
            body = credits
        } else if path.hasSuffix("/v1/charging/observations/history") {
            body = ["items": chargingReports()]
        } else if let post = posts().first(where: { path.hasSuffix($0["id"] as? String ?? "-") }) {
            body = ["post": post.merging([
                "body_text": """
                Como economizar no dia a dia

                Este é um texto inventado para conferir a leitura de uma publicação no aplicativo.

                - Compare os preços antes de sair
                - Calibre os pneus a cada quinze dias
                - Evite acelerações bruscas
                """,
                "like_count": 12, "dislike_count": 1,
            ]) { old, _ in old }]
        } else if let station = stationReply(to: url) {
            body = station
        } else {
            throw HttpClientError.unavailable
        }
        return try JSONSerialization.data(withJSONObject: body)
    }

    /// The invented conversation receives one reply a moment after it opens.
    static func followForum(postId: String, receive: @MainActor (ForumLiveEvent) async -> Void) async throws {
        await receive(.ready)
        try await Task.sleep(for: .seconds(3))
        let reply = comment("00000000-0000-4000-8000-000000000304", post: postId, alias: "Duda Exemplo",
                            text: "Calibrei ontem e já senti a diferença.", hours: 0)
        let data = try JSONSerialization.data(withJSONObject: ["comment": reply])
        if let event = ForumLiveEvent(name: "comment", data: data, postId: postId) { await receive(event) }
        try await Task.sleep(for: .seconds(3_600))
    }

    private static func posts() -> [[String: Any]] {
        [
            ["id": "00000000-0000-4000-8000-000000000201", "kind": "EDITORIAL", "category": "maintenance",
             "title": "Cinco hábitos que reduzem o consumo",
             "excerpt": "Pequenas mudanças na direção e na manutenção ajudam a gastar menos combustível.",
             "first_published_at": time(2), "comments_enabled": true,
             "source": ["name": "Fonte de exemplo", "url": "https://example.com/"]],
            ["id": "00000000-0000-4000-8000-000000000202", "kind": "TOPIC", "category": "prices",
             "title": "Qual app vocês usam para anotar os gastos?", "public_alias": "Motorista Exemplo",
             "excerpt": "Quero organizar os abastecimentos do mês e comparar com o mês passado.",
             "first_published_at": time(30), "comments_enabled": true],
            ["id": "00000000-0000-4000-8000-000000000203", "kind": "NEWS", "category": "electric",
             "title": "Novos pontos de recarga na região", "excerpt": "Notícia inventada para conferir a lista.",
             "first_published_at": time(24 * 12), "comments_enabled": true],
            ["id": "00000000-0000-4000-8000-000000000204", "kind": "BULLETIN", "category": "prices",
             "title": "Boletim de exemplo: gasolina comum", "excerpt": "Números inventados para conferir a página.",
             "first_published_at": time(24 * 14), "updated_at": time(24 * 13), "comments_enabled": true,
             "supersedes_post_id": "00000000-0000-4000-8000-000000000205",
             "bulletin": [
                 "methodology_version": "forum-official-mean-v1", "template_version": "forum-bulletin-v1",
                 "fuel": "GASOLINE_REGULAR", "unit": "L",
                 "current": ["survey_start": "2026-01-11", "survey_end": "2026-01-17", "observation_count": 120,
                             "sampled_stations": 110, "source_stations": 130],
                 "previous": ["survey_start": "2026-01-04", "survey_end": "2026-01-10", "observation_count": 118,
                              "sampled_stations": 108, "source_stations": 131],
             ]],
        ]
    }

    private static func comments() -> [[String: Any]] {
        let post = "00000000-0000-4000-8000-000000000201"
        let first = "00000000-0000-4000-8000-000000000301"
        var main = comment(first, post: post, alias: "Ana Exemplo", text: "A dica dos pneus funcionou para mim.", hours: 1)
        main["reply_count"] = 1
        main["like_count"] = 3
        var reply = comment("00000000-0000-4000-8000-000000000302", post: post, alias: "Beto Exemplo", text: "Aqui também.", hours: 0)
        reply["parent_id"] = first
        reply["depth"] = 1
        main["top_reply"] = reply
        return [main, comment("00000000-0000-4000-8000-000000000303", post: post, alias: "Caio Exemplo", text: "Vou testar nesta semana.", hours: 5)]
    }

    private static func comment(_ id: String, post: String, alias: String, text: String, hours: Int) -> [String: Any] {
        ["id": id, "post_id": post, "public_alias": alias, "body_text": text, "created_at": time(hours),
         "depth": 0, "revision": 1, "reply_count": 0, "like_count": 0, "dislike_count": 0]
    }

    private static func chargingReports() -> [[String: Any]] {
        [
            ["id": "00000000-0000-4000-8000-000000000421", "connector_code": "CCS2", "condition": "OFF_PEAK",
             "observed_day": String(time(20).prefix(10)), "note": "Vaga fácil de achar.", "price_milli_brl_per_kwh": 1_890,
             "helpful": 4, "not_helpful": 1,
             "operational": ["event": "WORKED", "target_scope": "SITE", "observed_at": time(20)]],
            ["id": "00000000-0000-4000-8000-000000000422", "connector_code": "CCS2", "condition": "STANDARD",
             "observed_day": String(time(90).prefix(10)), "note": "", "helpful": 0, "not_helpful": 0,
             "operational": ["event": "IN_USE", "target_scope": "EQUIPMENT", "observed_at": time(90),
                             "connection_group_id": "00000000-0000-4000-8000-000000000411"]],
        ]
    }

    static func time(_ hoursAgo: Int) -> String {
        ISO8601DateFormatter().string(from: Date(timeIntervalSinceNow: Double(-3_600 * hoursAgo)))
    }
}
#endif
