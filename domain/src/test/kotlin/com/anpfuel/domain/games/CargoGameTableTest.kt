package com.anpfuel.domain.games

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class CargoGameTableTest {
    @Test fun `the field fills the truck and the whole table stays`() {
        assertEquals(CargoBox(48f, 72f, 315f, 490f), CargoTable.FIELD)
        assertEquals(CargoTable.CENTER, CargoTable.FIELD.x + CargoTable.FIELD.width / 2)
        assertEquals(CargoPoint(48f, 72f), CargoTable.place(CargoCell(0, 0)))
        assertEquals(CargoPoint(328f, 527f), CargoTable.place(CargoCell(13, 8)))
        assertEquals(GameTableFit(1f, true), GameTableFit.of(412f, 634f, CargoTable.TITLE, CargoTable.BOARD))
    }

    @Test fun `the next piece stands against the right side, centred in the height`() {
        assertEquals(listOf(CargoPoint(46f, 0f), CargoPoint(69f, 0f), CargoPoint(46f, 23f), CargoPoint(69f, 23f)), CargoTable.next(CargoPiece.O4))
        assertEquals(listOf(0f, 23f, 46f, 69f).map { CargoPoint(it, 11.5f) }, CargoTable.next(CargoPiece.I4))
    }

    @Test fun `the sign takes a touch in 48 units or more`() {
        assertTrue(CargoTable.touchesSign(205.5f, 609f))
        assertTrue(CargoTable.touchesSign(110f, 585f) && CargoTable.touchesSign(300f, 633f))
        assertFalse(CargoTable.touchesSign(205.5f, 561f) || CargoTable.touchesSign(60f, 609f) || CargoTable.touchesSign(205.5f, 640f))
    }

    /** The position of the approved page: a piece at row 4 whose landing place is row 11. */
    @Test fun `lanes go from the piece to its landing place`() {
        val page = position(CargoPiece.L4, turn = 2, row = 4, column = 3, lines = listOf("....1....", "........."))
        assertEquals(11, page.landingRow)
        assertEquals(
            listOf(CargoBox(153f, 282f, 35f, 175f), CargoBox(188f, 247f, 35f, 210f), CargoBox(223f, 247f, 35f, 210f)),
            CargoTable.lanes(page),
        )
        assertEquals(emptyList<CargoBox>(), CargoTable.lanes(page.act(CargoAction.DROP)!!))
        assertEquals(emptyList<CargoBox>(), CargoTable.lanes(position(CargoPiece.I4, turn = 1, row = 9)))
    }

    @Test fun `the outline runs just inside the piece`() {
        val square = CargoTable.outline(listOf(CargoCell(0, 0), CargoCell(0, 1), CargoCell(1, 0), CargoCell(1, 1)))
        assertEquals(listOf(CargoPoint(50f, 74f), CargoPoint(116f, 74f), CargoPoint(116f, 140f), CargoPoint(50f, 140f)), square.map { it.corner })
        assertEquals(CargoCorner(CargoPoint(50f, 80f), CargoPoint(50f, 74f), CargoPoint(56f, 74f)), square.first())
        for (piece in CargoPiece.entries) for (turn in 0..3) {
            val corners = CargoTable.outline(piece.cells(turn))
            assertEquals(when (piece) { CargoPiece.I3, CargoPiece.I4, CargoPiece.O4 -> 4; CargoPiece.L3, CargoPiece.L4, CargoPiece.J4 -> 6; else -> 8 }, corners.size)
        }
        assertEquals(emptyList<CargoCorner>(), CargoTable.outline(emptyList()))
    }
}
