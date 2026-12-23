import Foundation

/// Whether the profile's "Company mode" entry is open (Android `CompanyModeEntryRule`, B-BR-EMP-ENTRY-01).
/// It never grants access: the company page reads the membership from the server again.
public struct EnterpriseEntry: Equatable, Sendable {
    public var signedIn: Bool
    public var hasSelection: Bool
    public var isBusy: Bool
    /// How many companies the server listed for this account, or nil while no whole list was read.
    public var listedCompanies: Int?
    /// What the last whole list proved on this device, or nil when the account was never checked here.
    public var remembered: Bool?

    public init(signedIn: Bool, hasSelection: Bool = false, isBusy: Bool = false, listedCompanies: Int? = nil, remembered: Bool? = nil) {
        self.signedIn = signedIn
        self.hasSelection = hasSelection
        self.isBusy = isBusy
        self.listedCompanies = listedCompanies
        self.remembered = remembered
    }

    /// A selected company always keeps the entry open, so the way back to personal mode never disappears.
    public var isOpen: Bool {
        guard signedIn else { return false }
        return hasSelection || (linkToRecord ?? (remembered == true))
    }

    /// The link a whole, idle list proves; nil while it proves nothing.
    public var linkToRecord: Bool? {
        guard !isBusy, let listedCompanies else { return nil }
        return listedCompanies > 0
    }

    /// The profile reads the list itself only while the link is unknown and no company is in use.
    public var shouldProbe: Bool {
        signedIn && remembered == nil && !hasSelection && !isBusy
    }
}

/// One yes or no per signed account, under a hash of the server and the account: neither the account nor any
/// company data is stored.
public struct EnterpriseEntryHints {
    private static let name = "enterprise_membership_hint"
    private static let yes = "linked"
    private static let no = "none"
    private let defaults: UserDefaults

    public init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
    }

    public func linked(accountId: String, origin: String) -> Bool? {
        held[Self.key(accountId, origin)].map { $0 == Self.yes }
    }

    public func record(_ linked: Bool, accountId: String, origin: String) {
        var hints = held
        hints[Self.key(accountId, origin)] = linked ? Self.yes : Self.no
        defaults.set(hints, forKey: Self.name)
    }

    /// Sign-out, account deletion or a server change leaves nothing about companies on this device.
    public func forget() {
        defaults.removeObject(forKey: Self.name)
    }

    private var held: [String: String] { defaults.dictionary(forKey: Self.name) as? [String: String] ?? [:] }

    private static func key(_ accountId: String, _ origin: String) -> String {
        EnterpriseCanonicalJson.sha256Hex(Data("\(origin)|\(accountId)".utf8))
    }
}
