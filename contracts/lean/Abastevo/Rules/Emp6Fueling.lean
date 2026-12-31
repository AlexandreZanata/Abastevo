import Abastevo.Rules.FuelingsReview

/-! What the reviewer, the author and the amendment rules may do to one fueling (`docs/enterprise/contract.md`,
B-BR-EMP-625, 635, 651 and 653). The states, the history and the reviewer's decision are those of `FuelingsReview`. -/

namespace Abastevo.Emp6Fueling

open Lean FuelingsReview

/-- What one stored entry does to the version in force. -/
theorem one_entry (s t : Standing) (e : Entry) (h : FuelingsReview.read s e = some t) :
    t.state ≠ .draft ∧ (t.state = .inReview → e.kind = .«open») := by
  obtain ⟨kind, revision, state⟩ := e
  unfold FuelingsReview.read at h
  cases kind <;> simp only at h
  case void => split at h <;> simp_all <;> subst h <;> simp
  case amend =>
    split at h
    · rename_i ok; simp only [Option.some.injEq] at h; subst h; simp [ok.1]
    · cases h
  all_goals
    split at h
    · cases h
    · cases k : s.state <;> simp [k, next] at h <;> obtain ⟨_, rfl⟩ := h <;> simp

theorem last_entry (history : List Entry) (from_ s : Standing) (some_entry : history ≠ [])
    (h : history.foldlM FuelingsReview.read from_ = some s) :
    s.state ≠ .draft ∧ (s.state = .inReview → ∃ e, history.getLast? = some e ∧ e.kind = .«open») := by
  induction history generalizing from_ with
  | nil => exact absurd rfl some_entry
  | cons e rest ih =>
    simp only [List.foldlM_cons, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
    obtain ⟨t, one, others⟩ := h
    by_cases z : rest = []
    · subst z
      simp only [List.foldlM_nil, Option.pure_def, Option.some.injEq] at others
      subst others
      exact ⟨(one_entry _ _ _ one).1, fun r => ⟨e, by simp, (one_entry _ _ _ one).2 r⟩⟩
    · obtain ⟨a, b⟩ := ih t z others
      refine ⟨a, fun r => ?_⟩
      obtain ⟨last, is, kind⟩ := b r
      exact ⟨last, by simp [List.getLast?_cons, is], kind⟩

theorem standing_fold {history : List Entry} {s : Standing} (h : standing history = some s) :
    history ≠ [] ∧ history.foldlM FuelingsReview.read {} = some s := by
  unfold standing at h
  split at h
  · cases h
  · exact ⟨by assumption, h⟩

/-- An approval always follows an explicit opening: a record is in review only when its last entry is the opening. -/
@[rule "B-BR-EMP-625"]
theorem an_approval_follows_an_opening (history : List Entry) (s : Standing) (h : standing history = some s)
    (d : Decision) (same : d.state = s.state) (approved : decision d = .done .approved) :
    ∃ e, history.getLast? = some e ∧ e.kind = .«open» := by
  obtain ⟨some_entry, fold⟩ := standing_fold h
  have step := (accepted d _ approved).2.2.2.2.1
  rw [only_an_approval_approves d approved] at step
  have : d.state = .inReview := by revert step; cases d.state <;> simp [next]
  exact (last_entry history _ s some_entry fold).2 (same ▸ this)

/-- Whoever decides has the right, wrote nothing of the fueling, is not responsible for it, and read its last
version. -/
@[rule "B-BR-EMP-625"]
theorem a_decision_is_of_another_person_with_the_right (d : Decision) (s : State) (h : decision d = .done s) :
    d.permitted = true ∧ d.who = .someoneElse ∧ d.current = true :=
  ⟨(accepted d s h).2.2.1, (accepted d s h).2.2.2.1, (accepted d s h).2.1⟩

/-- A rejection says whether the fuel entered the tank, and nothing else says it. -/
@[rule "B-BR-EMP-625"]
theorem a_rejection_says_if_the_fuel_entered_the_tank (d : Decision) (s : State) (h : decision d = .done s) :
    d.tankGiven = true ↔ s = .rejected := by
  have step := (accepted d s h).2.2.2.2.1
  have asked : decide (d.kind = .reject) = d.tankGiven := by
    unfold decision at h
    split at h
    · cases h
    · rename_i ok; simp only [not_or, Decidable.not_not] at ok; exact ok.2.1
  rw [← asked]
  revert step
  cases d.state <;> cases d.kind <;> simp [next] <;> rintro rfl <;> simp

/-- No warning is lost in an approval: each one has its own note. -/
@[rule "B-BR-EMP-625"]
theorem an_approval_has_a_note_for_each_warning (d : Decision) (h : decision d = .done .approved) :
    ∀ w ∈ d.warnings, d.notes.lookup w = some .said := by
  have := ((accepted d _ h).2.2.2.2.2 (only_an_approval_approves d h)).2
  simp only [noted, Bool.and_eq_true, List.all_eq_true, decide_eq_true_eq] at this
  exact this.2

/-! ### The author's own change (`AuthorChange.Next`) -/

structure Change where
  kind : Kind := .resubmit
  revision : Nat := 1
  reason : Text := .empty
  who : Who := .author
  permitted : Bool := true
  deriving DecidableEq

def change (history : List Entry) (c : Change) : Except Answer Entry :=
  if history = [] ∨ c.kind ≠ .cancel ∧ c.kind ≠ .resubmit then .error .invalid
  else match standing history with
    | none => .error .unavailable
    | some s =>
      if s.after = true then .error .conflict
      else if c.revision = 0 ∨ c.reason = .blank ∨ c.reason = .long ∨ c.kind = .resubmit ∧ c.reason ≠ .empty then
        .error .invalid
      else if c.permitted = false ∨ c.who ≠ .author then .error .forbidden
      else if c.revision ≠ s.revision then .error .conflict
      else match next s.state c.kind with
        | none => .error .conflict
        | some t => .ok ⟨c.kind, if c.kind = .resubmit then s.revision + 1 else s.revision, t⟩

/-- What an accepted change of the author means. -/
theorem changed {history : List Entry} {c : Change} {e : Entry} (h : change history c = .ok e) :
    ∃ s, standing history = some s ∧ s.after = false ∧ c.permitted = true ∧ c.who = .author ∧ c.revision = s.revision ∧
      (c.kind = .cancel ∨ c.kind = .resubmit) ∧ next s.state c.kind = some e.state ∧ e.kind = c.kind ∧
      e.revision = if c.kind = .resubmit then s.revision + 1 else s.revision := by
  unfold change at h
  split at h
  · cases h
  · rename_i kind
    split at h
    · cases h
    · rename_i s at_
      split at h
      · cases h
      · rename_i after
        split at h
        · cases h
        · split at h
          · cases h
          · rename_i right
            split at h
            · cases h
            · rename_i version
              split at h
              · cases h
              · rename_i t step
                simp only [Except.ok.injEq] at h
                subst h
                refine ⟨s, at_, by simpa using after, by simp_all, by simp_all, by simpa using version, ?_, step,
                  rfl, rfl⟩
                simp only [not_or] at kind
                rcases Decidable.em (c.kind = .cancel) with k | k
                · exact .inl k
                · exact .inr (Decidable.not_not.mp fun r => kind.2 ⟨k, r⟩)

/-- Only the author, with a current right, changes a fueling, and only the version that the author read. -/
@[rule "B-BR-EMP-635"]
theorem only_the_author_changes_the_version_they_read (history : List Entry) (c : Change) (e : Entry)
    (h : change history c = .ok e) :
    c.who = .author ∧ c.permitted = true ∧ ∃ s, standing history = some s ∧ c.revision = s.revision := by
  obtain ⟨s, at_, _, right, who, version, _⟩ := changed h
  exact ⟨who, right, s, at_, version⟩

/-- A correction answers a return and opens the next version for a new review; a cancellation comes before the review
or after a return, and makes no version. -/
@[rule "B-BR-EMP-635"]
theorem a_correction_answers_a_return (history : List Entry) (c : Change) (e : Entry) (h : change history c = .ok e)
    (s : Standing) (at_ : standing history = some s) :
    (c.kind = .resubmit → s.state = .returned ∧ e.state = .submitted ∧ e.revision = s.revision + 1) ∧
    (c.kind = .cancel → (s.state = .submitted ∨ s.state = .returned) ∧ e.state = .cancelled ∧
      e.revision = s.revision) := by
  obtain ⟨s', at', _, _, _, _, _, step, _, version⟩ := changed h
  obtain rfl : s' = s := Option.some.inj (at' ▸ at_)
  obtain ⟨some_entry, fold⟩ := standing_fold at_
  have written := (last_entry history _ _ some_entry fold).1
  constructor <;> intro k <;> rw [k] at step version
  · revert step; cases s'.state <;> simp [next, version] <;> exact Eq.symm
  · revert step written; cases s'.state <;> simp [next, version] <;> exact Eq.symm

/-- The change is one more entry of a history that stays readable. -/
@[rule "B-BR-EMP-635"]
theorem a_change_only_adds_an_entry (history : List Entry) (c : Change) (e : Entry) (h : change history c = .ok e) :
    standing (history ++ [e]) = some ⟨e.revision, e.state, false⟩ := by
  obtain ⟨s, at_, after, _, _, _, kind, step, same, version⟩ := changed h
  rw [standing_append history e s at_]
  obtain ⟨k, r, t⟩ := e
  obtain ⟨sr, ss, sa⟩ := s
  simp only at after step same version
  subst same after version
  rcases kind with k | k <;> rw [k] at step <;> simp [FuelingsReview.read, k, step]

/-- The same command sent again is refused, so a repeated send makes no second version and no second cancellation. -/
@[rule "B-BR-EMP-635"]
theorem the_same_change_is_made_once (history : List Entry) (c : Change) (e : Entry) (h : change history c = .ok e) :
    ∀ again, change (history ++ [e]) c ≠ .ok again := by
  intro again twice
  have now := a_change_only_adds_an_entry history c e h
  obtain ⟨s, _, _, _, _, version, kind, step, _, next_⟩ := changed h
  obtain ⟨s', at', _, _, _, version', _, step', _, _⟩ := changed twice
  obtain rfl : _ = s' := Option.some.inj (now ▸ at')
  simp only at version' step'
  rcases kind with k | k
  · rw [k] at step step'
    have : e.state = .cancelled := by revert step; cases s.state <;> simp [next] <;> exact Eq.symm
    simp [this, next] at step'
  · simp only [k, ite_true] at next_; omega

/-- While somebody reviews a fueling, and after it is approved, rejected, cancelled or voided, its author changes
nothing. -/
@[rule "B-BR-EMP-635" "B-BR-EMP-653"]
theorem a_fueling_in_other_hands_is_closed_to_its_author (history : List Entry) (c : Change) (e : Entry)
    (h : change history c = .ok e) (s : Standing) (at_ : standing history = some s) :
    s.state ≠ .inReview ∧ s.state ≠ .approved ∧ s.state ≠ .rejected ∧ s.state ≠ .cancelled ∧ s.state ≠ .voided := by
  obtain ⟨s', at', _, _, _, _, kind, step, _⟩ := changed h
  obtain rfl : s' = s := Option.some.inj (at' ▸ at_)
  revert step
  rcases kind with k | k <;> rw [k] <;> cases s'.state <;> simp [next]

/-! ### Two fuelings that look alike -/

/-- The day and the minute of the day, when it is known. -/
structure Supply where
  asset : Nat := 1
  product : String := "DIESEL_S10"
  day : Nat := 10
  minute : Option Nat := some 480
  quantity : Int := 100
  paid : Int := 500
  deriving DecidableEq, Repr

/-- `Supply.Similar`. -/
def similar (a b : Supply) (window : Nat) : Bool :=
  let near := match a.minute, b.minute with
    | some m, some n => decide (((a.day * 1440 + m : Nat) : Int) - (b.day * 1440 + n : Nat) ≤ window) &&
        decide (((b.day * 1440 + n : Nat) : Int) - (a.day * 1440 + m : Nat) ≤ window)
    | _, _ => a.day == b.day
  a.asset == b.asset && a.product == b.product &&
    (near && (a.quantity == b.quantity || a.paid == b.paid) ||
      a.day == b.day && a.quantity == b.quantity && a.paid == b.paid)

/-- Only the same vehicle and the same product, with the same quantity or the same amount, look alike. -/
@[rule "B-BR-EMP-651"]
theorem only_the_same_vehicle_and_product_look_alike (a b : Supply) (window : Nat) (h : similar a b window = true) :
    a.asset = b.asset ∧ a.product = b.product ∧ (a.quantity = b.quantity ∨ a.paid = b.paid) := by
  simp only [similar, Bool.and_eq_true, Bool.or_eq_true, beq_iff_eq] at h
  obtain ⟨⟨asset, product⟩, ⟨_, q⟩ | ⟨⟨_, q⟩, _⟩⟩ := h
  · exact ⟨asset, product, q⟩
  · exact ⟨asset, product, .inl q⟩

/-- Each of the two shows the other, so neither is approved without the question. -/
@[rule "B-BR-EMP-651"]
theorem each_of_the_two_shows_the_other (a b : Supply) (window : Nat) : similar a b window = similar b a window := by
  have turned {α : Type} [BEq α] [LawfulBEq α] (x y : α) : (x == y) = (y == x) := by
    rw [Bool.eq_iff_iff]; constructor <;> intro h <;> simp only [beq_iff_eq] at h ⊢ <;> exact h.symm
  unfold similar
  rw [turned a.asset b.asset, turned a.product b.product, turned a.quantity b.quantity, turned a.paid b.paid,
    turned a.day b.day]
  cases a.minute with
  | none => cases b.minute <;> rfl
  | some m => cases b.minute with
    | none => rfl
    | some n => simp only [Bool.and_comm (decide (((a.day * 1440 + m : Nat) : Int) - _ ≤ _))]

/-- Keeping both holds for the two versions compared: when the other one is corrected, the old answer is refused and a
new one is needed. -/
@[rule "B-BR-EMP-651"]
theorem a_corrected_fueling_is_questioned_again (k : KeepBoth) (corrected : Nat) (later : k.otherRevision < corrected)
    (pairs : ∀ p ∈ k.pairs, p.other = k.other → p.revision = corrected) : keepBoth k ≠ none := by
  intro h
  obtain ⟨_, _, _, _, p, m, other, version, _⟩ := keeping_both_needs_a_reason_and_another_person k h
  have := pairs p m other
  omega

/-- Whoever keeps both wrote neither and drove neither, and says why; a pair already decided is not decided again. -/
@[rule "B-BR-EMP-651"]
theorem both_are_kept_by_a_third_person_once (k : KeepBoth) (h : keepBoth k = none) :
    k.opened = .someoneElse ∧ k.compared = .someoneElse ∧ k.reason = .said ∧ ∃ p ∈ k.pairs, p.decided = false := by
  obtain ⟨reason, opened, compared, _, p, m, _, _, open_⟩ := keeping_both_needs_a_reason_and_another_person k h
  exact ⟨opened, compared, reason, p, m, open_⟩

/-! ### The void of an approved fueling (`CheckVoid`) -/

inductive Month | «open» | locked | reopened | unproven
  deriving DecidableEq, Repr

namespace Month
def all : List Month := [.«open», .locked, .reopened, .unproven]
def code : Month → String
  | «open» => "OPEN" | locked => "LOCKED" | reopened => "REOPENED" | unproven => "REOPENED_WITHOUT_PROOF"
end Month

structure Voiding where
  named : Bool := true
  current : Bool := true
  state : State := .approved
  /-- A correction of the approved record waits for its own decision. -/
  waiting : Bool := false
  permitted : Bool := true
  who : Who := .someoneElse
  month : Month := .«open»
  reason : Text := .said
  deriving DecidableEq

inductive Refusal | invalid | forbidden | self | conflict | reason | month | unavailable
  deriving DecidableEq, Repr

def Refusal.code : Refusal → String
  | invalid => "INVALID" | forbidden => "FORBIDDEN" | self => "SELF_APPROVAL" | conflict => "CONFLICT"
  | reason => "REASON_REQUIRED" | month => "PERIOD_LOCKED" | unavailable => "UNAVAILABLE"

/-- Nothing is the answer that voids. -/
def voiding (v : Voiding) : Option Refusal :=
  if v.named = false then some .invalid
  else if v.permitted = false then some .forbidden
  else if v.who ≠ .someoneElse then some .self
  else if v.current = false ∨ v.state ≠ .approved ∨ v.waiting = true then some .conflict
  else if v.reason ≠ .said then some .reason
  else match v.month with
    | .locked => some .month
    | .unproven => some .unavailable
    | _ => none

/-- A void needs an approved record, a reason, a person who neither wrote nor drove it, and a month that takes changes;
a month that says it was reopened without the proof takes none. -/
@[rule "B-BR-EMP-653"]
theorem a_void_needs_a_reason_another_person_and_an_open_month (v : Voiding) (h : voiding v = none) :
    v.state = .approved ∧ v.permitted = true ∧ v.who = .someoneElse ∧ v.reason = .said ∧ v.current = true ∧
      v.waiting = false ∧ (v.month = .«open» ∨ v.month = .reopened) := by
  unfold voiding at h
  split at h
  · cases h
  · split at h
    · cases h
    · rename_i right
      split at h
      · cases h
      · rename_i who
        split at h
        · cases h
        · rename_i version
          split at h
          · cases h
          · rename_i reason
            simp only [not_or, Bool.not_eq_true, Bool.not_eq_false, Decidable.not_not] at right who version reason
            refine ⟨version.2.1, right, who, reason, version.1, version.2.2, ?_⟩
            revert h
            cases v.month <;> simp

/-- The void is one more entry: the version stays, and nothing before it is lost. -/
@[rule "B-BR-EMP-653"]
theorem a_void_keeps_the_version_and_the_history (history : List Entry) (s : Standing) (e : Entry)
    (at_ : standing history = some s) (approved : s.state = .approved) (void : e.kind = .void) :
    standing (history ++ [e]) = some ⟨s.revision, .voided, true⟩ := by
  rw [standing_append history e s at_]
  obtain ⟨kind, revision, state⟩ := e
  simp only at void
  subst void
  simp [FuelingsReview.read, approved]

/-- A voided fueling is voided for good: no decision, no second void and no other entry is accepted. -/
@[rule "B-BR-EMP-653"]
theorem a_voided_fueling_takes_nothing_else (history : List Entry) (s : Standing) (at_ : standing history = some s)
    (voided : s.state = .voided) :
    (∀ e, standing (history ++ [e]) = none) ∧ (∀ d : Decision, d.state = s.state → ∀ t, decision d ≠ .done t) ∧
    (∀ v : Voiding, v.state = s.state → voiding v ≠ none) := by
  refine ⟨fun e => ?_, fun d same t done => ?_, fun v same none_ => ?_⟩
  · rw [standing_append history e s at_]
    obtain ⟨kind, revision, state⟩ := e
    cases kind <;> simp [FuelingsReview.read, voided, next]
  · have := (accepted d t done).2.2.2.2.1
    rw [same, voided] at this
    simp [next] at this
  · have := (a_void_needs_a_reason_another_person_and_an_open_month v none_).1
    rw [same, voided] at this
    cases this

/-! ### Cases for the code -/

/-- How a fueling reaches each state, and two versions of the author's hand. -/
def lives : List (List Entry) :=
  let sent : List Entry := [⟨.submit, 1, .submitted⟩]
  let seen := sent ++ [⟨.«open», 1, .inReview⟩]
  let back := seen ++ [⟨.«return», 1, .returned⟩]
  let approved := seen ++ [⟨.approve, 1, .approved⟩]
  [[], sent, seen, back, seen ++ [⟨.reject, 1, .rejected⟩], sent ++ [⟨.cancel, 1, .cancelled⟩], approved,
   back ++ [⟨.resubmit, 2, .submitted⟩], back ++ [⟨.resubmit, 2, .submitted⟩, ⟨.«open», 2, .inReview⟩,
     ⟨.«return», 2, .returned⟩], approved ++ [⟨.amend, 2, .approved⟩], approved ++ [⟨.void, 1, .voided⟩],
   [⟨.«open», 1, .inReview⟩], back ++ [⟨.resubmit, 1, .submitted⟩], approved ++
   [⟨.void, 1, .voided⟩, ⟨.void, 1, .voided⟩]]

def word : Answer → String
  | .invalid => "INVALID" | .unavailable => "UNAVAILABLE" | .conflict => "CONFLICT" | .forbidden => "FORBIDDEN"
  | _ => "OTHER"

def changeCases : Array Json :=
  let one (history : List Entry) (c : Change) :=
    vector (Json.mkObj [("history", Json.arr (history.map fun e => Json.mkObj [("kind", e.kind.code),
        ("revision", e.revision), ("state", e.state.code)]).toArray), ("kind", c.kind.code), ("revision", c.revision),
        ("reason", c.reason.text), ("who", c.who.code), ("permitted", c.permitted)])
      (match change history c with
        | .ok e => Json.mkObj [("answer", "DONE"), ("revision", e.revision), ("state", e.state.code)]
        | .error a => Json.mkObj [("answer", word a)])
  let commands := [Kind.cancel, .resubmit].flatMap fun k => [0, 1, 2, 3].map fun r =>
      { kind := k, revision := r : Change }
  let returned := lives.getD 3 []
  let others := [Kind.cancel, .resubmit].flatMap fun k =>
    ([Text.empty, .blank, .said, .long].map fun r => { kind := k, reason := r : Change }) ++
    ([Who.someoneElse, .responsible].map fun w => { kind := k, who := w : Change }) ++
    [{ kind := k, permitted := false }, { kind := k, permitted := false, revision := 9 },
     { kind := k, who := .someoneElse, revision := 9 }]
  ((lives.flatMap fun h => commands.map (one h)) ++ others.map (one returned) ++
    Kind.all.map fun k => one returned { kind := k }).toArray

def supplyJson (s : Supply) : Json := Json.mkObj [("asset", s.asset), ("product", s.product), ("day", s.day),
  ("minute", toJson s.minute), ("quantity", s.quantity), ("paid", s.paid)]

def similarCases : Array Json :=
  let one (a b : Supply) (window : Nat) :=
    vector (Json.mkObj [("one", supplyJson a), ("other", supplyJson b), ("window", window)]) (similar a b window)
  let moments : List (Nat × Option Nat) := [(10, some 480), (10, some 510), (10, some 511), (10, some 450),
      (10, some 449),
    (10, none), (11, none), (11, some 480), (9, some 1439)]
  let values : List (Int × Int) := [(100, 500), (101, 500), (100, 501), (101, 501)]
  let near := moments.flatMap fun (d, m) => values.map fun (q, p) =>
    one {} { day := d, minute := m, quantity := q, paid := p } 30
  let untimed := moments.flatMap fun (d, m) => values.map fun (q, p) =>
    one { day := d, minute := m, quantity := q, paid := p } { minute := none } 30
  (near ++ untimed ++ [one {} { asset := 2 } 30, one {} { product := "ETHANOL" } 30,
    one { minute := some 1430 } { day := 11, minute := some 10, paid := 9 } 30,
    one { minute := some 1430 } { day := 11, minute := some 21, paid := 9 } 30, one {} { quantity := 9 } 0,
    one {} { minute := some 481, quantity := 9 } 0]).toArray

def voidCases : Array Json :=
  let one (v : Voiding) :=
    vector (Json.mkObj [("named", v.named), ("current", v.current), ("state", v.state.code), ("waiting", v.waiting),
      ("permitted", v.permitted), ("who", v.who.code), ("month", v.month.code), ("reason", v.reason.text)])
      (match voiding v with | none => "" | some r => r.code)
  let states := State.all.flatMap fun s => Month.all.map fun m => one { state := s, month := m }
  let people := [Who.someoneElse, .author, .responsible].flatMap fun w => [true, false].flatMap fun p =>
    [true, false].map fun c => one { who := w, permitted := p, current := c }
  let reasons := [Text.empty, .blank, .said, .long].flatMap fun r => Month.all.map fun m =>
      one { reason := r, month := m }
  (states ++ people ++ reasons ++ [one { named := false }, one { waiting := true },
      one { waiting := true, reason := .empty },
    one { named := false, permitted := false }]).toArray

def vectors : List Vectors :=
  [ ⟨"emp6/fueling-change", ["B-BR-EMP-635", "B-BR-EMP-653"], changeCases⟩,
    ⟨"emp6/fueling-similar", ["B-BR-EMP-651"], similarCases⟩,
    ⟨"emp6/fueling-void", ["B-BR-EMP-653"], voidCases⟩ ]

end Abastevo.Emp6Fueling
