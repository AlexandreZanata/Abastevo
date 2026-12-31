import Abastevo.Kernel.Contract

/-! Notices made on the server: account inbox and the ANP week (`docs/product/notifications.md`). -/

namespace Abastevo.CommunityNotices

open Lean

/-! ### Account notices (B-BR-NOTIF-02). People and facts are numbers. -/

inductive Kind | forumReply | helpdeskReply | validated | rejected
  deriving DecidableEq, Repr

namespace Kind
def all : List Kind := [.forumReply, .helpdeskReply, .validated, .rejected]
def code : Kind → String
  | forumReply => "forum.reply" | helpdeskReply => "helpdesk.reply"
  | validated => "contribution.validated" | rejected => "contribution.rejected"
end Kind

/-- The reason that came with a decision, by its shape: the service takes any short code, not only the listed ones. -/
inductive Reason | absent | coded | freeText
  deriving DecidableEq, Repr

namespace Reason
def all : List Reason := [.absent, .coded, .freeText]
def text : Reason → String | absent => "" | coded => "evidence-timeout" | freeText => "Bad photo, sorry"
end Reason

/-- What happened: who receives it, who did it and the comment, message or observation that it is about. -/
structure Fact where
  kind : Kind
  recipient : Nat
  actor : Nat
  about : Nat
  reason : Reason
  deriving DecidableEq

inductive Answer
  | notice (key : Kind × Nat)
  | own
  | invalid
  deriving DecidableEq

/-- `domain.NewForumReply`, `NewHelpdeskReply` and `NewContributionDecision`. -/
def notice (f : Fact) : Answer := match f.kind with
  | .forumReply => if f.recipient = f.actor then .own else .notice (f.kind, f.about)
  | .helpdeskReply => .notice (f.kind, f.about)
  | .validated => if f.reason = .absent then .notice (f.kind, f.about) else .invalid
  | .rejected => if f.reason = .coded then .notice (f.kind, f.about) else .invalid

/-- Nobody is told about their own reply. -/
@[rule "B-BR-NOTIF-02"]
theorem own_reply_makes_no_notice (person comment : Nat) (r : Reason) :
    notice ⟨.forumReply, person, person, comment, r⟩ = .own := by simp [notice]

/-- A rejection always carries a code; an empty reason or a sentence of a moderator never reaches the inbox. -/
@[rule "B-BR-NOTIF-02"]
theorem rejection_carries_a_code_and_no_sentence (f : Fact) (k : Kind × Nat) (r : f.kind = .rejected)
    (h : notice f = .notice k) : f.reason = .coded := by
  obtain ⟨kind, a, b, c, reason⟩ := f
  simp only at r; subst r
  by_cases e : reason = .coded
  · exact e
  · simp [notice, e] at h

/-- The table has one row for each account and key: writing the same event again keeps the first row. -/
abbrev Inbox := List (Nat × Kind × Nat)

def write (inbox : Inbox) (f : Fact) : Inbox := match notice f with
  | .notice k => if (f.recipient, k) ∈ inbox then inbox else (f.recipient, k) :: inbox
  | _ => inbox

theorem write_keeps (inbox : Inbox) (f : Fact) (row : Nat × Kind × Nat) (h : row ∈ inbox) : row ∈ write inbox f := by
  unfold write; split
  · split
    · exact h
    · exact List.mem_cons_of_mem _ h
  · exact h

theorem written_stays (rest : List Fact) (inbox : Inbox) (row : Nat × Kind × Nat) (h : row ∈ inbox) :
    row ∈ rest.foldl write inbox := by
  induction rest generalizing inbox with
  | nil => exact h
  | cons g rest ih => exact ih _ (write_keeps inbox g row h)

/-- A retried event never notifies twice, also when other events came between. -/
@[rule "B-BR-NOTIF-02"]
theorem retried_event_notifies_once (f : Fact) (between : List Fact) (inbox : Inbox) :
    write (between.foldl write (write inbox f)) f = between.foldl write (write inbox f) := by
  cases e : notice f with
  | own => simp [write, e]
  | invalid => simp [write, e]
  | notice k =>
    have : (f.recipient, k) ∈ write inbox f := by
      simp only [write, e]; split
      · assumption
      · exact List.mem_cons_self ..
    have := written_stays between _ _ this
    simp only [write, e] at this ⊢
    simp [this]

/-- One observation may tell its author twice: when it was validated and when a moderator refused it later. -/
@[rule "B-BR-NOTIF-02"]
theorem later_refusal_is_another_notice (person observation : Nat) :
    (write (write [] ⟨.validated, person, 0, observation, .absent⟩)
      ⟨.rejected, person, 0, observation, .coded⟩).length = 2 := by simp [write, notice]

/-! ### Reading and marking (B-BR-NOTIF-03) -/

/-- `domain.Limit`. -/
def pageLimit : Option Int → Option Int
  | none => some 30
  | some n => if 1 ≤ n ∧ n ≤ 50 then some n else none

/-- A page always has between 1 and 50 notices. -/
@[rule "B-BR-NOTIF-03"]
theorem page_is_bounded (asked : Option Int) (n : Int) (h : pageLimit asked = some n) : 1 ≤ n ∧ n ≤ 50 := by
  unfold pageLimit at h
  split at h
  · simp at h; omega
  · split at h
    · next ok => simp at h; omega
    · simp at h

inductive Marked
  | everything
  | these (ids : List Nat)
  deriving DecidableEq

def firstOf : List Nat → List Nat → List Nat
  | _, [] => []
  | seen, n :: rest => if n ∈ seen then firstOf seen rest else n :: firstOf (n :: seen) rest

/-- `domain.NewSelection`; number 0 is not an identifier. -/
def selection (ids : List Nat) (all : Bool) : Option Marked :=
  if all then (if ids = [] then some .everything else none)
  else if ids = [] ∨ 50 < ids.length ∨ 0 ∈ ids then none else some (.these (firstOf [] ids))

theorem firstOf_spec (rest seen : List Nat) : (firstOf seen rest).Nodup ∧
    (firstOf seen rest).length ≤ rest.length ∧ ∀ n ∈ firstOf seen rest, n ∈ rest ∧ n ∉ seen := by
  induction rest generalizing seen with
  | nil => simp [firstOf]
  | cons r rest ih =>
    by_cases known : r ∈ seen
    · obtain ⟨a, b, c⟩ := ih seen
      simp only [firstOf, known, ite_true]
      exact ⟨a, Nat.le_succ_of_le b, fun x hx => ⟨List.mem_cons_of_mem _ (c x hx).1, (c x hx).2⟩⟩
    · obtain ⟨a, b, c⟩ := ih (r :: seen)
      simp only [firstOf, known, ite_false]
      refine ⟨List.nodup_cons.mpr ⟨fun h => (c r h).2 (List.mem_cons_self ..), a⟩, Nat.succ_le_succ b, ?_⟩
      intro x hx
      rcases List.mem_cons.mp hx with rfl | hx
      · exact ⟨List.mem_cons_self .., known⟩
      · exact ⟨List.mem_cons_of_mem _ (c x hx).1, fun h => (c x hx).2 (List.mem_cons_of_mem _ h)⟩

/-- A request marks everything or up to fifty named notices, each one once, never a mix. -/
@[rule "B-BR-NOTIF-03"]
theorem marking_is_bounded (ids : List Nat) (all : Bool) (m : Marked) (h : selection ids all = some m) :
    (m = .everything ∧ all = true ∧ ids = []) ∨
      ∃ named, m = .these named ∧ all = false ∧ named.Nodup ∧ named.length ≤ 50 ∧ ∀ n ∈ named, n ∈ ids := by
  unfold selection at h
  split at h
  · next every =>
    split at h
    · next empty => simp at h; exact Or.inl ⟨h.symm, every, empty⟩
    · simp at h
  · next some_ =>
    split at h
    · simp at h
    · next ok =>
      simp only [Option.some.injEq] at h
      have ⟨a, b, c⟩ := firstOf_spec ids []
      exact Or.inr ⟨_, h.symm, by simpa using some_, a, by omega, fun n hn => (c n hn).1⟩

/-! ### The ANP week (B-BR-NOTIF-07). Dates are days, moments are seconds. -/

inductive Action | none_ | baseline | skip | send
  deriving DecidableEq, Repr

def Action.code : Action → String | none_ => "none" | baseline => "baseline" | skip => "skip" | send => "send"

/-- Today in Brasília, three hours behind UTC. -/
def today (now : Nat) : Int := (now - 3 * 3600 : Nat) / (24 * 3600)

/-- `domain.DecideWeekNotice`, by the last day of each survey. -/
def decideWeek (latest : Nat) (recorded : Option Nat) (now : Nat) : Action := match recorded with
  | none => .baseline
  | some last => if latest ≤ last then .none_ else if today now - latest > 14 then .skip else .send

/-- What the worker remembers and the weeks that it announced, the last one first. -/
abbrev Memory := Option Nat × List Nat

/-- One check: every week that is not refused is recorded, and only `send` announces it. -/
def check (m : Memory) (one : Nat × Nat) : Memory :=
  match decideWeek one.1 m.1 one.2 with
  | .none_ => m
  | .send => (some one.1, one.1 :: m.2)
  | _ => (some one.1, m.2)

def ordered (m : Memory) : Prop :=
  m.2.Pairwise (· > ·) ∧ ∀ week ∈ m.2, ∃ last, m.1 = some last ∧ week ≤ last

theorem check_stays_ordered (m : Memory) (one : Nat × Nat) (h : ordered m) : ordered (check m one) := by
  obtain ⟨memory, sent⟩ := m
  obtain ⟨sorted, known⟩ := h
  cases memory with
  | none =>
    simp only [check, decideWeek]
    refine ⟨sorted, fun week member => ?_⟩
    obtain ⟨_, impossible, _⟩ := known week member
    simp at impossible
  | some last =>
    have old : ∀ week ∈ sent, week ≤ last := fun week member => by
      obtain ⟨x, same, le⟩ := known week member; cases same; exact le
    simp only [check, decideWeek]
    by_cases stale : one.1 ≤ last
    · simp only [stale, ite_true]; exact ⟨sorted, known⟩
    · by_cases late : today one.2 - one.1 > 14
      · simp only [stale, late, ite_true, ite_false]
        exact ⟨sorted, fun week member => ⟨one.1, rfl, by have := old week member; omega⟩⟩
      · simp only [stale, late, ite_false]
        refine ⟨List.pairwise_cons.mpr ⟨fun week member => by have := old week member; omega, sorted⟩, ?_⟩
        intro week member
        rcases List.mem_cons.mp member with rfl | member
        · exact ⟨one.1, rfl, Nat.le_refl _⟩
        · exact ⟨one.1, rfl, by have := old week member; omega⟩

/-- Whatever the ANP publishes and whenever the worker looks, a week is announced at most once
and never after a newer one. -/
@[rule "B-BR-NOTIF-07"]
theorem each_week_is_announced_once_and_in_order (checks : List (Nat × Nat)) :
    (checks.foldl check (none, [])).2.Pairwise (· > ·) := by
  have : ∀ (checks : List (Nat × Nat)) (m : Memory), ordered m → ordered (checks.foldl check m) := by
    intro checks
    induction checks with
    | nil => exact fun _ h => h
    | cons one rest ih => exact fun m h => ih _ (check_stays_ordered m one h)
  exact (this checks (none, []) ⟨List.Pairwise.nil, by simp⟩).1

/-- The first check only records the week. -/
@[rule "B-BR-NOTIF-07"]
theorem first_check_announces_nothing (one : Nat × Nat) : (check (none, []) one).2 = [] := by
  simp [check, decideWeek]

/-- A week that ended more than fourteen days ago is not news. -/
@[rule "B-BR-NOTIF-07"]
theorem old_week_is_not_announced (latest now : Nat) (recorded : Option Nat)
    (h : decideWeek latest recorded now = .send) :
    today now ≤ latest + 14 := by
  unfold decideWeek at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · split at h
      · simp at h
      · omega

/-! ### Cases for the code -/

def noticeCases : Array Json :=
  (Kind.all.flatMap fun k => Reason.all.flatMap fun r => [1, 2].flatMap fun actor => [7, 8].map fun about =>
    let f : Fact := ⟨k, 1, actor, about, r⟩
    vector (Json.mkObj [("kind", k.code), ("recipient", 1), ("actor", (actor : Nat)), ("about", (about : Nat)),
        ("reason", r.text)])
      (match notice f with
        | .notice key => Json.mkObj [("answer", "notice"), ("kind", key.1.code), ("about", key.2), ("days", 30)]
        | .own => Json.mkObj [("answer", "own"), ("kind", ""), ("about", 0), ("days", 0)]
        | .invalid => Json.mkObj [("answer", "invalid"), ("kind", ""), ("about", 0), ("days", 0)])).toArray

def limitCases : Array Json :=
  ((none :: [-1, 0, 1, 2, 30, 49, 50, 51, 1000].map some).map fun (n : Option Int) =>
    vector (Json.mkObj [("limit", toJson n)]) (toJson (pageLimit n))).toArray

def selectionCases : Array Json :=
  let lists : List (List Nat) := [[], [1], [1, 1], [2, 1, 2, 3], [0], [1, 0], (List.range 50).map (· + 1),
    (List.range 51).map (· + 1), List.replicate 50 4, List.replicate 51 4]
  (lists.flatMap fun ids => [true, false].map fun (all : Bool) =>
    vector (Json.mkObj [("ids", toJson ids), ("all", all)]) (match selection ids all with
      | none => Json.mkObj [("accepted", false), ("all", false), ("ids", toJson ([] : List Nat))]
      | some .everything => Json.mkObj [("accepted", true), ("all", true), ("ids", toJson ([] : List Nat))]
      | some (.these named) => Json.mkObj [("accepted", true), ("all", false), ("ids", toJson named)])).toArray

def weekCases : Array Json :=
  let day := 24 * 3600
  -- The survey ends on day 20000; the day changes in Brasília at 03:00 UTC.
  ([none, some 19986, some 19993, some 19999, some 20000, some 20001].flatMap fun recorded =>
    [19995 * day, 20000 * day, 20003 * day, 20014 * day + 3 * 3600, 20015 * day + 3 * 3600 - 1, 20015 * day + 3 * 3600,
      20016 * day, 20100 * day].map fun (now : Nat) =>
      vector (Json.mkObj [("latest", 20000), ("recorded", toJson recorded), ("now", now)])
        (decideWeek 20000 recorded now).code).toArray

def vectors : List Vectors :=
  [ ⟨"community/notice-event", ["B-BR-NOTIF-02"], noticeCases⟩,
    ⟨"community/notice-limit", ["B-BR-NOTIF-03"], limitCases⟩,
    ⟨"community/notice-selection", ["B-BR-NOTIF-03"], selectionCases⟩,
    ⟨"community/notice-week", ["B-BR-NOTIF-07"], weekCases⟩ ]

end Abastevo.CommunityNotices
