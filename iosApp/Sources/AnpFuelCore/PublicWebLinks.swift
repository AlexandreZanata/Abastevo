import Foundation

/// B-BR-SHARE-01–05. Only public, canonical portal paths can become navigation.
public enum PublicWebLinks {
    public enum Destination: Equatable, Sendable {
        case city(state: String, slug: String)
        case station(String)
    }

    private static let origin = "https://abastevo.com.br"
    public static let terms = URL(string: origin + "/termos/")
    public static let privacy = URL(string: origin + "/privacidade/")
    public static let privacyContact = URL(string: origin + "/privacidade/#controlador")
    public static let deletionGuide = URL(string: origin + "/excluir-conta/")

    private static let fuels: Set<String> = [
        "gasolina-comum", "gasolina-aditivada", "gasolina-premium", "etanol",
        "diesel-s10", "diesel-s500", "gnv", "glp"
    ]

    static func slug(_ value: String) -> String {
        var result = ""
        var pendingDash = false
        for char in value.decomposedStringWithCanonicalMapping.unicodeScalars {
            if char.properties.generalCategory == .nonspacingMark || char == "'" || char == "’" { continue }
            switch char.value {
            case 48...57, 65...90, 97...122:
                if pendingDash && !result.isEmpty { result += "-" }
                result += String(char).lowercased()
                pendingDash = false
            default:
                pendingDash = true
            }
        }
        return result
    }

    public static func city(state: String, name: String) -> URL? {
        let path = slug(name)
        guard BrazilianState(rawValue: state.uppercased()) != nil, !path.isEmpty else { return nil }
        return URL(string: "\(origin)/precos/\(state.lowercased())/\(path)/")
    }

    public static func station(_ id: String) -> URL? {
        guard let uuid = UUID(uuidString: id), uuid.uuidString.lowercased() == id.lowercased() else { return nil }
        return URL(string: "\(origin)/postos/\(id.lowercased())/")
    }

    public static func destination(_ url: URL) -> Destination? {
        guard let parts = URLComponents(url: url, resolvingAgainstBaseURL: false),
              parts.scheme == "https", parts.host == "abastevo.com.br", parts.port == nil,
              parts.user == nil, parts.password == nil, parts.query == nil, parts.fragment == nil,
              parts.percentEncodedPath.hasPrefix("/") else { return nil }
        var path = String(parts.percentEncodedPath.dropFirst())
        if path.hasSuffix("/") { path.removeLast() }
        let items = path.components(separatedBy: "/")
        if items.count == 2, items[0] == "postos", station(items[1]) != nil {
            return .station(items[1].lowercased())
        }
        guard items.first == "precos", items.count == 3 || (items.count == 4 && fuels.contains(items[1])),
              let name = items.last, !name.isEmpty, name == slug(name) else { return nil }
        let state = items[items.count - 2].uppercased()
        guard BrazilianState(rawValue: state) != nil else { return nil }
        return .city(state: state, slug: name)
    }
}
