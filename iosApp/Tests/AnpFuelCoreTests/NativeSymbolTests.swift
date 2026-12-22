#if canImport(UIKit)
import UIKit
import XCTest
@testable import AnpFuelCore

final class NativeSymbolTests: XCTestCase {
    @MainActor
    func testEveryActionResolvesOnTheSimulator() {
        for (action, symbol) in NativeSymbol.actions {
            XCTAssertNotNil(UIImage(systemName: symbol), "\(action) needs an available iOS symbol")
        }
    }
}
#endif
