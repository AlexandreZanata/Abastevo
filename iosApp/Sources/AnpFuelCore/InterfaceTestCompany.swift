#if DEBUG && targetEnvironment(simulator)
import Foundation

/// An invented account and company for the interface tests. No record of it leaves the simulator.
public extension InterfaceTestData {
    static let companyArgument = "-AbastevoInterfaceTestCompany"
    static let employeeId = "00000000-0000-4000-8000-000000000403"
    static let truckId = "00000000-0000-4000-8000-000000000405"
    static let carId = "00000000-0000-4000-8000-000000000406"
    private static let membershipId = "00000000-0000-4000-8000-000000000402"

    static var showsCompany: Bool { isActive && ProcessInfo.processInfo.arguments.contains(companyArgument) }

    /// A signed-in account kept in memory only. The tokens are plain words no server accepts.
    static func secretStore(now: Date = Date()) -> IosKeychainSecretStore? {
        guard showsCompany else { return nil }
        let store = IosKeychainSecretStore(service: "com.anpfuel.app.interface-test", useMemoryOnly: true)
        let end = Int64(now.timeIntervalSince1970) + 86_400
        try? store.save(PortableAuth.Session(
            familyId: "00000000-0000-4000-8000-000000000400", accountId: "00000000-0000-4000-8000-000000000401",
            accessToken: "example-access", refreshToken: "example-refresh", accessExpiresAt: end, absoluteExpiresAt: end
        ))
        try? store.saveKey(AuthKeyBackup(username: "motorista-exemplo", accountKey: "EXAMPLEKEY000000"))
        return store
    }

    static var usesPilotFixture: Bool {
        showsCompany && ProcessInfo.processInfo.arguments.contains("-AbastevoInterfaceTestPilot")
    }

    static var companies: [EnterpriseContextSummary] {
        [
            EnterpriseContextSummary(
                organizationId: "00000000-0000-4000-8000-000000000411", membershipId: membershipId, name: "Transportadora Exemplo",
                status: EnterpriseOrganizationStatus(state: .active, reason: nil), dataMode: usesPilotFixture ? .pilot : .synthetic
            ),
            EnterpriseContextSummary(
                organizationId: "00000000-0000-4000-8000-000000000412", membershipId: "00000000-0000-4000-8000-000000000413",
                name: "Oficina Exemplo", status: EnterpriseOrganizationStatus(state: .suspended, reason: .billing)
            ),
        ]
    }

    static let suspendedCompany = "Frota Exemplo"

    /// The company's vehicles and one mission, as the server would have sent them.
    static func company(_ partition: EnterprisePartition, received: EnterpriseMissionClock) -> EnterprisePartitionSnapshot {
        let enrollment = EnterpriseEnrollment(
            membershipId: membershipId, enrollmentId: "00000000-0000-4000-8000-000000000404", revision: 1
        )
        let now = received.wallMillis
        var snapshot = EnterprisePartitionSnapshot(partition: partition, membershipId: membershipId)
        snapshot.companyMode = usesPilotFixture ? .pilot : .synthetic
        snapshot.enrollment = enrollment
        if !usesPilotFixture {
            let policy = #"{"revision":2,"policy":"EXPECTED","notice_version":"exemplo.2","notice_in_force_at":"2026-11-01T12:00:00Z","data_mode":"SYNTHETIC"}"#
            snapshot.trackingPolicy = try? EnterpriseTrackingPolicy.parse(
                Data(policy.utf8), readAtMillis: now, membershipId: membershipId, enrollmentId: enrollment.enrollmentId
            )
        }
        snapshot.reference = EnterpriseReferenceCache(
            membershipId: membershipId, enrollmentId: enrollment.enrollmentId, revision: 1, cursor: "example",
            confirmedAt: EnterpriseValues.formatInstant(epochMillis: now), forbidden: false,
            assets: [
                vehicle(truckId, name: "Caminhão exemplo", fleet: "12", plate: "EXE1A23", products: ["DIESEL_S10", "ARLA_32"], meter: 1, now: now),
                vehicle(carId, name: "Utilitário exemplo", fleet: "27", plate: "EXE4B56", products: ["GASOLINE_REGULAR", "ETHANOL"], meter: 2, now: now),
            ],
            receivedAtMillis: now
        )
        let mission = EnterpriseMissionItem(
            id: "00000000-0000-4000-8000-000000000431", unitId: "00000000-0000-4000-8000-000000000432", assetId: carId,
            employeeId: employeeId, title: "Entrega de peças", startsAt: EnterpriseValues.formatInstant(epochMillis: now + 3_600_000),
            endsAt: EnterpriseValues.formatInstant(epochMillis: now + 10_800_000), state: .assigned, revision: 1, answer: nil,
            plan: EnterpriseMissionPlan(
                destinationText: "Filial Modelo, Avenida Modelo, 900", destinationUnitId: nil, reason: "Reposição de estoque",
                load: .cargo, cargo: "Duas caixas", passengers: nil
            )
        )
        snapshot.missionInbox = try? EnterpriseMissionInbox(
            membershipId: membershipId, enrollmentId: enrollment.enrollmentId, employeeId: employeeId,
            page: EnterpriseMissionPage(items: [mission], truncated: false), received: received
        )
        return snapshot
    }

    private static func vehicle(
        _ id: String, name: String, fleet: String, plate: String, products: [String], meter: Int, now: Int64
    ) -> EnterpriseReferenceAsset {
        EnterpriseReferenceAsset(
            id: id, revision: 1, kind: "VEHICLE", usageBasis: "DISTANCE", state: "ACTIVE", name: name, fleetNumber: fleet, plate: plate,
            products: products,
            meters: [EnterpriseReferenceMeter(
                id: "00000000-0000-4000-8000-00000000042\(meter)", kind: .odometer, modulus: nil,
                segmentId: "00000000-0000-4000-8000-00000000044\(meter)",
                installedAt: EnterpriseValues.formatInstant(epochMillis: now - 31_536_000_000)
            )],
            assignmentKind: "PRIMARY", assignmentValidTo: nil
        )
    }

    /// The open trip's route, a document about to expire and a fueling authorization.
    static func tripField(_ tripId: String, nowMillis: Int64) -> EnterpriseTripField? {
        let request = "00000000-0000-4000-8000-000000000451"
        let place = "00000000-0000-4000-8000-000000000452"
        let until = nowMillis / 1_000 + 172_800
        let body = #"""
        {"schema_version":1,"request_id":"\#(request)","membership_id":"\#(membershipId)","enrollment_id":"\#(request)","field":{
        "trip_id":"\#(tripId)","plan":{"id":"\#(place)","revision":1,"owner_kind":"TRIP","owner_id":"\#(tripId)","waypoints":[
        {"sequence":1,"label":"Pátio Exemplo","source":"ORGANIZATION_PLACE","place_id":"\#(place)","lat_e7":-125425000,"lon_e7":-557114000},
        {"sequence":2,"label":"Filial Modelo","source":"COORDINATES","lat_e7":-125600000,"lon_e7":-557300000},
        {"sequence":3,"label":"Portão do cliente","source":"TEXT_ONLY","lat_e7":0,"lon_e7":0}],
        "avoid_toll":true,"avoid_motorway":false,"avoid_ferry":true,"avoid_unpaved":false,"heavy_asset_notice":true,
        "planned_distance_metres":null,"planned_distance_source":null,"updated_at":"2026-12-15T10:00:00+00:00"},
        "expired":0,"due_soon":1,"nearest_days":12,"open_maintenance":1,"voucher":{"id":"\#(place)","product":"DIESEL_S10","unit":"L",
        "max_quantity_milli":200000,"max_centavos":125000,"valid_until":\#(until),"state":"ISSUED"}}}
        """#
        return try? EnterpriseTripFieldWire.parse(
            Data(body.utf8), requestId: request, membershipId: membershipId, enrollmentId: request, tripId: tripId
        )
    }

    static func checklist(assetId: String, context: String, nowMillis: Int64) -> EnterpriseChecklistApplicable {
        EnterpriseChecklistApplicable(
            assetId: assetId, context: context, required: true, templateId: "00000000-0000-4000-8000-000000000441",
            name: "Inspeção diária", version: 1,
            items: [
                EnterpriseChecklistItem(position: 1, label: "Freios funcionam", critical: true, optional: false, photoOnNotOk: false),
                EnterpriseChecklistItem(position: 2, label: "Pneus calibrados", critical: false, optional: false, photoOnNotOk: false),
                EnterpriseChecklistItem(position: 3, label: "Carga amarrada", critical: false, optional: true, photoOnNotOk: false),
            ],
            policyRevision: 1, policyMode: "WARN", evaluatedAtMillis: nowMillis, validitySeconds: 3_600
        )
    }

    /// The company still holds the problem report, and refused the separate reading after its review.
    static func reviewed(_ held: EnterprisePartitionSnapshot, nowMillis: Int64) -> EnterprisePartitionSnapshot {
        guard let enrollment = held.enrollment else { return held }
        var snapshot = held
        let time = EnterpriseValues.formatInstant(epochMillis: nowMillis)
        let receipts = held.queue.filter { $0.status == .pending && ($0.kind == .incident || $0.kind == .meterReading) }.map { item in
            EnterpriseAcknowledgement(
                operationId: item.id, payloadDigest: item.operation.payloadDigest, result: .acceptedForReview, code: "PERMISSION_CHANGED",
                entityRevision: nil, receivedAt: time, reviewItemId: EnterpriseValues.newId(), warnings: []
            )
        }
        EnterpriseQueue.apply(receipts, to: &snapshot, nowMillis: nowMillis)
        let readings = snapshot.queue.filter { $0.kind == .meterReading }.compactMap { $0.reviewExpectation(enrollment) }
        let answers = readings.map { reading -> EnterpriseReviewResolution? in
            EnterpriseReviewResolution(
                operationId: reading.operationId, payloadDigest: reading.payloadDigest, reviewItemId: reading.reviewItemId,
                resolutionId: EnterpriseValues.newId(), outcome: .refused, reason: "O valor não confere com a foto do painel.",
                resolvedAt: time, entityRevision: nil
            )
        }
        EnterpriseQueue.applyReviews(answers, for: readings, to: &snapshot, nowMillis: nowMillis)
        return snapshot
    }

    /// A fueling the company returned, with the values it holds now.
    static func returnedFueling(_ fact: EnterpriseFuelingFact, nowMillis: Int64) -> EnterpriseFuelingAuthorReview {
        EnterpriseFuelingAuthorReview(
            fuelingId: fact.id, state: .returned, revision: 1, sequence: 2, reason: "O total não confere com a nota.",
            recordedAt: EnterpriseValues.formatInstant(epochMillis: nowMillis),
            values: EnterpriseFuelingAuthorReview.Values(
                product: fact.product, quantityMilli: fact.quantityMilli, paidCentavos: fact.paidCentavos, fill: fact.fill
            )
        )
    }

    /// The finished trip that the company returned, so its page shows the reason and the way to add a note.
    static func returnedTrip(_ tripId: String, revision: Int64, nowMillis: Int64) -> EnterpriseTripAuthorReview {
        EnterpriseTripAuthorReview(
            tripId: tripId, state: .returned, revision: revision, sequence: 2, reason: "Explique a parada fora da rota.",
            recordedAt: EnterpriseValues.formatInstant(epochMillis: nowMillis)
        )
    }

    /// What the invented company still owes the invented member, read by the same rules as a real answer.
    static func reimbursements(history: Bool) throws -> EnterpriseReimbursementPage {
        func cost(_ number: Int, _ category: String, day: String, due: Int, paid: Int, state: String) -> [String: Any] {
            [
                "expense_id": "00000000-0000-4000-8000-00000000046\(number)", "source": category == "FUEL" ? "FUELING" : "DIRECT",
                "category": category, "asset_id": truckId, "reporting_day": day, "employee_id": employeeId,
                "employee_name": "Motorista exemplo", "state": state, "revision": 1, "due_centavos": String(due),
                "paid_centavos": String(paid), "remaining_centavos": String(max(0, due - paid)),
            ]
        }
        var rows = [
            cost(1, "TOLL", day: "2026-12-18", due: 2_480, paid: 0, state: "OPEN"),
            cost(2, "FUEL", day: "2026-12-15", due: 110_500, paid: 60_000, state: "PARTIALLY_SETTLED"),
        ]
        if history { rows.append(cost(3, "PARKING", day: "2026-12-02", due: 1_800, paid: 1_800, state: "SETTLED")) }
        return try EnterpriseReimbursementWire.page(
            ["items": rows, "open_records": 2, "open_centavos": "52980", "next_cursor": "", "data_mode": "SYNTHETIC"],
            employeeId: employeeId, history: history
        )
    }

    private static func noticeRow(_ number: Int, _ kind: String, _ params: [String: Any], isRead: Bool) -> [String: Any] {
        [
            "id": "00000000-0000-4000-8000-00000000047\(number)", "kind": kind, "template": kind, "params": params, "link_path": NSNull(),
            "created_at": "2026-12-1\(9 - number)T12:00:00Z", "read_at": isRead ? "2026-12-19T13:00:00Z" as Any : NSNull(),
        ]
    }

    static func notices(unreadOnly: Bool) throws -> EnterpriseNoticePage {
        var rows = [
            noticeRow(1, "exp.reimbursement.changed", ["change": "PAYMENT"], isRead: false),
            noticeRow(2, "appr.record.decided", ["record": "FUELING", "outcome": "RETURNED"], isRead: false),
        ]
        if !unreadOnly {
            rows.append(noticeRow(3, "data.watch.changed", ["change": "DECREASE", "source": "ANP", "survey_end": "2026-12-12"], isRead: true))
        }
        return try EnterpriseNoticeWire.page(["notices": rows, "next_cursor": "", "data_mode": "SYNTHETIC"], unreadOnly: unreadOnly)
    }

    static func readNotice(_ id: String) throws -> EnterpriseNotice {
        guard let known = try notices(unreadOnly: false).items.first(where: { $0.id == id }),
              let read = EnterpriseNotice(id: known.id, subject: known.subject, createdAtMillis: known.createdAtMillis,
                                          readAtMillis: known.createdAtMillis + 60_000) else { throw EnterpriseAccessError.unavailable }
        return read
    }

    /// A synthetic completed trip exercised through the real journal and without a location source.
    static func withTrackingHistory(_ held: EnterprisePartitionSnapshot) -> EnterprisePartitionSnapshot {
        guard let index = held.trips.firstIndex(where: { $0.finishOperationId != nil }),
              let enrollment = held.enrollment, let end = held.trips[index].finishedAtMillis,
              let finishId = held.trips[index].finishOperationId else { return held }
        let trip = held.trips[index]
        func envelope(at: Int64) -> EnterpriseEnvelope {
            EnterpriseEnvelope(partition: held.partition, membershipId: held.membershipId,
                               enrollmentId: enrollment.enrollmentId, operationId: EnterpriseValues.newId(),
                               declared: .at(epochMillis: at, zone: .current))
        }
        var result = held
        result.trips[index].finishOperationId = nil
        result.trips[index].finishedAtMillis = nil
        do {
            let first = try result.queueTracking(
                .action(resume: false, origin: .tripScreen, permission: .approximate, visible: true),
                tripId: trip.id, envelope: envelope(at: trip.startedAtMillis), summary: "Rastreamento de exemplo"
            )
            guard let run = result.trackingRun(tripId: trip.id) else { return held }
            let point = EnterpriseTrackingSampler.Observation(latitude: 0, longitude: 0, accuracy: 800, speed: nil,
                                                               bearing: nil, mock: false, elapsedMillis: 1_000)
            try result.sampleTracking(run: run, bootId: "simulator", report: point, nowElapsed: 1_000,
                                      nowWall: trip.startedAtMillis, granted: .approximate, visible: true,
                                      economy: false, summary: "Exemplo")
            guard let batch = try result.sealTracking(tripId: trip.id, now: end, force: true, summary: "Lote de exemplo")
            else { return held }
            let stop = try result.queueTracking(.event(.interrupt, .permissionRevoked), tripId: trip.id,
                                                envelope: envelope(at: end), summary: "Interrupção de exemplo")
            result.trips[index].finishOperationId = finishId
            result.trips[index].finishedAtMillis = end
            try result.followTracking(tripId: trip.id, envelope: envelope(at: end), summary: "Encerramento de exemplo")
            let receipts = [first, batch, stop].map { row in
                EnterpriseAcknowledgement(operationId: row.id, payloadDigest: row.operation.payloadDigest, result: .accepted,
                                          code: nil, entityRevision: 1, receivedAt: EnterpriseValues.formatInstant(epochMillis: end),
                                          reviewItemId: nil, warnings: [])
            }
            EnterpriseQueue.apply(receipts, to: &result, nowMillis: end)
            return result
        } catch {
            return held
        }
    }
}
#endif
