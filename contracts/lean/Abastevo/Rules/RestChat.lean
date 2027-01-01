import Abastevo.Kernel.Contract

/-! The fuel of a fleet and the reading connection of a chat (`docs/product/chat-connect.md`, B-BR-CHAT-13 and -15). -/

namespace Abastevo.RestChat

open Lean (Json toJson)

/-! ### Monthly fuel for a fleet -/

/-- The mean of a survey is `num / den` thousandths of a real for one litre. `week` says that it is a whole known
week. -/
structure Quote where
  num : Nat
  den : Nat
  count : Nat
  week : Bool
  deriving Repr

def Quote.valid (q : Quote) : Bool :=
  q.week && decide (0 < q.den) && decide (q.den ≤ q.count) && decide (0 < q.num) && decide (q.num / q.den ≤ 1000000)

/-- One representative trip with its return, the trips of the whole fleet in a month, and tenths of km for a litre. -/
structure Plan where
  trip : Nat
  trips : Nat
  economy : Nat
  deriving Repr

def Plan.valid (p : Plan) : Bool :=
  decide (1 ≤ p.trip) && decide (p.trip ≤ 10000) && decide (1 ≤ p.trips) && decide (p.trips ≤ 1000000) &&
    decide (5 ≤ p.economy) && decide (p.economy ≤ 1000)

structure Estimate where
  km : Nat
  /-- The exact volume, `litresNum / litresDen`. -/
  litresNum : Nat
  litresDen : Nat
  /-- The volume that people read, in thousandths of a litre. -/
  shown : Nat
  cents : Nat
  deriving DecidableEq, Repr

/-- `domain.Quote.FleetBudget`. -/
def fleet (q : Quote) (p : Plan) : Option Estimate :=
  if p.valid = true ∧ q.valid = true then
    let km := p.trip * p.trips
    let g := Nat.gcd (km * 10) p.economy
    some {
      km, litresNum := km * 10 / g, litresDen := p.economy / g
      shown := (2 * (km * 10 * 1000) + p.economy) / (2 * p.economy)
      cents := (2 * (q.num * km) + q.den * p.economy) / (2 * (q.den * p.economy)) }
  else none

theorem half_up (x y : Nat) (pos : 0 < y) :
    2 * ((2 * x + y) / (2 * y) * y) ≤ 2 * x + y ∧ 2 * x < 2 * ((2 * x + y) / (2 * y) * y) + y := by
  have a := Nat.div_mul_le_self (2 * x + y) (2 * y)
  have b := Nat.lt_div_mul_add (a := 2 * x + y) (b := 2 * y) (by omega)
  have e : ∀ q, q * (2 * y) = 2 * (q * y) := fun q => by rw [Nat.mul_left_comm]
  rw [e] at a b
  omega

theorem fleet_some {q : Quote} {p : Plan} {e : Estimate} (h : fleet q p = some e) :
    p.valid = true ∧ q.valid = true ∧ e.km = p.trip * p.trips ∧
      e.litresNum = p.trip * p.trips * 10 / Nat.gcd (p.trip * p.trips * 10) p.economy ∧
      e.litresDen = p.economy / Nat.gcd (p.trip * p.trips * 10) p.economy ∧
      e.shown = (2 * (p.trip * p.trips * 10 * 1000) + p.economy) / (2 * p.economy) ∧
      e.cents = (2 * (q.num * (p.trip * p.trips)) + q.den * p.economy) / (2 * (q.den * p.economy)) := by
  unfold fleet at h
  split at h
  · next c => obtain rfl := Option.some.inj h; exact ⟨c.1, c.2, rfl, rfl, rfl, rfl, rfl⟩
  · cases h

/-- There is an estimate exactly for a plan inside the limits and a whole survey. -/
@[rule "B-BR-CHAT-13"]
theorem an_estimate_needs_a_plan_inside_the_limits_and_a_whole_survey (q : Quote) (p : Plan) :
    (fleet q p).isSome = true ↔
      (1 ≤ p.trip ∧ p.trip ≤ 10000) ∧ (1 ≤ p.trips ∧ p.trips ≤ 1000000) ∧ (5 ≤ p.economy ∧ p.economy ≤ 1000) ∧
        q.week = true ∧ 0 < q.den ∧ q.den ≤ q.count ∧ 0 < q.num ∧ q.num / q.den ≤ 1000000 := by
  unfold fleet
  split
  · next c =>
    simp [Plan.valid, Quote.valid] at c
    have w : q.week = true := c.2.1.1.1.1
    simp [w]; omega
  · next c =>
    simp [Plan.valid, Quote.valid] at c
    simp only [Option.isSome_none, Bool.false_eq_true, false_iff]
    intro ⟨a, b, d, w, x, y, z, u⟩
    have := c a.1 a.2 b.1 b.2 d.1 d.2 w x y z
    omega

/-- The distance counts each trip once, and the volume that goes with the estimate is the exact fraction, reduced. -/
@[rule "B-BR-CHAT-13"]
theorem the_volume_is_exact_and_the_distance_counts_each_trip_once (q : Quote) (p : Plan) (e : Estimate)
    (h : fleet q p = some e) :
    e.km = p.trip * p.trips ∧ e.km ≤ 10000000000 ∧ 0 < e.litresDen ∧
      e.litresNum * p.economy = e.km * 10 * e.litresDen ∧ Nat.Coprime e.litresNum e.litresDen := by
  obtain ⟨v, _, km, n, d, _, _⟩ := fleet_some h
  simp [Plan.valid] at v
  have g0 : 0 < Nat.gcd (p.trip * p.trips * 10) p.economy := Nat.gcd_pos_of_pos_right _ (by omega)
  have x := Nat.gcd_dvd_left (p.trip * p.trips * 10) p.economy
  have y := Nat.gcd_dvd_right (p.trip * p.trips * 10) p.economy
  refine ⟨km, ?_, ?_, ?_, ?_⟩
  · rw [km]; exact Nat.mul_le_mul v.1.1.1.1.2 v.1.1.2
  · rw [d]; exact Nat.div_pos (Nat.le_of_dvd (by omega) y) g0
  · rw [n, d, km]
    generalize Nat.gcd (p.trip * p.trips * 10) p.economy = g at *
    obtain ⟨a, ha⟩ := x; obtain ⟨b, hb⟩ := y
    rw [ha, hb, Nat.mul_div_cancel_left _ g0, Nat.mul_div_cancel_left _ g0]
    rw [Nat.mul_left_comm, Nat.mul_assoc]
  · rw [n, d]; exact Nat.coprime_div_gcd_div_gcd g0

/-- Only the amount is rounded, once: with the exact mean `num / den` and the exact volume of the estimate it is the
nearest cent, and half a cent goes up. Written without fractions; one cent is ten thousandths of a real. -/
@[rule "B-BR-CHAT-13"]
theorem the_amount_is_the_exact_product_rounded_once_half_up (q : Quote) (p : Plan) (e : Estimate)
    (h : fleet q p = some e) :
    2 * (e.cents * (10 * (q.den * e.litresDen))) ≤ 2 * (q.num * e.litresNum) + 10 * (q.den * e.litresDen) ∧
      2 * (q.num * e.litresNum) < 2 * (e.cents * (10 * (q.den * e.litresDen))) + 10 * (q.den * e.litresDen) := by
  have ⟨_, _, pos, exact_, _⟩ := the_volume_is_exact_and_the_distance_counts_each_trip_once q p e h
  obtain ⟨v, w, km, _, _, _, c⟩ := fleet_some h
  simp [Plan.valid] at v; simp [Quote.valid] at w
  have y0 : 0 < q.den * p.economy := Nat.mul_pos (by omega) (by omega)
  have ⟨a, b⟩ := half_up (q.num * (p.trip * p.trips)) (q.den * p.economy) y0
  rw [← c, ← km] at a b
  -- Both sides times `litresDen`, then the exact fraction of the volume.
  have k : ∀ {m n : Nat}, m ≤ n → m * (10 * e.litresDen) ≤ n * (10 * e.litresDen) := fun u => Nat.mul_le_mul_right _ u
  have k' : ∀ {m n : Nat}, m < n → m * (10 * e.litresDen) < n * (10 * e.litresDen) := fun u =>
    Nat.mul_lt_mul_of_pos_right u (by omega)
  have a' := k a; have b' := k' b
  have s1 : 2 * (e.cents * (q.den * p.economy)) * (10 * e.litresDen) =
      2 * (e.cents * (10 * (q.den * e.litresDen))) * p.economy := by ac_rfl
  have s2 : (2 * (q.num * e.km) + q.den * p.economy) * (10 * e.litresDen) =
      (2 * (q.num * e.litresNum) + 10 * (q.den * e.litresDen)) * p.economy := by
    have t : 2 * (q.num * e.km) * (10 * e.litresDen) = 2 * (q.num * e.litresNum) * p.economy := by
      have : 2 * (q.num * e.litresNum) * p.economy = 2 * q.num * (e.litresNum * p.economy) := by ac_rfl
      rw [this, exact_]; ac_rfl
    rw [Nat.add_mul, Nat.add_mul, t]; congr 1; ac_rfl
  have s3 : 2 * (q.num * e.km) * (10 * e.litresDen) = 2 * (q.num * e.litresNum) * p.economy := by
    have : 2 * (q.num * e.litresNum) * p.economy = 2 * q.num * (e.litresNum * p.economy) := by ac_rfl
    rw [this, exact_]; ac_rfl
  have s4 : (2 * (e.cents * (q.den * p.economy)) + q.den * p.economy) * (10 * e.litresDen) =
      (2 * (e.cents * (10 * (q.den * e.litresDen))) + 10 * (q.den * e.litresDen)) * p.economy := by
    rw [Nat.add_mul, Nat.add_mul, s1]; congr 1; ac_rfl
  rw [s1, s2] at a'; rw [s3, s4] at b'
  exact ⟨Nat.le_of_mul_le_mul_right a' (by omega), Nat.lt_of_mul_lt_mul_right b'⟩

/-- The volume that people read is the nearest thousandth of a litre, and the cents fit in the exact whole numbers
of JavaScript. -/
@[rule "B-BR-CHAT-13"]
theorem the_volume_shown_is_near_and_the_cents_fit (q : Quote) (p : Plan) (e : Estimate) (h : fleet q p = some e) :
    2 * (e.shown * p.economy) ≤ 2 * (e.km * 10 * 1000) + p.economy ∧
      2 * (e.km * 10 * 1000) < 2 * (e.shown * p.economy) + p.economy ∧ e.cents < 2 ^ 53 := by
  have ⟨_, most, _⟩ := the_volume_is_exact_and_the_distance_counts_each_trip_once q p e h
  obtain ⟨v, w, km, _, _, s, c⟩ := fleet_some h
  simp [Plan.valid] at v; simp [Quote.valid] at w
  have ⟨a, b⟩ := half_up (p.trip * p.trips * 10 * 1000) p.economy (by omega)
  rw [← s, ← km] at a b
  refine ⟨a, b, ?_⟩
  rw [← km] at c
  have den : 0 < q.den := by omega
  have num : q.num < 1000001 * q.den := (Nat.div_lt_iff_lt_mul den).mp (by omega)
  rw [c]
  apply (Nat.div_lt_iff_lt_mul (Nat.mul_pos (by omega) (Nat.mul_pos den (by omega)))).mpr
  have x : q.num * e.km ≤ 1000001 * q.den * 10000000000 := Nat.mul_le_mul (Nat.le_of_lt num) most
  have y : q.den * 5 ≤ q.den * p.economy := Nat.mul_le_mul_left _ (by omega)
  omega

/-- The volume in the file of a Brazilian spreadsheet: no decimals when it is whole, and otherwise a comma. -/
def sheet (shown : Nat) : String :=
  if shown % 1000 = 0 then toString (shown / 1000)
  else
    let r := toString (shown % 1000)
    s!"{shown / 1000},{String.join (List.replicate (3 - r.length) "0")}{r}"

/-! ### A connection that only reads -/

inductive Call
  | tools
  | price
  /-- A budget in litres or for a fleet; `scenario` is what it is about. -/
  | litres (scenario : Nat)
  | fleet (scenario : Nat)
  /-- The state of the last receipt that this connection got. -/
  | status
  /-- The account holder decides in the panel of Abastevo. -/
  | owner (yes : Bool)
  deriving DecidableEq, Repr

inductive Reply
  | tools (names : List String)
  | price
  | pending
  | scope
  | refused
  | state (code : String)
  | none_
  deriving DecidableEq, Repr

/-- One connection: what the consent gave, what waits for the owner, what was asked and the last receipt. -/
structure Book where
  prepare : Bool
  pending : Option (Bool × Nat) := none
  asked : List (Bool × Nat) := []
  last : Option String := none
  deriving Repr

def ask (b : Book) (what : Bool × Nat) : Reply × Book :=
  if b.prepare = false then (.scope, b)
  else if b.pending.isSome ∨ what ∈ b.asked ∨ 10 ≤ b.asked.length then (.refused, b)
  else (.pending, { b with pending := some what, asked := what :: b.asked, last := some "pending_confirmation" })

/-- `server.mcp` for the calls of a chat, and `Service.Resolve` for the owner. -/
def step (b : Book) : Call → Reply × Book
  | .tools => (.tools ("anp_weekly_price" :: if b.prepare then
      ["prepare_fuel_budget", "fuel_budget_status", "prepare_fleet_budget"] else []), b)
  | .price => (.price, b)
  | .litres n => ask b (false, n)
  | .fleet n => ask b (true, n)
  | .status => if b.prepare = false then (.scope, b) else match b.last with
    | none => (.refused, b)
    | some s => (.state s, b)
  | .owner yes => match b.pending with
    | none => (.none_, b)
    | some _ => (.none_, { b with pending := none, last := some (if yes then "confirmed" else "rejected") })

def run : Book → List Call → List Reply × Book
  | b, [] => ([], b)
  | b, c :: t => ((step b c).1 :: (run (step b c).2 t).1, (run (step b c).2 t).2)

theorem step_scope (b : Book) (c : Call) : (step b c).2.prepare = b.prepare := by
  cases c <;> simp only [step, ask] <;> repeat' split
  all_goals rfl

/-- Nothing that the chat says or calls gives the permission to prepare: it stays what the consent page gave. -/
@[rule "B-BR-CHAT-15"]
theorem no_answer_of_the_chat_grants_the_permission (b : Book) (calls : List Call) :
    (run b calls).2.prepare = b.prepare := by
  induction calls generalizing b with
  | nil => rfl
  | cons c t ih => simp only [run]; rw [ih, step_scope]

theorem step_reading (b : Book) (c : Call) (r : b.prepare = false) (p : b.pending = none) : (step b c).2 = b := by
  cases c <;> simp [step, ask, r, p]

/-- Without the permission only the weekly price is listed, a budget of either kind is refused for the missing
permission, and nothing ever waits for the owner. -/
@[rule "B-BR-CHAT-15"]
theorem a_reading_connection_lists_one_tool_and_leaves_nothing_to_review (b : Book) (calls : List Call)
    (r : b.prepare = false) (p : b.pending = none) :
    (run b calls).2.pending = none ∧ (step b .tools).1 = .tools ["anp_weekly_price"] ∧
      (∀ n, (step b (.litres n)).1 = .scope ∧ (step b (.fleet n)).1 = .scope) ∧ .pending ∉ (run b calls).1 := by
  refine ⟨?_, by simp [step, r], fun n => by simp [step, ask, r], ?_⟩
  · induction calls with
    | nil => exact p
    | cons c t ih => simp only [run, step_reading b c r p]; exact ih
  · induction calls with
    | nil => simp [run]
    | cons c t ih =>
      simp only [run, step_reading b c r p, List.mem_cons, not_or]
      refine ⟨?_, ih⟩
      cases c <;> simp [step, ask, r, p]

theorem step_pending (b : Book) (c : Call) (what : Bool × Nat) (h : (step b c).2.pending = some what) :
    b.pending = some what ∨ (step b c).1 = .pending := by
  cases c <;> simp only [step, ask] at h ⊢ <;> repeat' split at h
  all_goals first
    | exact .inl h
    | (split <;> simp_all)
    | simp_all

/-- What waits for the owner comes from a call of this connection that the server answered with
`pending_confirmation`. -/
@[rule "B-BR-CHAT-15"]
theorem a_review_comes_from_a_successful_preparation (b : Book) (calls : List Call) (what : Bool × Nat)
    (fresh : b.pending = none) (h : (run b calls).2.pending = some what) : .pending ∈ (run b calls).1 := by
  suffices s : ∀ (calls : List Call) (b : Book), (run b calls).2.pending = some what →
      b.pending = some what ∨ .pending ∈ (run b calls).1 by
    rcases s calls b h with x | x
    · rw [fresh] at x; cases x
    · exact x
  intro calls
  induction calls with
  | nil => intro b h; exact .inl h
  | cons c t ih =>
    intro b h
    simp only [run] at h ⊢
    rcases ih _ h with x | x
    · rcases step_pending b c what x with y | y
      · exact .inl y
      · exact .inr (by rw [y]; exact .head _)
    · exact .inr (.tail _ x)

/-! ### Cases -/

def quotes : List Quote := [⟨10001, 2, 2, true⟩, ⟨6390, 1, 5, true⟩, ⟨1, 1, 1, true⟩, ⟨19999, 3, 7, true⟩]

def plans : List Plan := [⟨120, 900, 30⟩, ⟨1, 1, 5⟩, ⟨1, 1, 1000⟩, ⟨1, 1, 999⟩, ⟨100, 200, 30⟩, ⟨999, 1, 998⟩, ⟨7, 11,
  13⟩,
  ⟨5, 1, 10⟩, ⟨10000, 1000000, 5⟩, ⟨10000, 1, 1000⟩, ⟨3, 7, 6⟩, ⟨250, 40, 25⟩]

def tries : List (Quote × Plan) :=
  (quotes.flatMap fun q => plans.map fun p => (q, p)) ++
  [(⟨1000000, 1, 1, true⟩, ⟨10000, 1000000, 5⟩), (⟨1000001, 1, 1, true⟩, ⟨1, 1, 5⟩), (⟨2000001, 2, 2, true⟩, ⟨10, 1,
    10⟩),
   (⟨0, 1, 1, true⟩, ⟨10, 1, 10⟩), (⟨5000, 0, 1, true⟩, ⟨10, 1, 10⟩), (⟨5000, 2, 1, true⟩, ⟨10, 1, 10⟩),
   (⟨5000, 1, 1, false⟩, ⟨10, 1, 10⟩), (⟨5, 1, 1, true⟩, ⟨1, 1, 10⟩), (⟨5, 1, 1, true⟩, ⟨10, 1, 10⟩), (⟨4, 1, 1,
     true⟩, ⟨1, 1, 10⟩)] ++
  ([(0, 1, 10), (10001, 1, 10), (10000, 1, 10), (1, 0, 10), (1, 1000001, 10), (1, 1000000, 10), (1, 1, 4), (1, 1,
    1001), (1, 1, 0)].map
    fun (a, b, c) => (⟨6000, 1, 5, true⟩, ⟨a, b, c⟩))

def fleets : Vectors where
  name := "rest/fleet-budget"
  rules := ["B-BR-CHAT-13"]
  cases := (tries.map fun (q, p) =>
    vector (Json.mkObj [("num", toJson q.num), ("den", toJson q.den), ("count", toJson q.count), ("week",
      toJson q.week),
        ("trip", toJson p.trip), ("trips", toJson p.trips), ("economy", toJson p.economy)])
      (match fleet q p with
        | none => Json.null
        | some e => Json.mkObj [("km", toJson e.km), ("litresNum", toJson e.litresNum), ("litresDen",
          toJson e.litresDen),
            ("sheet", toJson (sheet e.shown)), ("cents", toJson e.cents)])).toArray

def Call.wire : Call → List Json
  | tools => ["tools", toJson (0 : Nat)] | price => ["price", toJson (0 : Nat)] | litres n => ["litres", toJson n]
  | fleet n => ["fleet", toJson n] | status => ["status", toJson (0 : Nat)]
  | owner y => [if y then "approve" else "reject", toJson (0 : Nat)]

def Reply.wire : Reply → String
  | tools names => ",".intercalate names | price => "price" | pending => "pending_confirmation"
  | scope => "insufficient_scope" | refused => "refused" | state s => s | none_ => ""

def alphabet : List Call := [.tools, .price, .litres 1, .fleet 1, .fleet 2, .status, .owner true, .owner false]

def scripts : List (List Call) :=
  (alphabet.flatMap fun a => alphabet.map fun b => [a, b]) ++
  [.litres 1, .fleet 1].flatMap (fun a => [Call.owner true, .owner false, .fleet 2].flatMap fun b =>
    [Call.litres 1, .fleet 1, .litres 2, .fleet 2].map fun c => [a, .status, b, .status, c, .status, .price, .tools]) ++
  [(List.range 11).flatMap fun n => [Call.fleet (n + 1), .owner (n % 2 == 0)]]

def readings : Vectors where
  name := "rest/chat-scope"
  rules := ["B-BR-CHAT-15"]
  cases := ([false, true].flatMap fun prepare => scripts.map fun calls =>
    let (replies, b) := run { prepare } calls
    vector (Json.mkObj [("prepare", toJson prepare), ("calls", toJson (calls.map Call.wire))])
      (Json.mkObj [("replies", toJson (replies.map Reply.wire)), ("waiting", toJson b.pending.isSome)])).toArray

def vectors : List Vectors := [fleets, readings]

end Abastevo.RestChat
