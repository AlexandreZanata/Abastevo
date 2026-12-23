import XCTest
@testable import AnpFuelCore

final class DriverPhotoCropTests: XCTestCase {
    func testCenteredAndDraggedFramesReachOnlyTheImageEdges() throws {
        var frame = try XCTUnwrap(DriverPhotoCrop(width: 601, height: 250))
        XCTAssertEqual(frame.pixels, CGRect(x: 176, y: 0, width: 250, height: 250))
        frame.move(dx: 9999, dy: 80, viewport: 210)
        XCTAssertEqual(frame.pixels.minX, 0)
        XCTAssertEqual(frame.pixels.minY, 0)
        frame.move(dx: -9999, dy: -999, viewport: 210)
        XCTAssertEqual(frame.pixels.maxX, 601)
        XCTAssertEqual(frame.pixels.maxY, 250)
    }

    func testZoomLimitsProtectSourceResolutionAndIgnoreBadGestures() throws {
        XCTAssertNil(DriverPhotoCrop(width: 0, height: 3))
        XCTAssertNil(DriverPhotoCrop(width: 3, height: -1))
        var frame = try XCTUnwrap(DriverPhotoCrop(width: 160, height: 800))
        frame.zoomTo(40)
        XCTAssertEqual(frame.zoom, 1.25)
        XCTAssertEqual(frame.pixels.width, 128)
        let before = frame
        frame.move(dx: .nan, dy: 30, viewport: 100)
        frame.move(dx: 40, dy: 30, viewport: 0)
        frame.zoomTo(.infinity)
        XCTAssertEqual(frame, before)
        frame.zoomTo(-1)
        XCTAssertEqual(frame.zoom, 1)
        let tiny = try XCTUnwrap(DriverPhotoCrop(width: 50, height: 30))
        XCTAssertEqual(tiny.maxZoom, 1)
        XCTAssertEqual(tiny.pixels.height, 30)
    }

    func testScaledPanAndPortraitBounds() throws {
        var frame = try XCTUnwrap(DriverPhotoCrop(width: 1024, height: 2048))
        frame.zoomTo(8)
        XCTAssertEqual(frame.zoom, 4)
        frame.move(dx: 50, dy: -100, viewport: 200)
        XCTAssertEqual(frame.pixels, CGRect(x: 320, y: 1024, width: 256, height: 256))
        frame.adjust(horizontal: 2, vertical: -2)
        XCTAssertEqual(frame.pixels, CGRect(x: 768, y: 0, width: 256, height: 256))
    }

    func testBackFromThePreviewReturnsToTheSameCropAndAFailureStaysThere() throws {
        var frame = try XCTUnwrap(DriverPhotoCrop(width: 1024, height: 2048))
        var edit = DriverPhotoEdit<String, String>(source: "picked", frame: frame)
        frame.zoomTo(2)
        edit.use("turned", frame)
        edit.show("ready")
        XCTAssertEqual(edit.picture, "ready")
        XCTAssertTrue(edit.back())
        XCTAssertNil(edit.picture)
        XCTAssertEqual(edit.source, "turned")
        XCTAssertEqual(edit.frame, frame)
        XCTAssertFalse(edit.failed)
        edit.fail()
        XCTAssertTrue(edit.failed)
        XCTAssertEqual(edit.frame, frame)
        edit.use("turned", frame)
        XCTAssertFalse(edit.failed, "the next try starts without the message")
        XCTAssertFalse(edit.back(), "the crop itself leads back to the profile")
    }
}
