import Abastevo.Kernel.Contract

/-! Access: rights that end by themselves (`docs/enterprise/privacy-security.md`). Times are seconds. -/

namespace Abastevo.AccessExpiry

open Lean

/-! ### The link of a private file (BR-PRIV-004) -/

/-- Who asks for what. Numbers stand for ids; `revision` is the version of the file. -/
structure Ask where
  company : Nat := 1
  member : Nat := 1
  document : Nat := 1
  revision : Nat := 1
  deriving DecidableEq, Repr

structure Link where
  of : Ask := {}
  issued : Nat := 1000
  expires : Nat := 1300
  /-- Signed with the secret of this server. -/
  genuine : Bool := true
  deriving Repr

/-- `Tokens.Issue`. -/
def issue (of : Ask) (now : Nat) : Link := { of, issued := now, expires := now + 300 }

/-- `Tokens.Verify`: the signature, whose binding is the whole question, and then the deadline inside. -/
def opens (l : Link) (ask : Ask) (now : Nat) : Bool :=
  l.genuine && l.of == ask && decide (now < l.issued + 900)
    && decide (l.issued ≤ now) && decide (now < l.expires)
    && decide (l.issued < l.expires) && decide (l.expires - l.issued ≤ 300)

/-- Whatever time a link carries, it dies at most five minutes after its issue. -/
@[rule "BR-PRIV-004"]
theorem no_link_lives_longer_than_five_minutes (l : Link) (ask : Ask) (now : Nat) (h : opens l ask now = true) :
    l.issued ≤ now ∧ now < l.issued + 300 := by
  simp only [opens, Bool.and_eq_true, decide_eq_true_eq] at h
  omega

/-- A link of one person never opens for another person, another company, another file or another version. -/
@[rule "BR-PRIV-004"]
theorem a_link_opens_only_for_its_member_and_document (of ask : Ask) (issuedAt now : Nat)
    (h : opens (issue of issuedAt) ask now = true) :
    of.member = ask.member ∧ of.company = ask.company ∧ of.document = ask.document ∧ of.revision = ask.revision := by
  simp only [opens, issue, Bool.and_eq_true, beq_iff_eq] at h
  obtain ⟨⟨⟨⟨⟨⟨_, same⟩, _⟩, _⟩, _⟩, _⟩, _⟩ := h
  simp [same]

/-- The link that the server gives works for its member during the whole five minutes. -/
@[rule "BR-PRIV-004"]
theorem an_issued_link_works_for_five_minutes (of : Ask) (issuedAt now : Nat) (h : issuedAt ≤ now)
    (before : now < issuedAt + 300) : opens (issue of issuedAt) of now = true := by
  have a : now < issuedAt + 900 := by omega
  have b : issuedAt < issuedAt + 300 := by omega
  simp [opens, issue, h, before, a, b]

/-! ### Closing a company (BR-PRIV-012)

These two theorems are about the date of the closure only. The rule also says that the data is deleted on that date,
and no function does it yet, so no theorem carries the rule. -/

/-- `ClosureDeadline`: when the data of the company is due, or no closure. -/
def closureDeadline (nameTyped : Bool) (days : Int) (now : Nat) : Option Nat :=
  let days := if days = 0 then 30 else days
  if !nameTyped ∨ days < 7 ∨ 90 < days then none else some (now + days.toNat * 86400)

/-- `ClosureDue`. -/
def closureDue (now deadline : Nat) : Bool := decide (deadline ≤ now)

/-- Nothing is due in the first seven days, and everything is due after ninety. -/
theorem the_closure_period_is_seven_to_ninety_days (nameTyped : Bool) (days : Int) (closed deadline : Nat)
    (h : closureDeadline nameTyped days closed = some deadline) :
    (∀ now, now < closed + 7 * 86400 → closureDue now deadline = false)
      ∧ (∀ now, closed + 90 * 86400 ≤ now → closureDue now deadline = true) := by
  unfold closureDeadline at h
  simp only at h
  generalize (if days = 0 then 30 else days) = length at h
  split at h
  · simp at h
  · simp only [Option.some.injEq] at h
    simp only [closureDue, decide_eq_true_eq, decide_eq_false_iff_not]
    constructor <;> intro now _ <;> omega

/-- A company is never closed without its own name typed again. -/
theorem a_closure_needs_the_name_typed_again (days : Int) (now : Nat) :
    closureDeadline false days now = none := by
  simp [closureDeadline]

/-! ### A support session (BR-TEN-008, BR-PRIV-021, BR-BACK-002) -/

inductive Consent | requested | approved | active | denied | ended | expired
  deriving DecidableEq, Repr

namespace Consent
def all : List Consent := [requested, approved, active, denied, ended, expired]
def code : Consent → String
  | requested => "REQUESTED" | approved => "APPROVED" | active => "ACTIVE" | denied => "DENIED"
  | ended => "ENDED" | expired => "EXPIRED"
end Consent

inductive Decision | approve | deny | end_
  deriving DecidableEq, Repr

namespace Decision
def all : List Decision := [.approve, .deny, .end_]
def code : Decision → String | approve => "APPROVE" | deny => "DENY" | end_ => "END"
end Decision

/-- Two hours. -/
def window : Nat := 7200

structure Session where
  state : Consent
  revision : Nat
  expires : Nat
  deriving DecidableEq, Repr

/-- `Consent.At`. -/
def Session.at (s : Session) (now : Nat) : Consent :=
  if s.state = .denied ∨ s.state = .ended then s.state else if s.expires ≤ now then .expired else s.state

/-- `Consent.Permits`: `sameRequest` is the exact company, operator, category and batch; `live` is the session. -/
def Session.permits (s : Session) (now : Nat) (sameRequest live : Bool) : Bool :=
  sameRequest && live && s.revision == 2 && (s.at now == .active || s.at now == .approved)

structure Move where
  decision : Decision
  revision : Nat
  now : Nat
  /-- The company named the one file that the operator may see. -/
  hasBatch : Bool
  deriving Repr

/-- `Consent.Decide`; nothing is a refusal, with its name in `refusal`. -/
def Session.decide (s : Session) (m : Move) : Except String Session :=
  if m.revision ≠ s.revision ∨ s.at m.now = .expired then .error "conflict"
  else if (m.decision = .approve) ≠ m.hasBatch then .error "invalid"
  else match m.decision with
    | .approve => if s.state ≠ .requested ∨ m.revision ≠ 1 then .error "conflict"
      else .ok ⟨.approved, s.revision + 1, m.now + window⟩
    | .deny => if s.state ≠ .requested ∨ m.revision ≠ 1 then .error "conflict"
      else .ok ⟨.denied, s.revision + 1, s.expires⟩
    | .end_ => if (s.state ≠ .approved ∧ s.state ≠ .active) ∨ m.revision ≠ 2 then .error "conflict"
      else .ok ⟨.ended, s.revision + 1, s.expires⟩

/-- A request, and then any decisions; what is refused changes nothing. -/
def life (moves : List Move) (s : Session) : Session :=
  moves.foldl (fun s m => match s.decide m with | .ok next => next | .error _ => s) s

/-- How an operator asks: nothing is approved yet. -/
def asked (expires : Nat) : Session := ⟨.requested, 1, expires⟩

/-- What the past of a session says about it now. -/
def Honest (past : List Move) (s : Session) : Prop :=
  (s.state = .requested ∧ s.revision = 1) ∨ s.state = .denied ∨ s.state = .ended
    ∨ (s.state = .approved ∧ s.revision = 2
        ∧ ∃ m ∈ past, m.decision = .approve ∧ m.hasBatch = true ∧ s.expires = m.now + window)

theorem honest_after_a_move (past : List Move) (s : Session) (m : Move) (h : Honest past s) :
    Honest (past ++ [m]) (match s.decide m with | .ok next => next | .error _ => s) := by
  have keep : Honest (past ++ [m]) s := by
    rcases h with h | h | h | ⟨a, r, w, mem, rest⟩
    · exact Or.inl h
    · exact Or.inr (Or.inl h)
    · exact Or.inr (Or.inr (Or.inl h))
    · exact Or.inr (Or.inr (Or.inr ⟨a, r, w, List.mem_append_left _ mem, rest⟩))
  unfold Session.decide
  split
  · rename_i next eq
    split at eq; · simp at eq
    split at eq; · simp at eq
    rename_i fresh batch
    split at eq
    · rename_i kind
      split at eq; · simp at eq
      rename_i start
      simp only [Except.ok.injEq] at eq
      subst eq
      simp only [not_or, Decidable.not_not] at start fresh
      refine Or.inr (Or.inr (Or.inr ⟨rfl, ?_, m, by simp, kind, ?_, rfl⟩))
      · simp only; omega
      · simpa [kind] using batch
    · split at eq; · simp at eq
      simp only [Except.ok.injEq] at eq
      subst eq
      exact Or.inr (Or.inl rfl)
    · split at eq; · simp at eq
      simp only [Except.ok.injEq] at eq
      subst eq
      exact Or.inr (Or.inr (Or.inl rfl))
  · exact keep

theorem honest_life (moves past : List Move) (s : Session) (h : Honest past s) :
    Honest (past ++ moves) (life moves s) := by
  induction moves generalizing past s with
  | nil => simpa [life] using h
  | cons m rest ih =>
    have := ih (past ++ [m]) _ (honest_after_a_move past s m h)
    simpa [life, List.append_assoc] using this

/-- An operator reads only what the company approved, in the two hours after its approval, whatever happened. -/
@[rule "BR-TEN-008", rule "BR-PRIV-021", rule "BR-BACK-002"]
theorem an_operator_reads_only_inside_an_approved_window (moves : List Move) (requestEnds now : Nat)
    (sameRequest live : Bool) (h : (life moves (asked requestEnds)).permits now sameRequest live = true) :
    sameRequest = true ∧ live = true
      ∧ ∃ m ∈ moves, m.decision = .approve ∧ m.hasBatch = true ∧ now < m.now + window := by
  have past := honest_life moves [] (asked requestEnds) (Or.inl ⟨rfl, rfl⟩)
  simp only [List.nil_append] at past
  generalize life moves (asked requestEnds) = s at h past
  simp only [Session.permits, Bool.and_eq_true, Bool.or_eq_true, beq_iff_eq] at h
  obtain ⟨⟨⟨same, alive⟩, _⟩, open_⟩ := h
  refine ⟨same, alive, ?_⟩
  rcases past with ⟨st, _⟩ | st | st | ⟨st, _, m, mem, kind, batch, ends⟩
  · unfold Session.at at open_; rw [st] at open_; split at open_ <;> simp_all
  · unfold Session.at at open_; simp [st] at open_
  · unfold Session.at at open_; simp [st] at open_
  · refine ⟨m, mem, kind, batch, ?_⟩
    simp only [Session.at, st, ends] at open_
    by_cases late : m.now + window ≤ now
    · simp [late] at open_
    · omega

theorem a_closed_session_refuses_every_decision (s : Session) (m : Move)
    (closed : s.state = .denied ∨ s.state = .ended) : ∃ why, s.decide m = .error why := by
  unfold Session.decide
  split; · exact ⟨_, rfl⟩
  split; · exact ⟨_, rfl⟩
  rcases closed with h | h <;> cases m.decision <;> simp [h]

/-- A denied or ended session stays so: no later decision opens it again. -/
@[rule "BR-TEN-008", rule "BR-BACK-002"]
theorem a_closed_session_never_opens_again (moves : List Move) (s : Session)
    (closed : s.state = .denied ∨ s.state = .ended) (now : Nat) (sameRequest live : Bool) :
    (life moves s).permits now sameRequest live = false := by
  have stays : ∀ (moves : List Move) (s : Session), s.state = .denied ∨ s.state = .ended →
      (life moves s).state = .denied ∨ (life moves s).state = .ended := by
    intro moves
    induction moves with
    | nil => exact fun s h => h
    | cons m rest ih =>
      intro s h
      obtain ⟨why, refused⟩ := a_closed_session_refuses_every_decision s m h
      simp only [life, List.foldl_cons, refused] at ih ⊢
      exact ih s h
  rcases stays moves s closed with h | h <;> simp [Session.permits, Session.at, h]

/-! ### A lost device (BR-PRIV-018, B-BR-EMP-34) -/

/-- What a device can observe by itself. `boot` is one start of the device; both clocks are milliseconds. -/
structure Clock where
  boot : Nat := 7
  elapsed : Nat := 1000
  wall : Nat := 50000
  deriving Repr

inductive Lease | allow | reconfirm | erase
  deriving DecidableEq, Repr

def Lease.code : Lease → String | allow => "ALLOW" | reconfirm => "RECONFIRM" | erase => "ERASE"

/-- `EnterpriseOfflineProtection.evaluate`. -/
def lease (contact now : Clock) (validity : Nat) : Lease :=
  let sameBoot := now.boot = contact.boot ∧ contact.elapsed ≤ now.elapsed
  if sameBoot ∧ validity ≤ now.elapsed - contact.elapsed then .erase
  else if ¬ sameBoot ∧ contact.wall + validity ≤ now.wall then .erase
  else if ¬ sameBoot ∨ now.wall < contact.wall then .reconfirm
  else .allow

/-- A device that stays on erases at the end of the validity, whatever its wall clock says. -/
@[rule "BR-PRIV-018" "B-BR-EMP-34"]
theorem the_validity_ends_whatever_the_wall_clock_says (contact now : Clock) (validity : Nat)
    (sameBoot : now.boot = contact.boot) (late : contact.elapsed + validity ≤ now.elapsed) :
    lease contact now validity = .erase := by
  have a : contact.elapsed ≤ now.elapsed := by omega
  have b : validity ≤ now.elapsed - contact.elapsed := by omega
  simp [lease, sameBoot, a, b]

/-- Data opens without contact only in the same start of the device, inside the validity, and while no clock was set
back. -/
@[rule "BR-PRIV-018" "B-BR-EMP-34"]
theorem data_opens_only_inside_the_validity (contact now : Clock) (validity : Nat)
    (h : lease contact now validity = .allow) :
    now.boot = contact.boot ∧ contact.elapsed ≤ now.elapsed ∧ now.elapsed < contact.elapsed + validity
      ∧ contact.wall ≤ now.wall := by
  unfold lease at h
  simp only at h
  split at h; · simp at h
  split at h; · simp at h
  split at h; · simp at h
  · rename_i first _ third
    simp only [not_or, Decidable.not_not] at third
    refine ⟨third.1.1, third.1.2, ?_, by omega⟩
    have : ¬ validity ≤ now.elapsed - contact.elapsed := fun late => first ⟨third.1, late⟩
    omega

/-- Work that was not sent goes only past the validity, by the clock that never stops or, after a restart, by the
clock of the wall. Inside the validity a restart or a clock set back only asks for a contact. -/
@[rule "B-BR-EMP-34"]
theorem nothing_goes_inside_the_validity (contact now : Clock) (validity : Nat)
    (h : lease contact now validity = .erase) :
    (now.boot = contact.boot ∧ contact.elapsed + validity ≤ now.elapsed) ∨ contact.wall + validity ≤ now.wall := by
  unfold lease at h
  simp only at h
  split at h
  · next past => exact .inl ⟨past.1.1, by omega⟩
  · split at h
    · next past => exact .inr past.2
    · split at h <;> simp at h

/-- After a restart nothing opens before a contact, and past the validity the data goes. -/
@[rule "BR-PRIV-018" "B-BR-EMP-34"]
theorem a_restart_never_opens_the_data (contact now : Clock) (validity : Nat) (restarted : now.boot ≠ contact.boot) :
    lease contact now validity ≠ .allow
      ∧ (contact.wall + validity ≤ now.wall → lease contact now validity = .erase) := by
  constructor
  · intro h
    exact restarted (data_opens_only_inside_the_validity contact now validity h).1
  · intro late
    simp [lease, restarted, late]

/-! ### Cases -/

def linkCases : Array Json := Id.run do
  let mut out := #[]
  let add (l : Link) (ask : Ask) (now : Nat) : Json :=
    vector (Json.mkObj [("member", ask.member), ("document", ask.document), ("company", ask.company),
      ("revision", ask.revision), ("issued", l.issued), ("expires", l.expires), ("genuine", l.genuine), ("now", now)])
      (toJson (opens l ask now))
  for now in [999, 1000, 1001, 1299, 1300, 1899, 1900] do
    for expires in [999, 1000, 1001, 1299, 1300, 1301, 1900] do
      out := out.push (add { expires } {} now)
  for ask in ([{ member := 2 }, { document := 2 }, { company := 2 }, { revision := 2 }] : List Ask) do
    for now in [1000, 1299] do
      out := out.push (add {} ask now)
  for now in [1000, 1299, 1300] do
    out := out.push (add { genuine := false } {} now)
  return out

def closureCases : Array Json := Id.run do
  let mut out := #[]
  for nameTyped in [true, false] do
    for days in ([-1, 0, 1, 6, 7, 8, 30, 89, 90, 91, 365] : List Int) do
      for later in ([0, 6, 7, 29, 30, 89, 90] : List Nat) do
        let deadline := closureDeadline nameTyped days 1000
        out := out.push (vector (Json.mkObj [("nameTyped", nameTyped), ("days", toJson days), ("now", 1000),
          ("later", (1000 + later * 86400 : Nat))]) (Json.mkObj [("deadline", toJson (deadline.getD 0)),
          ("due", (deadline.map (closureDue (1000 + later * 86400))).getD false)]))
  return out

def decideCases : Array Json := Id.run do
  let mut out := #[]
  for state in Consent.all do
    for decision in Decision.all do
      for (held, sent) in ([(1, 1), (2, 2), (1, 2), (3, 3)] : List (Nat × Nat)) do
        for hasBatch in [true, false] do
          for now in [999, 1000] do
            let s : Session := ⟨state, held, 1000⟩
            let result := match s.decide ⟨decision, sent, now, hasBatch⟩ with
              | .ok next => Json.mkObj [("state", next.state.code), ("revision", next.revision),
                  ("expires", next.expires), ("refusal", "")]
              | .error why => Json.mkObj [("state", ""), ("revision", 0), ("expires", 0), ("refusal", why)]
            out := out.push (vector (Json.mkObj [("state", state.code), ("held", held), ("expires", 1000),
              ("decision", decision.code), ("sent", sent), ("hasBatch", hasBatch), ("now", (now : Nat))]) result)
  return out

def permitCases : Array Json := Id.run do
  let mut out := #[]
  for state in Consent.all do
    for revision in [1, 2, 3] do
      for (sameRequest, live) in [(true, true), (true, false), (false, true)] do
        for now in [999, 1000, 1001] do
          let s : Session := ⟨state, revision, 1000⟩
          out := out.push (vector (Json.mkObj [("state", state.code), ("revision", (revision : Nat)),
            ("expires", 1000), ("sameRequest", sameRequest), ("live", live), ("now", (now : Nat))])
            (toJson (s.permits now sameRequest live)))
  return out

def leaseCases : Array Json := Id.run do
  let month := 30 * 86400000
  let mut out := #[]
  for boot in [7, 8] do
    for elapsed in [999, 1000, 1000 + month - 1, 1000 + month, 1001 + month] do
      for wall in [0, 49999, 50000, 50000 + month - 1, 50000 + month] do
        let contact : Clock := {}
        out := out.push (vector (Json.mkObj [("boot", (boot : Nat)), ("elapsed", (elapsed : Nat)),
          ("wall", (wall : Nat)), ("contactBoot", contact.boot), ("contactElapsed", contact.elapsed),
          ("contactWall", contact.wall)]) (lease contact ⟨boot, elapsed, wall⟩ month).code)
  return out

def vectors : List Vectors := [
  ⟨"access/file-link", ["BR-PRIV-004"], linkCases⟩,
  ⟨"access/closure", ["BR-PRIV-012"], closureCases⟩,
  ⟨"access/support-decision", ["BR-TEN-008", "BR-PRIV-021", "BR-BACK-002"], decideCases⟩,
  ⟨"access/support-read", ["BR-TEN-008", "BR-PRIV-021", "BR-BACK-002"], permitCases⟩,
  ⟨"access/device-lease", ["BR-PRIV-018", "B-BR-EMP-34"], leaseCases⟩]

end Abastevo.AccessExpiry
