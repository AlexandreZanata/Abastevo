import Abastevo.Kernel.Contract

/-! Backoffice: who may open which administrative route (`docs/product/backoffice.md` §1). -/

namespace Abastevo.BackofficeAccess

open Lean

/-- The catalogue of permissions that a role can hold. -/
inductive Power
  | accountsRead | accountsBenefits | accountsBadges | accountsNames | contributorsRead | contributorsManage
  | forumRead | forumPublish | forumComments | moderationRead | moderationDecide | moderationBlock
  | helpdeskRead | helpdeskReply | claimsRead | claimsDocuments | claimsDecide | claimsAuthority
  | companiesRead | companiesManage | companiesSupport | coinsReview | coinsManage | usageRead | sourcesRead
  | crashesRead | auditRead
  deriving DecidableEq, Repr

namespace Power
/-- In the order of the catalogue. -/
def all : List Power :=
  [.accountsRead, .accountsBenefits, .accountsBadges, .accountsNames, .contributorsRead, .contributorsManage,
   .forumRead, .forumPublish, .forumComments, .moderationRead, .moderationDecide, .moderationBlock,
   .helpdeskRead, .helpdeskReply, .claimsRead, .claimsDocuments, .claimsDecide, .claimsAuthority,
   .companiesRead, .companiesManage, .companiesSupport, .coinsReview, .coinsManage, .usageRead, .sourcesRead,
   .crashesRead, .auditRead]
def code : Power → String
  | accountsRead => "accounts.read" | accountsBenefits => "accounts.benefits"
  | accountsBadges => "accounts.badges" | accountsNames => "accounts.names"
  | contributorsRead => "contributors.read" | contributorsManage => "contributors.manage"
  | forumRead => "forum.read" | forumPublish => "forum.publish" | forumComments => "forum.comments"
  | moderationRead => "moderation.read" | moderationDecide => "moderation.decide"
  | moderationBlock => "moderation.block" | helpdeskRead => "helpdesk.read" | helpdeskReply => "helpdesk.reply"
  | claimsRead => "claims.read" | claimsDocuments => "claims.documents" | claimsDecide => "claims.decide"
  | claimsAuthority => "claims.authority" | companiesRead => "companies.read"
  | companiesManage => "companies.manage" | companiesSupport => "companies.support"
  | coinsReview => "coins.review" | coinsManage => "coins.manage" | usageRead => "usage.read"
  | sourcesRead => "sources.read" | crashesRead => "crashes.read" | auditRead => "audit.read"
end Power

/-- What a route asks for: the own session, one power or the owner's key. -/
inductive Need | own | owner | power (p : Power)
  deriving DecidableEq, Repr

def Need.code : Need → String
  | own => "any" | owner => "owner" | power p => p.code

/-- One route: the area is the first part of the path after `/v1/admin/`. -/
structure Route where
  method : String
  area : String
  rest : String
  need : Need
  deriving Repr

def Route.pattern (r : Route) : String := "/v1/admin/" ++ r.area ++ r.rest

/-- `domain.routePermissions`. -/
def routes : List Route :=
  [ ⟨"GET", "session", "", .own⟩,
    ⟨"DELETE", "session", "", .own⟩,
    ⟨"GET", "overview", "", .own⟩,
    ⟨"GET", "second-factor", "", .own⟩,
    ⟨"POST", "second-factor", "", .own⟩,
    ⟨"POST", "second-factor", "/confirm", .own⟩,
    ⟨"POST", "second-factor", "/disable", .own⟩,
    ⟨"POST", "sessions", "/revoke-all", .owner⟩,
    ⟨"GET", "team", "", .owner⟩,
    ⟨"POST", "team", "/roles", .owner⟩,
    ⟨"POST", "team", "/roles/{id}/edit", .owner⟩,
    ⟨"POST", "team", "/roles/{id}/archive", .owner⟩,
    ⟨"POST", "team", "/members", .owner⟩,
    ⟨"POST", "team", "/members/{id}/edit", .owner⟩,
    ⟨"POST", "team", "/members/{id}/invite", .owner⟩,
    ⟨"POST", "team", "/members/{id}/suspend", .owner⟩,
    ⟨"POST", "team", "/members/{id}/reactivate", .owner⟩,
    ⟨"POST", "team", "/members/{id}/remove", .owner⟩,
    ⟨"GET", "accounts", "", .power .accountsRead⟩,
    ⟨"GET", "accounts", "/{id}", .power .accountsRead⟩,
    ⟨"GET", "grants", "", .power .accountsRead⟩,
    ⟨"POST", "accounts", "/{id}/grants", .power .accountsBenefits⟩,
    ⟨"POST", "grants", "/{id}/revoke", .power .accountsBenefits⟩,
    ⟨"GET", "roles", "", .power .accountsRead⟩,
    ⟨"POST", "accounts", "/{id}/roles", .power .accountsBadges⟩,
    ⟨"POST", "role-assignments", "/{id}/revoke", .power .accountsBadges⟩,
    ⟨"POST", "accounts", "/{id}/public-name/reset", .power .accountsNames⟩,
    ⟨"GET", "audit", "", .power .auditRead⟩,
    ⟨"GET", "usage", "", .power .usageRead⟩,
    ⟨"GET", "sources", "", .power .sourcesRead⟩,
    ⟨"GET", "crashes", "", .power .crashesRead⟩,
    ⟨"GET", "owner-overview", "", .owner⟩,
    ⟨"GET", "pauta", "/affiliates", .owner⟩,
    ⟨"POST", "pauta", "/affiliates", .owner⟩,
    ⟨"GET", "github", "/contributors", .power .contributorsRead⟩,
    ⟨"GET", "contributor-claims", "", .power .contributorsRead⟩,
    ⟨"POST", "contributor-claims", "/{id}/approve", .power .contributorsManage⟩,
    ⟨"POST", "contributor-claims", "/{id}/reject", .power .contributorsManage⟩,
    ⟨"POST", "accounts", "/{id}/github-link", .power .contributorsManage⟩,
    ⟨"POST", "contributor-profiles", "/{account_id}/hide", .power .contributorsManage⟩,
    ⟨"POST", "contributor-profiles", "/{account_id}/unhide", .power .contributorsManage⟩,
    ⟨"GET", "forum", "/sources", .power .forumRead⟩,
    ⟨"GET", "forum", "/posts", .power .forumRead⟩,
    ⟨"GET", "forum", "/posts/{id}", .power .forumRead⟩,
    ⟨"POST", "forum", "/posts", .power .forumPublish⟩,
    ⟨"POST", "forum", "/posts/{id}/edit", .power .forumPublish⟩,
    ⟨"POST", "forum", "/posts/{id}/publish", .power .forumPublish⟩,
    ⟨"POST", "forum", "/posts/{id}/reject", .power .forumPublish⟩,
    ⟨"POST", "forum", "/posts/{id}/hide", .power .forumPublish⟩,
    ⟨"POST", "forum", "/posts/{id}/unhide", .power .forumPublish⟩,
    ⟨"GET", "forum", "/schedules", .power .forumRead⟩,
    ⟨"POST", "forum", "/posts/{id}/schedule", .power .forumPublish⟩,
    ⟨"POST", "forum", "/posts/{id}/unschedule", .power .forumPublish⟩,
    ⟨"GET", "forum", "/comments", .power .forumComments⟩,
    ⟨"POST", "forum", "/comments/{id}/publish", .power .forumComments⟩,
    ⟨"POST", "forum", "/comments/{id}/reject", .power .forumComments⟩,
    ⟨"GET", "moderation", "/cases", .power .moderationRead⟩,
    ⟨"GET", "moderation", "/cases/{id}", .power .moderationRead⟩,
    ⟨"POST", "moderation", "/cases/{id}/decide", .power .moderationDecide⟩,
    ⟨"POST", "moderation", "/cases/{id}/block", .power .moderationBlock⟩,
    ⟨"GET", "station-claims", "", .power .claimsRead⟩,
    ⟨"GET", "station-claims", "/{id}", .power .claimsRead⟩,
    ⟨"POST", "station-claims", "/{id}/documents/{proof_id}", .power .claimsDocuments⟩,
    ⟨"POST", "station-claims", "/{id}/decide", .power .claimsDecide⟩,
    ⟨"GET", "station-representations", "", .power .claimsRead⟩,
    ⟨"POST", "station-representations", "/{id}/state", .power .claimsAuthority⟩,
    ⟨"GET", "pilots", "", .power .companiesRead⟩,
    ⟨"GET", "organizations", "", .power .companiesRead⟩,
    ⟨"POST", "organizations", "/{org_id}/approve", .power .companiesManage⟩,
    ⟨"POST", "organizations", "/{org_id}/suspend", .power .companiesManage⟩,
    ⟨"POST", "organizations", "/{org_id}/reactivate", .power .companiesManage⟩,
    ⟨"POST", "organizations", "/{org_id}/support/request", .power .companiesSupport⟩,
    ⟨"POST", "organizations", "/{org_id}/support/read", .power .companiesSupport⟩,
    ⟨"GET", "coins", "/overview", .power .coinsReview⟩,
    ⟨"GET", "coins", "/reviews", .power .coinsReview⟩,
    ⟨"GET", "coins", "/reviews/{id}", .power .coinsReview⟩,
    ⟨"POST", "coins", "/reviews/{id}/photo", .power .coinsReview⟩,
    ⟨"POST", "coins", "/reviews/{id}/decide", .power .coinsReview⟩,
    ⟨"GET", "coins", "/accounts/{id}", .power .coinsManage⟩,
    ⟨"POST", "coins", "/accounts/{id}/suspension", .power .coinsManage⟩,
    ⟨"GET", "helpdesk", "/reports", .power .helpdeskRead⟩,
    ⟨"GET", "helpdesk", "/reports/{id}", .power .helpdeskRead⟩,
    ⟨"POST", "helpdesk", "/reports/{id}/reply", .power .helpdeskReply⟩,
    ⟨"POST", "helpdesk", "/reports/{id}/resolve", .power .helpdeskReply⟩,
    ⟨"POST", "helpdesk", "/reports/{id}/close", .power .helpdeskReply⟩,
    ⟨"POST", "helpdesk", "/files/{id}/open", .power .helpdeskRead⟩,
    ⟨"GET", "helpdesk", "/files/{id}/content", .power .helpdeskRead⟩,
    ⟨"GET", "defense", "", .owner⟩,
    ⟨"GET", "defense", "/incidents", .owner⟩,
    ⟨"GET", "defense", "/incidents/{id}", .owner⟩,
    ⟨"POST", "defense", "/settings", .owner⟩,
    ⟨"POST", "defense", "/incidents/{id}/approve", .owner⟩,
    ⟨"POST", "defense", "/incidents/{id}/diagnose", .owner⟩,
    ⟨"POST", "defense", "/incidents/{id}/verdict", .owner⟩,
    ⟨"POST", "defense", "/clients/{id}/release", .owner⟩,
    ⟨"POST", "defense", "/release-all", .owner⟩,
    ⟨"POST", "defense", "/tests", .owner⟩ ]

/-- `domain.RoutePermission`: a route outside the table asks for the owner. -/
def needOf (method pattern : String) : Need × Bool :=
  match routes.find? fun r => r.method == method && r.pattern == pattern with
  | some r => (r.need, true)
  | none => (.owner, false)

/-- `domain.Allowed`. -/
def allowed (owner : Bool) (held : List Power) : Need → Bool
  | .own => true
  | .owner => owner
  | .power p => owner || held.contains p

/-- `domain.ParsePermissions`: `none` in the list is a name outside the catalogue. -/
def parse (raw : List (Option Power)) : Option (List Power) :=
  if raw.length = 0 ∨ 32 < raw.length then none
  else if raw.all Option.isSome then some (Power.all.filter fun p => raw.contains (some p))
  else none

theorem all_powers (p : Power) : p ∈ Power.all := by cases p <;> decide

/-- A route that nobody put in the table is closed to every employee, whatever the roles. -/
@[rule "BO-01"]
theorem a_missing_route_refuses_every_employee (method pattern : String) (held : List Power)
    (h : (needOf method pattern).2 = false) : allowed false held (needOf method pattern).1 = false := by
  unfold needOf at h ⊢
  split at h
  · cases h
  · rfl

/-- What asks for no permission reaches only the own session, the own second factor and the
first screen: no other area may be marked `any`. -/
@[rule "BO-01"]
theorem only_the_own_session_needs_no_permission :
    ∀ r ∈ routes, r.need = .own → r.area ∈ ["session", "overview", "second-factor"] := by decide

/-- No area that an employee can change belongs to the team, and ending every session is not a power. -/
@[rule "BO-01"]
theorem the_team_and_the_sessions_belong_to_the_owner (held : List Power) (r : Route) (h : r ∈ routes)
    (a : r.area = "team" ∨ r.area = "sessions" ∨ r.area = "owner-overview" ∨ r.area = "pauta") :
    allowed false held r.need = false := by
  have closed : ∀ r ∈ routes, (r.area = "team" ∨ r.area = "sessions" ∨ r.area = "owner-overview" ∨ r.area = "pauta") →
      r.need = .owner := by decide
  rw [closed r h a]; rfl

/-- A role opens nothing beyond the powers written in it, so one power never opens the route of another. -/
@[rule "BO-01"]
theorem a_role_opens_only_what_it_names (raw : List (Option Power)) (held : List Power) (p : Power)
    (h : parse raw = some held) (o : allowed false held (.power p) = true) : some p ∈ raw := by
  unfold parse at h
  split at h
  · cases h
  · split at h
    · injection h with h
      subst h
      simp only [allowed, Bool.false_or, List.contains_iff_mem, List.mem_filter] at o
      exact o.2
    · cases h

/-- No route of the defence opens for an employee, whatever the owner put in the role. -/
@[rule "BO-80"]
theorem no_role_opens_the_defence (raw : List (Option Power)) (held : List Power) (_ : parse raw = some held)
    (r : Route) (h : r ∈ routes) (a : r.area = "defense") : allowed false held r.need = false := by
  have closed : ∀ r ∈ routes, r.area = "defense" → r.need = .owner := by decide
  rw [closed r h a]; rfl

/-- What an employee needs for a route that asks for one power is that power in the role. -/
theorem opens_with (held : List Power) (p : Power) (o : allowed false held (.power p) = true) : p ∈ held := by
  simpa [allowed] using o

/-- Blocking a contributor has a route of its own, and no other power of moderation opens it. -/
@[rule "BO-21"]
theorem the_block_route_needs_the_power_to_block (held : List Power) (r : Route) (h : r ∈ routes)
    (a : r.area = "moderation" ∧ r.rest = "/cases/{id}/block") (o : allowed false held r.need = true) :
    .moderationBlock ∈ held := by
  have need : ∀ r ∈ routes, r.area = "moderation" ∧ r.rest = "/cases/{id}/block" →
      r.need = .power .moderationBlock := by decide
  rw [need r h a] at o
  exact opens_with held _ o

/-- The two parts of the coins never open each other: the account view needs `coins.manage`, and the
queue, the photos and the decisions need `coins.review`. -/
@[rule "BO-43"]
theorem each_part_of_the_coins_needs_its_own_power (held : List Power) (r : Route) (h : r ∈ routes)
    (a : r.area = "coins") (o : allowed false held r.need = true) :
    if r.rest = "/accounts/{id}" ∨ r.rest = "/accounts/{id}/suspension" then .coinsManage ∈ held
    else .coinsReview ∈ held := by
  have need : ∀ r ∈ routes, r.area = "coins" → r.need =
      if r.rest = "/accounts/{id}" ∨ r.rest = "/accounts/{id}/suspension" then .power .coinsManage
      else .power .coinsReview := by decide
  rw [need r h a] at o
  split at o <;> rename_i c <;> simp only [c, ite_true, ite_false] <;> exact opens_with held _ o

/-- Who only reads the help reports answers, resolves and closes none. -/
@[rule "BO-54"]
theorem reading_a_report_changes_none (held : List Power) (reads : .helpdeskReply ∉ held) (r : Route) (h : r ∈ routes)
    (a : r.area = "helpdesk") (o : allowed false held r.need = true) :
    r.rest ≠ "/reports/{id}/reply" ∧ r.rest ≠ "/reports/{id}/resolve" ∧ r.rest ≠ "/reports/{id}/close" ∧
      .helpdeskRead ∈ held := by
  have need : ∀ r ∈ routes, r.area = "helpdesk" →
      (r.need = .power .helpdeskReply) ∨ (r.need = .power .helpdeskRead ∧ r.rest ≠ "/reports/{id}/reply" ∧
        r.rest ≠ "/reports/{id}/resolve" ∧ r.rest ≠ "/reports/{id}/close") := by decide
  rcases need r h a with n | ⟨n, b, c, d⟩
  · rw [n] at o; exact absurd (opens_with held _ o) reads
  · rw [n] at o; exact ⟨b, c, d, opens_with held _ o⟩

/-- An accepted role has 1 to 32 different powers, exactly the ones that were asked for. -/
@[rule "BO-09"]
theorem an_accepted_role_is_what_was_asked (raw : List (Option Power)) (held : List Power) (h : parse raw = some held) :
    1 ≤ held.length ∧ held.length ≤ 32 ∧ held.Nodup ∧ ∀ p, p ∈ held ↔ some p ∈ raw := by
  unfold parse at h
  split at h
  · cases h
  · rename_i size
    split at h
    · rename_i known
      injection h with h
      subst h
      have same : ∀ p, p ∈ (Power.all.filter fun p => raw.contains (some p)) ↔ some p ∈ raw := by
        intro p; simp [List.mem_filter, all_powers p]
      refine ⟨?_, ?_, ?_, same⟩
      · cases raw with
        | nil => simp at size
        | cons first rest =>
          have k : first.isSome = true := by simp [List.all_cons] at known; exact known.1
          obtain ⟨p, e⟩ := Option.isSome_iff_exists.mp k
          exact List.length_pos_of_mem ((same p).mpr (by simp [e]))
      · exact Nat.le_trans (List.length_filter_le _ _) (by decide)
      · exact List.Nodup.sublist List.filter_sublist (by decide)
    · cases h

/-- One unknown name refuses the whole role: a typing error never becomes a smaller role in silence. -/
@[rule "BO-09"]
theorem an_unknown_name_refuses_the_role (raw : List (Option Power)) (h : none ∈ raw) : parse raw = none := by
  unfold parse
  split
  · rfl
  · rw [ite_eq_right]
    intro known
    have := List.all_eq_true.mp known none h
    cases this

/-! ### Cases for the code -/

def routeCase (method pattern : String) : Json :=
  let answer := needOf method pattern
  vector (Json.mkObj [("method", method), ("pattern", pattern)])
    (Json.mkObj [("need", answer.1.code), ("known", answer.2)])

/-- The table, the same paths under another method and paths that nobody listed. -/
def routeCases : Array Json :=
  (routes.map (fun r => routeCase r.method r.pattern) ++
    [routeCase "PUT" "/v1/admin/team", routeCase "DELETE" "/v1/admin/accounts/{id}",
     routeCase "POST" "/v1/admin/audit", routeCase "GET" "/v1/admin/team/members/{id}",
     routeCase "GET" "/v1/admin/", routeCase "GET" "/v1/admin/unknown", routeCase "" ""]).toArray

def allowedCases : Array Json :=
  let needs := [Need.own, .owner] ++ Power.all.map .power
  let sets := [[], [.accountsRead], [.claimsDocuments, .claimsDecide], [.auditRead, .moderationBlock], Power.all]
  ([false, true].flatMap fun owner => sets.flatMap fun held => needs.map fun need =>
    vector (Json.mkObj [("owner", owner), ("held", toJson (held.map Power.code)), ("need", need.code)])
      (allowed owner held need)).toArray

def parseCase (raw : List (Option Power)) (unknown : String := "accounts.write") : Json :=
  let answer := parse raw
  vector (Json.mkObj [("names", toJson (raw.map fun p => (p.map Power.code).getD unknown))])
    (Json.mkObj [("accepted", answer.isSome), ("held", toJson ((answer.getD []).map Power.code))])

def parseCases : Array Json :=
  let known (n : Nat) (p : Power) : List (Option Power) := List.replicate n (some p)
  ([parseCase [], parseCase [none], parseCase [none] "owner", parseCase [none] "any", parseCase [none] "",
    parseCase [some .auditRead, none], parseCase [none, some .auditRead] "AUDIT.READ",
    parseCase [some .auditRead, some .accountsRead], parseCase [some .accountsRead, some .accountsRead],
    parseCase (known 31 .coinsReview), parseCase (known 32 .coinsReview), parseCase (known 33 .coinsReview),
    parseCase (Power.all.map some), parseCase (Power.all.reverse.map some),
    parseCase (Power.all.map some ++ known 5 .usageRead), parseCase (Power.all.map some ++ known 6 .usageRead)] ++
    Power.all.map fun p => parseCase [some p]).toArray

def vectors : List Vectors :=
  [ ⟨"backoffice/route-permission", ["BO-01", "BO-21", "BO-43", "BO-54", "BO-80"], routeCases⟩,
    ⟨"backoffice/allowed", ["BO-01", "BO-80"], allowedCases⟩,
    ⟨"backoffice/role-permissions", ["BO-09"], parseCases⟩ ]

end Abastevo.BackofficeAccess
