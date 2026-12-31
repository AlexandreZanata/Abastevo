import Abastevo.Kernel.Contract

/-! Recovery of the test-mode Fiscal subscription (`docs/enterprise/modules/fiscal-issuance.md`, section 13).
Model of `settlement.ResolveTerm`, `Released` and `Renews`. Times are Unix seconds.
Two levels: lists of provider facts where the order matters, and one paid term with what is known about it. -/

namespace Abastevo.Fis2Checkout

open Lean

def reference : Int := 30 * 60
/-- The reservation window and the 24 hours in which the last session expires at the provider. -/
def abandon : Int := reference + 86400
def grace : Int := 6 * 3600

inductive State | unpaid | active | grace | review | ended | abandoned
  deriving DecidableEq, Repr

def State.code : State → String
  | unpaid => "UNPAID" | active => "ACTIVE" | grace => "GRACE" | review => "REVIEW" | ended => "ENDED"
  | abandoned => "ABANDONED"

/-! ### A reservation without a completed checkout -/

inductive Kind | expiry | completion | payment | refund | other
  deriving DecidableEq, Repr

/-- A provider fact that arrived for a reservation, and whether every field of it matches: signature, link,
reference, plan and amount. -/
structure Fact where
  kind : Kind
  matching : Bool
  created : Int
  deriving DecidableEq, Repr

def Fact.closes (f : Fact) (now issued : Int) : Bool :=
  f.matching && decide (issued ≤ f.created) && decide (f.created ≤ now)

/-- `ResolveTerm` while no completed checkout names the reservation. -/
def unbound (now issued : Int) (facts : List Fact) : State :=
  if now - issued < reference then .unpaid
  else if abandon ≤ now - issued ∧ (∀ f ∈ facts, f.kind = .expiry) ∧ ∃ f ∈ facts,
    f.closes now issued = true then .abandoned
  else .review

/-- `Released`: the audited resolution of an operator at that second. -/
def released (now issued resolved : Int) (facts : List Fact) : Bool :=
  decide (abandon ≤ resolved - issued) && decide (resolved ≤ now) && facts.all (·.kind = .expiry)

/-- A reservation closes by itself only after the full wait, with a matching signed expiry and no other evidence. -/
@[rule "B-BR-FIS-110"]
theorem closes_only_with_a_signed_expiry (now issued : Int) (facts : List Fact)
    (h : unbound now issued facts = .abandoned) :
    issued + 88200 ≤ now ∧ (∃ f ∈ facts, f.kind = .expiry ∧ f.matching = true ∧ issued ≤ f.created ∧ f.created ≤ now) ∧
      ∀ f ∈ facts, f.kind = .expiry := by
  unfold unbound at h
  split at h
  · exact absurd h (by simp)
  · split at h
    · rename_i c
      obtain ⟨w, all, f, m, g⟩ := c
      simp only [Fact.closes, Bool.and_eq_true, decide_eq_true_eq] at g
      simp only [abandon, reference] at w
      exact ⟨by omega, ⟨f, m, all f m, g.1.1, g.1.2, g.2⟩, all⟩
    · exact absurd h (by simp)

/-- An operator closes it only after the same wait, and any evidence of a payment refuses, even one that comes later. -/
@[rule "B-BR-FIS-111"]
theorem operator_cannot_hide_a_payment (now issued resolved : Int) (facts : List Fact)
    (h : released now issued resolved facts = true) :
    issued + 88200 ≤ resolved ∧ resolved ≤ now ∧ ∀ f ∈ facts, f.kind ≠ .completion ∧ f.kind ≠ .payment ∧
      f.kind ≠ .refund := by
  simp only [released, Bool.and_eq_true, decide_eq_true_eq, List.all_eq_true] at h
  have wait := h.1.1
  simp only [abandon, reference] at wait
  refine ⟨by omega, h.1.2, fun f m => ?_⟩
  have := h.2 f m
  simp_all

/-- What arrives later can only reopen: a closed reservation with one more completion is closed no more. -/
@[rule "B-BR-FIS-110" "B-BR-FIS-111"]
theorem completion_reopens (now issued resolved : Int) (facts : List Fact) (f : Fact) (c : f.kind = .completion) :
    unbound now issued (facts ++ [f]) ≠ .abandoned ∧ released now issued resolved (facts ++ [f]) = false := by
  constructor
  · intro h
    have := (closes_only_with_a_signed_expiry _ _ _ h).2.2 f (by simp)
    simp [c] at this
  · simp [released, c]

/-! ### A paid term -/

inductive Status | active | pastDue | canceled | incompleteExpired
  deriving DecidableEq, Repr

def Status.terminal (s : Status) : Bool := s = .canceled ∨ s = .incompleteExpired

inductive Refund | none | part | full
  deriving DecidableEq, Repr

inductive Dispute | none | won | pending | lost
  deriving DecidableEq, Repr

/-- One piece of the evidence of the next term. -/
inductive Piece | absent | good | adverse
  deriving DecidableEq, Repr

/-- A term `[start, stop)` that was paid once, and what the provider said about it. `subscription`, `invoice` and
`payment` are the three pieces of the next term. They exist only after the end of this one. -/
structure Paid where
  start : Int
  stop : Int
  status : Status
  cancelling : Bool
  refund : Refund
  dispute : Dispute
  failed : Bool
  subscription : Piece
  invoice : Piece
  payment : Bool
  deriving DecidableEq, Repr

def month : Int := 31 * 86400

structure Answer where
  state : State
  start : Int
  stop : Int
  deriving DecidableEq, Repr

def within (start stop now : Int) (clean : Bool) : Answer :=
  if start ≤ now ∧ now < stop then ⟨.active, start, stop⟩
  else if clean ∧ stop ≤ now ∧ now < stop + grace then ⟨.grace, start, stop⟩
  else ⟨.review, 0, 0⟩

def Paid.renewed (p : Paid) : Bool := p.subscription = .good ∧ p.invoice = .good ∧ p.payment = true

def Paid.contested (p : Paid) : Bool := p.dispute = .pending ∨ p.dispute = .lost

/-- Nothing speaks against the term that ended nor against its renewal. -/
def Paid.clean (p : Paid) : Bool :=
  !p.cancelling && !p.failed && decide (p.dispute = .none) && decide (p.subscription ≠ .adverse) &&
    decide (p.invoice ≠ .adverse)

/-- `ResolveTerm` for a completed checkout. -/
def resolve (p : Paid) (now : Int) : Answer :=
  if p.status.terminal = true then
    if p.refund = .part ∨ p.contested = true then ⟨.review, 0, 0⟩ else ⟨.ended, 0, 0⟩
  else if p.refund ≠ .none ∨ p.contested = true ∨ p.status ≠ .active then ⟨.review, 0, 0⟩
  else if p.renewed = true then within p.stop (p.stop + month) now true
  else within p.start p.stop now p.clean

theorem within_grace (start stop now : Int) (clean : Bool) (h : (within start stop now clean).state = .grace) :
    clean = true ∧ stop ≤ now ∧ now < stop + 21600 ∧ within start stop now clean = ⟨.grace, start, stop⟩ := by
  unfold within at h ⊢
  split at h
  · simp at h
  · split at h
    · rename_i a b
      simp only [grace] at b
      rw [ite_eq_right a, ite_eq_left (by simpa [grace] using b)]
      exact ⟨b.1, b.2.1, by omega, rfl⟩
    · simp at h

/-- Grace needs an active subscription and nothing adverse, lasts six hours and serves the term that was paid. -/
@[rule "B-BR-FIS-112"]
theorem grace_covers_only_missing_evidence (p : Paid) (now : Int) (h : (resolve p now).state = .grace) :
    p.status = .active ∧ p.refund = .none ∧
      (p.renewed = true ∧ p.stop + month ≤ now ∧ now < p.stop + month + 21600 ∧
          resolve p now = ⟨.grace, p.stop, p.stop + month⟩ ∨
        p.renewed = false ∧ p.stop ≤ now ∧ now < p.stop + 21600 ∧ resolve p now = ⟨.grace, p.start, p.stop⟩ ∧
          p.cancelling = false ∧ p.failed = false ∧ p.dispute = .none ∧ p.subscription ≠ .adverse ∧
          p.invoice ≠ .adverse) := by
  unfold resolve at h ⊢
  split at h
  · split at h <;> simp at h
  · rename_i t
    split at h
    · simp at h
    · rename_i c
      simp only [not_or, Decidable.not_not] at c
      rw [ite_eq_right t, ite_eq_right (by simp [c.1, c.2.1, c.2.2])]
      split at h
      · rename_i r
        have := within_grace _ _ _ _ h
        rw [ite_eq_left r]
        exact ⟨c.2.2, c.1, .inl ⟨r, this.2.1, this.2.2.1, this.2.2.2⟩⟩
      · rename_i r
        have g := within_grace _ _ _ _ h
        have k := g.1
        simp only [Paid.clean, Bool.and_eq_true, Bool.not_eq_true', decide_eq_true_eq] at k
        rw [ite_eq_right r]
        exact ⟨c.2.2, c.1, .inr ⟨by simpa using r, g.2.1, g.2.2.1, g.2.2.2, k.1.1.1.1, k.1.1.1.2, k.1.1.2, k.1.2, k.2⟩⟩

/-- At the last second plus one the grace is over: without a renewal the term needs a review. -/
@[rule "B-BR-FIS-112"]
theorem grace_ends_at_the_exact_second (p : Paid) (now : Int) (a : p.status = .active) (r : p.renewed = false)
    (h : p.stop + 21600 ≤ now) : resolve p now = ⟨.review, 0, 0⟩ := by
  unfold resolve
  have : p.status.terminal = false := by simp [a, Status.terminal]
  rw [ite_eq_right (by simp [this]), ite_eq_right (c := p.renewed = true) (by simp [r])]
  have g : grace = 21600 := rfl
  have w : within p.start p.stop now p.clean = ⟨.review, 0, 0⟩ := by
    unfold within
    rw [ite_eq_right (by omega), ite_eq_right (fun c => by omega)]
  rw [w]
  split <;> rfl

/-- A completed checkout always takes precedence: its reservation is never taken for an abandoned one. -/
@[rule "B-BR-FIS-110"]
theorem completed_is_never_abandoned (p : Paid) (now : Int) :
    (resolve p now).state ≠ .abandoned ∧ (resolve p now).state ≠ .unpaid := by
  have w : ∀ a b c, (within a b now c).state ≠ .abandoned ∧ (within a b now c).state ≠ .unpaid := by
    intro a b c; unfold within; split
    · simp
    · split <;> simp
  unfold resolve
  split
  · split <;> simp
  · split
    · simp
    · split <;> exact w _ _ _

/-- A payment that was refunded never gives access again. It ends only when all of it came back and the
subscription is terminal, without a dispute that is open or lost. -/
@[rule "B-BR-FIS-113"]
theorem refund_never_becomes_active (p : Paid) (now : Int) (h : p.refund ≠ .none) :
    (resolve p now).state = .ended ∧ p.refund = .full ∧ p.status.terminal = true ∧ p.dispute ≠ .pending ∧
      p.dispute ≠ .lost ∨
      (resolve p now).state = .review ∧ (p.refund = .part ∨ p.status.terminal = false ∨ p.dispute = .pending ∨
        p.dispute = .lost) := by
  unfold resolve
  cases r : p.refund <;> cases t : p.status.terminal <;> cases d : p.dispute <;> simp_all [Paid.contested]

/-! ### Who may still be charged -/

/-- `checkout` or a snapshot of a subscription, by number. Number 0 is no subscription. -/
structure Notice where
  checkout : Bool
  subscription : Nat
  valid : Bool
  created : Nat
  /-- The snapshot is terminal or carries a scheduled cancellation. -/
  cancels : Bool
  deriving DecidableEq, Repr

def Notice.snapshotOf (n : Notice) (s : Nat) : Bool := !n.checkout && n.subscription == s

/-- The walk of `charging`: the latest second and whether every snapshot of it cancels. -/
def latest (s : Nat) : List Notice → Nat × Bool → Nat × Bool
  | [], acc => acc
  | n :: rest, acc =>
    latest s rest
      (if n.snapshotOf s then
        if acc.1 < n.created then (n.created, n.cancels)
        else if n.created = acc.1 then (acc.1, acc.2 && n.cancels) else acc
      else acc)

def charging (s : Nat) (ns : List Notice) : Bool :=
  ns.any (fun n => n.subscription == s && !n.valid) || !(latest s ns (0, false)).2

/-- `Renews`. -/
def renews (closed : Bool) (ns : List Notice) : Bool :=
  if closed then false
  else !ns.any (·.checkout) || ns.any fun n => n.checkout && (n.subscription == 0 || charging n.subscription ns)

theorem latest_spec (s : Nat) (ns seen : List Notice) (acc : Nat × Bool)
    (low : ∀ n ∈ seen, n.snapshotOf s = true → n.created ≤ acc.1)
    (all : acc.2 = true → (∃ n ∈ seen, n.snapshotOf s = true ∧ n.created = acc.1) ∧
      ∀ n ∈ seen, n.snapshotOf s = true → n.created = acc.1 → n.cancels = true)
    (h : (latest s ns acc).2 = true) :
    ∃ t, (∃ n ∈ seen ++ ns, n.snapshotOf s = true ∧ n.created = t) ∧
      ∀ n ∈ seen ++ ns, n.snapshotOf s = true → n.created ≤ t ∧ (n.created = t → n.cancels = true) := by
  induction ns generalizing seen acc with
  | nil =>
    have := all h
    refine ⟨acc.1, by simpa using this.1, fun n m k => ?_⟩
    have m : n ∈ seen := by simpa using m
    exact ⟨low n m k, this.2 n m k⟩
  | cons x rest ih =>
    simp only [latest] at h
    have step := ih (seen ++ [x]) _ ?_ ?_ h
    · simpa using step
    · intro n m k
      rcases List.mem_append.1 m with m | m
      · have := low n m k
        split
        · split
          · omega
          · split <;> exact this
        · exact this
      · have : n = x := by simpa using m
        subst this
        rw [ite_eq_left k]
        split
        · simp
        · split <;> omega
    · intro c
      split at c
      · rename_i k
        rw [ite_eq_left k]
        split at c
        · rename_i lt
          rw [ite_eq_left lt]
          refine ⟨⟨x, by simp, k, rfl⟩, fun n m kn e => ?_⟩
          rcases List.mem_append.1 m with m | m
          · have := low n m kn; simp only at e; omega
          · have : n = x := by simpa using m
            subst this; exact c
        · rename_i lt
          rw [ite_eq_right lt]
          split at c
          · rename_i eq
            rw [ite_eq_left eq]
            simp only [Bool.and_eq_true] at c
            have p := all c.1
            obtain ⟨⟨w, wm, wk, we⟩, rest_⟩ := p
            refine ⟨⟨w, by simp [wm], wk, we⟩, fun n m kn e => ?_⟩
            rcases List.mem_append.1 m with m | m
            · exact rest_ n m kn e
            · have : n = x := by simpa using m
              subst this; exact c.2
          · rename_i ne
            rw [ite_eq_right ne]
            obtain ⟨⟨w, wm, wk, we⟩, rest_⟩ := all c
            refine ⟨⟨w, by simp [wm], wk, we⟩, fun n m kn e => ?_⟩
            rcases List.mem_append.1 m with m | m
            · exact rest_ n m kn e
            · have : n = x := by simpa using m
              subst this; exact absurd e ne
      · rename_i k
        rw [ite_eq_right k]
        obtain ⟨⟨w, wm, wk, we⟩, rest_⟩ := all c
        refine ⟨⟨w, by simp [wm], wk, we⟩, fun n m kn e => ?_⟩
        rcases List.mem_append.1 m with m | m
        · exact rest_ n m kn e
        · have : n = x := by simpa using m
          subst this; exact absurd kn k

/-- A company may close only when the attempt is closed, or when there is a checkout and, for each one, all of the
latest snapshots of its subscription cancel and none is invalid. A pending checkout has no completion, so it refuses. -/
@[rule "B-BR-FIS-114"]
theorem closes_only_after_a_signed_cancellation (closed : Bool) (ns : List Notice) (h : renews closed ns = false) :
    closed = true ∨ (∃ n ∈ ns, n.checkout = true) ∧ ∀ n ∈ ns, n.checkout = true → n.subscription ≠ 0 ∧
      (∀ m ∈ ns, m.subscription = n.subscription → m.valid = true) ∧
      ∃ t, (∃ m ∈ ns, m.snapshotOf n.subscription = true ∧ m.created = t) ∧
        ∀ m ∈ ns, m.snapshotOf n.subscription = true → m.created ≤ t ∧ (m.created = t → m.cancels = true) := by
  cases closed with
  | true => exact .inl rfl
  | false =>
    right
    simp only [renews, Bool.false_eq_true, ite_false, Bool.or_eq_false_iff, Bool.not_eq_false', List.any_eq_true,
      List.any_eq_false, Bool.and_eq_true, Bool.or_eq_true, not_and, not_or, beq_iff_eq, Bool.not_eq_true] at h
    refine ⟨h.1, fun n m c => ?_⟩
    have := h.2 n m c
    have ch := this.2
    simp only [charging, Bool.or_eq_false_iff, List.any_eq_false, Bool.and_eq_true, beq_iff_eq, not_and,
      Bool.not_eq_true', Bool.not_eq_false, Bool.not_eq_false'] at ch
    refine ⟨this.1, fun x mx e => ch.1 x mx e, ?_⟩
    simpa using latest_spec n.subscription ns [] (0, false) (by simp) (by simp) ch.2

/-- The order of arrival changes nothing about a pending checkout: with no completion the answer is always yes. -/
@[rule "B-BR-FIS-114"]
theorem pending_checkout_refuses (ns : List Notice) (h : ∀ n ∈ ns, n.checkout = false) : renews false ns = true := by
  have : ns.any (·.checkout) = false := by simpa using h
  simp [renews, this]

/-! ### Cases for the code -/

def Kind.code : Kind → String
  | expiry => "checkout.session.expired" | completion => "checkout.session.completed"
  | payment => "invoice_payment.paid"
  | refund => "charge.refunded" | other => "other"

def issued : Int := 1797951600

/-- Each list at the limits of the wait, with an operator resolution at the first second and around it. -/
def unboundCases : Array Json :=
  let e : Fact := ⟨.expiry, true, issued + 86400⟩
  let lists : List (List Fact) :=
    [[], [e], [{ e with matching := false }], [{ e with created := issued - 1 }], [{ e with created := issued }],
     [{ e with created := issued + abandon }], [{ e with created := issued + abandon + 1 }], [e, e],
     [{ e with matching := false }, e], [e, ⟨.completion, true, issued + 60⟩], [⟨.completion, false, issued + 60⟩],
     [e, ⟨.payment, true, issued + 60⟩], [⟨.payment, true, issued + 60⟩], [⟨.refund, true, issued + 60⟩, e],
     [⟨.other, true, issued⟩, e]]
  let moments : List (Int × Int) :=
    [(0, 0), (reference - 1, 0), (reference, 0), (abandon - 1, abandon - 1), (abandon - 1, abandon), (abandon,
      abandon - 1),
     (abandon, abandon), (abandon + 1, abandon), (abandon + 90 * 86400, abandon)]
  (lists.flatMap fun facts => moments.map fun (at_, resolved) =>
    vector
      (Json.mkObj [("issued", issued), ("now", issued + at_), ("resolved", issued + resolved),
        ("facts", Json.arr (facts.map fun f =>
          Json.mkObj [("type", f.kind.code), ("matching", f.matching), ("created", f.created)]).toArray)])
      (Json.mkObj [("state", (unbound (issued + at_) issued facts).code),
        ("released", released (issued + at_) issued (issued + resolved) facts)])).toArray

def Status.code : Status → String
  | active => "active" | pastDue => "past_due" | canceled => "canceled" | incompleteExpired => "incomplete_expired"

def Refund.code : Refund → String
  | none => "" | part => "partial" | full => "full"

def Dispute.code : Dispute → String
  | none => "" | won => "won" | pending => "needs_response" | lost => "lost"

def Piece.code : Piece → String
  | absent => "" | good => "good" | adverse => "adverse"

def termCases : Array Json :=
  let p : Paid :=
    { start := issued + 10, stop := issued + 10 + 30 * 86400, status := .active, cancelling := false, refund := .none
      dispute := .none, failed := false, subscription := .absent, invoice := .absent, payment := false }
  let answer (p : Paid) (now : Int) : Json :=
    let a := resolve p now
    vector
      (Json.mkObj [("issued", issued), ("now", now), ("start", p.start), ("stop", p.stop), ("status", p.status.code),
        ("cancelling", p.cancelling), ("refund", p.refund.code), ("dispute", p.dispute.code), ("failed", p.failed),
        ("subscription", p.subscription.code), ("invoice", p.invoice.code), ("payment", p.payment)])
      (Json.mkObj [("state", a.state.code), ("start", a.start), ("stop", a.stop)])
  let inside := p.stop - 1
  let after := p.stop + 60
  let ends (p : Paid) : List Json :=
    [inside, p.stop, after, p.stop + grace - 1, p.stop + grace, p.stop + 30 * 86400].map (answer p)
  let known : List Paid :=
    [p, { p with cancelling := true }, { p with failed := true }] ++
    ([Dispute.won, .pending, .lost].map fun d => { p with dispute := d }) ++
    ([Refund.part, .full].map fun r => { p with refund := r })
  let statuses : List Paid :=
    [Status.pastDue, .canceled, .incompleteExpired].flatMap fun s =>
      [{ p with status := s }, { p with status := s, refund := .part }, { p with status := s, refund := .full },
       { p with status := s, refund := .full, dispute := .won },
       { p with status := s, refund := .full, dispute := .pending },
       { p with status := s, refund := .full, dispute := .lost }, { p with status := s, dispute := .lost },
       { p with status := s, failed := true }]
  let pieces : List Paid :=
    [Piece.absent, .good, .adverse].flatMap fun s => [Piece.absent, .good, .adverse].flatMap fun i =>
      [false, true].map fun y =>
      { p with subscription := s, invoice := i, payment := y }
  let whole : Paid := { p with subscription := .good, invoice := .good, payment := true }
  let next := p.stop + month
  (known.flatMap ends ++ (statuses.flatMap fun q => [inside, after].map (answer q)) ++
    (pieces.flatMap fun q => [after, p.stop + grace - 1, p.stop + grace].map (answer q)) ++
    ([next - 1, next, next + grace - 1, next + grace].map (answer whole)) ++
    (known.drop 1).flatMap (fun q =>
      [after, p.stop + grace].flatMap fun t =>
        [answer { q with subscription := .good } t,
         answer { q with subscription := .good, invoice := .good, payment := true } t])
  ).toArray

def renewCases : Array Json :=
  let c (s : Nat) : Notice := ⟨true, s, true, 1, false⟩
  let snap (s created : Nat) (cancels : Bool) : Notice := ⟨false, s, true, created, cancels⟩
  let broken (s created : Nat) : Notice := ⟨false, s, false, created, true⟩
  let answer (closed : Bool) (ns : List Notice) : Json :=
    vector (Json.mkObj [("closed", closed), ("facts", Json.arr (ns.map fun n =>
      Json.mkObj [("checkout", n.checkout), ("subscription", n.subscription), ("valid", n.valid), ("created",
        n.created),
        ("cancels", n.cancels)]).toArray)]) (renews closed ns)
  let lists : List (List Notice) :=
    [[], [c 0], [c 1], [snap 1 2 true], [c 1, snap 1 2 false], [c 1, snap 1 2 true], [c 1, snap 1 2 true,
      snap 1 3 false],
     [c 1, snap 1 2 false, snap 1 3 true], [c 1, snap 1 3 true, snap 1 2 false], [c 1, snap 1 3 false, snap 1 2 true],
     [c 1, snap 1 2 true, snap 1 2 false], [c 1, snap 1 2 false, snap 1 2 true], [c 1, snap 1 2 true, snap 1 2 true],
     [c 1, snap 1 2 true, broken 1 1], [c 1, broken 1 3], [c 1, snap 1 2 true, broken 2 3], [c 1, snap 2 2 true],
     [c 1, snap 1 2 true, c 2], [c 1, snap 1 2 true, c 2, snap 2 2 true], [c 1, snap 1 2 true, c 2, snap 2 2 false],
     [c 1, snap 1 2 true, c 0], [snap 1 2 true, c 1], [snap 1 2 true, snap 1 3 true, c 1, snap 1 1 false],
     [{ c 1 with valid := false }, snap 1 2 true]]
  (lists.flatMap fun ns => [answer false ns, answer true ns]).toArray

def vectors : List Vectors :=
  [ ⟨"fis2/checkout-unbound", ["B-BR-FIS-110", "B-BR-FIS-111"], unboundCases⟩,
    ⟨"fis2/checkout-term", ["B-BR-FIS-110", "B-BR-FIS-112", "B-BR-FIS-113"], termCases⟩,
    ⟨"fis2/checkout-renews", ["B-BR-FIS-114"], renewCases⟩ ]

end Abastevo.Fis2Checkout
