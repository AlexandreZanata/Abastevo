import AnpFuelCore
import Foundation

/// The exact company, member and session a list of own data was opened for. Another selection never reuses it.
struct EnterpriseMemberListBinding: Equatable {
    let generation: UUID
    let familyId: String
    let partition: EnterprisePartition
    let membershipId: String
    let employeeId: String?
}

/// B-BR-EMP-780, 844: the member's own balances and notices. Both are read on the company account channel when the person
/// opens them, and nothing of them is saved on this device.
extension EnterpriseCoordinator {
    func memberListBinding() -> EnterpriseMemberListBinding? {
        guard let active, !active.locked, active.partition.accountId == accountId, active.partition.origin == origin,
              let family = sessions.currentFamilyId() else { return nil }
        return EnterpriseMemberListBinding(
            generation: panelGeneration, familyId: family, partition: active.partition,
            membershipId: active.summary.membershipId, employeeId: active.employeeId
        )
    }

    func ownReimbursements(
        _ binding: EnterpriseMemberListBinding, _ request: EnterpriseOwnList<EnterpriseReimbursementPage>.Request
    ) async throws -> EnterpriseReimbursementPage {
        try checkMemberList(binding)
        // Without an employee record the company has no cost to pay back to this member.
        guard let employee = binding.employeeId else { throw EnterpriseAccessError.unavailable }
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany { return try InterfaceTestData.reimbursements(history: request.filter) }
        #endif
        let page = try await companyClient().ownReimbursements(
            partition: binding.partition, employeeId: employee, familyId: binding.familyId, history: request.filter, cursor: request.cursor
        )
        try checkMemberList(binding)
        return page
    }

    func ownNotices(_ binding: EnterpriseMemberListBinding, _ request: EnterpriseNoticeBoard.List.Request) async throws -> EnterpriseNoticePage {
        try checkMemberList(binding)
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany { return try InterfaceTestData.notices(unreadOnly: request.filter) }
        #endif
        let page = try await companyClient().ownNotices(
            partition: binding.partition, membershipId: binding.membershipId, familyId: binding.familyId,
            unreadOnly: request.filter, cursor: request.cursor
        )
        try checkMemberList(binding)
        return page
    }

    func markNoticeRead(_ binding: EnterpriseMemberListBinding, _ mark: EnterpriseNoticeBoard.Mark) async throws -> EnterpriseNotice {
        try checkMemberList(binding)
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsCompany { return try InterfaceTestData.readNotice(mark.noticeId) }
        #endif
        let notice = try await companyClient().markNoticeRead(
            partition: binding.partition, membershipId: binding.membershipId, familyId: binding.familyId,
            noticeId: mark.noticeId, operationId: mark.operationId
        )
        try checkMemberList(binding)
        return notice
    }

    private func checkMemberList(_ binding: EnterpriseMemberListBinding) throws {
        guard memberListBinding() == binding else { throw EnterpriseAccessError.stale }
        guard !isOfflineProbe() else { throw EnterpriseAccessError.offline }
    }
}
