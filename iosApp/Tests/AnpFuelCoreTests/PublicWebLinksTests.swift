import XCTest
@testable import AnpFuelCore

final class PublicWebLinksTests: XCTestCase {
    func testHelpOpensOnlyCanonicalOperatorPagesWithoutAnIdentityOrAppRoute() throws {
        let support = [
            (PublicWebLinks.terms, "/termos/"),
            (PublicWebLinks.privacy, "/privacidade/"),
            (PublicWebLinks.privacyContact, "/privacidade/#controlador"),
            (PublicWebLinks.deletionGuide, "/excluir-conta/")
        ]
        for (target, path) in support {
            let url = try XCTUnwrap(target)
            XCTAssertEqual(url.absoluteString, "https://abastevo.com.br" + path)
            XCTAssertNil(PublicWebLinks.destination(url))
        }
    }

    func testPortalSlugVectors() {
        // contracts/testdata/share-links/slug-v1.psv
        let vectors = [
            ("ALTA FLORESTA D'OESTE", "alta-floresta-doeste"),
            ("SÃO PAULO", "sao-paulo"),
            ("SAO PAULO", "sao-paulo"),
            ("CUIABÁ", "cuiaba"),
            ("MOGI DAS CRUZES", "mogi-das-cruzes"),
            ("Espigão D’Oeste", "espigao-doeste"),
            ("GUAJARÁ-MIRIM", "guajara-mirim"),
            ("  --Sant'Ana  do  Livramento-- ", "santana-do-livramento"),
            ("Itapajé / Ceará", "itapaje-ceara"),
            ("ÑANDÚ ç Ü", "nandu-c-u"),
            ("JOAO PESSOA", "joao-pessoa"),
            ("João Pessoa", "joao-pessoa"),
            ("Foz do Iguaçu", "foz-do-iguacu"),
            ("SANTA BÁRBARA D'OESTE", "santa-barbara-doeste"),
            ("Biritiba Mirim", "biritiba-mirim"),
            ("", ""),
            ("'’", ""),
        ]
        for (name, expected) in vectors {
            XCTAssertEqual(PublicWebLinks.slug(name), expected)
        }
    }

    func testPublicPathsRoundTripWithoutTrackingOrLocation() throws {
        let base = "https://abastevo.com.br"
        let city = try XCTUnwrap(PublicWebLinks.city(state: "MT", name: "Várzea Grande"))
        XCTAssertEqual(city.absoluteString, base + "/precos/mt/varzea-grande/")
        for prefix in ["", "gasolina-comum/", "gasolina-aditivada/", "gasolina-premium/", "etanol/",
                       "diesel-s10/", "diesel-s500/", "gnv/", "glp/"] {
            let url = try XCTUnwrap(URL(string: base + "/precos/" + prefix + "mt/varzea-grande/"))
            XCTAssertEqual(PublicWebLinks.destination(url), .city(state: "MT", slug: "varzea-grande"))
        }
        let id = "1acf13ae-bf2a-44b2-a6b6-fb31d91a2831"
        let station = try XCTUnwrap(PublicWebLinks.station(id.uppercased()))
        XCTAssertEqual(station.absoluteString, base + "/postos/" + id + "/")
        XCTAssertEqual(PublicWebLinks.destination(station), .station(id))
        XCTAssertNil(PublicWebLinks.station("cnpj:123"))
        XCTAssertNil(PublicWebLinks.city(state: "invalid", name: "São Paulo"))
        XCTAssertNil(PublicWebLinks.city(state: "SP", name: "---"))
    }

    func testRefusesOtherHostsAndAmbiguousPaths() throws {
        for url in ["http://abastevo.com.br/precos/mt/cuiaba", "https://abastevo.com.br.invalid/precos/mt/cuiaba/",
                    "https://abastevo.com.br:9000/precos/mt/cuiaba", "https://a@abastevo.com.br/precos/mt/cuiaba/"] {
            XCTAssertNil(PublicWebLinks.destination(try XCTUnwrap(URL(string: url))))
        }
        for path in ["precos/mt/", "postos/account", "precos/boletim-gasolina/", "precos//mt/cuiaba",
                     "precos/gasolina/mt/cuiaba/", "precos/mt/cuiaba/extra", "precos/mt/cu%2Fiaba", "precos/mt/--",
                     "precos/mt/cuiaba?test=1", "precos/mt/cuiaba#other", "precos/mt/cuiaba//"] {
            XCTAssertNil(PublicWebLinks.destination(try XCTUnwrap(URL(string: "https://abastevo.com.br/" + path))))
        }
    }
}
