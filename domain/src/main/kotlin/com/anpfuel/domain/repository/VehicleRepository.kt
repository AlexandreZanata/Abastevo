package com.anpfuel.domain.repository

import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.valueobject.DomainId

/**
 * Port for local vehicle profiles (UC-010).
 */
interface VehicleRepository {

    suspend fun listAll(): List<Vehicle>

    suspend fun findById(id: DomainId): Vehicle?

    suspend fun save(vehicle: Vehicle)

    /** Refuse deletion with [VehicleInUseByShift] while any local shift still needs this vehicle. */
    suspend fun delete(id: DomainId)

    suspend fun count(): Int
}

/** Local vehicles are shared across sessions. Never expose the shift or its owner. */
class VehicleInUseByShift : DomainException("vehicle-in-use-by-shift")
