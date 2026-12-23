import Foundation

/// Decoder of `RoadCostWeatherAlerts`. An unreadable row is left out, never repaired.
enum WeatherAlertWire {
    static let budget = 256 * 1024

    private struct Row: Decodable {
        let id: String
        let event: String
        let severity: WeatherSeverity
        let startsAt: String
        let endsAt: String
        let risks: [String]?
        let instructions: [String]?
        let sourceUrl: String?

        var alert: WeatherAlert? {
            guard let id = WeatherAlertWire.text(id, max: 100), let event = WeatherAlertWire.text(event, max: 160),
                  let start = LedgerTime.parse(startsAt), let end = LedgerTime.parse(endsAt) else { return nil }
            return WeatherAlert(
                id: id, event: event, severity: severity, startsAt: start, endsAt: end,
                risks: WeatherAlertWire.texts(risks), instructions: WeatherAlertWire.texts(instructions),
                sourceUrl: sourceUrl.flatMap(WeatherAlertWire.instituteLink)
            )
        }
    }

    private struct Item: Decodable {
        let row: Row?
        init(from decoder: Decoder) throws { row = try? Row(from: decoder) }
    }

    private struct Envelope: Decodable {
        let source: String
        let alerts: [Item]
    }

    private static func text(_ value: String, max: Int) -> String? {
        let clean = value.trimmingCharacters(in: .whitespacesAndNewlines)
        return clean.isEmpty || clean.count > max ? nil : clean
    }

    private static func texts(_ values: [String]?) -> [String] {
        (values ?? []).prefix(20).compactMap { value in
            let clean = value.trimmingCharacters(in: .whitespacesAndNewlines)
            return clean.isEmpty ? nil : String(clean.prefix(1_000))
        }
    }

    /// The detail opens this link, so it can only be INMET's own site.
    static func instituteLink(_ value: String) -> URL? {
        guard value.count <= 300, let parts = URLComponents(string: value), parts.scheme?.lowercased() == "https",
              parts.user == nil, parts.password == nil, let host = parts.host?.lowercased(),
              host == "inmet.gov.br" || host.hasSuffix(".inmet.gov.br") else { return nil }
        return parts.url
    }

    static func alerts(_ data: Data) throws -> [WeatherAlert] {
        guard data.count <= budget else { throw HttpClientError.oversizedResponse }
        guard let answer = try? AbastevoHttpClient.publicDecoder().decode(Envelope.self, from: data),
              answer.source == "INMET", answer.alerts.count <= 50 else { throw HttpClientError.invalidJson }
        return answer.alerts.compactMap { $0.row?.alert }
    }
}

extension AbastevoHttpClient {
    /// B-BR-ROAD-09: the INMET alerts of one municipality. Only its public IBGE code travels, without session or location.
    public func weatherAlerts(municipalityCode: String) async throws -> [WeatherAlert] {
        guard municipalityCode.range(of: #"\A[0-9]{7}\z"#, options: .regularExpression) != nil else {
            throw HttpClientError.invalidRequest
        }
        let data = try await publicRead(
            path: "/v1/road-costs/weather-alerts", query: [URLQueryItem(name: "municipality", value: municipalityCode)],
            maxBytes: WeatherAlertWire.budget
        )
        return try WeatherAlertWire.alerts(data)
    }
}
