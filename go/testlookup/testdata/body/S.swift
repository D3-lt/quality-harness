import XCTest
import Testing

final class FooTests: XCTestCase {
    func testOne() {
        XCTAssertEqual("a}", "a}")
        let s = "interp \(1 + 2) end"
        _ = s
    }
}

@Test func swiftTesting() {
    #expect(1 == 1)
}

@Test("named", .tags(.x)) func second() { #expect("\"") }
