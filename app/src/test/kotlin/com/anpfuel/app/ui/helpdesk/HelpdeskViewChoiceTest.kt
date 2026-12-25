package com.anpfuel.app.ui.helpdesk

import com.anpfuel.domain.helpdesk.HelpdeskView
import com.anpfuel.domain.helpdesk.HelpdeskViewStore
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

class HelpdeskViewChoiceTest {

    private class Store(var view: HelpdeskView = HelpdeskView.CONVERSA) : HelpdeskViewStore {
        var saves = 0

        override fun load() = view

        override fun save(view: HelpdeskView) {
            saves++
            this.view = view
        }
    }

    @Test
    fun `starts with the view kept on the device`() {
        assertEquals(HelpdeskView.CONVERSA, HelpdeskViewChoice(Store()).view.value)
        assertEquals(HelpdeskView.PROTOCOLO, HelpdeskViewChoice(Store(HelpdeskView.PROTOCOLO)).view.value)
    }

    @Test
    fun `a choice is shown on every screen and remembered`() {
        val store = Store()
        val choice = HelpdeskViewChoice(store)
        val list = HelpdeskViewSwitchViewModel(choice)
        val thread = HelpdeskViewSwitchViewModel(choice)

        list.choose(HelpdeskView.PROTOCOLO)
        list.choose(HelpdeskView.PROTOCOLO)

        assertEquals(HelpdeskView.PROTOCOLO, thread.view.value)
        assertEquals(HelpdeskView.PROTOCOLO, store.view)
        assertEquals(1, store.saves)
        assertEquals(HelpdeskView.PROTOCOLO, HelpdeskViewChoice(store).view.value)
    }
}
