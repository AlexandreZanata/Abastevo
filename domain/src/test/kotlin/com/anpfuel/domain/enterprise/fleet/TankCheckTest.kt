package com.anpfuel.domain.enterprise.fleet

import com.anpfuel.domain.enterprise.fueling.FuelUnit
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class TankCheckTest {
    @Test fun `only compatible capacities are comparable and tanks remain separate`() {
        val main = ReferenceTank(1, TankRole.MAIN, 80_000, FuelUnit.L, listOf("DIESEL_S10"))
        val spare = ReferenceTank(2, TankRole.AUXILIARY, 20_000, FuelUnit.L, listOf("DIESEL_S10"))
        val unknown = ReferenceTank(3, TankRole.MAIN, null, FuelUnit.M3, listOf("GNV"))
        assertFalse(main.aboveCapacity(50_000, FuelUnit.L))
        assertTrue(spare.aboveCapacity(50_000, FuelUnit.L))
        assertFalse(spare.aboveCapacity(50_000, FuelUnit.M3))
        assertFalse(unknown.aboveCapacity(Long.MAX_VALUE, FuelUnit.M3))
        assertFalse(main.aboveCapacity(80_000, FuelUnit.L))
    }
}
