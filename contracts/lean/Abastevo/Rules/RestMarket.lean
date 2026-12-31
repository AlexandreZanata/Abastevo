import Abastevo.Kernel.Contract

/-! Mercado Pro: the free analyses, the paid term and the comparison of cities (`docs/product/market-subscription.md`
and `docs/product/market-pro.md`). -/

namespace Abastevo.RestMarket

open Lean (Json toJson)

/-! ### The free analyses of a month (B-BR-MPRO-02) -/

/-- `domain.Renews`: the first day of the next month in UTC. -/
def renews (year month : Nat) : Nat × Nat := if month = 12 then (year + 1, 1) else (year, month + 1)

/-- One analysis: when it was asked, whether a paid term covers it, what it asks and whether an answer came out. The
question is the operation and its normalized text; `domain.Query` keeps only a digest of both. -/
structure Call where
  year : Nat
  month : Nat
  paid : Bool
  what : Bool × Nat
  answered : Bool
  deriving Repr

structure Usage where
  renewal : Nat × Nat
  used : List (Bool × Nat)
  deriving Repr

/-- What is left of the usage when a call comes: a new month starts empty. -/
def Usage.at_ (u : Usage) (c : Call) : List (Bool × Nat) := if u.renewal = renews c.year c.month then u.used else []

/-- `Service.Analyze` around `domain.Admit` and `domain.Repeated`: whether the analysis runs, and the usage after it. -/
def step (u : Usage) (c : Call) : Bool × Usage :=
  let used := u.at_ c
  let renewal := renews c.year c.month
  if c.paid = false ∧ 10 ≤ used.length ∧ c.what ∉ used then (false, ⟨renewal, used⟩)
  else if c.answered = true ∧ c.paid = false ∧ c.what ∉ used then (true, ⟨renewal, c.what :: used⟩)
  else (true, ⟨renewal, used⟩)

def run : Usage → List Call → List (Bool × Usage)
  | _, [] => []
  | u, c :: t => step u c :: run (step u c).2 t

/-- The allowance renews once for each calendar month: two moments share it only in the same month of the same year. -/
@[rule "B-BR-MPRO-02"]
theorem one_renewal_for_each_month (y m y' m' : Nat) (a : 1 ≤ m ∧ m ≤ 12) (b : 1 ≤ m' ∧ m' ≤ 12) :
    renews y m = renews y' m' ↔ y = y' ∧ m = m' := by
  unfold renews
  split <;> split <;> simp <;> omega

theorem at_ok (u : Usage) (c : Call) (h : u.used.Nodup ∧ u.used.length ≤ 10) :
    (u.at_ c).Nodup ∧ (u.at_ c).length ≤ 10 := by
  unfold Usage.at_; split
  · exact h
  · simp

theorem step_ok (u : Usage) (c : Call) (h : u.used.Nodup ∧ u.used.length ≤ 10) :
    (step u c).2.used.Nodup ∧ (step u c).2.used.length ≤ 10 := by
  have ⟨n, l⟩ := at_ok u c h
  simp only [step]
  split
  · exact ⟨n, l⟩
  · next a =>
    split
    · next b =>
      refine ⟨List.nodup_cons.mpr ⟨b.2.2, n⟩, ?_⟩
      have : ¬ 10 ≤ (u.at_ c).length := fun x => a ⟨b.2.1, x, b.2.2⟩
      simp only [List.length_cons]; omega
    · exact ⟨n, l⟩

/-- Whatever an account asks, never more than ten different questions are used in a month. -/
@[rule "B-BR-MPRO-02"]
theorem at_most_ten_different_questions (calls : List Call) (u : Usage) (h : u.used.Nodup ∧ u.used.length ≤ 10) :
    ∀ x ∈ run u calls, x.2.used.Nodup ∧ x.2.used.length ≤ 10 := by
  induction calls generalizing u with
  | nil => intro x m; cases m
  | cons c t ih =>
    intro x m
    rcases List.mem_cons.mp m with rfl | m
    · exact step_ok u c h
    · exact ih _ (step_ok u c h) x m

/-- The same question on the same operation runs again until the month changes and uses nothing more. -/
@[rule "B-BR-MPRO-02"]
theorem a_repeated_question_costs_nothing (u : Usage) (c : Call) (month : u.renewal = renews c.year c.month)
    (seen : c.what ∈ u.used) : step u c = (true, u) := by
  have e : u.at_ c = u.used := by simp [Usage.at_, month]
  simp only [step, e, seen, not_true_eq_false, and_false, ite_false]
  rw [← month]

/-- An analysis is refused only to an account without a paid term that already used ten others in this month. In a new
month every question runs again. -/
@[rule "B-BR-MPRO-02"]
theorem a_refusal_needs_ten_others_in_this_month (u : Usage) (c : Call) :
    (step u c).1 = false ↔
      c.paid = false ∧ u.renewal = renews c.year c.month ∧ 10 ≤ u.used.length ∧ c.what ∉ u.used := by
  simp only [step, Usage.at_]
  by_cases m : u.renewal = renews c.year c.month
  · simp only [m, ite_true, true_and]
    split
    · next h => simp [h]
    · next h => split <;> simp <;> exact fun a b => Decidable.by_contra fun x => h ⟨a, b, x⟩
  · simp only [m, ite_false, false_and, and_false, iff_false]
    simp; split <;> simp

/-- Only an answer uses the allowance: a failed analysis and one of a subscriber leave it as it was. -/
@[rule "B-BR-MPRO-02"]
theorem only_a_free_answer_is_counted (u : Usage) (c : Call) (h : c.answered = false ∨ c.paid = true) :
    (step u c).2.used = u.at_ c := by
  simp only [step]
  split
  · rfl
  · split
    · next b => rcases h with h | h <;> simp [h] at b
    · rfl

/-- An analysis on one operation leaves the questions of the other as they were, so the same text is a new question
there. -/
@[rule "B-BR-MPRO-02"]
theorem the_two_operations_never_share_a_question (u : Usage) (c : Call) (operation : Bool) (n : Nat)
    (other : operation ≠ c.what.1) : (operation, n) ∈ (step u c).2.used ↔ (operation, n) ∈ u.at_ c := by
  simp only [step]
  split
  · rfl
  · split
    · rw [List.mem_cons]
      exact ⟨fun h => h.elim (fun e => absurd (congrArg Prod.fst e) other) id, .inr⟩
    · rfl

/-- The first answer to a question of a free account uses one of the ten, and no more. -/
@[rule "B-BR-MPRO-02"]
theorem a_new_answer_uses_one (u : Usage) (c : Call) (free : c.paid = false) (answered : c.answered = true)
    (ran : (step u c).1 = true) (new : c.what ∉ u.at_ c) : (step u c).2.used = c.what :: u.at_ c := by
  simp only [step] at ran ⊢
  split
  · next h => rw [ite_eq_left h] at ran; cases ran
  · rw [ite_eq_left ⟨answered, free, new⟩]

/-! ### The paid term (B-BR-MPRO-03) -/

inductive Contract | none_ | pending | processing | active | pastDue | cancelled | reversed
  deriving DecidableEq, Repr

namespace Contract
def all : List Contract := [none_, pending, processing, active, pastDue, cancelled, reversed]
def code : Contract → String
  | none_ => "" | pending => "pending" | processing => "processing" | active => "active" | pastDue => "past_due"
  | cancelled => "cancelled" | reversed => "reversed"
end Contract

/-- `domain.Covered`; a term that was never paid has no start. -/
def covered (state : Contract) (start : Option Nat) (end_ : Nat) (undone : Bool) (now : Nat) : Bool :=
  match state, start with
  | .active, some s | .pastDue, some s | .cancelled, some s => !undone && decide (s ≤ now) && decide (now < end_)
  | _, _ => false

/-- Access exists only inside a paid term that nobody took back, and only with a contract that Stripe confirmed. -/
@[rule "B-BR-MPRO-03"]
theorem access_needs_a_paid_term_that_still_runs (c : Contract) (start : Option Nat) (e now : Nat) (undone : Bool)
    (h : covered c start e undone now = true) :
    undone = false ∧ (∃ s, start = some s ∧ s ≤ now ∧ now < e) ∧ (c = .active ∨ c = .pastDue ∨ c = .cancelled) := by
  cases c <;> cases start <;> simp [covered] at h ⊢ <;> exact ⟨h.1.1, h.1.2, h.2⟩

/-- Cancelling keeps what was paid: until the end of the term the access is that of an active contract. -/
@[rule "B-BR-MPRO-03"]
theorem cancelling_keeps_the_paid_remainder (start : Option Nat) (e now : Nat) (undone : Bool) :
    covered .cancelled start e undone now = covered .active start e undone now := by
  cases start <;> rfl

/-- A full refund or an open dispute removes the access at once, in every state and at every moment. -/
@[rule "B-BR-MPRO-03"]
theorem a_reversed_payment_removes_the_access (c : Contract) (start : Option Nat) (e now : Nat) :
    covered c start e true now = false := by
  cases c <;> cases start <;> simp [covered]

/-- After the end of the term the access does not come back without another payment. -/
@[rule "B-BR-MPRO-03"]
theorem the_access_ends_with_the_term (c : Contract) (start : Option Nat) (e now later : Nat) (undone : Bool)
    (over : e ≤ now) (after : now ≤ later) : covered c start e undone later = false := by
  cases c <;> cases start <;> simp [covered] <;> omega

/-! ### The comparison of cities (B-BR-MPRO-04) -/

def insert_ (a : Nat) : List Nat → List Nat
  | [] => [a]
  | b :: t => if a ≤ b then a :: b :: t else b :: insert_ a t

def sort : List Nat → List Nat
  | [] => []
  | a :: t => insert_ a (sort t)

/-- No city equals the one before it. -/
def apart : List Nat → Bool
  | a :: b :: t => decide (a ≠ b) && apart (b :: t)
  | _ => true

/-- `marketComparison`: the cities in order, which also are the key of the metering. -/
def compare (known : Nat → Bool) (cities : List Nat) : Option (List Nat) :=
  if cities.length < 2 ∨ 5 < cities.length then none
  else if (sort cities).all known && apart (sort cities) then some (sort cities) else none

theorem insert_comm (a b : Nat) (l : List Nat) : insert_ a (insert_ b l) = insert_ b (insert_ a l) := by
  induction l with
  | nil => simp only [insert_]; split <;> split <;> first | rfl | (have : a = b := by omega); subst this; rfl | omega
  | cons c t ih =>
    rcases Nat.lt_trichotomy a b with z | rfl | z
    · have w : ¬ b ≤ a := by omega
      have v : a ≤ b := by omega
      by_cases x : a ≤ c <;> by_cases y : b ≤ c <;> simp only [insert_, x, y, v, w, ite_true, ite_false, ih]
      omega
    · rfl
    · have w : ¬ a ≤ b := by omega
      have v : b ≤ a := by omega
      by_cases x : a ≤ c <;> by_cases y : b ≤ c <;> simp only [insert_, x, y, v, w, ite_true, ite_false, ih]
      omega

theorem sort_of_perm {l m : List Nat} (h : l.Perm m) : sort l = sort m := by
  induction h with
  | nil => rfl
  | cons a _ ih => simp only [sort, ih]
  | swap a b l => simp only [sort]; exact insert_comm b a (sort l)
  | trans _ _ x y => exact x.trans y

theorem insert_perm (a : Nat) (l : List Nat) : (insert_ a l).Perm (a :: l) := by
  induction l with
  | nil => exact .refl _
  | cons b t ih =>
    simp only [insert_]; split
    · exact .refl _
    · exact (ih.cons b).trans (.swap a b t)

theorem sort_perm : ∀ l : List Nat, (sort l).Perm l
  | [] => .refl _
  | a :: t => (insert_perm a (sort t)).trans ((sort_perm t).cons a)

theorem insert_sorted (a : Nat) (l : List Nat) (h : l.Pairwise (· ≤ ·)) : (insert_ a l).Pairwise (· ≤ ·) := by
  induction l with
  | nil => simp [insert_]
  | cons b t ih =>
    have ⟨x, y⟩ := List.pairwise_cons.mp h
    simp only [insert_]; split
    · next le =>
      refine List.pairwise_cons.mpr ⟨fun c m => ?_, h⟩
      rcases List.mem_cons.mp m with rfl | m
      · exact le
      · exact Nat.le_trans le (x c m)
    · next le =>
      refine List.pairwise_cons.mpr ⟨fun c m => ?_, ih y⟩
      rcases List.mem_cons.mp ((insert_perm a t).mem_iff.mp m) with rfl | m
      · omega
      · exact x c m

theorem sort_sorted : ∀ l : List Nat, (sort l).Pairwise (· ≤ ·)
  | [] => .nil
  | a :: t => insert_sorted a _ (sort_sorted t)

theorem apart_iff_nodup : ∀ l : List Nat, l.Pairwise (· ≤ ·) → (apart l = true ↔ l.Nodup)
  | [], _ => by simp [apart]
  | [a], _ => by simp [apart]
  | a :: b :: t, h => by
    have ⟨x, y⟩ := List.pairwise_cons.mp h
    have ih := apart_iff_nodup (b :: t) y
    simp only [apart, Bool.and_eq_true, decide_eq_true_eq, ih, List.nodup_cons (a := a)]
    refine and_congr_left fun _ => ⟨fun ne m => ?_, fun n e => n (by rw [e]; exact .head _)⟩
    have low := x b (.head _)
    rcases List.mem_cons.mp m with e | m
    · exact ne e
    · have := (List.pairwise_cons.mp y).1 a m; omega

/-- A comparison is accepted exactly for two to five different cities of the edition; everything else stops here,
before the metering. -/
@[rule "B-BR-MPRO-04"]
theorem two_to_five_different_known_cities (known : Nat → Bool) (cities : List Nat) :
    (compare known cities).isSome = true ↔
      2 ≤ cities.length ∧ cities.length ≤ 5 ∧ cities.Nodup ∧ ∀ c ∈ cities, known c = true := by
  have p := sort_perm cities
  have a : (sort cities).all known = true ↔ ∀ c ∈ cities, known c = true := by
    simp only [List.all_eq_true]; exact ⟨fun h c m => h c (p.mem_iff.mpr m), fun h c m => h c (p.mem_iff.mp m)⟩
  have b := (apart_iff_nodup _ (sort_sorted cities)).trans p.nodup_iff
  unfold compare
  split
  · next h => simp; intro x y; omega
  · next h =>
    split
    · next k =>
      rw [Bool.and_eq_true, a, b] at k
      simp only [Option.isSome_some, true_iff]; exact ⟨by omega, by omega, k.2, k.1⟩
    · next k =>
      rw [Bool.and_eq_true, a, b] at k
      simp only [Option.isSome_none, Bool.false_eq_true, false_iff]; exact fun x => k ⟨x.2.2.2, x.2.2.1⟩

/-- The same set in another order has the same key, so it counts once; and two sets that share a key are the same. -/
@[rule "B-BR-MPRO-04"]
theorem the_key_is_the_set_of_cities (known : Nat → Bool) (x y : List Nat) (ok : (compare known x).isSome = true) :
    compare known x = compare known y ↔ x.Perm y := by
  constructor
  · intro h
    have oky := ok; rw [h] at oky
    have value : ∀ z, (compare known z).isSome = true → compare known z = some (sort z) := by
      intro z hz; unfold compare at hz ⊢; split at hz
      · cases hz
      · next n => rw [ite_eq_right n]; split at hz
                  · next k => rw [ite_eq_left k]
                  · cases hz
    rw [value x ok, value y oky] at h
    exact (sort_perm x).symm.trans ((Option.some.inj h) ▸ sort_perm y)
  · intro h; unfold compare; rw [sort_of_perm h, h.length_eq]

/-- One area of the map for one vehicle type, or for all of them (`marketRegion.row`). -/
structure Area where
  total : Int
  /-- The change against the same month twelve months before, when that month is known. -/
  delta : Option Int
  types : List (String × Int × Option Int)
  deriving Repr

def row (a : Area) (segment : String) : Option (Int × Option Int) :=
  if segment = "" then some (a.total, a.delta.map fun d => a.total - d)
  else (a.types.find? fun t => t.1 = segment).map fun t => (t.2.1, t.2.2)

/-- The number of a year before gives back the published change, and a missing year stays missing instead of zero. -/
@[rule "B-BR-MPRO-04"]
theorem a_missing_year_stays_missing (a : Area) :
    ∃ before, row a "" = some (a.total, before) ∧ (before = none ↔ a.delta = none) ∧
      ∀ b, before = some b → a.delta = some (a.total - b) := by
  refine ⟨a.delta.map fun d => a.total - d, by simp [row], by simp, fun b h => ?_⟩
  cases d : a.delta with
  | none => rw [d] at h; cases h
  | some x =>
    rw [d] at h; simp at h; simp; omega

/-- A type that the edition does not have gives no row: never the total, never a zero. -/
@[rule "B-BR-MPRO-04"]
theorem an_unknown_type_has_no_row (a : Area) (s : String) (named : s ≠ "") (unknown : ∀ t ∈ a.types, t.1 ≠ s) :
    row a s = none := by
  simp only [row, named, ite_false, Option.map_eq_none_iff, List.find?_eq_none, decide_eq_true_eq]
  exact unknown

/-! ### Cases -/

def ask (year month : Nat) (paid : Bool) (op : Bool) (n : Nat) (answered : Bool := true) : Call :=
  ⟨year, month, paid, (op, n), answered⟩

def many (n : Nat) (op := false) (month := 11) : List Call := (List.range n).map fun i => ask 2026 month false op i

def months : List (List Call) := [
  many 12, many 9 ++ many 2 true, many 10 ++ many 10, many 10 ++ [ask 2026 11 false true 3],
  many 10 ++ [ask 2026 11 true false 40, ask 2026 11 false false 40, ask 2026 11 false false 4],
  many 10 ++ [ask 2026 12 false false 40, ask 2026 12 false false 0, ask 2027 1 false false 0,
    ask 2027 12 false false 0],
  many 11 (month := 12) ++ [ask 2027 1 false false 99, ask 2027 1 false false 99],
  (List.range 12).map (fun i => ask 2026 11 false false i false) ++ [ask 2026 11 false false 7],
  (List.range 12).map (fun i => ask 2026 11 true false i) ++ many 3,
  [ask 2026 11 false false 1, ask 2026 11 false true 1, ask 2026 11 false false 1, ask 2026 11 false true 1 false],
  (List.range 12).map (fun i => ask 2026 (i + 1) false false i),
  (List.range 12).map (fun i => ask (2026 + i) 12 false (i % 2 == 0) 5),
  many 9 ++ [ask 2026 11 false true 50 false, ask 2026 11 false true 50, ask 2026 11 false true 51 false,
    ask 2026 11 false true 51],
  [ask 2028 2 false false 1, ask 2028 3 false false 1, ask 2028 2 false false 1]]

def queries : Vectors where
  name := "rest/free-queries"
  rules := ["B-BR-MPRO-02"]
  cases := (months.map fun calls =>
    vector (Json.mkObj [("calls", toJson (calls.map fun c => Json.mkObj [("year", toJson c.year), ("month",
      toJson c.month),
        ("paid", toJson c.paid), ("opportunities", toJson c.what.1), ("query", toJson c.what.2),
        ("answered", toJson c.answered)]))])
      (toJson ((run ⟨(0, 0), []⟩ calls).map fun (ok, u) => Json.mkObj [("runs", toJson ok), ("used",
        toJson u.used.length),
        ("renews", toJson [u.renewal.1, u.renewal.2])]))).toArray

def terms : Vectors where
  name := "rest/paid-cover"
  rules := ["B-BR-MPRO-03"]
  cases := (Contract.all.flatMap fun c => [false, true].flatMap fun undone =>
    ([(none, 200, 150), (none, 200, 0)] ++ [99, 100, 101, 199, 200, 201].map fun now => (some 100, 200, now)).map
      fun (start, e, now) =>
        vector (Json.mkObj [("state", toJson c.code), ("start", toJson start), ("end", toJson e), ("reversed",
          toJson undone),
          ("now", toJson now)]) (toJson (covered c start e undone now))).toArray

def cities : List Nat := [5107925, 5107909, 5103403, 3550308, 3304557, 5300108]

def sets : List (List Nat) :=
  [[], [5107925], cities, cities.take 5, (cities.take 5).reverse, cities.take 4, [5107925, 5107925], [5107925, 9999999],
    [9999999, 5107925], [5107925, 5107909, 5107925], [3550308, 5107925, 3304557, 5107925, 5300108]] ++
  (cities.flatMap fun a => cities.map fun b => [a, b]) ++
  ((cities.take 3).flatMap fun a => (cities.take 3).flatMap fun b => (cities.take 3).map fun c => [a, b, c])

def comparisons : Vectors where
  name := "rest/market-comparison"
  rules := ["B-BR-MPRO-04"]
  cases := (sets.map fun s => vector (toJson (s.map toString))
    (toJson ((compare (fun c => cities.contains c) s).map fun k => k.map toString))).toArray

def rows : Vectors where
  name := "rest/market-row"
  rules := ["B-BR-MPRO-04"]
  cases := ([none, some 0, some 5, some (-7), some 100].flatMap fun delta =>
    ["", "Automóvel", "Caminhão", "Motoneta", "automóvel"].map fun s =>
      let a : Area := ⟨100, delta, [("Automóvel", 60, some 55), ("Caminhão", 0, none), ("Automóvel", 1, none)]⟩
      vector (Json.mkObj [("total", toJson a.total), ("delta", toJson a.delta), ("segment", toJson s),
          ("types", toJson (a.types.map fun t => Json.mkObj [("name", toJson t.1), ("count", toJson t.2.1),
            ("previous", toJson t.2.2)]))])
        (match row a s with
          | none => Json.null
          | some (n, p) => Json.mkObj [("count", toJson n), ("previous", toJson p)])).toArray

def vectors : List Vectors := [queries, terms, comparisons, rows]

end Abastevo.RestMarket
