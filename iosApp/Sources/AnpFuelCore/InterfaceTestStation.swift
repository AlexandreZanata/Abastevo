#if DEBUG && targetEnvironment(simulator)
import Foundation

/// The invented station, quality and occurrence answers of the interface tests. They follow the server's own format, so
/// the pictures show each page the way a real answer fills it.
extension InterfaceTestData {
    private static let edition = "00000000-0000-4000-8000-000000000501"
    private static let olderEdition = "00000000-0000-4000-8000-000000000502"
    private static let sample = "AMOSTRA-EXEMPLO-1"

    /// Nil leaves the route unavailable, as every other one.
    static func stationReply(to url: URL) -> [String: Any]? {
        let parts = url.path.split(separator: "/").map(String.init)
        guard let start = parts.firstIndex(of: "v1") else { return nil }
        let route = Array(parts[(start + 1)...])
        let query = (URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems ?? [])
            .reduce(into: [String: String]()) { $0[$1.name] = $1.value }
        switch route.first {
        case "stations":
            if route.count == 3, route[1] == "by-cnpj" { return place(cnpj: route[2]).map(directory) }
            guard route.count > 1, let place = place(route[1]) else { return nil }
            if route.count == 2 { return directory(place) }
            if route[2] == "prices" { return prices(place) }
            return route[2] == "profile" ? profile(place) : nil
        case "feedback":
            guard let station = query["station_id"], let fuel = query["product"], place(station) != nil else { return nil }
            if route.last == "stats" { return ["stats": rating(station, fuel: fuel)] }
            return route.count == 2 ? ["comments": comments(station, fuel: fuel)] : nil
        case "quality":
            return quality(Array(route.dropFirst()), query: query)
        case "prices":
            return route.last == "ranking" && query["survey_week_start"] == nil ? latestSurvey(query) : nil
        default:
            return nil
        }
    }

    // MARK: - Station

    private static func directory(_ place: StationPlace) -> [String: Any] {
        [
            "station_id": place.id, "display_name": place.name, "legal_name": "COMÉRCIO EXEMPLO LTDA",
            "address_source": "anp",
            "address": ["raw": place.address, "bairro": "CENTRO", "municipio": "SORRISO", "uf": "MT"],
            "cnpj_normalized": place.cnpj, "municipality_code": "5107925", "state": "MT", "location_quality": "reviewed",
            "coordinates": ["lat": place.latitude, "lon": place.longitude], "current_revision_id": edition,
            "official": ["source": "registry-csv", "display_name": place.name, "municipality_code": "5107925", "state": "MT", "finished_at": time(200)],
        ]
    }

    private static func prices(_ place: StationPlace) -> [String: Any] {
        ["items": [
            ["station_id": place.id, "fuel_product": FuelProduct.gasolineRegular.wireCode, "unit": FuelProduct.gasolineRegular.unitWire,
             "condition": ["kind": "STANDARD"],
             "official": ["source": "ANP", "currency": "BRL", "amount_milli_brl": place.gasolineMilli, "collected_on": day(4),
                          "survey_week": ["start": day(6), "end": day(1)]] as [String: Any],
             "community": ["source": "COMMUNITY", "availability": "AVAILABLE", "amount_milli_brl": place.gasolineMilli - 100,
                           "currency": "BRL", "confidence": "MEDIUM", "freshness": "FRESH", "independent_supporters": 2,
                           "confirmation_count": 2, "last_observation_received_at": time(1), "expires_at": time(-22),
                           "algorithm_version": "example", "projection_version": 1] as [String: Any]] as [String: Any],
        ]]
    }

    private static func profile(_ place: StationPlace) -> [String: Any] {
        ["station_id": place.id, "display_name": place.name, "revision": 1, "has_badge": false,
         "business": ["opening_hours": "Todos os dias, das 6h às 22h", "services": "convenience,restroom,wifi",
                      "description": "Texto inventado para conferir o perfil."]]
    }

    private static func rating(_ station: String, fuel: String) -> [String: Any] {
        ["station_id": station, "product": fuel, "count": 8, "sum": 36, "mean_milli": 4_500]
    }

    private static func comments(_ station: String, fuel: String) -> [[String: Any]] {
        [("511", "Ana Exemplo", "Atendimento rápido e preço igual ao da placa.", 6),
         ("512", "Beto Exemplo", "O calibrador estava parado no fim da tarde.", 30)].map { id, alias, text, hours in
            ["id": "00000000-0000-4000-8000-000000000" + id, "station_id": station, "product": fuel, "public_alias": alias,
             "text": text, "created_at": time(hours), "depth": 0, "revision": 1]
        }
    }

    /// The newest survey for the price radar. Only regular gasoline in the invented city has prices.
    private static func latestSurvey(_ query: [String: String]) -> [String: Any]? {
        guard let fuel = query["fuel"], let unit = query["unit"], let state = query["uf"], let code = query["ibge_code"] else { return nil }
        let sold = code == "5107925" && fuel == FuelProduct.gasolineRegular.wireCode
        let found = sold ? (1...3).compactMap { place("00000000-0000-4000-8000-00000000000\($0)") } : []
        let stations = found.map { place -> [String: Any] in
            ["station_id": place.id, "name": place.name, "amount_milli_brl": place.gasolineMilli, "currency": "BRL",
             "collected_on": day(4), "state": state, "ibge_code": code]
        }
        let interpretation: [String: Any] = [
            "source": ["kind": "ANP_WEEKLY", "survey_week_start": day(6)], "product": ["fuel": fuel, "unit": unit],
            "condition": ["kind": "STANDARD"],
            "geography": ["level": "MUNICIPALITY", "country": "BR", "uf": state, "ibge_code": code],
            "metric": ["kind": "OBSERVATION_PRICE", "group_by": "STATION", "sort": "ASC"],
            "policy_version": "mex-exploration-v1",
        ]
        let coverage: [String: Any] = [
            "source_observations": found.count, "stations_with_price": found.count, "source_stations": found.count,
            "municipalities": sold ? 1 : 0, "states": sold ? 1 : 0, "unlocated_observations": 0, "sampled": true,
            "national_completeness_claimed": false,
        ]
        return [
            "interpretation": interpretation, "coverage": coverage, "stations": stations, "areas": [Any](),
            "source": ["kind": "ANP_WEEKLY", "survey_week_start": day(6), "survey_week_end": day(1), "revision_id": edition,
                       "published_at": time(20), "source_url": "https://example.com/", "source_checksum": "example"],
            "next_cursor": NSNull(), "generated_at": time(0),
        ]
    }

    // MARK: - Quality and occurrences

    private static func quality(_ route: [String], query: [String: String]) -> [String: Any]? {
        let station = query["station_id"] ?? "", fuel = query["fuel"] ?? FuelProduct.gasolineRegular.wireCode
        switch route {
        case ["summary"]:
            return ["station_id": station, "lease": lease(query["revision_id"] ?? edition),
                    "fuel_cells": [["fuel_product": fuel, "conformity": "CONFORMING", "count": 6, "last_observed": day(40)]],
                    "sample_dimensions": ["available": true, "items": [
                        ["fuel_product": fuel, "samples": 3, "visits": 2, "conforming": 3, "nonconforming": 0, "unresolved": 0,
                         "oldest_observed_on": day(70), "newest_observed_on": day(40), "score_state": "UNAVAILABLE", "score": NSNull()],
                    ]] as [String: Any]]
        case ["assays"]:
            return ["station_id": station, "lease": lease(query["revision_id"] ?? edition), "items": assays(fuel)]
        case ["samples", sample]:
            return ["sample_ref": sample, "lease": lease(query["revision_id"] ?? edition),
                    "assays": assays(FuelProduct.gasolineRegular.wireCode)]
        case ["revisions"]:
            return ["source": "pmqc", "stream": "pmqc-assay-v1", "items": [revision(edition, name: "Outubro de exemplo", isCurrent: true),
                                                                          revision(olderEdition, name: "Setembro de exemplo", isCurrent: false)]]
        case ["revisions", edition], ["revisions", olderEdition]:
            return ["lease": lease(route[1]), "resources": [
                ["url": "https://www.gov.br/anp/exemplo.zip", "sha256": String(repeating: "0", count: 64), "member_name": "exemplo.csv"],
            ]]
        case ["actions"]:
            return ["items": occurrences(), "lease": enforcementLease()]
        case ["actions", "coverage"]:
            return ["observations": 2, "cases": 2, "date_basis": "document_day", "lease": enforcementLease()]
        case ["enforcement", "stations"]:
            return ["items": [["id": "00000000-0000-4000-8000-000000000001", "display_name": "POSTO EXEMPLO CENTRO", "municipality": "SORRISO",
                               "state": "MT", "status": "ACTIVE", "record_count": 1]], "lease": enforcementLease()]
        case ["enforcement", "stations", "coverage"]:
            return ["stations": 1, "records": 1, "lease": enforcementLease()]
        default:
            guard route.count == 2, route[0] == "actions",
                  let record = occurrences().first(where: { $0["id"] as? String == route[1] }) else { return nil }
            return record.merging(["lease": enforcementLease()]) { old, _ in old }
        }
    }

    private static func lease(_ revision: String) -> [String: Any] {
        ["source": "pmqc", "stream": "pmqc-assay-v1", "edition": revision == edition ? "Outubro de exemplo" : "Setembro de exemplo",
         "revision_id": revision, "published_at": time(300), "available": true, "stale": false, "revision_status": "published",
         "provenance_state": "VERIFIED", "is_current_stream": revision == edition]
    }

    private static func enforcementLease() -> [String: Any] {
        lease(edition).merging(["source": "enforcement", "stream": "enforcement-v1"]) { _, new in new }
    }

    private static func revision(_ id: String, name: String, isCurrent: Bool) -> [String: Any] {
        ["revision_id": id, "edition": name, "revision_status": isCurrent ? "published" : "superseded",
         "provenance_state": "VERIFIED", "is_current_stream": isCurrent]
    }

    private static func assays(_ fuel: String) -> [[String: Any]] {
        [("521", "Teor de etanol", "27", "% vol"), ("522", "Aspecto", "Límpido", "")].map { id, name, result, unit in
            ["id": "00000000-0000-4000-8000-000000000" + id, "sample_ref": sample, "assay_ref": name, "observed_on": day(40),
             "fuel_product": fuel, "result_text": result, "unit": unit, "conformity": "CONFORMING"]
        }
    }

    private static func occurrences() -> [[String: Any]] {
        [("531", "company-shaped", "SORRISO", 20), ("532", "other", "CUIABÁ", 45)].map { id, subject, city, age in
            ["id": "00000000-0000-4000-8000-000000000" + id, "native_key": "exemplo-" + id, "source_profile": "anp-enforcement-xlsx-2019-v1",
             "subject_kind": subject, "uf": "MT", "municipality": city, "segment": "Revenda de Combustíveis", "document_day": day(age),
             "date_basis": "document_day", "document_number": "EXEMPLO-" + id, "procedure": "Procedimento de exemplo",
             "result": "Texto inventado que ocupa o lugar do resultado publicado pela ANP.", "evidence_ref": "exemplo:" + id]
        }
    }

    private static func day(_ daysAgo: Int) -> String { String(time(24 * daysAgo).prefix(10)) }
}
#endif
