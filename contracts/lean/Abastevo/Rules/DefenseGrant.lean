import Abastevo.Rules.CoinsPremium

/-! Access given by the team: what a tier contains, how long a grant may last and how it lives beside the
payments (`docs/product/admin-tiers.md`, B-BR-ENT-04, -05, -08 and -09). Times are seconds.
The sum of the sources is the model of `CoinsPremium`; here is what it says about a grant. -/

namespace Abastevo.DefenseGrant

open Lean CoinsPremium

/-! ### The catalogue: `domain.Capabilities` -/

def bundle : List String :=
  ["cloud.sync", "cloud.backup", "cloud.restore", "alerts.advanced", "professional.write", "professional.report",
   "vehicles.multiple"]

def profile : String := "contributor.profile"

def capabilities (tier : String) (version : Int) : Option (List String) :=
  if version ≠ 1 then none
  else if tier = "PRO" ∨ tier = "ENTERPRISE" then some bundle
  else if tier = "CONTRIBUTOR" then some (bundle ++ [profile])
  else none

/-- A tier is always worth what the paid Premium is worth, and the only thing beyond it is the public profile of a
contributor: a company label gives no right over a team, a station or another account. -/
@[rule "ENT-05"]
theorem a_tier_is_the_paid_bundle_and_at_most_the_profile (tier : String) (version : Int) (caps : List String)
    (h : capabilities tier version = some caps) (c : String) :
    c ∈ caps ↔ c ∈ bundle ∨ (tier = "CONTRIBUTOR" ∧ c = profile) := by
  unfold capabilities at h
  split at h
  · cases h
  · split at h
    · rename_i paid
      injection h with h
      subst h
      have : tier ≠ "CONTRIBUTOR" := by rcases paid with k | k <;> subst k <;> decide
      simp [this]
    · split at h
      · rename_i k
        injection h with h
        subst h
        simp [k]
      · cases h

/-- What the catalogue does not know gives nothing: another name, another spelling or another version. -/
@[rule "ENT-05"]
theorem what_the_catalogue_does_not_know_gives_nothing (tier : String) (version : Int)
    (h : version ≠ 1 ∨ tier ∉ ["PRO", "CONTRIBUTOR", "ENTERPRISE"]) : capabilities tier version = none := by
  unfold capabilities
  rcases h with h | h
  · simp [h]
  · simp only [List.mem_cons, List.not_mem_nil, or_false, not_or] at h
    simp [h.1, h.2.1, h.2.2]

/-! ### The end of a grant: `domain.ValidEndAt` -/

def hour : Int := 3600
def fiveYears : Int := 5 * 365 * 24 * hour

def validEnd (now : Int) : Option Int → Bool
  | none => true
  | some stop => !decide (stop < now + hour) && !decide (now + fiveYears < stop)

/-- A grant either has no end or ends between one hour and five years from now, both limits included. -/
@[rule "ENT-04"]
theorem an_end_is_between_one_hour_and_five_years (now stop : Int) :
    validEnd now (some stop) = true ↔ now + hour ≤ stop ∧ stop ≤ now + fiveYears := by
  simp [validEnd, Int.not_lt]

/-! ### A grant beside the payments -/

/-- A grant only adds: the account keeps what it pays for and gets what the grant holds. -/
@[rule "ENT-08"]
theorem a_grant_only_adds (s : Snapshot) (now : Int) (g : Read s) (c : Nat) :
    c ∈ (evaluate (some s) now true).caps ↔
      c ∈ (evaluate (some { s with admin := [], grants := [] }) now true).caps ∨
        (adminActive s now = true ∧ c ∈ s.admin) := by
  rw [access_is_the_sum_of_the_active_sources s now g,
    access_is_the_sum_of_the_active_sources { s with admin := [], grants := [] } now (by simp [Read])]
  have a : storeActive { s with admin := [], grants := [] } now = storeActive s now := rfl
  have b : webActive { s with admin := [], grants := [] } now = webActive s now := rfl
  have d : adminActive { s with admin := [], grants := [] } now = false := by simp [adminActive]
  simp only [a, b, d, true_and, Bool.false_eq_true, false_and, or_false, or_assoc]

theorem admin_lines (s : Snapshot) (now : Int) (g : Read s) :
    (evaluate (some s) now true).tiers.filter (fun t => t.1 = .admin) =
      if adminActive s now then s.grants.map (Source.admin, ·) else [] := by
  rw [each_active_source_has_its_line s now g]
  have own (l : List (Option Int)) :
      (l.map (Source.admin, ·)).filter (fun t => decide (t.1 = Source.admin)) = l.map (Source.admin, ·) := by
    rw [List.filter_eq_self]; simp
  cases storeActive s now <;> cases webActive s now <;> cases ahead s.ads now <;> cases ahead s.coins now <;>
    cases adminActive s now <;> cases s.apple <;> simp [own]

/-- A payment, a refund or the end of a purchase changes no grant: whatever happens in the store or on the web, the
grants of the account stay active, with the same ends. -/
@[rule "ENT-08"]
theorem a_payment_changes_no_grant (s t : Snapshot) (now : Int) (g : Read s)
    (caps : t.admin = s.admin) (ends : t.grants = s.grants) :
    (evaluate (some t) now true).tiers.filter (fun t => t.1 = .admin) =
      (evaluate (some s) now true).tiers.filter (fun t => t.1 = .admin) := by
  have g' : Read t := by unfold Read; rw [caps, ends]; exact g
  rw [admin_lines s now g, admin_lines t now g']
  unfold adminActive
  rw [caps, ends]

/-- And a grant, its end or its removal changes no paid line. -/
@[rule "ENT-08"]
theorem a_grant_changes_no_payment (s : Snapshot) (now : Int) (g : Read s) (caps : List Nat)
    (ends : List (Option Int)) (g' : Read { s with admin := caps, grants := ends }) :
    (evaluate (some { s with admin := caps, grants := ends }) now true).tiers.filter (fun t => t.1 ≠ .admin) =
      (evaluate (some s) now true).tiers.filter (fun t => t.1 ≠ .admin) := by
  rw [each_active_source_has_its_line s now g, each_active_source_has_its_line _ now g']
  have none (p : Bool) (l : List (Option Int)) : List.filter (fun t => decide (t.1 ≠ Source.admin))
      (if p = true then l.map (Source.admin, ·) else []) = [] := by
    split
    · rw [List.filter_eq_nil_iff]; simp
    · rfl
  have a : storeActive { s with admin := caps, grants := ends } now = storeActive s now := rfl
  have b : webActive { s with admin := caps, grants := ends } now = webActive s now := rfl
  simp only [List.filter_append, none, a, b]

/-- Nothing but the grants of the team gives access now. -/
def OnlyGrants (s : Snapshot) (now : Int) : Prop :=
  storeActive s now = false ∧ webActive s now = false ∧ ahead s.ads now = false ∧ ahead s.coins now = false ∧
    adminActive s now = true

theorem nothing_before (s : Snapshot) (now : Int) (h : OnlyGrants s now) :
    withCoins (withAds (withWeb (ofStore s now) s now) s now) s now = ofStore s now := by
  obtain ⟨_, web, ads, coins, _⟩ := h
  have w : withWeb (ofStore s now) s now = ofStore s now := by
    unfold withWeb
    unfold webActive at web
    cases k : s.web with
    | nil => unfold add; cases s.webStop <;> simp
    | cons a rest =>
      rw [k] at web
      exact add_ended _ _ _ _ _ _ (by simpa using web)
  rw [w]
  unfold withCoins withAds
  rw [add_ended _ _ _ _ _ _ ads, add_ended _ _ _ _ _ _ coins]

theorem store_gives_nothing (s : Snapshot) (now : Int) (h : storeActive s now = false) :
    had (ofStore s now) = false := by
  unfold storeActive at h
  unfold ofStore had
  cases k : s.retired <;> cases l : fresh s.verified now <;> cases m : ahead s.stop now <;> cases n : s.state.paid <;>
    simp_all

/-- With only a grant active the status is active, says that the team gave it and lists each grant with its own end:
the proof of a purchase that is old, ended or missing does not show through. -/
@[rule "ENT-09"]
theorem only_a_grant_reads_as_given_by_the_team (s : Snapshot) (now : Int) (g : Read s) (h : OnlyGrants s now) :
    (evaluate (some s) now true).state = .active ∧ (evaluate (some s) now true).reason = .admin ∧
      (evaluate (some s) now true).tiers = s.grants.map (Source.admin, ·) := by
  refine ⟨?_, ?_, ?_⟩
  case refine_3 =>
    rw [each_active_source_has_its_line s now g]
    obtain ⟨a, b, c, d, e⟩ := h
    simp [a, b, c, d, e]
  all_goals
    have e : evaluate (some s) now true = addAdmin (ofStore s now) s now := by
      unfold evaluate; simp only [Bool.true_eq_false, ite_false]; rw [nothing_before s now h]
    have f := store_gives_nothing s now h.1
    have active := h.2.2.2.2
    rw [e]
    unfold adminActive at active
    unfold addAdmin
    by_cases a : s.admin = []
    · simp [a] at active
    · by_cases n : none ∈ s.grants
      · simp [a, n, f]
      · cases l : latest s.grants with
        | none => simp [a, n, f]
        | some stop =>
          have : ¬ stop ≤ now := by
            simp only [n, decide_false, Bool.false_or, l, ahead, Bool.and_eq_true, decide_eq_true_eq] at active
            omega
          simp [a, n, f, this]

/-- A purchase that gives access keeps its own reason: a grant beside it does not hide that the account pays. -/
@[rule "ENT-09"]
theorem a_grant_keeps_the_reason_of_a_purchase (s : Snapshot) (now : Int) (paid : storeActive s now = true) :
    (evaluate (some s) now true).reason = .verified := by
  have keepAdd (r : Status) (o : Source) (c : List Nat) (e : Option Int) (w : Reason)
      (k : had r = true ∧ r.reason = .verified) (hw : w = .verified) :
      had (add r o c e w now) = true ∧ (add r o c e w now).reason = .verified := by
    subst hw
    unfold add
    cases e with
    | none => exact k
    | some e =>
      simp only
      split
      · exact k
      · refine ⟨?_, rfl⟩
        have := k.1
        unfold had at this ⊢
        cases l : r.caps with
        | nil => rw [l] at this; simp at this
        | cons x rest =>
          have m : x ∈ union (x :: rest) c := (mem_union _ _ _).mpr (Or.inl (by simp))
          cases u : union (x :: rest) c with
          | nil => rw [u] at m; simp at m
          | cons => rfl
  have store : had (ofStore s now) = true ∧ (ofStore s now).reason = .verified := by
    unfold storeActive at paid
    unfold ofStore had
    cases k : s.retired <;> cases l : fresh s.verified now <;> cases m : ahead s.stop now <;>
      cases n : s.state.paid <;> simp_all [pro]
  have web := keepAdd (ofStore s now) .web s.web s.webStop
    (if had (ofStore s now) then .verified else .web) store (by rw [store.1]; rfl)
  have ads := keepAdd (withWeb (ofStore s now) s now) .ads pro s.ads
    (if had (withWeb (ofStore s now) s now) then (withWeb (ofStore s now) s now).reason else .ads) web
    (by unfold withWeb; rw [web.1]; exact web.2)
  have coins := keepAdd (withAds (withWeb (ofStore s now) s now) s now) .coins pro s.coins
    (if had (withAds (withWeb (ofStore s now) s now) s now) then
      (withAds (withWeb (ofStore s now) s now) s now).reason else .coins) ads
    (by unfold withAds; rw [ads.1]; exact ads.2)
  unfold evaluate
  simp only [Bool.true_eq_false, ite_false]
  unfold addAdmin
  have r : had (withCoins (withAds (withWeb (ofStore s now) s now) s now) s now) = true := coins.1
  have v : (withCoins (withAds (withWeb (ofStore s now) s now) s now) s now).reason = .verified := coins.2
  split
  · exact v
  · split
    · exact v
    · split
      · exact v
      · split
        · exact v
        · exact v

/-! ### Cases for the code -/

def tierCases : Array Json :=
  let tiers := ["PRO", "CONTRIBUTOR", "ENTERPRISE", "FREE", "", "pro", "PRO ", "ADMIN"]
  (tiers.flatMap fun tier => ([0, 1, 2, -1] : List Int).map fun version =>
    let caps := capabilities tier version
    vector (Json.mkObj [("tier", tier), ("version", toJson version)])
      (Json.mkObj [("known", caps.isSome), ("caps", toJson (caps.getD []))])).toArray

/-- Both sides of both limits, an end that already passed and no end at all. -/
def endCases : Array Json :=
  (([0, 1000] : List Int).flatMap fun now =>
    ([none] ++ ([-1, 0, 1, hour - 1, hour, hour + 1, 86400, fiveYears - 1, fiveYears, fiveYears + 1,
      2 * fiveYears] : List Int).map (fun d => some (now + d))).map fun stop =>
      vector (Json.mkObj [("now", toJson now), ("stop", toJson stop)]) (toJson (validEnd now stop))).toArray

def vectors : List Vectors :=
  [ ⟨"defense/tier-capabilities", ["ENT-05"], tierCases⟩, ⟨"defense/grant-end", ["ENT-04"], endCases⟩ ]

end Abastevo.DefenseGrant
