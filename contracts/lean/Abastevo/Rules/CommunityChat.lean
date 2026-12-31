import Abastevo.Kernel.Contract

/-! Chat connections: budgets, grants, receipts and registered clients (`docs/product/chat-connect.md`). -/

namespace Abastevo.CommunityChat

open Lean

/-! ### The monthly fuel budget (B-BR-CHAT-03) -/

/-- A survey answer: the exact mean is `num / den` thousandths of BRL for one litre. -/
structure Quote where
  num : Int
  den : Int
  count : Int
  /-- Days from the start of the survey week to its end. -/
  days : Int
  known : Bool
  deriving Repr

/-- `domain.Quote.Budget`, in cents. -/
def budget (q : Quote) (litres : Int) : Option Int :=
  if q.days = 6 ∧ q.known = true ∧ 1 ≤ litres ∧ litres ≤ 1000 ∧ 0 < q.den ∧ q.den ≤ q.count ∧ 0 < q.num ∧
      q.num / q.den ≤ 1000000 then some ((2 * (q.num * litres) + 10 * q.den) / (20 * q.den))
  else none

theorem budget_value {q : Quote} {l c : Int} (h : budget q l = some c) :
    0 < q.den ∧ 0 < q.num ∧ 1 ≤ l ∧ l ≤ 1000 ∧ c = (2 * (q.num * l) + 10 * q.den) / (20 * q.den) := by
  unfold budget at h
  split at h
  · next ok => cases h; exact ⟨ok.2.2.2.2.1, ok.2.2.2.2.2.2.1, ok.2.2.1, ok.2.2.2.1, rfl⟩
  · simp at h

/-- The amount is the exact one rounded once to the nearest cent, and half a cent goes up. -/
@[rule "B-BR-CHAT-03"]
theorem budget_is_the_exact_amount_rounded_half_up (q : Quote) (l c : Int) (h : budget q l = some c) :
    2 * c * (10 * q.den) - 10 * q.den ≤ 2 * (q.num * l) ∧ 2 * (q.num * l) < 2 * c * (10 * q.den) + 10 * q.den := by
  obtain ⟨den, _, _, _, rfl⟩ := budget_value h
  generalize hx : 2 * (q.num * l) + 10 * q.den = x
  have pos : 0 < 20 * q.den := by omega
  have low := Int.mul_ediv_self_le (x := x) (k := 20 * q.den) (by omega)
  have high := Int.lt_mul_ediv_self_add (x := x) pos
  have same : 2 * (x / (20 * q.den)) * (10 * q.den) = 20 * q.den * (x / (20 * q.den)) := by
    rw [show 2 * (x / (20 * q.den)) * (10 * q.den) = (2 * (10 * q.den)) * (x / (20 * q.den)) by
      rw [Int.mul_assoc, Int.mul_comm (x / (20 * q.den)), ← Int.mul_assoc]]
    congr 1; omega
  omega

/-- More litres never cost less. -/
@[rule "B-BR-CHAT-03"]
theorem more_litres_never_cost_less (q : Quote) (l m a b : Int) (more : l ≤ m)
    (ha : budget q l = some a) (hb : budget q m = some b) : a ≤ b := by
  obtain ⟨den, num, _, _, rfl⟩ := budget_value ha
  obtain ⟨_, _, _, _, rfl⟩ := budget_value hb
  apply Int.ediv_le_ediv (by omega)
  have := Int.mul_le_mul_of_nonneg_left more (Int.le_of_lt num)
  omega

/-- A sample that claims more weight than its observations, an empty week or an odd volume has no budget. -/
@[rule "B-BR-CHAT-03"]
theorem no_budget_without_a_whole_survey (q : Quote) (l : Int)
    (bad : q.days ≠ 6 ∨ q.known = false ∨ q.count < q.den ∨ q.den ≤ 0 ∨ q.num ≤ 0 ∨ l < 1 ∨ 1000 < l) :
    budget q l = none := by
  unfold budget
  split
  · next ok =>
    obtain ⟨a, b, c, d, e, f, g, _⟩ := ok
    simp only [b, Bool.true_eq_false, false_or] at bad
    omega
  · rfl

/-! ### Grants, budgets and receipts of one account (B-BR-CHAT-01, -02, -03, -04 and -06) -/

inductive Decision | pending | confirmed | rejected
  deriving DecidableEq, Repr

structure Grant where
  prepare : Bool := false
  born : Nat := 0
  redeemed : Bool := false
  gone : Bool := false
  calls : Nat := 0
  asked : List Nat := []
  budgets : List Nat := []

structure Note where
  grant : Nat := 0
  decision : Decision := .pending

/-- The memory of the connector: grants and receipts are numbered in the order of their creation. -/
structure Book where
  now : Nat := 0
  live : Bool := true
  made : Nat := 0
  grants : Nat → Grant := fun _ => {}
  noted : Nat := 0
  notes : Nat → Note := fun _ => {}

/-- The sign-in lasts ten minutes, and so does every grant that comes from it. -/
def lifetime : Nat := 600

/-- What the account holder, the chat and the clock can do. -/
inductive Op
  /-- The chat asked for the budget permission or not; the account holder ticked the extra box or not. -/
  | consent (asked ticked : Bool)
  | exchange (grant : Nat)
  /-- Somebody who holds the code but not the verifier. -/
  | steal (grant : Nat)
  | price (grant : Nat)
  | prepare (grant budget request : Nat)
  | status (grant note : Nat)
  | resolve (note : Nat) (confirm : Bool)
  | revoke (grant : Nat)
  | wait (seconds : Nat)
  | account (live : Bool)
  deriving Repr

inductive Answer
  | refused | granted | token | allowed | receipt | unknown | pending | confirmed | rejected | file | done
  deriving DecidableEq, Repr

def set {α : Type} (f : Nat → α) (i : Nat) (value : α) : Nat → α := fun j => if j = i then value else f j

def alive (s : Book) (i : Nat) : Bool := decide (i < s.made) && !(s.grants i).gone

def open_ (s : Book) : Nat := (List.range s.made).countP fun i => !(s.grants i).gone

def waits (s : Book) (i : Nat) : Bool :=
  (List.range s.noted).any fun n => (s.notes n).grant == i && (s.notes n).decision == .pending

/-- `Service.Access`, which every request of the chat passes first. -/
def mayCall (s : Book) (i : Nat) : Bool :=
  alive s i && s.live && (s.grants i).redeemed && decide ((s.grants i).calls < 120)

def called (s : Book) (i : Nat) : Book :=
  { s with grants := set s.grants i { s.grants i with calls := (s.grants i).calls + 1 } }

def expired (now : Nat) (g : Grant) : Bool := decide (lifetime ≤ now) || (!g.redeemed && decide (g.born + 60 ≤ now))

def step (s : Book) : Op → Book × Answer
  | .consent asked ticked =>
    if s.live = false ∨ lifetime ≤ s.now ∨ 6 ≤ open_ s ∨ (ticked = true ∧ asked = false) then (s, .refused)
    else ({ s with made := s.made + 1, grants := set s.grants s.made { prepare := ticked, born := s.now } }, .granted)
  | .exchange i =>
    if alive s i = false ∨ s.live = false then (s, .refused)
    else if (s.grants i).redeemed then ({ s with grants := set s.grants i { s.grants i with gone := true } }, .refused)
    else ({ s with grants := set s.grants i { s.grants i with redeemed := true } }, .token)
  | .steal _ => (s, .refused)
  | .price i => if mayCall s i then (called s i, .allowed) else (s, .refused)
  | .prepare i b r =>
    if mayCall s i then
      let g := s.grants i
      if g.prepare = false ∨ waits s i = true ∨ r ∈ g.asked ∨ b ∈ g.budgets ∨ 10 ≤ g.budgets.length then
        (called s i, .refused)
      else
        ({ s with
            grants := set s.grants i { g with calls := g.calls + 1, asked := r :: g.asked, budgets := b :: g.budgets },
            noted := s.noted + 1, notes := set s.notes s.noted { grant := i } }, .receipt)
    else (s, .refused)
  | .status i n =>
    if mayCall s i then
      (called s i, if (s.grants i).prepare = true ∧ n < s.noted ∧ (s.notes n).grant = i then
        match (s.notes n).decision with | .pending => .pending | .confirmed => .confirmed | .rejected => .rejected
      else .unknown)
    else (s, .refused)
  | .resolve n confirm =>
    if n < s.noted ∧ alive s (s.notes n).grant = true ∧ s.live = true ∧ (s.notes n).decision = .pending then
      ({ s with notes := set s.notes n { s.notes n with decision := if confirm then .confirmed else .rejected } },
        if confirm then .file else .rejected)
    else (s, .refused)
  | .revoke i =>
    if alive s i then ({ s with grants := set s.grants i { s.grants i with gone := true } }, .done) else (s, .refused)
  | .wait seconds =>
    let now := s.now + seconds
    ({ s with now := now, grants := fun i =>
        if expired now (s.grants i) then { s.grants i with gone := true } else s.grants i }, .done)
  | .account live => ({ s with live := live }, .done)

def after (s : Book) (ops : List Op) : Book := ops.foldl (fun s o => (step s o).1) s

theorem after_cons (s : Book) (o : Op) (ops : List Op) : after s (o :: ops) = after (step s o).1 ops := rfl

/-- How often a kind of answer comes back over a history. -/
def count (wanted : Op → Answer → Bool) (s : Book) : List Op → Nat
  | [] => 0
  | o :: ops => (if wanted o (step s o).2 then 1 else 0) + count wanted (step s o).1 ops

/-- A step never forgets a grant, and what is gone or redeemed stays so. -/
theorem step_keeps_grants (s : Book) (o : Op) (i : Nat) (h : i < s.made) :
    i < (step s o).1.made ∧ ((s.grants i).gone = true → ((step s o).1.grants i).gone = true) ∧
      ((s.grants i).redeemed = true → ((step s o).1.grants i).redeemed = true) ∧
      ((step s o).1.grants i).prepare = (s.grants i).prepare := by
  have other : i ≠ s.made := by omega
  cases o <;> simp only [step, called] <;> (repeat' split) <;> simp_all [set] <;>
    (repeat' split) <;> (try simp_all) <;> (try omega)

theorem step_keeps_notes (s : Book) (o : Op) (n : Nat) (h : n < s.noted) :
    n < (step s o).1.noted ∧ ((step s o).1.notes n).grant = (s.notes n).grant ∧
      ((s.notes n).decision ≠ .pending → ((step s o).1.notes n).decision = (s.notes n).decision) := by
  have other : n ≠ s.noted := by omega
  cases o <;> simp only [step, called] <;> (repeat' split) <;> simp_all [set] <;>
    (repeat' split) <;> (try simp_all) <;> (try omega)

/-- The grant that an operation needs. -/
def about (s : Book) (i : Nat) : Op → Bool
  | .exchange j | .steal j | .price j | .prepare j _ _ | .status j _ | .revoke j => j == i
  | .resolve n _ => decide (n < s.noted) && (s.notes n).grant == i
  | _ => false

/-- After a revocation, or once its time is over, a grant answers nothing again: no read, no budget, no
file for a budget that was waiting. -/
@[rule "B-BR-CHAT-02" "B-BR-CHAT-01"]
theorem nothing_works_after_a_grant_is_gone (ops : List Op) (s : Book) (i : Nat) (made : i < s.made)
    (gone : (s.grants i).gone = true) (o : Op) (its : about (after s ops) i o = true) :
    (step (after s ops) o).2 = .refused := by
  induction ops generalizing s with
  | nil =>
    simp only [after, List.foldl_nil] at its ⊢
    cases o <;> simp_all [about, step, mayCall, alive]
  | cons p rest ih =>
    have kept := step_keeps_grants s p i made
    exact ih (step s p).1 kept.1 (kept.2.1 gone) its

def tokenOf (i : Nat) : Op → Answer → Bool
  | .exchange j, a => j == i && a == .token
  | _, _ => false

def decisionOf (n : Nat) : Op → Answer → Bool
  | .resolve m _, a => m == n && a != .refused
  | _, _ => false

theorem token_redeems (s : Book) (o : Op) (i : Nat) (h : tokenOf i o (step s o).2 = true) :
    i < s.made ∧ (s.grants i).gone = false ∧ (s.grants i).redeemed = false ∧
      ((step s o).1.grants i).redeemed = true := by
  cases o <;> simp only [tokenOf, Bool.false_eq_true] at h
  next j =>
    simp only [Bool.and_eq_true, beq_iff_eq] at h
    obtain ⟨rfl, token⟩ := h
    simp only [step] at token ⊢
    split at token
    · simp at token
    · split at token
      · simp at token
      · simp_all [set, alive]

theorem decision_closes (s : Book) (o : Op) (n : Nat) (h : decisionOf n o (step s o).2 = true) :
    n < s.noted ∧ (s.notes n).decision = .pending ∧ ((step s o).1.notes n).decision ≠ .pending := by
  cases o <;> simp only [decisionOf, Bool.false_eq_true] at h
  next m confirm =>
    simp only [Bool.and_eq_true, beq_iff_eq, bne_iff_ne] at h
    obtain ⟨rfl, success⟩ := h
    simp only [step] at success ⊢
    split at success
    · cases confirm <;> simp_all [set]
    · simp at success

/-- A code gives at most one token over any history, whoever tries it again. -/
@[rule "B-BR-CHAT-02"]
theorem a_code_is_exchanged_at_most_once (ops : List Op) (s : Book) (i : Nat) :
    count (tokenOf i) s ops ≤
      if i < s.made ∧ ((s.grants i).redeemed = true ∨ (s.grants i).gone = true) then 0 else 1 := by
  induction ops generalizing s with
  | nil => simp [count]
  | cons o rest ih =>
    have next := ih (step s o).1
    simp only [count]
    by_cases token : tokenOf i o (step s o).2 = true
    · obtain ⟨made, here, fresh, redeemed⟩ := token_redeems s o i token
      have kept := step_keeps_grants s o i made
      simp only [kept.1, redeemed, true_or, and_self, ite_true] at next
      simp only [token, here, fresh, Bool.false_eq_true, or_self, and_false, ite_true, ite_false]; omega
    · simp only [token, Bool.false_eq_true, ite_false, Nat.zero_add]
      by_cases spent : i < s.made ∧ ((s.grants i).redeemed = true ∨ (s.grants i).gone = true)
      · have kept := step_keeps_grants s o i spent.1
        have still := spent.2.imp kept.2.2.1 kept.2.1
        simp only [kept.1, still, and_self, ite_true] at next
        simp only [spent, and_self, ite_true]; exact next
      · simp only [spent, ite_false]; split at next <;> omega

/-- One review gives one answer: a budget is downloaded or rejected at most once, never both. -/
@[rule "B-BR-CHAT-03" "B-BR-CHAT-06"]
theorem a_budget_is_decided_at_most_once (ops : List Op) (s : Book) (n : Nat) :
    count (decisionOf n) s ops ≤ if n < s.noted ∧ (s.notes n).decision ≠ .pending then 0 else 1 := by
  induction ops generalizing s with
  | nil => simp [count]
  | cons o rest ih =>
    have next := ih (step s o).1
    simp only [count]
    by_cases decided : decisionOf n o (step s o).2 = true
    · obtain ⟨noted, waiting, closed⟩ := decision_closes s o n decided
      have kept := step_keeps_notes s o n noted
      simp only [kept.1, closed, ne_eq, not_false_eq_true, and_self, ite_true] at next
      simp only [decided, waiting, ne_eq, not_true_eq_false, and_false, ite_true, ite_false]; omega
    · simp only [decided, Bool.false_eq_true, ite_false, Nat.zero_add]
      by_cases closed : n < s.noted ∧ (s.notes n).decision ≠ .pending
      · have kept := step_keeps_notes s o n closed.1
        have still : ((step s o).1.notes n).decision ≠ .pending := by rw [kept.2.2 closed.2]; exact closed.2
        simp only [kept.1, still, ne_eq, not_false_eq_true, and_self, ite_true] at next
        simp only [closed, ne_eq, not_false_eq_true, and_self, ite_true]; exact next
      · simp only [closed, ite_false]; split at next <;> omega

/-- A decision is final: nothing that happens later changes what the receipt says. -/
@[rule "B-BR-CHAT-06"]
theorem a_decision_is_final (ops : List Op) (s : Book) (n : Nat) (noted : n < s.noted)
    (closed : (s.notes n).decision ≠ .pending) : ((after s ops).notes n).decision = (s.notes n).decision := by
  induction ops generalizing s with
  | nil => rfl
  | cons o rest ih =>
    have kept := step_keeps_notes s o n noted
    rw [after_cons, ih (step s o).1 kept.1 (by rw [kept.2.2 closed]; exact closed), kept.2.2 closed]

/-- A receipt tells its state only to the grant that asked for the budget, and it opens no file. -/
@[rule "B-BR-CHAT-06"]
theorem a_receipt_answers_only_its_own_grant (s : Book) (i n : Nat) (other : (s.notes n).grant ≠ i) :
    (step s (.status i n)).2 = .refused ∨ (step s (.status i n)).2 = .unknown := by
  simp only [step]; split <;> simp [other]

/-- A chat that only reads never prepares a budget. The permission needs the request of the chat and the
extra box of the account holder, both. -/
@[rule "B-BR-CHAT-01" "B-BR-CHAT-03"]
theorem budgets_need_the_request_and_the_extra_box (ops : List Op) (s : Book)
    (none_ : ∀ i < s.made, (s.grants i).prepare = false) (never : Op.consent true true ∉ ops) (i b r : Nat) :
    (step (after s ops) (.prepare i b r)).2 = .refused := by
  induction ops generalizing s with
  | nil =>
    simp only [after, List.foldl_nil, step]
    split
    · next ok =>
      have made : i < s.made := by simp [mayCall, alive] at ok; exact ok.1.1.1.1
      simp [none_ i made]
    · rfl
  | cons o rest ih =>
    refine ih (step s o).1 ?_ (fun h => never (List.mem_cons_of_mem _ h))
    intro j made
    by_cases old : j < s.made
    · rw [(step_keeps_grants s o j old).2.2.2]; exact none_ j old
    · cases o
      case consent asked ticked =>
        simp only [step] at made ⊢
        split at made
        · exact absurd made old
        · next ok =>
          simp only at made
          have : j = s.made := by omega
          subst this
          simp only [ok, ite_false, set, ite_true]
          cases ticked
          · rfl
          · cases asked
            · simp at ok
            · exact absurd (List.mem_cons_self ..) never
      all_goals
        exfalso; apply old; revert made
        simp only [step, called]; (repeat' split) <;> simp

/-- The memory stays small: six connections for each account, 120 requests and ten budgets for each one. -/
@[rule "B-BR-CHAT-04"]
theorem the_memory_of_an_account_is_bounded (ops : List Op) (s : Book)
    (start : open_ s ≤ 6 ∧ ∀ i < s.made, (s.grants i).calls ≤ 120 ∧ (s.grants i).budgets.length ≤ 10) :
    open_ (after s ops) ≤ 6 ∧
      ∀ i < (after s ops).made,
        ((after s ops).grants i).calls ≤ 120 ∧ ((after s ops).grants i).budgets.length ≤ 10 := by
  induction ops generalizing s with
  | nil => exact start
  | cons o rest ih =>
    refine ih (step s o).1 ⟨?_, ?_⟩
    · have shrink : (step s o).1.made = s.made → open_ (step s o).1 ≤ 6 := by
        intro same
        refine Nat.le_trans ?_ start.1
        unfold open_; rw [same]
        apply List.countP_mono_left
        intro i member open_
        have := (step_keeps_grants s o i (List.mem_range.mp member)).2.1
        cases h : (s.grants i).gone
        · rfl
        · rw [this h] at open_; simp at open_
      cases o
      case consent asked ticked =>
        simp only [step]
        split
        · exact start.1
        · next ok =>
          unfold open_ at ok ⊢
          simp only [List.range_succ, List.countP_append]
          have same : (List.range s.made).countP (fun i => !(set s.grants s.made
              { prepare := ticked, born := s.now } i).gone) =
              (List.range s.made).countP fun i => !(s.grants i).gone := by
            apply List.countP_congr
            intro i member
            have : i ≠ s.made := by have := List.mem_range.mp member; omega
            simp [set, this]
          rw [same]
          simp [set]; omega
      all_goals (apply shrink; simp only [step, called]; try ((repeat' split) <;> simp))
    · intro i made
      by_cases old : i < s.made
      · have bound := start.2 i old
        have other : i ≠ s.made := by omega
        revert made
        cases o <;> simp only [step, called] <;> (repeat' split) <;> intro _ <;> simp_all [set, mayCall] <;>
          (repeat' split) <;> (try simp_all) <;> (try omega)
      · revert made
        cases o <;> simp only [step, called] <;> (repeat' split) <;> intro made <;> simp_all [set] <;>
          (repeat' split) <;> (try simp_all) <;> (try omega)

/-- While the account is suspended or signed out no chat reads, prepares or finishes anything. -/
@[rule "B-BR-CHAT-02"]
theorem a_dead_account_gives_nothing (s : Book) (dead : s.live = false) (o : Op) :
    (step s o).2 = .refused ∨ (step s o).2 = .done := by
  cases o <;> simp [step, mayCall, dead]
  split <;> simp

/-! ### Registered clients (B-BR-CHAT-10, B-BR-CHAT-12) -/

/-- One registration and the secret whose digest the operator supplied for it, if any. -/
structure Client where
  id : String
  name : String
  callback : String
  method : String
  unlisted : Bool
  secret : Option String
  deriving DecidableEq

def methodOf (c : Client) : String := if c.method = "" then "none" else c.method

def differ {α : Type} [DecidableEq α] : List α → Bool
  | [] => true
  | a :: rest => !rest.contains a && differ rest

theorem differ_nodup {α : Type} [DecidableEq α] (l : List α) (h : differ l = true) : l.Nodup := by
  induction l with
  | nil => exact List.nodup_nil
  | cons a rest ih =>
    simp only [differ, Bool.and_eq_true, Bool.not_eq_true', List.contains_eq_mem, decide_eq_false_iff_not] at h
    exact List.nodup_cons.mpr ⟨h.1, ih h.2⟩

/-- `domain.NewRegistry`: a list that leaves room for a mistake about who asks is refused as a whole. -/
def registry (clients : List Client) : Bool :=
  !clients.isEmpty && decide (clients.length ≤ 32) && differ (clients.map (·.id)) &&
    differ (clients.map (·.name.toLower)) && differ (clients.map (·.callback)) &&
    clients.all (fun c => ["", "none", "client_secret_basic", "client_secret_post"].contains c.method &&
      (c.secret.isSome == (methodOf c != "none")) && (!c.unlisted || methodOf c != "none")) &&
    differ (clients.filterMap (·.secret))

def strong (secret : String) : Bool :=
  decide (43 ≤ secret.length) && decide (secret.length ≤ 128) &&
    secret.toList.all fun c => c.isAlphanum || "._~-".toList.contains c

/-- `domain.Registry.Authenticate`. -/
def authenticate (clients : List Client) (id method secret : String) : Bool :=
  match clients.find? (·.id == id) with
  | none => false
  | some c => methodOf c == method &&
      (if method = "none" then secret == "" else strong secret && c.secret == some secret)

theorem authenticated {clients : List Client} {id method secret : String}
    (h : authenticate clients id method secret = true) :
    ∃ c ∈ clients, c.id = id ∧ methodOf c = method ∧ (method = "none" → secret = "") ∧
      (method ≠ "none" → c.secret = some secret) := by
  unfold authenticate at h
  split at h
  · simp at h
  · next c found =>
    refine ⟨c, List.mem_of_find?_eq_some found, by simpa using List.find?_some found, ?_⟩
    simp only [Bool.and_eq_true, beq_iff_eq] at h
    refine ⟨h.1, fun e => ?_, fun e => ?_⟩
    · simpa [e] using h.2
    · have := h.2; simp only [e, ite_false, Bool.and_eq_true, beq_iff_eq] at this; exact this.2

theorem registered {clients : List Client} (h : registry clients = true) :
    (clients.map (·.id)).Nodup ∧ (clients.filterMap (·.secret)).Nodup ∧
      ∀ c ∈ clients, c.secret.isSome = (methodOf c != "none") ∧ (c.unlisted = true → methodOf c ≠ "none") := by
  simp only [registry, Bool.and_eq_true, List.all_eq_true, beq_iff_eq, Bool.or_eq_true, Bool.not_eq_true',
    bne_iff_ne] at h
  obtain ⟨⟨⟨⟨⟨_, ids⟩, _⟩, _⟩, each⟩, secrets⟩ := h
  refine ⟨differ_nodup _ ids, differ_nodup _ secrets, fun c member => ⟨(each c member).1.2, fun personal => ?_⟩⟩
  exact (each c member).2.resolve_left (by simp [personal])

theorem same_of_nodup {α β : Type} (f : α → β) : ∀ {l : List α}, (l.map f).Nodup →
    ∀ a ∈ l, ∀ b ∈ l, f a = f b → a = b
  | [], _, _, h, _, _, _ => absurd h List.not_mem_nil
  | c :: rest, nodup, a, ha, b, hb, same => by
    simp only [List.map_cons, List.nodup_cons, List.mem_map, not_exists, not_and] at nodup
    rcases List.mem_cons.mp ha with rfl | ha' <;> rcases List.mem_cons.mp hb with rfl | hb'
    · rfl
    · exact absurd same.symm (nodup.1 b hb')
    · exact absurd same (nodup.1 a ha')
    · exact same_of_nodup f nodup.2 a ha' b hb' same

theorem owner_of_secret {l : List Client} (nodup : (l.filterMap (·.secret)).Nodup) (a b : Client) (ha : a ∈ l)
    (hb : b ∈ l) (s : String) (sa : a.secret = some s) (sb : b.secret = some s) : a = b := by
  induction l with
  | nil => simp at ha
  | cons c rest ih =>
    have inside : ∀ d ∈ rest, d.secret = some s → s ∈ rest.filterMap (·.secret) :=
      fun d hd h => List.mem_filterMap.mpr ⟨d, hd, h⟩
    rcases List.mem_cons.mp ha with rfl | ha' <;> rcases List.mem_cons.mp hb with rfl | hb'
    · rfl
    · simp only [List.filterMap_cons, sa, List.nodup_cons] at nodup; exact absurd (inside b hb' sb) nodup.1
    · simp only [List.filterMap_cons, sb, List.nodup_cons] at nodup; exact absurd (inside a ha' sa) nodup.1
    · refine ih ?_ ha' hb'
      cases h : c.secret with
      | none => simpa only [List.filterMap_cons, h] using nodup
      | some t => simp only [List.filterMap_cons, h, List.nodup_cons] at nodup; exact nodup.2

/-- A client that was registered with a secret never passes without it, nor by another method. -/
@[rule "B-BR-CHAT-10"]
theorem a_client_has_one_method (clients : List Client) (id m n s t : String) (ok : registry clients = true)
    (one : authenticate clients id m s = true) (two : authenticate clients id n t = true) : m = n ∧ s = t := by
  obtain ⟨c, hc, idc, rfl, cs, cp⟩ := authenticated one
  obtain ⟨d, hd, idd, rfl, ds, dp⟩ := authenticated two
  have := same_of_nodup _ (registered ok).1 c hc d hd (idc.trans idd.symm)
  subst this
  refine ⟨rfl, ?_⟩
  by_cases public_ : methodOf c = "none"
  · rw [cs public_, ds public_]
  · exact Option.some.inj ((cp public_).symm.trans (dp public_))

/-- A secret opens one client only. -/
@[rule "B-BR-CHAT-10"]
theorem a_secret_opens_one_client (clients : List Client) (a b m n s : String) (ok : registry clients = true)
    (hm : m ≠ "none") (hn : n ≠ "none") (one : authenticate clients a m s = true)
    (two : authenticate clients b n s = true) : a = b := by
  obtain ⟨c, hc, rfl, _, _, cs⟩ := authenticated one
  obtain ⟨d, hd, rfl, _, _, ds⟩ := authenticated two
  rw [owner_of_secret (registered ok).2.1 c d hc hd s (cs hm) (ds hn)]

/-- A personal registration, which the setup directory does not show, always proves itself with a secret. -/
@[rule "B-BR-CHAT-12"]
theorem a_personal_client_never_passes_as_public (clients : List Client) (c : Client) (s : String)
    (ok : registry clients = true) (mine : c ∈ clients) (personal : c.unlisted = true) :
    authenticate clients c.id "none" s = false := by
  cases h : authenticate clients c.id "none" s with
  | false => rfl
  | true =>
    obtain ⟨d, hd, same, method, _⟩ := authenticated h
    have := same_of_nodup _ (registered ok).1 d hd c mine same
    subst this
    exact absurd method (((registered ok).2.2 d hd).2 personal)

/-- `domain.ListedClients`. -/
def directory (clients : List Client) : List String := (clients.filter (!·.unlisted)).map (·.id)

/-- The setup directory shows every shared client and no personal one. -/
@[rule "B-BR-CHAT-12"]
theorem the_directory_shows_exactly_the_shared_clients (clients : List Client) (c : Client)
    (ok : registry clients = true) (mine : c ∈ clients) : c.id ∈ directory clients ↔ c.unlisted = false := by
  simp only [directory, List.mem_map, List.mem_filter, Bool.not_eq_true']
  constructor
  · rintro ⟨d, ⟨hd, shared⟩, same⟩
    rwa [same_of_nodup _ (registered ok).1 d hd c mine same] at shared
  · exact fun shared => ⟨c, ⟨mine, shared⟩, rfl⟩

/-! ### The authorization request and its language hint (B-BR-CHAT-11, B-BR-CHAT-02) -/

abbrev Params := List (String × String)

def splitAt_ (c : Char) : List Char → List (List Char)
  | [] => [[]]
  | x :: rest => if x = c then [] :: splitAt_ c rest else
      match splitAt_ c rest with
      | [] => [[x]]
      | part :: parts => (x :: part) :: parts

/-- A language tag: letters first, then short parts. -/
def tag (raw : List Char) : Bool :=
  match splitAt_ '-' raw with
  | [] => false
  | first :: rest => decide (2 ≤ first.length) && decide (first.length ≤ 8) && first.all Char.isAlpha &&
      rest.all fun part => decide (1 ≤ part.length) && decide (part.length ≤ 8) && part.all Char.isAlphanum

def hint (raw : String) : Bool := decide (raw.utf8ByteSize ≤ 256) && (splitAt_ ' ' raw.toList).all tag

def required : List String :=
  ["resource", "response_type", "code_challenge_method", "state", "code_challenge", "scope", "client_id",
    "redirect_uri"]

def values (ps : Params) (key : String) : List String := (ps.filter (·.1 == key)).map (·.2)

def base64url (c : Char) : Bool := c.isAlphanum || c == '-' || c == '_'

/-- 32 bytes in base64url: 43 characters, and the last one leaves no loose bits. -/
def challenge (raw : String) : Bool :=
  decide (raw.length = 43) && raw.toList.all base64url && "AEIMQUYcgkosw048".toList.contains (raw.toList.getLastD 'x')

def scopeOf (raw : String) : Option String :=
  if raw = "prices.read" then some raw
  else if raw = "prices.read budget.prepare" ∨ raw = "budget.prepare prices.read" then some "prices.read budget.prepare"
  else none

/-- `domain.ParseRequest`: the client, its exact callback and the scope of the grant that the owner will see. -/
def request (registered : List (String × String)) (resource : String) (ps : Params) :
    Option (String × String × String) :=
  let one (key : String) : String := (values ps key).headD ""
  let state := one "state"
  if (values ps "ui_locales").length ≤ 1 ∧ (values ps "ui_locales").all hint = true ∧
      ps.all (fun p => p.1 == "ui_locales" || required.contains p.1) = true ∧
      required.all (fun key => (values ps key).length == 1) = true ∧
      one "resource" = resource ∧ one "response_type" = "code" ∧ one "code_challenge_method" = "S256" ∧
      (1 ≤ state.length ∧ state.length ≤ 512 ∧ state.toList.all (fun c => '!' ≤ c && c ≤ '~') = true) ∧
      challenge (one "code_challenge") = true ∧ registered.contains (one "client_id", one "redirect_uri") = true
  then (scopeOf (one "scope")).map fun scope => (one "client_id", one "redirect_uri", scope)
  else none

theorem values_append (ps qs : Params) (key : String) : values (ps ++ qs) key = values ps key ++ values qs key := by
  simp [values]

/-- The language of the chat is read and forgotten: the same request with or without it. -/
@[rule "B-BR-CHAT-11"]
theorem the_language_hint_changes_nothing (clients : List (String × String)) (resource h : String) (ps : Params)
    (once : values ps "ui_locales" = []) (good : hint h = true) :
    request clients resource (ps ++ [("ui_locales", h)]) = request clients resource ps := by
  have same : ∀ key ∈ required, values (ps ++ [("ui_locales", h)]) key = values ps key := by
    intro key member
    rw [values_append]
    have : ("ui_locales" == key) = false := by
      simp only [required, List.mem_cons, List.not_mem_nil, or_false] at member
      rcases member with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> decide
    simp [values, this]
  have hints : values (ps ++ [("ui_locales", h)]) "ui_locales" = [h] := by
    rw [values_append, once]; simp [values]
  have each : required.all (fun key => (values (ps ++ [("ui_locales", h)]) key).length == 1) =
      required.all fun key => (values ps key).length == 1 := by
    rw [Bool.eq_iff_iff, List.all_eq_true, List.all_eq_true]
    exact ⟨fun all key member => by rw [← same key member]; exact all key member,
      fun all key member => by rw [same key member]; exact all key member⟩
  unfold request
  simp only [hints, once, each, List.all_append, List.all_cons, List.all_nil, good,
    same "resource" (by decide), same "response_type" (by decide), same "code_challenge_method" (by decide),
    same "state" (by decide), same "code_challenge" (by decide), same "scope" (by decide),
    same "client_id" (by decide), same "redirect_uri" (by decide)]
  exact ite_congr (by simp) (fun _ => rfl) (fun _ => rfl)

/-- A hint that is not a list of language tags, or that comes twice, refuses the request. -/
@[rule "B-BR-CHAT-11"]
theorem a_bad_or_repeated_hint_is_refused (clients : List (String × String)) (resource : String) (ps : Params)
    (bad : 1 < (values ps "ui_locales").length ∨ ∃ h ∈ values ps "ui_locales", hint h = false) :
    request clients resource ps = none := by
  unfold request
  simp only
  split
  · next ok =>
    rcases bad with twice | ⟨h, member, wrong⟩
    · omega
    · have := List.all_eq_true.mp ok.2.1 h member; rw [wrong] at this; simp at this
  · rfl

/-- What is granted goes to a registered client at its exact callback, and never beyond the two scopes. -/
@[rule "B-BR-CHAT-02" "B-BR-CHAT-11"]
theorem a_request_names_a_registered_callback (clients : List (String × String)) (resource : String) (ps : Params)
    (id callback scope : String) (h : request clients resource ps = some (id, callback, scope)) :
    (id, callback) ∈ clients ∧ (scope = "prices.read" ∨ scope = "prices.read budget.prepare") := by
  unfold request at h
  simp only at h
  split at h
  · next ok =>
    simp only [Option.map_eq_some_iff, Prod.mk.injEq] at h
    obtain ⟨s, found, rfl, rfl, rfl⟩ := h
    refine ⟨by simpa using ok.2.2.2.2.2.2.2.2.2, ?_⟩
    unfold scopeOf at found
    split at found
    · next read => cases found; exact Or.inl read
    · split at found
      · cases found; exact Or.inr rfl
      · simp at found
  · simp at h

/-! ### Cases -/

def codeOf : Answer → String
  | .refused => "refused" | .granted => "granted" | .token => "token" | .allowed => "allowed"
  | .receipt => "receipt" | .unknown => "unknown" | .pending => "pending_confirmation"
  | .confirmed => "confirmed" | .rejected => "rejected" | .file => "file" | .done => "done"

def named : Op → Json
  | .consent a b => row "consent" 0 0 0 a b
  | .exchange i => row "exchange" i 0 0 false false
  | .steal i => row "steal" i 0 0 false false
  | .price i => row "price" i 0 0 false false
  | .prepare i b r => row "prepare" i b r false false
  | .status i n => row "status" i n 0 false false
  | .resolve n c => row "resolve" n 0 0 c false
  | .revoke i => row "revoke" i 0 0 false false
  | .wait s => row "wait" s 0 0 false false
  | .account l => row "account" 0 0 0 l false
where
  row (op : String) (n m k : Nat) (a b : Bool) : Json :=
    Json.mkObj [("op", op), ("n", n), ("m", m), ("k", k), ("a", a), ("b", b)]

def answers (s : Book) : List Op → List Answer
  | [] => []
  | o :: rest => (step s o).2 :: answers (step s o).1 rest

/-- A plain generator, so that the histories are the same on every machine. -/
def drawn (seed : Nat) : Nat → List Nat
  | 0 => []
  | n + 1 => (seed / 65536) :: drawn ((seed * 1103515245 + 12345) % 2147483648) n

def opOf (x : Nat) : Op :=
  let i := x / 16 % 3
  let j := x / 64 % 3
  match x % 16 with
  | 0 => .consent true true
  | 1 => .consent true (x / 16 % 2 == 0)
  | 2 | 3 => .exchange i
  | 4 => .price i
  | 5 | 6 | 7 => .prepare i j (x / 256 % 4)
  | 8 | 9 => .status i j
  | 10 | 11 | 12 => .resolve j (x / 16 % 2 == 0)
  | 13 => .revoke i
  | 14 => .wait ([1, 59, 60, 300].getD (x / 16 % 4) 1)
  | _ => .account (x / 16 % 4 != 0)

def opened : List Op := [.consent true true, .exchange 0]

def histories : List (List Op) :=
  [ opened ++ [.exchange 0, .price 0], [.consent true true, .steal 0, .exchange 0, .price 0],
    opened ++ [.prepare 0 1 1, .status 0 0, .resolve 0 true, .status 0 0, .resolve 0 true, .resolve 0 false,
      .status 0 0],
    opened ++ [.prepare 0 1 1, .resolve 0 false, .resolve 0 true, .status 0 0, .prepare 0 1 2, .prepare 0 2 1,
      .prepare 0 2 2],
    opened ++ [.prepare 0 1 1, .prepare 0 2 2, .resolve 0 true, .prepare 0 2 2],
    opened ++ [.prepare 0 1 1, .revoke 0, .resolve 0 true, .status 0 0, .price 0, .revoke 0],
    opened ++ [.consent true true, .exchange 1, .prepare 0 1 1, .status 1 0, .prepare 1 1 1, .status 0 1, .status 1 1,
      .resolve 1 true, .status 0 0, .resolve 0 false],
    [.consent true false, .exchange 0, .price 0, .prepare 0 1 1, .status 0 0], [.consent false true, .exchange 0],
    [.consent false false, .exchange 0, .prepare 0 1 1, .price 0],
    [.consent true true, .wait 59, .exchange 0, .wait 540, .price 0, .wait 1, .price 0, .consent true true],
    [.consent true true, .wait 60, .exchange 0], [.wait 599, .consent true true, .exchange 0, .wait 1, .price 0],
    opened ++ [.prepare 0 1 1, .wait 600, .resolve 0 true],
    opened ++ [.prepare 0 1 1, .account false, .resolve 0 true, .price 0, .consent true true, .account true,
      .resolve 0 true],
    [.consent true true, .account false, .exchange 0, .account true, .exchange 0],
    (List.range 7).map (fun _ => .consent true true) ++ [.revoke 3, .consent true true, .consent true true],
    (List.range 6).map (fun _ => .consent true true) ++ [.wait 60, .consent true true],
    opened ++ (List.range 121).map (fun _ => .price 0) ++ [.prepare 0 1 1],
    opened ++ (List.range 11).flatMap fun b => [.prepare 0 b b, .resolve b (b % 2 == 0)] ]

def ledgerCases : Array Json :=
  ((histories ++ (List.range 140).map fun seed => opened ++ (drawn (seed * 7919 + 17) 14).map opOf).map fun ops =>
    vector (Json.mkObj [("ops", Json.arr (ops.map named).toArray)])
      (toJson ((answers {} ops).map codeOf))).toArray

def budgetCases : Array Json :=
  let one (num den count days : Int) (known : Bool) (litres : Int) : Json :=
    vector (Json.mkObj [("num", num), ("den", den), ("count", count), ("days", days), ("known", known),
        ("litres", litres)])
      (match budget ⟨num, den, count, days, known⟩ litres with | some c => toJson c | none => Json.null)
  (([(10001, 2, 2), (6000, 1, 1), (5995, 1, 9), (17777, 3, 3), (1, 1, 1), (1, 400, 400), (123457, 19, 20),
      (1000000, 1, 1), (1000001, 1, 1), (2000001, 2, 2), (2000002, 2, 2)] : List (Int × Int × Int)).flatMap fun q =>
      ([1, 2, 5, 10, 33, 80, 999, 1000] : List Int).map fun l => one q.1 q.2.1 q.2.2 6 true l) |>.append
    [ one 6000 1 1 6 true 0, one 6000 1 1 6 true 1001, one 6000 1 1 6 true (-1), one 6000 1 1 5 true 10,
      one 6000 1 1 7 true 10, one 6000 1 1 6 false 10, one 6000 2 1 6 true 10, one 6000 0 1 6 true 10,
      one 6000 (-1) 1 6 true 10, one 0 1 1 6 true 10, one (-6000) 1 1 6 true 10, one 6000 1 0 6 true 10 ] |>.toArray

def key (c : Char) (n : Nat) : String := String.ofList (List.replicate n c)

def shared : Client := ⟨"shared", "Shared Chat", "https://client.invalid/a", "", false, none⟩
def posting : Client :=
  ⟨"posting", "Posting Chat", "https://client.invalid/b", "client_secret_post", false, some (key 'p' 43)⟩
def personal : Client :=
  ⟨"personal", "One Person", "https://client.invalid/c", "client_secret_basic", true, some (key 'q' 128)⟩

def lists : List (List Client) :=
  let methods := ["", "none", "client_secret_basic", "client_secret_post", "private_key_jwt"]
  [[], [shared], [shared, posting, personal], [personal],
    [shared, { posting with id := "shared" }], [shared, { posting with name := "SHARED CHAT" }],
    [shared, { posting with callback := shared.callback }], [posting, { personal with secret := posting.secret }],
    [shared, { posting with secret := some (key 'p' 42) }], [shared, { posting with secret := some (key 'p' 129) }]] ++
  methods.flatMap fun m => [none, some (key 's' 50)].flatMap fun s => [true, false].map fun u =>
    [shared, ⟨"other", "Other Chat", "https://client.invalid/d", m, u, s⟩]

def clientJson (c : Client) : Json :=
  Json.mkObj [("id", c.id), ("name", c.name), ("callback", c.callback), ("method", c.method),
    ("unlisted", c.unlisted), ("secret", match c.secret with | some s => toJson s | none => Json.null)]

def clientCases : Array Json :=
  (lists.flatMap fun l =>
    let tries := [("shared", "none", ""), ("shared", "none", "x"), ("shared", "client_secret_post", key 'p' 43),
      ("posting", "client_secret_post", key 'p' 43), ("posting", "client_secret_basic", key 'p' 43),
      ("posting", "none", ""), ("posting", "client_secret_post", key 'p' 44),
      ("posting", "client_secret_post", key 'p' 42),
      ("personal", "client_secret_basic", key 'q' 128), ("personal", "none", ""),
      ("personal", "client_secret_basic", ""),
      ("other", "client_secret_basic", key 's' 50), ("other", "client_secret_post", key 's' 50), ("other", "none", ""),
      ("nobody", "none", "")]
    [vector (Json.mkObj [("clients", Json.arr (l.map clientJson).toArray),
        ("tries", Json.arr (tries.map fun t => toJson [t.1, t.2.1, t.2.2]).toArray)])
      (Json.mkObj [("valid", registry l), ("directory", toJson (if registry l then directory l else [])),
        ("passes", toJson (tries.map fun t => registry l && authenticate l t.1 t.2.1 t.2.2))])]).toArray

def whole : Params :=
  [("client_id", "demo"), ("redirect_uri", "https://client.invalid/cb"), ("state", "once"), ("response_type", "code"),
    ("code_challenge_method", "S256"), ("code_challenge", key 'A' 43), ("resource", "https://chat.invalid/mcp"),
    ("scope", "prices.read budget.prepare")]

def changed (name value : String) : Params := whole.map fun p => if p.1 = name then (name, value) else p

def requestCases : Array Json :=
  let long (last : String) : String := String.ofList (List.flatten (List.replicate 85 "en ".toList)) ++ last
  let hints := ["pt", "pt-BR", "en-US pt-BR es-419", "zh-Hant-TW", "", "e", "en_US", "en--US", "en-", "-en",
    "en  pt", " en", "en ", "en\n", "abcdefgh", "abcdefghi", "en-abcdefgh", "en-abcdefghi", "e1", "en-1",
    key 'a' 8 ++ " " ++ key 'b' 9, long "e", long "en"]
  let params : List Params :=
    [whole] ++ hints.map (fun h => whole ++ [("ui_locales", h)]) ++
    [whole ++ [("ui_locales", "en"), ("ui_locales", "pt")], ("ui_locales", "en") :: whole,
      whole ++ [("scope", "prices.read")],
      whole ++ [("organization", "x")], whole ++ [("ui_locales", "en"), ("organization", "x")]] ++
    required.map (fun k => whole.filter (·.1 != k)) ++
    required.map (fun k => (whole.filter (·.1 != k)) ++ [("ui_locales", "en")]) ++
    required.map (fun k => changed k "") ++
    [changed "scope" "prices.read", changed "scope" "budget.prepare prices.read", changed "scope" "budget.prepare",
      changed "scope" "prices.read prices.read", changed "scope" "prices.read budget.prepare org.read",
      changed "client_id" "other", changed "client_id" "second", changed "redirect_uri" "https://client.invalid/cb/",
      changed "redirect_uri" "https://second.invalid/cb", changed "response_type" "token",
      changed "code_challenge_method" "plain", changed "resource" "https://chat.invalid", changed "state" (key 's' 512),
      changed "state" (key 's' 513), changed "state" "a b", changed "state" "~!", changed "code_challenge" (key 'A' 42),
      changed "code_challenge" (key 'A' 44), changed "code_challenge" (key 'A' 42 ++ "B"),
      changed "code_challenge" (key 'A' 42 ++ "8"),
      changed "code_challenge" (key '_' 42 ++ "g"), changed "code_challenge" (key '+' 42 ++ "A")]
  (params.map fun ps =>
    vector (Json.mkObj [("params", Json.arr (ps.map fun p => toJson [p.1, p.2]).toArray)])
      (match request [("demo", "https://client.invalid/cb"), ("second", "https://second.invalid/cb")]
          "https://chat.invalid/mcp" ps with
        | some (a, b, c) => toJson [a, b, c] | none => toJson ([] : List String))).toArray

def vectors : List Vectors :=
  [ ⟨"community/chat-budget", ["B-BR-CHAT-03"], budgetCases⟩,
    ⟨"community/chat-ledger", ["B-BR-CHAT-01", "B-BR-CHAT-02", "B-BR-CHAT-03", "B-BR-CHAT-04", "B-BR-CHAT-06"],
      ledgerCases⟩,
    ⟨"community/chat-client", ["B-BR-CHAT-10", "B-BR-CHAT-12"], clientCases⟩,
    ⟨"community/chat-request", ["B-BR-CHAT-02", "B-BR-CHAT-11"], requestCases⟩ ]

end Abastevo.CommunityChat
