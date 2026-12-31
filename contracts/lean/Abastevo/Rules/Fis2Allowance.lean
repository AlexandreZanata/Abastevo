import Abastevo.Kernel.Contract

/-! Places of the document allowance and the redacted status of the journals
(`docs/enterprise/modules/fiscal-issuance.md`, section 13). Model of `client.DocumentFits`, `allowance` and
`countState`. The count itself is made by SQL, so the sequence model states what it has to give. -/

namespace Abastevo.Fis2Allowance

open Lean

inductive Plan | starter | business | scale | unknown
  deriving DecidableEq, Repr

def Plan.code : Plan → String
  | starter => "STARTER" | business => "BUSINESS" | scale => "SCALE" | unknown => "FREE"

def limit : Plan → Int
  | .starter => 100 | .business => 1000 | .scale => 5000 | .unknown => 0

/-- `DocumentFits`: room for one more document. -/
def fits (limit confirmed pending : Int) : Bool :=
  decide (0 ≤ confirmed) && decide (0 ≤ pending) && decide (confirmed + pending < limit)

/-! ### A term over time -/

/-- What the journal says that a reserved place is worth. -/
inductive Worth | pending | confirmed | released
  deriving DecidableEq, Repr

/-- The place of each operation. An operation has at most one. -/
abbrev Term := List (Nat × Worth)

inductive Step
  /-- A new reservation, or the same command again. -/
  | reserve (op : Nat)
  /-- The journal reached a final state: a document or none. -/
  | settle (op : Nat) (document : Bool)
  deriving DecidableEq, Repr

def count (w : Worth) (t : Term) : Int := (t.filter fun p => p.2 = w).length

def used (t : Term) : Int := count .confirmed t + count .pending t

def Term.has (t : Term) (op : Nat) : Bool := t.any fun p => p.1 = op

def settleOne (op : Nat) (document : Bool) (p : Nat × Worth) : Nat × Worth :=
  if p.1 = op ∧ p.2 = .pending then (p.1, if document then .confirmed else .released) else p

/-- One step. The answer says whether the command was accepted. -/
def step (limit : Int) (t : Term) : Step → Term × Bool
  | .reserve op =>
    if t.has op then (t, true)
    else if fits limit (count .confirmed t) (count .pending t) then ((op, .pending) :: t, true)
    else (t, false)
  | .settle op document => (t.map (settleOne op document), true)

def run (limit : Int) (steps : List Step) : Term := steps.foldl (fun t s => (step limit t s).1) []

theorem count_nonneg (w : Worth) (t : Term) : 0 ≤ count w t := by simp [count]

theorem count_cons (w : Worth) (p : Nat × Worth) (t : Term) :
    count w (p :: t) = count w t + if p.2 = w then 1 else 0 := by
  unfold count
  by_cases h : p.2 = w <;> simp [h]

theorem settle_keeps_the_limit (op : Nat) (document : Bool) (t : Term) :
    used (t.map (settleOne op document)) ≤ used t := by
  induction t with
  | nil => simp
  | cons p t ih =>
    unfold used at ih ⊢
    simp only [List.map_cons, count_cons]
    have one : ((if (settleOne op document p).2 = .confirmed then 1 else 0 : Int) +
        if (settleOne op document p).2 = .pending then 1 else 0) ≤
        (if p.2 = .confirmed then 1 else 0) + if p.2 = .pending then 1 else 0 := by
      unfold settleOne
      split
      · rename_i c
        rw [c.2]
        cases document <;> simp
      · exact Int.le_refl _
    omega

theorem step_keeps_the_limit (limit : Int) (t : Term) (s : Step) (h : used t ≤ limit) :
    used (step limit t s).1 ≤ limit := by
  cases s with
  | settle op document => exact Int.le_trans (settle_keeps_the_limit op document t) h
  | reserve op =>
    unfold step
    simp only
    split
    · exact h
    · split
      · rename_i f
        simp only [fits, Bool.and_eq_true, decide_eq_true_eq] at f
        unfold used
        simp only [count_cons, reduceCtorEq, ite_false, ite_true]
        omega
      · exact h

/-- Confirmed plus pending never pass the allowance, whatever the order of reservations and answers. -/
@[rule "B-BR-FIS-245"]
theorem never_passes_the_allowance (limit : Int) (h : 0 ≤ limit) (steps : List Step) :
    used (run limit steps) ≤ limit := by
  unfold run
  have start : used [] ≤ limit := by simpa [used, count] using h
  generalize ([] : Term) = t at start ⊢
  induction steps generalizing t with
  | nil => exact start
  | cons s rest ih => exact ih _ (step_keeps_the_limit limit t s start)

theorem has_map (op x : Nat) (document : Bool) (t : Term) : Term.has (t.map (settleOne op document)) x = t.has x := by
  unfold Term.has
  rw [List.any_map]
  congr 1
  funext p
  simp only [Function.comp, settleOne]
  split <;> rfl

/-- A repeated command is the same operation: it is accepted, also in a full term, and takes no other place.
The database holds this part (B-BR-FIS-244), so it carries no rule. -/
theorem repeated_command_counts_once (limit : Int) (t : Term) (op : Nat) (between : List Step)
    (h : (step limit t (.reserve op)).2 = true) :
    let later := between.foldl (fun t s => (step limit t s).1) (step limit t (.reserve op)).1
    step limit later (.reserve op) = (later, true) := by
  have placed : (step limit t (.reserve op)).1.has op = true := by
    unfold step at h ⊢
    simp only at h ⊢
    split
    · assumption
    · rename_i a
      rw [ite_eq_right a] at h
      split
      · simp [Term.has]
      · rename_i b
        rw [ite_eq_right b] at h
        exact absurd h (by simp)
  have stays : ∀ (l : List Step) (u : Term), u.has op = true →
    (l.foldl (fun t s => (step limit t s).1) u).has op = true := by
    intro l
    induction l with
    | nil => exact fun u h => h
    | cons s rest ih =>
      intro u hu
      refine ih _ ?_
      cases s with
      | settle x d => exact (has_map x op d u).trans hu
      | reserve x =>
        unfold step
        simp only
        split
        · exact hu
        · split
          · unfold Term.has at hu ⊢
            simp [hu]
          · exact hu
  intro later
  have := stays between _ placed
  show step limit later (.reserve op) = (later, true)
  unfold step
  simp only [later]
  rw [ite_eq_left this]

/-- Only a final answer without a document gives a place back. A place without an answer stays taken.
The database holds this part (B-BR-FIS-244), so the cases below do not prove it for the product. -/
theorem only_the_journal_releases (limit : Int) (t : Term) (op : Nat) (h : (op, Worth.pending) ∈ t) (s : Step)
    (other : ∀ d, s ≠ .settle op d) : (op, Worth.pending) ∈ (step limit t s).1 := by
  cases s with
  | reserve x =>
    unfold step
    simp only
    split
    · exact h
    · split
      · exact List.mem_cons_of_mem _ h
      · exact h
  | settle x d =>
    have ne : op ≠ x := fun e => other d (by rw [e])
    refine List.mem_map.2 ⟨(op, .pending), h, ?_⟩
    simp [settleOne, ne]

/-! ### The term that pays -/

structure Status where
  state : String
  plan : Plan
  canWrite : Bool
  start : Int
  stop : Int
  access : Int
  deriving Repr

/-- `allowance`: the term that is valid now. -/
def Status.term (s : Status) : Bool :=
  (s.state == "ACTIVE" || s.state == "GRACE") && s.canWrite && decide (0 < s.start) && decide (s.start < s.stop) &&
    decide (s.stop ≤ s.access) && decide (s.plan ≠ .unknown)

/-- A new reservation needs a paid term or its grace. Every other state refuses. -/
@[rule "B-BR-FIS-245"]
theorem only_a_paid_term_reserves (s : Status) (h : s.term = true) :
    (s.state = "ACTIVE" ∨ s.state = "GRACE") ∧ s.canWrite = true ∧ 0 < limit s.plan := by
  simp only [Status.term, Bool.and_eq_true, Bool.or_eq_true, beq_iff_eq, decide_eq_true_eq] at h
  refine ⟨h.1.1.1.1.1, h.1.1.1.1.2, ?_⟩
  cases p : s.plan <;> simp_all [limit]

/-! ### The redacted status -/

inductive Kind | goods | service
  deriving DecidableEq, Repr

inductive Stage | preparing | sent | review | matched | rejected | abandoned
  deriving DecidableEq, Repr

def Stage.open_ : Stage → Bool
  | preparing | sent | review => true
  | _ => false

/-- A row of the redacted copy. A name that this release does not know is `none`. -/
structure Row where
  kind : Option Kind
  stage : Option Stage
  attempts : Int
  /-- Zero is a missing time. -/
  oldest : Nat
  deriving DecidableEq, Repr

def Row.known (r : Row) : Bool := r.kind.isSome && r.stage.isSome && decide (1 ≤ r.attempts) && decide (r.oldest ≠ 0)

def total : List Row → Int
  | [] => 0
  | r :: rest => r.attempts + total rest

def Row.at (k : Kind) (s : Stage) (r : Row) : Bool := decide (r.kind = some k ∧ r.stage = some s)

/-- The count of one state. The code writes the number of the row and does not add it, so the last row wins. -/
def counted : List Row → Kind → Stage → Int
  | [], _, _ => 0
  | r :: rest, k, s => if r.at k s && !rest.any (Row.at k s) then r.attempts else counted rest k s

theorem counted_absent (rows : List Row) (k : Kind) (s : Stage) (h : rows.any (Row.at k s) = false) :
    counted rows k s = 0 := by
  induction rows with
  | nil => rfl
  | cons r rest ih =>
    simp only [List.any_cons, Bool.or_eq_false_iff] at h
    simp [counted, h.1, ih h.2]

/-- The oldest open attempt of a kind. -/
def waiting (k : Kind) : List Row → Option Nat
  | [] => none
  | r :: rest =>
    if r.kind = some k ∧ r.stage.any Stage.open_ = true then
      match waiting k rest with
      | none => some r.oldest
      | some t => some (min r.oldest t)
    else waiting k rest

def stages : List Stage := [.preparing, .sent, .review, .matched, .rejected, .abandoned]

structure Summary where
  counts : Kind → Stage → Int
  since : Kind → Option Nat

/-- `JournalStatus`: the whole answer or none. -/
def summary (rows : List Row) : Option Summary :=
  if rows.all Row.known then some ⟨counted rows, fun k => waiting k rows⟩ else none

/-- An unknown kind or state refuses the whole answer, and every attempt is in exactly one count. The query groups
by kind and state, so no pair comes twice. -/
@[rule "B-BR-FIS-246"]
theorem answer_is_never_partial (rows : List Row) (s : Summary) (h : summary rows = some s)
    (grouped : (rows.map fun r => (r.kind, r.stage)).Nodup) :
    (∀ r ∈ rows, r.known = true) ∧
      total rows = (([Kind.goods, .service].flatMap fun k => stages.map fun g => s.counts k g).sum) := by
  unfold summary at h
  split at h
  · rename_i all
    rw [List.all_eq_true] at all
    simp only [Option.some.injEq] at h
    subst h
    refine ⟨all, ?_⟩
    simp only
    induction rows with
    | nil => rfl
    | cons r rest ih =>
      simp only [List.map_cons, List.nodup_cons] at grouped
      have known := all r (by simp)
      have sum := ih grouped.2 (fun x m => all x (List.mem_cons_of_mem _ m))
      obtain ⟨kind, stage, n, t⟩ := r
      match kind, stage with
      | none, _ => simp [Row.known] at known
      | some _, none => simp [Row.known] at known
      | some kind, some stage =>
        have only : rest.any (Row.at kind stage) = false := by
          rw [List.any_eq_false]
          intro x m e
          simp only [Row.at, decide_eq_true_eq] at e
          exact grouped.1 (List.mem_map.2 ⟨x, m, by rw [e.1, e.2]⟩)
        have zero := counted_absent rest kind stage only
        have own : counted (⟨some kind, some stage, n, t⟩ :: rest) kind stage = n := by
          rw [counted, only]; simp [Row.at]
        have others : ∀ k g, ¬(kind = k ∧ stage = g) →
            counted (⟨some kind, some stage, n, t⟩ :: rest) k g = counted rest k g := by
          intro k g ne
          rw [counted]
          simp [Row.at, ne]
        rw [total, sum]
        generalize counted (⟨some kind, some stage, n, t⟩ :: rest) = after at own others ⊢
        generalize counted rest = before at zero others ⊢
        cases kind <;> cases stage <;> simp [stages, own, others, zero] <;> omega
  · exact absurd h (by simp)

/-- `since` is the time of the oldest attempt that still waits, and absent only when none waits. -/
@[rule "B-BR-FIS-246"]
theorem since_is_the_oldest_open (k : Kind) (rows : List Row) :
    match waiting k rows with
    | none => ∀ r ∈ rows, r.kind = some k → r.stage.any Stage.open_ = false
    | some t => (∃ r ∈ rows, r.kind = some k ∧ r.stage.any Stage.open_ = true ∧ r.oldest = t) ∧
        ∀ r ∈ rows, r.kind = some k → r.stage.any Stage.open_ = true → t ≤ r.oldest := by
  induction rows with
  | nil => simp [waiting]
  | cons r rest ih =>
    have e : waiting k (r :: rest) = if r.kind = some k ∧ r.stage.any Stage.open_ = true then
        (match waiting k rest with | none => some r.oldest | some t => some (min r.oldest t)) else waiting k rest := rfl
    rw [e]
    by_cases c : r.kind = some k ∧ r.stage.any Stage.open_ = true
    · rw [ite_eq_left c]
      cases w : waiting k rest with
      | none =>
        rw [w] at ih
        simp only at ih ⊢
        refine ⟨⟨r, by simp, c.1, c.2, rfl⟩, fun x m a b => ?_⟩
        rcases List.mem_cons.1 m with e | e
        · rw [e]; exact Nat.le_refl _
        · have := ih x e a; rw [b] at this; exact absurd this (by simp)
      | some t =>
        rw [w] at ih
        simp only at ih ⊢
        obtain ⟨⟨y, my, ky, oy, ty⟩, low⟩ := ih
        refine ⟨?_, fun x m a b => ?_⟩
        · rcases Nat.le_total r.oldest t with l | l
          · exact ⟨r, by simp, c.1, c.2, by omega⟩
          · exact ⟨y, by simp [my], ky, oy, by omega⟩
        · rcases List.mem_cons.1 m with e | e
          · rw [e]; omega
          · have := low x e a b; omega
    · rw [ite_eq_right c]
      cases w : waiting k rest with
      | none =>
        rw [w] at ih
        simp only at ih ⊢
        intro x m a
        rcases List.mem_cons.1 m with e | e
        · rw [e] at a ⊢; cases o : r.stage.any Stage.open_ with
          | false => rfl
          | true => exact absurd ⟨a, o⟩ c
        · exact ih x e a
      | some t =>
        rw [w] at ih
        simp only at ih ⊢
        obtain ⟨⟨y, my, rest_⟩, low⟩ := ih
        refine ⟨⟨y, by simp [my], rest_⟩, fun x m a b => ?_⟩
        rcases List.mem_cons.1 m with e | e
        · rw [e] at a b; exact absurd ⟨a, b⟩ c
        · exact low x e a b

/-! ### Cases for the code -/

def plans : List Plan := [.starter, .business, .scale, .unknown]

def fitsCases : Array Json :=
  (plans.flatMap fun p =>
    let l := limit p
    [(0, 0), (l - 1, 0), (0, l - 1), (l, 0), (0, l), (l + 1, 0), (l - 1, 1), (l - 2, 1), (1, l - 1), (1, l - 2), (-1,
      0), (0, -1), (-1, 1),
      (l, -1), (l / 2, l - l / 2), (l / 2, l - l / 2 - 1)].map fun (c, q) =>
        vector (Json.mkObj [("plan", p.code), ("confirmed", (c : Int)), ("pending", (q : Int))])
          (Json.mkObj [("limit", l), ("fits", fits l c q)])).toArray

def Step.json : Step → Json
  | reserve op => Json.mkObj [("reserve", op), ("document", false)]
  | settle op d => Json.mkObj [("settle", op), ("document", d)]

/-- Runs on the Starter plan that begin with some confirmed documents. -/
def runCases : Array Json :=
  let filled (n : Nat) : List Step := (List.range n).flatMap fun i => [.reserve (i + 1), .settle (i + 1) true]
  let answer (first : Nat) (steps : List Step) : Json :=
    let start := run 100 (filled first)
    let last := steps.foldl (fun (t, l) s => let n := step 100 t s; (n.1, l ++ [n.2])) (start, ([] : List Bool))
    vector (Json.mkObj [("confirmed", first), ("steps", Json.arr (steps.map Step.json).toArray)])
      (Json.mkObj [("accepted", Json.arr (last.2.map (Json.bool ·)).toArray), ("confirmed", count .confirmed last.1),
        ("pending", count .pending last.1)])
  let runs : List (List Step) :=
    [[.reserve 200], [.reserve 200, .reserve 200, .reserve 200], [.reserve 200, .reserve 201], [.reserve 200,
      .settle 200 true, .reserve 201],
     [.reserve 200, .settle 200 false, .reserve 201], [.reserve 200, .settle 200 false, .reserve 200, .reserve 201],
     [.reserve 200, .settle 200 false, .reserve 201, .reserve 202], [.reserve 200, .settle 200 true,
       .settle 200 false, .reserve 201],
     [.reserve 200, .reserve 201, .settle 201 true, .reserve 201], [.reserve 1, .reserve 200]]
  ([0, 98, 99, 100].flatMap fun n => runs.map (answer n)).toArray

def termCases : Array Json :=
  let s : Status := { state := "ACTIVE", plan := .starter, canWrite := true, start := 1000, stop := 2000
                      access := 2000 }
  let cases : List Status :=
    (["ACTIVE", "GRACE", "REVIEW", "UNPAID", "ENDED", "ABANDONED", "NONE", ""].map fun x => { s with state := x }) ++
    (plans.flatMap fun p => [{ s with plan := p }, { s with plan := p, state := "GRACE" }]) ++
    [{ s with canWrite := false }, { s with state := "GRACE", canWrite := false }, { s with start := 0 },
      { s with start := -1 },
     { s with start := 1 }, { s with start := 1999 }, { s with start := 2000 }, { s with start := 2001 },
       { s with access := 1999 },
     { s with access := 2001 }]
  (cases.map fun s =>
    vector (Json.mkObj [("state", s.state), ("plan", s.plan.code), ("canWrite", s.canWrite), ("start", s.start),
      ("stop", s.stop),
      ("access", s.access)])
      (if s.term then Json.mkObj [("enabled", true), ("start", s.start), ("stop", s.stop), ("limit", limit s.plan)]
        else Json.mkObj [("enabled", false), ("start", (0 : Nat)), ("stop", (0 : Nat)), ("limit", (0 : Nat))])).toArray

def Kind.code : Kind → String
  | goods => "GOODS" | service => "SERVICE"

def Stage.code : Stage → String
  | preparing => "PREPARING" | sent => "SENT" | review => "REVIEW" | matched => "MATCHED" | rejected => "REJECTED"
  | abandoned => "ABANDONED"

def countCases : Array Json :=
  let answer (rows : List Row) : Json :=
    let side (s : Summary) (k : Kind) : Json :=
      Json.mkObj [("counts", Json.arr (stages.map fun g => (s.counts k g : Json)).toArray), ("since",
        (s.since k).getD 0)]
    vector
      (Json.arr (rows.map fun r => Json.mkObj [("kind", (r.kind.map Kind.code).getD "CARGO"),
        ("state", (r.stage.map Stage.code).getD "LOST"), ("attempts", r.attempts), ("oldest", r.oldest)]).toArray)
      (match summary rows with
        | none => Json.null
        | some s => Json.arr #[side s .goods, side s .service])
  let full : List Row := [Kind.goods, .service].flatMap fun k => stages.zipIdx.map fun (g, i) =>
    ⟨some k, some g, i + 1 + (if k = .goods then 10 else 20), 500 - 7 * i⟩
  let r : Row := ⟨some .goods, some .sent, 2, 90⟩
  ([[], full, full.reverse, [r], [{ r with kind := none }], [{ r with stage := none }], [{ r with attempts := 0 }],
    [{ r with attempts := -1 }],
    [{ r with attempts := 1 }], [{ r with oldest := 0 }], full ++ [{ r with stage := none }],
      [{ r with kind := none }] ++ full,
    [r, ⟨some .goods, some .review, 1, 80⟩], [r, ⟨some .goods, some .review, 1, 100⟩],
    [r, ⟨some .goods, some .matched, 1, 10⟩], [⟨some .goods, some .matched, 1, 10⟩],
    [⟨some .goods, some .rejected, 3, 10⟩, ⟨some .service, some .abandoned, 1, 5⟩],
    [r, ⟨some .service, some .preparing, 4, 7⟩], [r, { r with attempts := 5, oldest := 95 }],
    [{ r with attempts := 5, oldest := 95 }, r]] ++
   (stages.map fun g => [(⟨some .goods, some g, 1, 60⟩ : Row)]) ++
   (stages.map fun g => [(⟨some .service, some g, 9, 61⟩ : Row)])).map answer |>.toArray

def vectors : List Vectors :=
  [ ⟨"fis2/allowance-fits", ["B-BR-FIS-245"], fitsCases⟩,
    ⟨"fis2/allowance-run", ["B-BR-FIS-245"], runCases⟩,
    ⟨"fis2/allowance-term", ["B-BR-FIS-245"], termCases⟩,
    ⟨"fis2/journal-count", ["B-BR-FIS-246"], countCases⟩ ]

end Abastevo.Fis2Allowance
