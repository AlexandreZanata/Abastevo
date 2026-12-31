#if canImport(UIKit)
import SwiftUI
import UIKit

/// From the visible top left of the table, in units of the drawing.
struct GameTouch {
    let point: CGPoint
    let way: CGSize
    let time: TimeInterval
    var dragging: Bool
}

enum GameTouchMove {
    case waiting, dragging, ignored, played
}

/// A thumb may rest on the table while another finger plays. Only a drag or a tap commits a finger.
/// The other fingers then do nothing, even when they leave the table. A button of the page does the same to them.
struct GameTouches<Finger>: UIViewRepresentable {
    let unit: CGFloat
    let begin: (CGPoint, TimeInterval) -> Finger?
    let move: (inout Finger, GameTouch) -> GameTouchMove
    let lift: (Finger, GameTouch) -> Void
    /// A button was used while this finger was on the table. True when the finger may still do something.
    var stays: (inout Finger) -> Bool = { _ in false }
    var cancel: () -> Void = {}

    func makeUIView(context: Context) -> Pad {
        let pad = Pad()
        pad.isMultipleTouchEnabled = true
        return pad
    }

    func updateUIView(_ pad: Pad, context: Context) {
        pad.reader = self
        context.environment.gameHands.rest = { [weak pad] in pad?.rest() }
    }

    static func dismantleUIView(_ pad: Pad, coordinator: Void) { pad.clear() }

    final class Pad: UIView {
        var reader: GameTouches?
        private var fingers: [ObjectIdentifier: (start: CGPoint, finger: Finger)] = [:]
        private var active: ObjectIdentifier?

        private func point(_ touch: UITouch, _ unit: CGFloat) -> CGPoint {
            let at = touch.location(in: self)
            return CGPoint(x: at.x / unit, y: at.y / unit)
        }

        override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
            guard active == nil, let reader else { return }
            for touch in touches {
                let start = point(touch, reader.unit)
                if let finger = reader.begin(start, touch.timestamp) { fingers[ObjectIdentifier(touch)] = (start, finger) }
            }
        }

        override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent?) { follow(touches, ending: false) }
        override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent?) { follow(touches, ending: true) }

        private func follow(_ touches: Set<UITouch>, ending: Bool) {
            guard let reader else { return }
            for touch in touches {
                let id = ObjectIdentifier(touch)
                guard var contact = fingers.removeValue(forKey: id) else { continue }
                let at = point(touch, reader.unit)
                let way = CGSize(width: at.x - contact.start.x, height: at.y - contact.start.y)
                var step = GameTouch(point: at, way: way, time: touch.timestamp, dragging: active == id)
                switch reader.move(&contact.finger, step) {
                case .ignored: continue
                case .played: // A quick swipe has already dropped the load.
                    fingers.removeAll()
                    active = nil
                    return
                case .dragging:
                    step.dragging = true
                    active = id
                    fingers.removeAll()
                case .waiting: break
                }
                if ending {
                    fingers.removeAll()
                    active = nil
                    reader.lift(contact.finger, step)
                    return
                }
                fingers[id] = contact
            }
        }

        override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent?) {
            for touch in touches {
                let id = ObjectIdentifier(touch)
                if id == active { clear() } else { fingers[id] = nil }
            }
        }

        /// A drag goes on.
        func rest() {
            for (id, var contact) in fingers where id != active {
                fingers[id] = reader?.stays(&contact.finger) == true ? contact : nil
            }
        }

        func clear() {
            fingers.removeAll()
            guard active != nil else { return }
            active = nil
            reader?.cancel()
        }
    }
}
#endif
