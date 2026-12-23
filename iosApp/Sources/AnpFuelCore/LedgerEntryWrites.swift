import Foundation

/// Changes to the local ledger and garage. The app shows the new snapshot only after its write succeeded, so an
/// entry that is on screen is also on the phone.
extension PersistedAppSnapshot {
    /// The same snapshot with a new entry on top, or with the changed entry in its place.
    public func storing(_ record: LedgerEntryRecord) -> PersistedAppSnapshot {
        var next = self
        if let index = next.ledgerEntries.firstIndex(where: { $0.id == record.id }) {
            next.ledgerEntries[index] = record
        } else {
            next.ledgerEntries.insert(record, at: 0)
        }
        return next
    }

    public func removing(_ record: LedgerEntryRecord) -> PersistedAppSnapshot {
        var next = self
        next.ledgerEntries.removeAll { $0.id == record.id && $0.kind == record.kind }
        return next
    }

    /// The garage without these vehicles, and the ones that really left it. A vehicle with an open shift stays,
    /// and the entries of a removed one stay too.
    public func removingVehicles(_ ids: Set<String>) -> (snapshot: PersistedAppSnapshot, removed: Set<String>) {
        let removed = Set(vehicles.map(\.id).filter { ids.contains($0) && !hasOpenShift(vehicleId: $0) })
        var next = self
        next.vehicles.removeAll { removed.contains($0.id) }
        return (next, removed)
    }
}

extension LedgerEntryForm {
    /// Builds the record and hands the new snapshot to `write`. False from `write` is a refusal, so the form stays open.
    public func save(
        id: String, in snapshot: PersistedAppSnapshot, timezone: String, write: (PersistedAppSnapshot) -> Bool
    ) -> Result<LedgerEntryRecord, LedgerFormError> {
        build(id: id, vehicles: snapshot.vehicles, timezone: timezone).flatMap { record in
            write(snapshot.storing(record)) ? .success(record) : .failure(.notSaved)
        }
    }

    /// Why this kind cannot be registered for a vehicle, known before anything is typed.
    public static func refusal(of kind: LedgerEntryKind, for propulsion: Propulsion) -> LedgerFormError? {
        switch kind {
        case .refuel: return propulsion.supportsFuel ? nil : .refuelUnavailable
        case .charge: return propulsion.supportsElectric ? nil : .chargeUnavailable
        case .expense, .odometer: return nil
        }
    }
}
