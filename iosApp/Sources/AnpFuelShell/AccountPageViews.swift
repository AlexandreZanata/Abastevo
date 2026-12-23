import SwiftUI
import AnpFuelCore

/// Person mark, title and one explanation: the account is connected, or a new key was issued.
struct AccountStatusCard: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    let subtitle: String

    var body: some View {
        RowsCard {
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 12) {
                    AbIcon("person_outlined")
                    Text(title).font(.titleMedium).accessibilityAddTraits(.isHeader)
                }
                Text(subtitle).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(20)
        }
    }
}

/// The account page without an account.
struct AccountGuestCard: View {
    @Environment(\.colorScheme) private var scheme
    let signIn: () -> Void

    var body: some View {
        RowsCard {
            VStack(alignment: .leading, spacing: 16) {
                HStack(spacing: 12) {
                    AbIcon("person_outlined")
                    Text(String(localized: "android.account_guest_title"))
                        .font(.titleLarge)
                        .accessibilityAddTraits(.isHeader)
                }
                Text(String(localized: "android.account_guest_subtitle"))
                    .font(.bodyMedium)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                Button(String(localized: "android.profile_action_sign_in"), action: signIn)
                    .buttonStyle(.abastevoWideFilled)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(24)
        }
    }
}

/// Premium, the copies on other devices and the people this account blocked.
struct AccountEntries: View {
    @ObservedObject var viewModel: AppStateViewModel

    var body: some View {
        GoldEntryCard(title: String(localized: "android.premium_section_title")) {
            viewModel.activeSheet = .premium
        } icon: { AbIcon("premium_crown") }
        RowsCard {
            link("person_outlined", String(localized: "android.ledger_sync_title"),
                 String(localized: "android.ledger_sync_explanation")) {
                LedgerSyncView(viewModel: viewModel, ledger: viewModel.ledger)
            }
        }
        RowsCard {
            link("block", String(localized: "android.blocked_users_title"),
                 String(localized: "android.blocked_users_entry_subtitle")) {
                CommunityBlockedUsersView(model: viewModel.communitySafety) { viewModel.activeSheet = .auth }
            }
        }
    }

    private func link<Destination: View>(
        _ icon: String, _ title: String, _ subtitle: String, @ViewBuilder destination: @escaping () -> Destination
    ) -> some View {
        NavigationLink(destination: destination) { ToolRowLabel(icon: icon, title: title, subtitle: subtitle) }
            .buttonStyle(.plain)
    }
}

/// Public name, photo, recovery e-mail and Google of the signed-in account.
struct AccountProfileSection: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var access: AccountAccessModel

    var body: some View {
        GroupTitle(text: String(localized: "android.profile_account_section"))
        AccountStatusCard(
            title: String(localized: "android.profile_signed_in_title"),
            subtitle: String(localized: "android.profile_signed_in_subtitle")
        )
        if let profile = access.profile {
            AccountProtectionCard(viewModel: viewModel, access: access, profile: profile)
            AccountFieldsCard(viewModel: viewModel, access: access, profile: profile, needsLinkProof: needsLinkProof)
            if !profile.providers.contains(PortableAuth.providerGoogle), needsLinkProof {
                FormCard {
                    AccountReauthenticationSection(viewModel: viewModel, access: access)
                    AccountAccessErrorSection(error: access.error) { access.clearError() }
                }
            }
        } else if access.isLoadingProfile {
            SkeletonGroup { SkeletonCard(height: 220) }
        } else if let error = access.profileError {
            NoticeRow(text: AccountAccessCopy.message(for: error), actionLabel: String(localized: "android.action_retry")) {
                access.loadProfile()
            }
            .disabled(viewModel.isAuthWorking)
        }
    }

    private var needsLinkProof: Bool {
        if case .needsRefresh = viewModel.authFlowState { return true }
        return access.googleLinkNeedsProof
    }
}

enum AccountProtection {
    /// Holds the account that already answered "not now".
    static let dismissedKey = "account.protection.dismissed"
}

/// Asks once for a name and a recovery e-mail, because a lost key without them loses the account.
private struct AccountProtectionCard: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var access: AccountAccessModel
    let profile: PortableAuth.Profile
    @AppStorage(AccountProtection.dismissedKey) private var dismissed = ""

    var body: some View {
        if profile.hasAccountKey, profile.name == nil || profile.recoveryEmailHint == nil, dismissed != profile.accountId {
            AccountPaddedCard {
                Text(String(localized: "android.auth_protect_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
                Text(String(localized: "android.auth_protect_copy"))
                if profile.name == nil {
                    NavigationLink(String(localized: "android.auth_edit_name")) {
                        PublicNameEditView(viewModel: viewModel, access: access, initialName: access.pendingGoogleName)
                    }
                }
                if profile.recoveryEmailHint == nil {
                    NavigationLink(String(localized: "android.auth_add_recovery_email")) {
                        AccountCodeJourneyView(viewModel: viewModel, access: access, journey: .recoveryEmail)
                    }
                }
                Button(String(localized: "android.auth_protect_dismiss")) { dismissed = profile.accountId }
            }
        }
    }
}

private struct AccountFieldsCard: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var access: AccountAccessModel
    let profile: PortableAuth.Profile
    let needsLinkProof: Bool

    var body: some View {
        AccountPaddedCard {
            name
            RowDivider()
            photo
            RowDivider()
            recovery
            google
        }
    }

    @ViewBuilder
    private var name: some View {
        if !profile.profileComplete && profile.providers.contains(PortableAuth.providerGoogle) {
            Text(String(localized: "auth.google.confirm_name")).font(.titleMedium)
        }
        title(String(localized: "android.auth_public_name"))
        Text(profile.publicName).privacySensitive()
        NavigationLink(String(localized: "android.auth_edit_name")) {
            PublicNameEditView(viewModel: viewModel, access: access, initialName: profile.name ?? access.pendingGoogleName)
        }
    }

    @ViewBuilder
    private var photo: some View {
        title(String(localized: "android.drivers_photo_entry"))
        Text(String(localized: "android.drivers_photo_entry_account"))
        NavigationLink(String(localized: "android.drivers_photo_change")) {
            CommunityDriverProfileView(host: viewModel, selected: nil)
        }
        .accessibilityIdentifier("account.driver-photo")
    }

    @ViewBuilder
    private var recovery: some View {
        title(String(localized: "android.auth_recovery_email_title"))
        if let hint = profile.recoveryEmailHint { Text(hint).privacySensitive() }
        NavigationLink(profile.recoveryEmailHint == nil
            ? String(localized: "android.auth_add_recovery_email") : String(localized: "android.auth_change_email")) {
            AccountCodeJourneyView(viewModel: viewModel, access: access, journey: .recoveryEmail)
        }
    }

    @ViewBuilder
    private var google: some View {
        if profile.providers.contains(PortableAuth.providerGoogle) {
            RowDivider()
            Text(String(localized: "android.auth_google_linked"))
        } else if !needsLinkProof {
            RowDivider()
            GoogleSignInControl(viewModel: viewModel, access: access, mode: .link)
        }
    }

    private func title(_ text: String) -> some View {
        Text(text).font(.titleMedium).accessibilityAddTraits(.isHeader)
    }
}

/// White card with the wider margins of the account fields; its actions are plain text.
private struct AccountPaddedCard<Content: View>: View {
    @ViewBuilder let content: () -> Content

    var body: some View {
        RowsCard {
            VStack(alignment: .leading, spacing: 8, content: content)
                .font(.bodyLarge)
                .buttonStyle(.abastevoText)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(20)
        }
    }
}
