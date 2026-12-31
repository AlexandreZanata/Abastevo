import Abastevo.Kernel.Contract

/-! One Premium entitlement from many sources (`docs/product/payments/store-billing.md`, B-BR-STORE-02, -06;
`docs/product/payments/rewarded-ads.md`, B-BR-ADS-06; `docs/product/community/coins.md`, B-BR-COIN-16).
Times are seconds. -/

namespace Abastevo.CoinsPremium

open Lean

inductive State
  | absent | none | pending | active | canceled | grace | hold | paused | expired | revoked | unknown
  deriving DecidableEq, Repr

namespace State
def all : List State :=
  [.absent, .none, .pending, .active, .canceled, .grace, .hold, .paused, .expired, .revoked, .unknown]
def code : State → String
  | absent => "" | none => "NONE" | pending => "PENDING" | active => "ACTIVE" | canceled => "CANCELED"
  | grace => "GRACE" | hold => "HOLD" | paused => "PAUSED" | expired => "EXPIRED" | revoked => "REVOKED"
  | unknown => "UNKNOWN"
/-- A purchase in this state is paid for. -/
def paid : State → Bool
  | active | canceled | grace => true
  | _ => false
end State

inductive Source | play | appStore | web | ads | coins | admin
  deriving DecidableEq, Repr

def Source.code : Source → String
  | play => "play" | appStore => "app_store" | web => "web" | ads => "ads" | coins => "coins" | admin => "admin"

inductive Reason
  | inactive | noPurchase | retired | stale | expired | verified | ineligible | web | ads | coins | admin
  deriving DecidableEq, Repr

def Reason.code : Reason → String
  | inactive => "account-inactive" | noPurchase => "no-purchase" | retired => "purchase-retired"
  | stale => "proof-stale" | expired => "access-expired" | verified => "verified" | ineligible => "state-ineligible"
  | web => "verified-web" | ads => "verified-ads" | coins => "verified-coins" | admin => "verified-admin"

/-- What the server read for one account. A capability is its number in the PRO bundle. -/
structure Snapshot where
  apple : Bool
  state : State
  stop : Option Int
  verified : Option Int
  retired : Bool
  web : List Nat
  webStop : Option Int
  ads : Option Int
  coins : Option Int
  admin : List Nat
  /-- One end for each grant of the team; none is a grant without an end. -/
  grants : List (Option Int)
  deriving Repr

structure Status where
  state : State
  reason : Reason
  caps : List Nat
  stop : Option Int
  tiers : List (Source × Option Int)
  deriving Repr

def pro : List Nat := [0, 1, 2, 3, 4, 5, 6]

def ahead (stop : Option Int) (now : Int) : Bool :=
  match stop with
  | none => false
  | some e => decide (now < e)

/-- The proof of the store is less than 15 minutes old. -/
def fresh (verified : Option Int) (now : Int) : Bool :=
  match verified with
  | none => false
  | some v => decide (v ≤ now) && decide (now - v < 900)

/-- The purchase of the store, before any other source. -/
def ofStore (s : Snapshot) (now : Int) : Status :=
  let shown := if s.state = .absent then State.unknown else s.state
  if s.retired = true then ⟨shown, .retired, [], s.stop, []⟩
  else if fresh s.verified now = false then ⟨shown, .stale, [], s.stop, []⟩
  else if ahead s.stop now = false then ⟨shown, .expired, [], s.stop, []⟩
  else if s.state.paid = true then ⟨shown, .verified, pro, s.stop, [(if s.apple then .appStore else .play, s.stop)]⟩
  else ⟨shown, .ineligible, [], s.stop, []⟩

/-- Adds what is new and keeps the order. -/
def union (a : List Nat) : List Nat → List Nat
  | [] => a
  | c :: rest => union (if c ∈ a then a else a ++ [c]) rest

/-- `laterEnd`: only a source that gives access has a say in the end. -/
def later (current : Option Int) (new : Int) (had : Bool) : Option Int :=
  match current with
  | none => some new
  | some c => if had = true ∧ new ≤ c then some c else some new

def had (r : Status) : Bool := !r.caps.isEmpty

/-- One more source with an end: web, ads or coins. -/
def add (r : Status) (source : Source) (caps : List Nat) (stop : Option Int) (reason : Reason) (now : Int) : Status :=
  match stop with
  | none => r
  | some e =>
    if caps = [] ∨ e ≤ now then r
    else ⟨.active, reason, union r.caps caps, later r.stop e (had r), r.tiers ++ [(source, some e)]⟩

def latest : List (Option Int) → Option Int
  | [] => none
  | none :: rest => latest rest
  | some e :: rest => match latest rest with | none => some e | some m => some (max e m)

/-- The grants of the team, open-ended ones too. -/
def addAdmin (r : Status) (s : Snapshot) (now : Int) : Status :=
  if s.admin = [] then r
  else if none ∈ s.grants then
    ⟨.active, if had r then r.reason else .admin, union r.caps s.admin, none, r.tiers ++ s.grants.map (Source.admin, ·)⟩
  else match latest s.grants with
    | none => ⟨.active, if had r then r.reason else .admin, union r.caps s.admin, r.stop, r.tiers⟩
    | some e =>
      if e ≤ now then r
      else ⟨.active, if had r then r.reason else .admin, union r.caps s.admin, later r.stop e (had r),
        r.tiers ++ s.grants.map (Source.admin, ·)⟩

def withWeb (r : Status) (s : Snapshot) (now : Int) : Status :=
  add r .web s.web s.webStop (if had r then .verified else .web) now
def withAds (r : Status) (s : Snapshot) (now : Int) : Status :=
  add r .ads pro s.ads (if had r then r.reason else .ads) now
def withCoins (r : Status) (s : Snapshot) (now : Int) : Status :=
  add r .coins pro s.coins (if had r then r.reason else .coins) now

/-- `domain.Evaluate`. -/
def evaluate (s : Option Snapshot) (now : Int) (live : Bool) : Status :=
  if live = false then ⟨.none, .inactive, [], none, []⟩
  else match s with
    | none => ⟨.none, .noPurchase, [], none, []⟩
    | some s => addAdmin (withCoins (withAds (withWeb (ofStore s now) s now) s now) s now) s now

/-! ### What the rules say -/

/-- The purchase gives access: the store said so less than 15 minutes ago and its end did not come. -/
def storeActive (s : Snapshot) (now : Int) : Bool :=
  !s.retired && fresh s.verified now && ahead s.stop now && s.state.paid
def webActive (s : Snapshot) (now : Int) : Bool := !s.web.isEmpty && ahead s.webStop now
def adminActive (s : Snapshot) (now : Int) : Bool :=
  !s.admin.isEmpty && (decide (none ∈ s.grants) || ahead (latest s.grants) now)

/-- A grant of the team always has a line and a capability; both come from the same rows. -/
def Read (s : Snapshot) : Prop := s.admin = [] ↔ s.grants = []

theorem mem_union (a b : List Nat) (x : Nat) : x ∈ union a b ↔ x ∈ a ∨ x ∈ b := by
  induction b generalizing a with
  | nil => simp [union]
  | cons c rest ih =>
    rw [union, ih]
    by_cases h : c ∈ a
    · simp only [h, ite_true, List.mem_cons]
      constructor
      · rintro (k | k)
        · exact Or.inl k
        · exact Or.inr (Or.inr k)
      · rintro (k | k | k)
        · exact Or.inl k
        · subst k; exact Or.inl h
        · exact Or.inr k
    · simp only [h, ite_false, List.mem_append, List.mem_cons, List.not_mem_nil, or_false, or_assoc]

theorem mem_add (r : Status) (o : Source) (c : List Nat) (e : Option Int) (w : Reason) (now : Int) (x : Nat) :
    x ∈ (add r o c e w now).caps ↔ x ∈ r.caps ∨ (ahead e now = true ∧ x ∈ c) := by
  unfold add
  cases e with
  | none => simp [ahead]
  | some e =>
    simp only [ahead, decide_eq_true_eq]
    split
    · rename_i h
      rcases h with h | h
      · subst h; simp
      · have : ¬ now < e := by omega
        simp [this]
    · rename_i h
      have : now < e := by omega
      simp [mem_union, this]

theorem latest_none (l : List (Option Int)) (h : latest l = none) (n : none ∉ l) : l = [] := by
  cases l with
  | nil => rfl
  | cons a rest =>
    cases a with
    | none => simp at n
    | some e => simp only [latest] at h; split at h <;> contradiction

theorem mem_addAdmin (r : Status) (s : Snapshot) (now : Int) (g : Read s) (x : Nat) :
    x ∈ (addAdmin r s now).caps ↔ x ∈ r.caps ∨ (adminActive s now = true ∧ x ∈ s.admin) := by
  unfold addAdmin adminActive
  by_cases a : s.admin = []
  · simp [a]
  · have a' : s.admin.isEmpty = false := by simpa using a
    by_cases n : none ∈ s.grants
    · simp [a, a', n, mem_union]
    · cases l : latest s.grants with
      | none => exact absurd (latest_none _ l n) (fun k => a (g.mpr k))
      | some e =>
        by_cases p : e ≤ now
        · have : ¬ now < e := by omega
          simp [a, n, p, ahead, this]
        · have : now < e := by omega
          simp [a, a', n, p, ahead, this, mem_union]

theorem mem_store (s : Snapshot) (now : Int) (x : Nat) :
    x ∈ (ofStore s now).caps ↔ storeActive s now = true ∧ x ∈ pro := by
  unfold ofStore storeActive
  cases s.retired <;> cases fresh s.verified now <;> cases ahead s.stop now <;> cases s.state.paid <;> simp

/-- The account has a capability exactly when an active source grants it: no source takes from another one, and
nothing is granted without a source or to an account that is not active. -/
@[rule "B-BR-STORE-02"]
theorem access_is_the_sum_of_the_active_sources (s : Snapshot) (now : Int) (g : Read s) (live : Bool) (x : Nat) :
    x ∈ (evaluate (some s) now live).caps ↔ live = true ∧ (
      (storeActive s now = true ∧ x ∈ pro) ∨ (webActive s now = true ∧ x ∈ s.web) ∨
      (ahead s.ads now = true ∧ x ∈ pro) ∨ (ahead s.coins now = true ∧ x ∈ pro) ∨
      (adminActive s now = true ∧ x ∈ s.admin)) := by
  cases live with
  | false => simp [evaluate]
  | true =>
  simp only [true_and]
  have w : (ahead s.webStop now = true ∧ x ∈ s.web) ↔ (webActive s now = true ∧ x ∈ s.web) := by
    unfold webActive
    cases k : s.web with
    | nil => simp
    | cons a rest => simp
  unfold evaluate withCoins withAds withWeb
  simp only [Bool.true_eq_false, ite_false]
  rw [mem_addAdmin _ _ _ g, mem_add, mem_add, mem_add, mem_store, w]
  simp only [or_assoc]

theorem tiers_add (r : Status) (o : Source) (c : List Nat) (e : Option Int) (w : Reason) (now : Int) (h : c ≠ []) :
    (add r o c e w now).tiers = r.tiers ++ (if ahead e now then [(o, e)] else []) := by
  unfold add
  cases e with
  | none => simp [ahead]
  | some e =>
    by_cases k : e ≤ now
    · have : ¬ now < e := by omega
      simp [k, ahead, this]
    · have : now < e := by omega
      simp [h, k, ahead, this]

theorem tiers_web (r : Status) (s : Snapshot) (now : Int) :
    (withWeb r s now).tiers = r.tiers ++ (if webActive s now then [(.web, s.webStop)] else []) := by
  unfold withWeb webActive
  by_cases h : s.web = []
  · rw [h]; unfold add; cases s.webStop <;> simp
  · rw [tiers_add _ _ _ _ _ _ h]
    have : s.web.isEmpty = false := by simpa using h
    simp [this]

theorem tiers_admin (r : Status) (s : Snapshot) (now : Int) (g : Read s) :
    (addAdmin r s now).tiers = r.tiers ++ (if adminActive s now then s.grants.map (Source.admin, ·) else []) := by
  unfold addAdmin adminActive
  by_cases a : s.admin = []
  · simp [a]
  · have a' : s.admin.isEmpty = false := by simpa using a
    by_cases n : none ∈ s.grants
    · simp [a, a', n]
    · cases l : latest s.grants with
      | none => exact absurd (latest_none _ l n) (fun k => a (g.mpr k))
      | some e =>
        by_cases p : e ≤ now
        · have : ¬ now < e := by omega
          simp [a, n, p, ahead, this]
        · have : now < e := by omega
          simp [a, a', n, p, ahead, this]

theorem tiers_store (s : Snapshot) (now : Int) :
    (ofStore s now).tiers = if storeActive s now then [(if s.apple then .appStore else .play, s.stop)] else [] := by
  unfold ofStore storeActive
  cases s.retired <;> cases fresh s.verified now <;> cases ahead s.stop now <;> cases s.state.paid <;> simp

/-- The status has one line for each active source, with the end of that source. -/
@[rule "B-BR-STORE-02"]
theorem each_active_source_has_its_line (s : Snapshot) (now : Int) (g : Read s) :
    (evaluate (some s) now true).tiers =
      (if storeActive s now then [(if s.apple then .appStore else .play, s.stop)] else []) ++
      (if webActive s now then [(.web, s.webStop)] else []) ++ (if ahead s.ads now then [(.ads, s.ads)] else []) ++
      (if ahead s.coins now then [(.coins, s.coins)] else []) ++
      (if adminActive s now then s.grants.map (Source.admin, ·) else []) := by
  unfold evaluate
  simp only [Bool.true_eq_false, ite_false]
  rw [tiers_admin _ _ _ g]
  unfold withCoins withAds
  rw [tiers_add _ _ _ _ _ _ (by simp [pro]), tiers_add _ _ _ _ _ _ (by simp [pro]), tiers_web, tiers_store]

/-- Ad time changes no line of another source: it never extends, delays or replaces one. -/
@[rule "B-BR-ADS-06"]
theorem ads_leave_the_other_sources_alone (s : Snapshot) (now : Int) (g : Read s) (e : Option Int) :
    (evaluate (some { s with ads := e }) now true).tiers.filter (fun t => t.1 ≠ .ads) =
      (evaluate (some s) now true).tiers.filter (fun t => t.1 ≠ .ads) := by
  rw [each_active_source_has_its_line s now g, each_active_source_has_its_line { s with ads := e } now g]
  have a (e : Option Int) : List.filter (fun t => decide (t.1 ≠ Source.ads))
      (if ahead e now = true then [(Source.ads, e)] else []) = [] := by split <;> simp
  have b : storeActive { s with ads := e } now = storeActive s now := rfl
  have c : webActive { s with ads := e } now = webActive s now := rfl
  have d : adminActive { s with ads := e } now = adminActive s now := rfl
  simp only [List.filter_append, a, b, c, d]

/-- Neither does coin time. -/
@[rule "B-BR-COIN-16"]
theorem coins_leave_the_other_sources_alone (s : Snapshot) (now : Int) (g : Read s) (e : Option Int) :
    (evaluate (some { s with coins := e }) now true).tiers.filter (fun t => t.1 ≠ .coins) =
      (evaluate (some s) now true).tiers.filter (fun t => t.1 ≠ .coins) := by
  rw [each_active_source_has_its_line s now g, each_active_source_has_its_line { s with coins := e } now g]
  have a (e : Option Int) : List.filter (fun t => decide (t.1 ≠ Source.coins))
      (if ahead e now = true then [(Source.coins, e)] else []) = [] := by split <;> simp
  have b : storeActive { s with coins := e } now = storeActive s now := rfl
  have c : webActive { s with coins := e } now = webActive s now := rfl
  have d : adminActive { s with coins := e } now = adminActive s now := rfl
  simp only [List.filter_append, a, b, c, d]

theorem add_ended (r : Status) (o : Source) (c : List Nat) (e : Option Int) (w : Reason) (now : Int)
    (h : ahead e now = false) : add r o c e w now = r := by
  unfold add
  cases e with
  | none => rfl
  | some e => simp only [ahead, decide_eq_false_iff_not] at h; have : e ≤ now := by omega
              simp [this]

/-- Earned time ends on its own: from its end on, the status is the one of an account that never had it. -/
@[rule "B-BR-ADS-06" "B-BR-COIN-16"]
theorem earned_time_leaves_no_trace (s : Snapshot) (now : Int) (a : ahead s.ads now = false)
    (c : ahead s.coins now = false) :
    evaluate (some s) now true = evaluate (some { s with ads := none, coins := none }) now true := by
  have k : ∀ r : Status, addAdmin r { s with ads := none, coins := none } now = addAdmin r s now := fun _ => rfl
  have w : ∀ r : Status, withWeb r { s with ads := none, coins := none } now = withWeb r s now := fun _ => rfl
  have o : ofStore { s with ads := none, coins := none } now = ofStore s now := rfl
  unfold evaluate
  simp only [Bool.true_eq_false, ite_false, k, w, o]
  unfold withCoins withAds
  rw [add_ended _ _ _ _ _ _ c, add_ended _ _ _ _ _ _ a, add_ended _ _ _ none _ _ rfl, add_ended _ _ _ none _ _ rfl]

/-! ### The end that is shown -/

/-- The end of the access is the end of the last active source, and no source runs longer. -/
def Honest (r : Status) : Prop := (r.caps = [] ↔ r.tiers = []) ∧ (r.tiers ≠ [] → ∃ m, r.stop = some m ∧
  (∃ t ∈ r.tiers, t.2 = some m) ∧ ∀ t ∈ r.tiers, ∀ e, t.2 = some e → e ≤ m)

theorem union_ne_nil (a b : List Nat) (h : b ≠ []) : union a b ≠ [] := by
  intro k
  cases b with
  | nil => exact h rfl
  | cons c rest => have := (mem_union a (c :: rest) c).mpr (Or.inr (by simp)); rw [k] at this; simp at this

theorem honest_add (r : Status) (o : Source) (c : List Nat) (e : Option Int) (w : Reason) (now : Int)
    (h : Honest r) : Honest (add r o c e w now) := by
  unfold add
  cases e with
  | none => exact h
  | some e =>
    by_cases k : c = [] ∨ e ≤ now
    · simp only [k, ite_true]; exact h
    · have c' : c ≠ [] := fun q => k (Or.inl q)
      simp only [k, ite_false]
      refine ⟨by simp [union_ne_nil _ _ c'], fun _ => ?_⟩
      by_cases t : r.tiers = []
      · have hd : had r = false := by simp [had, h.1.mpr t]
        refine ⟨e, ?_, ⟨(o, some e), by simp, rfl⟩, ?_⟩
        · simp only [later, hd]; cases r.stop <;> simp
        · simp [t]
      · obtain ⟨m, s, ⟨u, mu, eu⟩, up⟩ := h.2 t
        have hd : had r = true := by
          have : r.caps ≠ [] := fun q => t (h.1.mp q)
          simpa [had] using this
        by_cases q : e ≤ m
        · refine ⟨m, by simp [later, s, hd, q], ⟨u, by simp [mu], eu⟩, ?_⟩
          intro v hv x hx
          rcases List.mem_append.mp hv with hv | hv
          · exact up v hv x hx
          · simp only [List.mem_singleton] at hv; subst hv; simp only [Option.some.injEq] at hx; omega
        · refine ⟨e, by simp [later, s, q], ⟨(o, some e), by simp, rfl⟩, ?_⟩
          intro v hv x hx
          rcases List.mem_append.mp hv with hv | hv
          · have := up v hv x hx; omega
          · simp only [List.mem_singleton] at hv; subst hv; simp only [Option.some.injEq] at hx; omega

theorem honest_store (s : Snapshot) (now : Int) : Honest (ofStore s now) := by
  unfold Honest ofStore
  cases s.retired <;> cases fresh s.verified now <;> cases k : ahead s.stop now <;> cases s.state.paid <;>
    simp [pro]
  cases q : s.stop with
  | none => simp [ahead, q] at k
  | some v => exact ⟨v, rfl, fun x hx => by injection hx with hx; omega⟩

theorem latest_is_the_last (l : List (Option Int)) (m : Int) (h : latest l = some m) :
    some m ∈ l ∧ ∀ e, some e ∈ l → e ≤ m := by
  induction l generalizing m with
  | nil => simp [latest] at h
  | cons a rest ih =>
    cases a with
    | none =>
      have := ih m h
      exact ⟨by simp [this.1], fun e he => this.2 e (by simpa using he)⟩
    | some a =>
      simp only [latest] at h
      cases k : latest rest with
      | none =>
        rw [k] at h; injection h with h; subst h
        refine ⟨by simp, fun e he => ?_⟩
        rcases List.mem_cons.mp he with he | he
        · injection he with he; omega
        · exfalso
          have : ∀ r : List (Option Int), some e ∈ r → latest r ≠ none := by
            intro r; induction r with
            | nil => simp
            | cons b t it =>
              intro mem q
              cases b with
              | none => exact it (by simpa using mem) q
              | some b => simp only [latest] at q; split at q <;> contradiction
          exact this rest he k
      | some b =>
        rw [k] at h; injection h with h
        have i := ih b k
        refine ⟨?_, fun e he => ?_⟩
        · by_cases c : a ≤ b
          · have : m = b := by omega
            subst this; simp [i.1]
          · have : m = a := by omega
            subst this; simp
        · rcases List.mem_cons.mp he with he | he
          · injection he with he; omega
          · have := i.2 e he; omega

theorem honest_admin (r : Status) (s : Snapshot) (now : Int) (g : Read s) (n : none ∉ s.grants) (h : Honest r) :
    Honest (addAdmin r s now) := by
  unfold addAdmin
  by_cases a : s.admin = []
  · rw [ite_eq_left a]; exact h
  · rw [ite_eq_right a, ite_eq_right n]
    cases l : latest s.grants with
    | none => exact absurd (latest_none _ l n) (fun k => a (g.mpr k))
    | some m =>
      by_cases p : m ≤ now
      · simp only [p, ite_true]; exact h
      · simp only [p, ite_false]
        obtain ⟨isIn, most⟩ := latest_is_the_last _ _ l
        have full : s.grants ≠ [] := fun k => a (g.mpr k)
        refine ⟨by simp [union_ne_nil _ _ a, full], fun _ => ?_⟩
        have mine : ∃ t ∈ r.tiers ++ s.grants.map (Source.admin, ·), t.2 = some m :=
          ⟨(.admin, some m), by simp [isIn], rfl⟩
        have ours : ∀ t ∈ s.grants.map (Source.admin, ·), ∀ e, t.2 = some e → e ≤ m := by
          intro t ht e he
          obtain ⟨q, hq, k⟩ := List.mem_map.mp ht
          subst k; simp only at he; subst he; exact most e hq
        by_cases t : r.tiers = []
        · have hd : had r = false := by simp [had, h.1.mpr t]
          refine ⟨m, ?_, mine, ?_⟩
          · simp only [later, hd]; cases r.stop <;> simp
          · rw [t, List.nil_append]; exact ours
        · obtain ⟨b, sb, ⟨u, mu, eu⟩, up⟩ := h.2 t
          have hd : had r = true := by
            have : r.caps ≠ [] := fun q => t (h.1.mp q)
            simpa [had] using this
          by_cases q : m ≤ b
          · refine ⟨b, by simp [later, sb, hd, q], ⟨u, by simp [mu], eu⟩, ?_⟩
            intro v hv x hx
            rcases List.mem_append.mp hv with hv | hv
            · exact up v hv x hx
            · have := ours v hv x hx; omega
          · refine ⟨m, by simp [later, sb, q], mine, ?_⟩
            intro v hv x hx
            rcases List.mem_append.mp hv with hv | hv
            · have := up v hv x hx; omega
            · exact ours v hv x hx

/-- While something is active, the end that the app shows is the last end of the active sources; the date of a
purchase that gives nothing is never shown as the end of Premium. -/
@[rule "B-BR-STORE-02" "B-BR-ADS-06" "B-BR-COIN-16"]
theorem the_end_is_the_last_active_end (s : Snapshot) (now : Int) (g : Read s)
    (n : none ∉ s.grants) (some_active : (evaluate (some s) now true).tiers ≠ []) :
    ∃ m, (evaluate (some s) now true).stop = some m ∧
      (∃ t ∈ (evaluate (some s) now true).tiers, t.2 = some m) ∧
      ∀ t ∈ (evaluate (some s) now true).tiers, ∀ e, t.2 = some e → e ≤ m := by
  have h : Honest (evaluate (some s) now true) := by
    unfold evaluate withCoins withAds withWeb
    simp only [Bool.true_eq_false, ite_false]
    exact honest_admin _ _ _ g n
      (honest_add _ _ _ _ _ _ (honest_add _ _ _ _ _ _ (honest_add _ _ _ _ _ _ (honest_store s now))))
  exact h.2 some_active

/-- A grant without an end is shown without an end, whatever else is active. -/
@[rule "B-BR-STORE-02"]
theorem an_open_grant_has_no_end (s : Snapshot) (now : Int) (a : s.admin ≠ []) (n : none ∈ s.grants) :
    (evaluate (some s) now true).stop = none := by simp [evaluate, addAdmin, a, n]

/-! ### The App Store lifecycle (B-BR-STORE-06) -/

/-- `domain.AppStoreState`. -/
def appStoreState (status : Int) (renews revoked : Bool) : State :=
  if revoked = true then .revoked
  else if status = 1 then (if renews then .active else .canceled)
  else if status = 2 then .expired
  else if status = 3 then .hold
  else if status = 4 then .grace
  else if status = 5 then .revoked
  else .unknown

/-- `domain.AppStoreValidUntil`. -/
def appStoreStop (state : State) (expires : Int) (grace : Option Int) : Int :=
  match grace with
  | none => expires
  | some g => if state = .grace ∧ expires < g then g else expires

/-- What the App Store said, just verified, on an account without any other source. -/
def apple (status : Int) (renews revoked : Bool) (expires : Int) (grace : Option Int) (now : Int) : Snapshot :=
  let state := appStoreState status renews revoked
  ⟨true, state, some (appStoreStop state expires grace), some now, false, [], none, none, none, [], []⟩

/-- A purchase of the App Store gives Premium only while it is active or in the grace period, never after a
revocation, and never past the paid or grace end. -/
@[rule "B-BR-STORE-06"]
theorem the_app_store_gives_only_paid_time (status : Int) (renews revoked : Bool) (expires : Int)
    (grace : Option Int) (now : Int) (h : (evaluate (some (apple status renews revoked expires grace now)) now
      true).caps ≠ []) : revoked = false ∧ (status = 1 ∧ now < expires ∨ status = 4 ∧
        (now < expires ∨ ∃ g, grace = some g ∧ now < g)) := by
  have g : Read (apple status renews revoked expires grace now) := by simp [Read, apple]
  obtain ⟨x, hx⟩ := List.exists_mem_of_ne_nil _ h
  have := ((access_is_the_sum_of_the_active_sources _ _ g true x).mp hx).2
  simp only [apple, webActive, adminActive, ahead, List.isEmpty_nil, Bool.not_true, Bool.false_and,
    Bool.false_eq_true, false_and, or_false, storeActive, Bool.and_eq_true, decide_eq_true_eq] at this
  obtain ⟨⟨⟨-, before⟩, paid⟩, -⟩ := this
  have r : revoked = false := by cases revoked with
    | false => rfl
    | true => simp [appStoreState, State.paid] at paid
  subst r
  refine ⟨rfl, ?_⟩
  by_cases one : status = 1
  · subst one
    refine Or.inl ⟨rfl, ?_⟩
    cases renews <;> cases grace <;> simp_all [appStoreState, appStoreStop]
  · by_cases four : status = 4
    · subst four
      refine Or.inr ⟨rfl, ?_⟩
      cases grace with
      | none => exact Or.inl (by simpa [appStoreStop] using before)
      | some e =>
        simp only [appStoreStop] at before
        split at before
        · exact Or.inr ⟨e, rfl, before⟩
        · exact Or.inl before
    · exfalso
      unfold appStoreState at paid
      simp only [one, four, Bool.false_eq_true, ite_false] at paid
      repeat' split at paid
      all_goals simp [State.paid] at paid

/-- Turning the renewal off takes nothing away before the end that was paid. -/
@[rule "B-BR-STORE-06"]
theorem cancelling_keeps_the_paid_time (expires now : Int) (h : now < expires) :
    (evaluate (some (apple 1 false false expires none now)) now true).caps = pro := by
  simp [evaluate, apple, appStoreState, appStoreStop, ofStore, fresh, ahead, h, State.paid, withWeb, withAds,
    withCoins, add, addAdmin]

/-- A pending, held, paused, expired, revoked or unknown purchase gives nothing, in any store. -/
@[rule "B-BR-STORE-06"]
theorem only_paid_states_give_access (s : Snapshot) (now : Int) (h : s.state.paid = false) (w : s.web = [])
    (a : ahead s.ads now = false) (c : ahead s.coins now = false) (g : s.admin = []) :
    (evaluate (some s) now true).caps = [] := by
  have o : (ofStore s now).caps = [] := by
    unfold ofStore; simp only [h, Bool.false_eq_true, ite_false]; repeat' split
    all_goals rfl
  have web : ∀ r, withWeb r s now = r := by intro r; unfold withWeb add; rw [w]; cases s.webStop <;> simp
  unfold evaluate
  simp only [Bool.true_eq_false, ite_false, web]
  unfold withCoins withAds addAdmin
  rw [ite_eq_left g, add_ended _ _ _ _ _ _ c, add_ended _ _ _ _ _ _ a, o]

/-! ### Cases for the code -/

def statusCase (s : Option Snapshot) (now : Int) (live : Bool) : Json :=
  let r := evaluate s now live
  vector (Json.mkObj [("now", toJson now), ("live", live), ("held", match s with
      | none => Json.null
      | some s => Json.mkObj [("apple", s.apple), ("state", s.state.code), ("stop", toJson s.stop),
          ("verified", toJson s.verified), ("retired", s.retired), ("web", toJson s.web),
          ("web_stop", toJson s.webStop), ("ads", toJson s.ads), ("coins", toJson s.coins), ("admin", toJson s.admin),
          ("grants", toJson s.grants)])])
    (Json.mkObj [("state", r.state.code), ("reason", r.reason.code), ("caps", toJson r.caps), ("stop", toJson r.stop),
      ("sources", toJson (r.tiers.map fun t => t.1.code)), ("ends", toJson (r.tiers.map fun t => t.2))])

def statusCases : Array Json :=
  let now : Int := 100000
  let base : Snapshot := ⟨false, .active, some (now + 50), some now, false, [], none, none, none, [], []⟩
  let empty := { base with state := .absent, stop := none, verified := none }
  let bools := [false, true]
  let states := State.all.flatMap fun k => bools.map fun p =>
    statusCase (some { base with state := k, apple := p }) now true
  let times := [none, some (now - 900), some (now - 899), some (now + 1)].flatMap fun (v : Option Int) =>
    [none, some now, some (now + 1)].flatMap fun (e : Option Int) => bools.map fun r =>
      statusCase (some { base with verified := v, stop := e, retired := r }) now true
  let ends : List (Option Int) := [none, some now, some (now + 10), some (now + 90)]
  let stores := [base, empty, { base with state := .hold, stop := some (now + 500) },
    { base with state := .revoked, apple := true, stop := some (now + 40) }]
  let earned := stores.flatMap fun s => ends.flatMap fun a => ends.map fun c =>
    statusCase (some { s with ads := a, coins := c }) now true
  let webs := stores.flatMap fun s => ends.flatMap fun w => [[], [0, 3], pro].map fun c =>
    statusCase (some { s with webStop := w, web := c, ads := some (now + 30) }) now true
  let grants : List (List (Option Int)) := [[none], [some now], [some (now + 20)], [some (now + 95), some (now + 20)],
    [some (now + 20), none]]
  let team := stores.flatMap fun s => grants.flatMap fun g => [none, some (now + 60)].flatMap fun (c : Option Int) =>
    [[3], pro].map fun p => statusCase (some { s with grants := g, admin := p, coins := c }) now true
  let none_ := [statusCase none now true, statusCase none now false, statusCase (some base) now false,
    statusCase (some { base with ads := some (now + 9), grants := [none], admin := pro }) now false]
  (states ++ times ++ earned ++ webs ++ team ++ none_).toArray

def appStoreCases : Array Json :=
  let bools := [false, true]
  ([-1, 0, 1, 2, 3, 4, 5, 6].flatMap fun (k : Int) => bools.flatMap fun a => bools.flatMap fun r =>
    [none, some 99, some 100, some 101].map fun (g : Option Int) =>
      let state := appStoreState k a r
      vector (Json.mkObj [("status", toJson k), ("renews", a), ("revoked", r), ("expires", toJson (100 : Int)),
        ("grace", toJson g)]) (toJson (state.code, appStoreStop state 100 g))).toArray

def vectors : List Vectors :=
  [ ⟨"coins/premium-sources", ["B-BR-STORE-02", "B-BR-STORE-06", "B-BR-ADS-06", "B-BR-COIN-16"], statusCases⟩,
    ⟨"coins/app-store-state", ["B-BR-STORE-06"], appStoreCases⟩ ]

end Abastevo.CoinsPremium
