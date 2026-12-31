import Abastevo.Kernel.Contract

/-! Abastevo Pauta: the paid term, the survey that may be sold and the referral money (`docs/product/pauta.md`,
`docs/product/pauta-editor.md`, `docs/product/pauta-affiliates.md`). Money is centavos, times are seconds. -/

namespace Abastevo.CoinsPauta

open Lean

/-! ### The commission of an invoice (B-BR-PAF-05) -/

def validRate (bps : Int) : Bool := decide (1 ≤ bps) && decide (bps ≤ 10000)

/-- `domain.Commission`. -/
def commission (gross refunded bps : Int) : Option Int :=
  if gross ≤ 0 ∨ 99999999 < gross ∨ refunded < 0 ∨ gross < refunded ∨ validRate bps = false then none
  else some ((gross - refunded) * bps / 10000)

/-- The partner gets the exact share of the money that stayed, cut to a whole centavo. -/
@[rule "B-BR-PAF-05"]
theorem the_commission_is_the_share_rounded_down (gross refunded bps c : Int)
    (h : commission gross refunded bps = some c) :
    0 ≤ c ∧ c ≤ gross - refunded ∧ 10000 * c ≤ (gross - refunded) * bps ∧
    (gross - refunded) * bps < 10000 * (c + 1) := by
  unfold commission at h
  split at h
  · contradiction
  · rename_i n
    simp only [not_or, validRate, Bool.not_eq_false, Bool.and_eq_true, decide_eq_true_eq] at n
    injection h with h
    have low : 0 ≤ (gross - refunded) * bps := Int.mul_nonneg (by omega) (by omega)
    have high : (gross - refunded) * bps ≤ (gross - refunded) * 10000 :=
      Int.mul_le_mul_of_nonneg_left (by omega) (by omega)
    omega

/-- A larger refund never leaves a larger commission, and a full refund leaves none. -/
@[rule "B-BR-PAF-05"]
theorem a_refund_never_raises_the_commission (gross less more bps a b : Int) (l : less ≤ more)
    (ha : commission gross less bps = some a) (hb : commission gross more bps = some b) :
    b ≤ a ∧ (more = gross → b = 0) := by
  have x := the_commission_is_the_share_rounded_down _ _ _ _ ha
  have y := the_commission_is_the_share_rounded_down _ _ _ _ hb
  have r : 0 ≤ bps := by
    unfold commission at ha
    split at ha
    · contradiction
    · rename_i n
      simp only [not_or, validRate, Bool.not_eq_false, Bool.and_eq_true, decide_eq_true_eq] at n
      omega
  have : (gross - more) * bps ≤ (gross - less) * bps := Int.mul_le_mul_of_nonneg_right (by omega) r
  constructor
  · omega
  · intro e; subst e; omega

/-- The entry of one invoice: what was given back so far and the commission that is left. -/
structure Entry where
  refunded : Int
  left : Option Int

/-- A notice names the whole refund so far; one that is not larger than the last is a repetition or came late. -/
def notice (gross bps : Int) (e : Entry) (refunded : Int) : Entry :=
  if refunded ≤ e.refunded then e else ⟨refunded, commission gross refunded bps⟩

/-- Repeated and late notices change nothing: the commission is the one of the largest refund, in any order. -/
@[rule "B-BR-PAF-05"]
theorem repeated_and_late_refunds_have_no_effect (gross bps : Int) (notices : List Int) :
    let last := notices.foldl (notice gross bps) ⟨0, commission gross 0 bps⟩
    last.refunded = notices.foldl max 0 ∧ last.left = commission gross (notices.foldl max 0) bps := by
  have general : ∀ (l : List Int) (r : Int), l.foldl (notice gross bps) ⟨r, commission gross r bps⟩ =
      ⟨l.foldl max r, commission gross (l.foldl max r) bps⟩ := by
    intro l
    induction l with
    | nil => intro r; rfl
    | cons n rest ih =>
      intro r
      by_cases h : n ≤ r
      · have : max r n = r := by omega
        simp only [List.foldl_cons, notice, h, ite_true, this]; exact ih r
      · have : max r n = n := by omega
        simp only [List.foldl_cons, notice, h, ite_false, this]; exact ih n
  intro last
  have : last = _ := general notices 0
  rw [this]; exact ⟨rfl, rfl⟩

/-! ### The code of a partner (B-BR-PAF-02) -/

def isDigit (c : Char) : Bool := decide (48 ≤ c.toNat) && decide (c.toNat ≤ 57)
def isUpper (c : Char) : Bool := decide (65 ≤ c.toNat) && decide (c.toNat ≤ 90)
def isLower (c : Char) : Bool := decide (97 ≤ c.toNat) && decide (c.toNat ≤ 122)
def alnum (c : Char) : Bool := isDigit c || isUpper c || isLower c
def up (c : Char) : Char := if isLower c then Char.ofNat (c.toNat - 32) else c
def blank (c : Char) : Bool := c = ' ' || c = '\t' || c = '\n' || c = '\r'

def trim (s : List Char) : List Char := ((s.dropWhile blank).reverse.dropWhile blank).reverse

def shaped (s : List Char) : Bool :=
  decide (4 ≤ s.length) && decide (s.length ≤ 24) && s.all (fun c => alnum c || c = '-') &&
    (s.head?.any alnum) && (s.getLast?.any alnum)

/-- `domain.Code`. -/
def code (raw : List Char) : Option (List Char) := if shaped (trim raw) then some ((trim raw).map up) else none

theorem ascii : ∀ n, n < 128 → (Char.ofNat n).toNat = n := by decide

theorem up_facts (c : Char) (h : alnum c = true) :
    (isDigit (up c) || isUpper (up c)) = true := by
  unfold up
  by_cases l : isLower c = true
  · simp only [l, ite_true]
    simp only [isLower, Bool.and_eq_true, decide_eq_true_eq] at l
    have v : (Char.ofNat (c.toNat - 32)).toNat = c.toNat - 32 := ascii _ (by omega)
    simp only [isDigit, isUpper, v, Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq]; omega
  · simp only [l, Bool.false_eq_true, ite_false]
    simpa [alnum, l] using h

theorem up_dash : up '-' = '-' := by decide

/-- A partner code has 4 to 24 capital letters, digits or hyphens, and no hyphen at its ends. -/
@[rule "B-BR-PAF-02"]
theorem a_code_has_one_form (raw c : List Char) (h : code raw = some c) :
    4 ≤ c.length ∧ c.length ≤ 24 ∧ (∀ x ∈ c, isDigit x = true ∨ isUpper x = true ∨ x = '-') ∧
    c.head? ≠ some '-' ∧ c.getLast? ≠ some '-' := by
  unfold code at h
  split at h
  · rename_i s
    injection h with h; subst h
    simp only [shaped, Bool.and_eq_true, decide_eq_true_eq, List.all_eq_true, Bool.or_eq_true] at s
    obtain ⟨⟨⟨⟨a, b⟩, all⟩, first⟩, last⟩ := s
    have no : ∀ x, alnum x = true → up x ≠ '-' := by
      intro x k e
      have := up_facts x k
      rw [e] at this; revert this; decide
    refine ⟨by simpa using a, by simpa using b, ?_, ?_, ?_⟩
    · intro x hx
      obtain ⟨y, hy, e⟩ := List.mem_map.mp hx
      subst e
      rcases all y hy with k | k
      · have := up_facts y k
        simp only [Bool.or_eq_true] at this
        rcases this with t | t
        · exact Or.inl t
        · exact Or.inr (Or.inl t)
      · subst k; rw [up_dash]; exact Or.inr (Or.inr rfl)
    · intro e
      rw [List.head?_map] at e
      cases k : (trim raw).head? with
      | none => simp [k] at e
      | some y => rw [k] at e first; simp at e first; exact no y first e
    · intro e
      rw [List.getLast?_map] at e
      cases k : (trim raw).getLast? with
      | none => simp [k] at e
      | some y => rw [k] at e last; simp at e last; exact no y last e
  · contradiction

/-! ### The referral of a checkout (B-BR-PAF-01, -03, -04) -/

/-- A cookie that a browser sends. -/
structure Cookie where
  code : List Char
  issued : Int
  /-- The signature is the one of the current secret over this code and moment. -/
  genuine : Bool

structure Program where
  enabled : Bool
  /-- The secret has 32 bytes at least. -/
  secret : Bool

inductive Referral | refused | nobody | code (c : List Char) | cookie (c : List Char)
  deriving DecidableEq

def thirtyDays : Int := 30 * 86400

/-- `Store.referral`: the typed code first, then the cookie. -/
def referral (p : Program) (typed : List Char) (held : Option Cookie) (now : Int) : Referral :=
  if typed ≠ [] then
    if p.enabled = false then .refused
    else match code typed with | none => .refused | some c => .code c
  else match held with
    | none => .nobody
    | some k =>
      if p.enabled = false ∨ p.secret = false ∨ k.genuine = false ∨ now < k.issued ∨ k.issued ≤ now - thirtyDays then
        .nobody
      else match code k.code with | none => .nobody | some c => .cookie c

/-- `Store.IssueCookie` gives a cookie. -/
def issues (p : Program) (raw : List Char) : Bool := p.enabled && p.secret && (code raw).isSome

/-- With the program off nobody is credited and no cookie is made. -/
@[rule "B-BR-PAF-01" "B-BR-PAUTA-04"]
theorem off_means_no_referral (p : Program) (typed raw : List Char) (held : Option Cookie) (now : Int)
    (off : p.enabled = false) (c : List Char) : issues p raw = false ∧ referral p typed held now ≠ .code c ∧
    referral p typed held now ≠ .cookie c := by
  refine ⟨by simp [issues, off], ?_, ?_⟩ <;>
    (unfold referral; simp only [off]; repeat' split) <;> simp_all

/-- A typed code always decides: the cookie never takes its place, not even when the code is wrong. -/
@[rule "B-BR-PAF-04"]
theorem a_typed_code_wins (p : Program) (typed : List Char) (held : Option Cookie) (now : Int) (t : typed ≠ []) :
    referral p typed held now = referral p typed none now ∧ ∀ c, referral p typed held now ≠ .cookie c := by
  constructor
  · simp [referral, t]
  · intro c; unfold referral; simp only [t, ne_eq, not_false_eq_true, ite_true]; repeat' split
    all_goals simp

/-- A bad cookie never stops a purchase. -/
@[rule "B-BR-PAF-04"]
theorem a_cookie_never_refuses_a_checkout (p : Program) (held : Option Cookie) (now : Int) :
    referral p [] held now ≠ .refused := by
  unfold referral; simp only [ne_eq, not_true_eq_false, ite_false]; repeat' split
  all_goals simp

/-- A cookie counts only with the signature of the current secret and for 30 days. -/
@[rule "B-BR-PAF-03" "B-BR-PAF-04"]
theorem a_cookie_counts_for_thirty_days (p : Program) (held : Option Cookie) (now : Int) (c : List Char)
    (h : referral p [] held now = .cookie c) : p.enabled = true ∧ p.secret = true ∧ ∃ k, held = some k ∧
      k.genuine = true ∧ k.issued ≤ now ∧ now < k.issued + 30 * 86400 ∧ code k.code = some c := by
  unfold referral at h
  simp only [ne_eq, not_true_eq_false, ite_false] at h
  cases held with
  | none => simp at h
  | some k =>
    simp only at h
    split at h
    · contradiction
    · rename_i n
      simp only [not_or, Bool.not_eq_false, thirtyDays] at n
      split at h
      · contradiction
      · rename_i c' e
        injection h with h; subst h
        exact ⟨n.1, n.2.1, k, rfl, n.2.2.1, by omega, by omega, e⟩

/-! ### The paid term (B-BR-PAUTA-03, B-BR-PAUTA-WEB-04) -/

inductive Contract | pending | processing | active | pastDue | cancelled | reversed | other
  deriving DecidableEq, Repr

def Contract.code : Contract → String
  | pending => "pending" | processing => "processing" | active => "active" | pastDue => "past_due"
  | cancelled => "cancelled" | reversed => "reversed" | other => "unexpected"

def price : Int := 4990

structure Term where
  state : Contract
  /-- The subscription of the provider is bound to the account. -/
  bound : Bool
  cancelling : Bool
  start : Option Int
  stop : Int
  refunded : Int
  deriving Repr

def inTerm (t : Term) (now : Int) : Bool :=
  t.bound && (match t.start with | none => false | some s => decide (s ≤ now)) && decide (now < t.stop)

/-- `domain.Access`: the access and the state that is shown. -/
def access (t : Term) (now : Int) : Bool × Contract :=
  if t.state = .active ∨ t.state = .pastDue ∨ t.state = .cancelled then
    if inTerm t now = false then (false, if t.state = .active then .processing else t.state)
    else if price ≤ t.refunded then (false, if t.state = .cancelled then .cancelled else .reversed)
    else (decide (0 ≤ t.refunded), t.state)
  else (false, t.state)

/-- Only a paid term of a bound subscription gives access: never a state alone, and nothing after its end or after
the money was given back. -/
@[rule "B-BR-PAUTA-03" "B-BR-PAUTA-WEB-04"]
theorem only_a_paid_term_gives_access (t : Term) (now : Int) (h : (access t now).1 = true) :
    t.bound = true ∧ (∃ s, t.start = some s ∧ s ≤ now) ∧ now < t.stop ∧ t.refunded < 4990 ∧
    (t.state = .active ∨ t.state = .pastDue ∨ t.state = .cancelled) := by
  unfold access at h
  split at h
  · rename_i st
    split at h
    · contradiction
    · rename_i i
      split at h
      · contradiction
      · rename_i r
        simp only [inTerm, Bool.not_eq_false, Bool.and_eq_true, decide_eq_true_eq] at i
        refine ⟨i.1.1, ?_, i.2, by simp only [price] at r; omega, st⟩
        cases k : t.start with
        | none => simp [k] at i
        | some s => simp only [k, decide_eq_true_eq] at i; exact ⟨s, rfl, i.1.2⟩
  · contradiction

/-- A renewal that failed or was cancelled takes nothing from the term that was paid. -/
@[rule "B-BR-PAUTA-03" "B-BR-PAUTA-WEB-04"]
theorem the_paid_term_is_kept_to_its_end (t : Term) (now : Int) (i : inTerm t now = true) (r : 0 ≤ t.refunded)
    (p : t.refunded < 4990) (s : t.state = .active ∨ t.state = .pastDue ∨ t.state = .cancelled) :
    (access t now).1 = true := by
  have : ¬ price ≤ t.refunded := by simp only [price]; omega
  simp [access, s, i, this, r]

/-- A screen never says "active" to someone who has no access. -/
@[rule "B-BR-PAUTA-WEB-04"]
theorem active_is_shown_only_with_access (t : Term) (now : Int) (r : 0 ≤ t.refunded)
    (h : (access t now).2 = .active) : (access t now).1 = true := by
  unfold access at h ⊢
  by_cases st : t.state = .active ∨ t.state = .pastDue ∨ t.state = .cancelled
  · rw [ite_eq_left st] at h ⊢
    cases i : inTerm t now with
    | false => simp only [i, ite_true] at h; split at h <;> simp_all
    | true =>
      simp only [i, Bool.true_eq_false, ite_false] at h ⊢
      split at h
      · split at h <;> simp_all
      · rename_i n; rw [ite_eq_right n]; simpa using r
  · rw [ite_eq_right st] at h; simp only at h; simp [h] at st

/-! ### The survey that is offered (B-BR-PAUTA-01) -/

/-- The calendar day in Brasília, three hours behind UTC. -/
def day (now : Int) : Int := (now - 10800) / 86400

structure Survey where
  first : Int
  last : Int
  stations : Nat
  lowest : Int
  highest : Int
  deriving Repr

/-- `City.Valid` for a named city, and `Service.current`. -/
def offered (s : Survey) (now : Int) : Bool :=
  decide (s.first ≤ s.last) && decide (s.last - s.first ≤ 6) && decide (5 ≤ s.stations) && decide (0 < s.lowest) &&
    decide (s.lowest ≤ s.highest) && decide (s.highest ≤ 1000000) && decide (day now ≤ s.last + 14) &&
    decide (s.last - 6 ≤ day now)

/-- What is offered is one week of prices, of five stations at least, that ended two weeks ago at most. -/
@[rule "B-BR-PAUTA-01"]
theorem only_a_current_survey_is_offered (s : Survey) (now : Int) (h : offered s now = true) :
    5 ≤ s.stations ∧ s.last - s.first < 7 ∧ now < (s.last + 15) * 86400 + 10800 ∧ s.lowest ≤ s.highest := by
  simp only [offered, Bool.and_eq_true, decide_eq_true_eq] at h
  obtain ⟨⟨⟨⟨⟨⟨⟨-, span⟩, five⟩, -⟩, order⟩, -⟩, age⟩, -⟩ := h
  unfold day at age
  exact ⟨five, by omega, by omega, order⟩

/-- A list that was read before is checked again: a survey that became too old never comes back. -/
@[rule "B-BR-PAUTA-01"]
theorem an_old_survey_never_returns (s : Survey) (now later : Int) (t : now ≤ later) (old : s.last + 14 < day now) :
    offered s later = false := by
  have : ¬ day later ≤ s.last + 14 := by unfold day at *; omega
  simp [offered, this]

/-! ### Cases for the code -/

def commissionCases : Array Json :=
  ([(4990, 0, 1000), (4990, 1901, 1000), (4990, 4990, 1000), (4990, 4991, 1000), (4990, 4989, 10000), (4990, -1, 1000),
      (1, 0, 1), (1, 0, 9999), (1, 0, 10000), (0, 0, 1000), (-5, 0, 1000), (99999999, 0, 10000), (99999999, 1, 9999),
      (100000000, 0, 1000), (4990, 0, 0), (4990, 0, 1), (4990, 0, 10000), (4990, 0, 10001), (4990, 0, -1), (9999, 0, 1),
      (10000, 0, 1), (10001, 1, 1), (10001, 2, 1), (333, 100, 3333)].map fun (c : Int × Int × Int) =>
    vector (toJson [c.1, c.2.1, c.2.2]) (toJson (commission c.1 c.2.1 c.2.2))).toArray

def codeCases : Array Json :=
  ((["AAA", "AAAA", "abcd", "aBc9", "  boas-90 \n", "-ABC", "ABC-", "A--B", "AB C", "ab_c", "ab.c", "a-b", "9999",
      "----", "", "    ", "ABCDEFGHIJKLMNOPQRSTUVWX", "ABCDEFGHIJKLMNOPQRSTUVWXY", "abcdefghij-0123456789-zz",
      "caf\u00e9", "@abc", "abc[", "abc`", "{abc", "/123", "123:", "\t\tz0-9\r"] : List String).map fun (s : String) =>
    vector s (match code s.toList with | none => Json.null | some c => String.ofList c)).toArray

def referralCases : Array Json :=
  let now : Int := 1800000000
  let bools := [false, true]
  let cookies : List (Option Cookie) := none :: ((bools.map fun g => some ⟨"TEST-7".toList, now - 60, g⟩) ++
    ([now + 1, now, now - thirtyDays + 1, now - thirtyDays, now - thirtyDays - 1].map fun i =>
      some ⟨"TEST-7".toList, i, true⟩) ++ [some ⟨"no".toList, now - 60, true⟩])
  ((["", "boas-90", "!"] : List String).flatMap fun (typed : String) => cookies.flatMap fun k =>
    bools.flatMap fun (e : Bool) => bools.map fun (s : Bool) =>
    vector (Json.mkObj [("typed", typed), ("enabled", e), ("secret", s), ("now", toJson now), ("cookie", match k with
        | none => Json.null
        | some k => Json.mkObj [("code", String.ofList k.code), ("issued", toJson k.issued), ("genuine", k.genuine)])])
      (match referral ⟨e, s⟩ typed.toList k now with
        | .refused => toJson ["refused", ""] | .nobody => toJson ["", ""]
        | .code c => toJson ["code", String.ofList c] | .cookie c => toJson ["cookie", String.ofList c])).toArray

def issueCases : Array Json :=
  ((["boas-90", "abc"] : List String).flatMap fun (raw : String) => [false, true].flatMap fun (e : Bool) =>
    [false, true].map fun (s : Bool) => vector (Json.mkObj [("code", raw), ("enabled", e), ("secret", s)])
      (issues ⟨e, s⟩ raw.toList)).toArray

def accessCases : Array Json :=
  let states : List Contract := [.pending, .processing, .active, .pastDue, .cancelled, .reversed, .other]
  (states.flatMap fun s => [(none, 0), (some 100, 0), (some 100, 1), (some 100, 4989), (some 100, 4990),
      (some 100, 5000), (some 100, -1)].flatMap fun (p : Option Int × Int) => [99, 100, 199, 200].map fun (now : Int) =>
    let t : Term := ⟨s, true, false, p.1, 200, p.2⟩
    (t, now)) |>.append (states.flatMap fun s => [false, true].flatMap fun b => [false, true].map fun c =>
      ((⟨s, b, c, some 100, 200, 0⟩ : Term), (150 : Int))) |>.map (fun x =>
    let (t, now) := x
    vector (Json.mkObj [("state", t.state.code), ("bound", t.bound), ("cancelling", t.cancelling),
        ("start", toJson t.start), ("stop", toJson t.stop), ("refunded", toJson t.refunded), ("now", toJson now)])
      (Json.mkObj [("active", (access t now).1), ("state", (access t now).2.code)])) |>.toArray

def surveyCases : Array Json :=
  let base : Survey := ⟨20800, 20806, 5, 5990, 6490⟩
  let mid : Int := 20810 * 86400 + 10800
  let shapes := [base, { base with first := 20799 }, { base with first := 20806 }, { base with first := 20807 },
    { base with stations := 4 }, { base with stations := 0 }, { base with lowest := 0 }, { base with lowest := 6490 },
    { base with lowest := 6491 }, { base with highest := 1000000 }, { base with highest := 1000001 }]
  let times : List Int := [20799 * 86400 + 97199, 20800 * 86400 + 10800, 20806 * 86400, 20820 * 86400 + 97199,
    20821 * 86400 + 10799, 20821 * 86400 + 10800, 20900 * 86400]
  ((shapes.map fun s => (s, mid)) ++ (times.map fun t => (base, t))).map (fun x =>
    let (s, now) := x
    vector (Json.mkObj [("first", toJson s.first), ("last", toJson s.last), ("stations", toJson s.stations),
      ("lowest", toJson s.lowest), ("highest", toJson s.highest), ("now", toJson now)]) (offered s now)) |>.toArray

def vectors : List Vectors :=
  [ ⟨"coins/pauta-commission", ["B-BR-PAF-05"], commissionCases⟩,
    ⟨"coins/pauta-partner-code", ["B-BR-PAF-02"], codeCases⟩,
    ⟨"coins/pauta-referral", ["B-BR-PAF-01", "B-BR-PAF-03", "B-BR-PAF-04", "B-BR-PAUTA-04"], referralCases⟩,
    ⟨"coins/pauta-referral-cookie", ["B-BR-PAF-01", "B-BR-PAF-03", "B-BR-PAUTA-04"], issueCases⟩,
    ⟨"coins/pauta-access", ["B-BR-PAUTA-03", "B-BR-PAUTA-WEB-04"], accessCases⟩,
    ⟨"coins/pauta-survey", ["B-BR-PAUTA-01"], surveyCases⟩ ]

end Abastevo.CoinsPauta
