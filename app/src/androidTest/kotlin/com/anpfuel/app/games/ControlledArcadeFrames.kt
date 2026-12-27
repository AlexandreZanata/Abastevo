package com.anpfuel.app.games

import android.view.Choreographer

/**
 * BUC-GME-M02. Supply a display timestamp only when the test requests a frame.
 * Input, lifecycle, collision, phase changes and drawing all go through the real ArcadeView.
 * Screenshot compression and Compose synchronization consume no game time.
 */
internal class ControlledArcadeFrames : ArcadeFrames {
    private var next: Choreographer.FrameCallback? = null
    private var timeNanos = 0L

    override fun post(callback: Choreographer.FrameCallback) {
        check(next == null) { "A frame is already scheduled" }
        next = callback
    }

    override fun remove(callback: Choreographer.FrameCallback) {
        if (next === callback) next = null
    }

    fun advanceUntil(view: ArcadeView, condition: ArcadeView.() -> Boolean) {
        // All proof steps are shorter than four seconds of simulation at 60 Hz.
        repeat(240) {
            if (condition(view)) return
            check(next === view) { "Expected the running view to schedule a frame at tick ${view.session.simulation.tick}" }
            next = null
            timeNanos += 16_666_667L
            view.doFrame(timeNanos)
        }
        check(condition(view)) { "Condition not reached at tick ${view.session.simulation.tick}" }
    }

    fun assertIdle() {
        check(next == null) { "A paused or finished game must have no pending frame" }
    }
}
