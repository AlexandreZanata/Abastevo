import Abastevo.Rules.CoinsPremium

/-! What makes a store purchase count: the server asks the store and compares the answer with the account that
asks (`docs/product/payments/store-billing.md`, B-BR-STORE-03, -04, -06, -16). Times are seconds. -/

namespace Abastevo.CoinsPurchase

open Lean CoinsPremium

inductive Refusal | denied | notFound | unavailable
  deriving DecidableEq, Repr

def Refusal.code : Refusal → String
  | denied => "denied" | notFound => "not-found" | unavailable => "unavailable"

/-- The request that the service sends to a store client for one signed-in account. -/
structure Ask where
  /-- The binding that the server derived from the account. -/
  account : String
  package : String
  live : Bool
  token : String
  /-- The account is on the App Store review list. -/
  sandbox : Bool
  deriving Repr

/-- The purchase that the service may commit. -/
structure Purchase where
  state : State
  stop : Option Int
  product : String
  plan : String
  acknowledged : Bool
  /-- The older purchase that this one replaces. -/
  linked : String
  deriving Repr

/-! ### Google Play -/

inductive Expiry | missing | date (at_ : Int) | malformed
  deriving DecidableEq, Repr

inductive Ack | pending | done | other
  deriving DecidableEq, Repr

/-- What Google Play answers about one token, as far as the server reads it. -/
structure PlayAnswer where
  account : String
  test : Bool
  items : Nat
  product : String
  plan : String
  state : String
  expiry : Expiry
  ack : Ack
  linked : String
  deriving Repr

structure Play where
  package : String
  live : Bool
  plans : List (String × String)

/-- The frozen words of Google Play. A word that nobody knows yet is not a paid state. -/
def playState (word : String) : State :=
  if word = "SUBSCRIPTION_STATE_PENDING" then .pending
  else if word = "SUBSCRIPTION_STATE_ACTIVE" then .active
  else if word = "SUBSCRIPTION_STATE_CANCELED" then .canceled
  else if word = "SUBSCRIPTION_STATE_IN_GRACE_PERIOD" then .grace
  else if word = "SUBSCRIPTION_STATE_ON_HOLD" then .hold
  else if word = "SUBSCRIPTION_STATE_PAUSED" then .paused
  else if word = "SUBSCRIPTION_STATE_EXPIRED" ∨ word = "SUBSCRIPTION_STATE_PENDING_PURCHASE_CANCELED" then .expired
  else .unknown

/-- What an HTTP status of a store says before the body is read. -/
def refused (http : Nat) : Option Refusal :=
  if http = 404 then some .notFound
  else if http = 400 then some .denied
  else if http < 200 ∨ 300 ≤ http then some .unavailable
  else none

def Expiry.stop : Expiry → Option Int
  | .date t => some t
  | _ => none

/-- `play.Client.Verify`. The tokens of this model are well formed unless they are empty. -/
def playVerify (c : Play) (r : Ask) (http : Nat) (a : PlayAnswer) : Except Refusal Purchase :=
  if r.live ≠ c.live ∨ r.package ≠ c.package ∨ r.account = "" ∨ r.token = "" then .error .denied
  else match refused http with
  | some e => .error e
  | none =>
    if a.account ≠ r.account ∨ a.test = c.live ∨ a.items ≠ 1 ∨ (a.product, a.plan) ∉ c.plans then .error .denied
    else if a.expiry = .malformed ∨ a.ack = .other ∨ (a.linked ≠ "" ∧ a.linked = r.token) then .error .denied
    else .ok ⟨playState a.state, a.expiry.stop, a.product, a.plan, decide (a.ack = .done), a.linked⟩

theorem other_bool (a b : Bool) (h : a ≠ b) : a = !b := by
  revert h; cases a <;> cases b <;> decide

theorem same_bool (a b : Bool) (h : (!a) = !b) : a = b := by
  revert h; cases a <;> cases b <;> decide

theorem play_accepts (c : Play) (r : Ask) (http : Nat) (a : PlayAnswer) (p : Purchase)
    (h : playVerify c r http a = .ok p) :
    (r.live = c.live ∧ r.package = c.package ∧ r.account ≠ "") ∧ refused http = none ∧
    (a.account = r.account ∧ a.test ≠ c.live ∧ a.items = 1 ∧ (a.product, a.plan) ∈ c.plans) ∧
    (a.linked = "" ∨ a.linked ≠ r.token) ∧
    p = ⟨playState a.state, a.expiry.stop, a.product, a.plan, decide (a.ack = .done), a.linked⟩ := by
  unfold playVerify at h
  split at h
  · contradiction
  · rename_i ask
    split at h
    · contradiction
    · rename_i answered
      split at h
      · contradiction
      · rename_i bound
        split at h
        · contradiction
        · rename_i shape
          injection h with h
          simp only [not_or, Decidable.not_not] at ask bound shape
          refine ⟨⟨ask.1, ask.2.1, ask.2.2.1⟩, answered, bound, ?_, h.symm⟩
          by_cases e : a.linked = ""
          · exact .inl e
          · exact .inr fun k => shape.2.2 ⟨e, k⟩

/-- Google Play itself must confirm the purchase, for this app, this environment and one plan of the catalog. -/
@[rule "B-BR-STORE-03"]
theorem play_confirms_app_environment_and_plan (c : Play) (r : Ask) (http : Nat) (a : PlayAnswer) (p : Purchase)
    (h : playVerify c r http a = .ok p) :
    200 ≤ http ∧ http < 300 ∧ r.package = c.package ∧ r.live = c.live ∧ a.test = !c.live ∧
    (p.product, p.plan) ∈ c.plans := by
  obtain ⟨ask, answered, bound, _, rfl⟩ := play_accepts c r http a p h
  have : 200 ≤ http ∧ http < 300 := by
    unfold refused at answered; repeat (split at answered; · contradiction)
    omega
  exact ⟨this.1, this.2, ask.2.1, ask.1, other_bool _ _ bound.2.1, bound.2.2.2⟩

/-- One Google Play purchase never counts for two accounts, whoever sends its token. -/
@[rule "B-BR-STORE-04"]
theorem a_play_purchase_has_one_account (c : Play) (r s : Ask) (m n : Nat) (a : PlayAnswer) (p q : Purchase)
    (h : playVerify c r m a = .ok p) (k : playVerify c s n a = .ok q) : r.account = s.account ∧ r.account ≠ "" := by
  have x := play_accepts c r m a p h
  have y := play_accepts c s n a q k
  exact ⟨x.2.2.1.1.symm.trans y.2.2.1.1, x.1.2.2⟩

/-- A purchase without a binding counts for nobody. -/
@[rule "B-BR-STORE-04"]
theorem an_unbound_play_purchase_is_denied (c : Play) (r : Ask) (http : Nat) (a : PlayAnswer) (p : Purchase)
    (e : a.account = "") : playVerify c r http a ≠ .ok p := fun h =>
  let x := play_accepts c r http a p h
  x.1.2.2 (x.2.2.1.1 ▸ e)

/-- A test purchase never counts in production, and a real one never counts in the test environment. -/
@[rule "B-BR-STORE-03"]
theorem a_play_purchase_has_one_environment (c d : Play) (r s : Ask) (m n : Nat) (a : PlayAnswer) (p q : Purchase)
    (h : playVerify c r m a = .ok p) (k : playVerify d s n a = .ok q) : c.live = d.live := by
  have x := (play_confirms_app_environment_and_plan c r m a p h).2.2.2.2.1
  have y := (play_confirms_app_environment_and_plan d s n a q k).2.2.2.2.1
  exact same_bool _ _ (x.symm.trans y)

/-- Only three words of Google Play are paid. A pending purchase and a word that nobody knows give nothing. -/
@[rule "B-BR-STORE-06"]
theorem only_three_play_words_are_paid (word : String) (h : (playState word).paid = true) :
    word = "SUBSCRIPTION_STATE_ACTIVE" ∨ word = "SUBSCRIPTION_STATE_CANCELED" ∨
    word = "SUBSCRIPTION_STATE_IN_GRACE_PERIOD" := by
  unfold playState at h
  split at h
  · simp [State.paid] at h
  · split at h
    · exact .inl ‹_›
    · split at h
      · exact .inr (.inl ‹_›)
      · split at h
        · exact .inr (.inr ‹_›)
        · repeat (split at h; · simp [State.paid] at h)
          simp [State.paid] at h

/-- The purchase of the asking account is accepted: the checks do not close the door on everybody. -/
@[rule "B-BR-STORE-03" "B-BR-STORE-04"]
theorem an_own_play_purchase_counts (c : Play) (r : Ask) (a : PlayAnswer) (t : Int)
    (ask : r.live = c.live ∧ r.package = c.package ∧ r.account ≠ "" ∧ r.token ≠ "") (b : a.account = r.account)
    (e : a.test = !c.live) (i : a.items = 1) (p : (a.product, a.plan) ∈ c.plans) (x : a.expiry = .date t)
    (k : a.ack ≠ .other) (l : a.linked = "") : ∃ q, playVerify c r 200 a = .ok q ∧ q.stop = some t := by
  have n : a.test ≠ c.live := by rw [e]; cases c.live <;> simp
  exact ⟨_, by simp [playVerify, ask, refused, b, n, i, p, x, k, l]; rfl, by simp [Expiry.stop]⟩

/-! ### App Store -/

/-- The signed renewal of one subscription. -/
structure Renewal where
  signed : Bool
  original : String
  live : Bool
  renews : Bool
  grace : Option Int
  deriving Repr

/-- The signed transaction that Apple returns, with the signature already compared with the pinned root. -/
structure Apple where
  /-- The answer names this subscription. -/
  original : String
  signed : Bool
  /-- The transaction inside the signature. -/
  inner : String
  bundle : String
  live : Bool
  autoRenewable : Bool
  product : String
  expires : Int
  account : String
  revoked : Bool
  status : Int
  renewal : Option Renewal
  deriving Repr

/-- One of the two servers of Apple. -/
structure Server where
  http : Nat
  live : Bool
  bundle : String
  last : Option Apple
  deriving Repr

structure Store where
  bundle : String
  live : Bool
  products : List String
  /-- The review switch of the owner. -/
  review : Bool

/-- `appstore.Client.purchase` on the answer of the server of one environment. -/
def readApple (c : Store) (r : Ask) (live : Bool) (s : Server) : Except Refusal Purchase :=
  if s.live ≠ live ∨ s.bundle ≠ c.bundle then .error .denied
  else match s.last with
  | none => .error .notFound
  | some t =>
    if t.original ≠ r.token then .error .notFound
    else if t.signed = false ∨ t.inner ≠ r.token ∨ t.bundle ≠ c.bundle ∨ t.live ≠ live ∨ t.autoRenewable = false ∨
        t.product ∉ c.products ∨ t.expires ≤ 0 ∨ t.account.toLower ≠ r.account then .error .denied
    else match t.renewal with
    | none =>
      let state := appStoreState t.status false t.revoked
      .ok ⟨state, some (appStoreStop state t.expires none), t.product, t.product, true, ""⟩
    | some n =>
      if n.signed = false ∨ n.original ≠ r.token ∨ n.live ≠ live then .error .denied
      else
        let state := appStoreState t.status n.renews t.revoked
        .ok ⟨state, some (appStoreStop state t.expires n.grace), t.product, t.product, true, ""⟩

/-- May the sandbox answer for this account? -/
def mayUseSandbox (c : Store) (r : Ask) : Bool := !c.live || (c.review && r.sandbox)

/-- `appstore.Client.Verify`: production answers first, and the sandbox only for who may use it. -/
def appleVerify (c : Store) (r : Ask) (production sandbox : Server) : Except Refusal Purchase :=
  if r.live ≠ c.live ∨ r.package ≠ c.bundle ∨ r.account = "" ∨ r.token.isNat = false then .error .denied
  else
    let second := match refused sandbox.http with
      | some e => .error e
      | none => readApple c r false sandbox
    if c.live = false then second
    else match refused production.http with
      | none => readApple c r true production
      | some .notFound => if mayUseSandbox c r then second else .error .notFound
      | some e => .error e

theorem apple_reads (c : Store) (r : Ask) (live : Bool) (s : Server) (p : Purchase)
    (h : readApple c r live s = .ok p) :
    ∃ t, s.last = some t ∧ t.signed = true ∧ t.bundle = c.bundle ∧ t.live = live ∧ t.product ∈ c.products ∧
      t.account.toLower = r.account ∧ p.product = t.product ∧
      p.state = appStoreState t.status ((t.renewal.map Renewal.renews).getD false) t.revoked := by
  unfold readApple at h
  split at h
  · contradiction
  · split at h
    · contradiction
    · rename_i t last
      split at h
      · contradiction
      · split at h
        · contradiction
        · rename_i good
          simp only [not_or, Decidable.not_not, Bool.not_eq_false] at good
          split at h
          · rename_i n
            injection h with h
            exact ⟨t, last, good.1, good.2.2.1, good.2.2.2.1, good.2.2.2.2.2.1, good.2.2.2.2.2.2.2, by simp [← h],
              by simp [← h, n]⟩
          · rename_i m n
            split at h
            · contradiction
            · injection h with h
              exact ⟨t, last, good.1, good.2.2.1, good.2.2.2.1, good.2.2.2.2.2.1, good.2.2.2.2.2.2.2, by simp [← h],
                by simp [← h, n]⟩

theorem apple_accepts (c : Store) (r : Ask) (a b : Server) (p : Purchase) (h : appleVerify c r a b = .ok p) :
    (r.live = c.live ∧ r.package = c.bundle ∧ r.account ≠ "") ∧
    ((c.live = true ∧ readApple c r true a = .ok p) ∨ (mayUseSandbox c r = true ∧ readApple c r false b = .ok p)) := by
  unfold appleVerify at h
  split at h
  · contradiction
  · rename_i ask
    simp only [not_or, Decidable.not_not] at ask
    refine ⟨⟨ask.1, ask.2.1, ask.2.2.1⟩, ?_⟩
    simp only at h
    split at h
    · rename_i test
      split at h
      · contradiction
      · exact .inr ⟨by simp [mayUseSandbox, test], h⟩
    · rename_i live
      split at h
      · exact .inl ⟨by simpa using live, h⟩
      · split at h
        · rename_i may
          split at h
          · contradiction
          · exact .inr ⟨may, h⟩
        · contradiction
      · contradiction

/-- An App Store purchase counts only with Apple's signature, for this app and for a product of the catalog. -/
@[rule "B-BR-STORE-03"]
theorem apple_confirms_signature_app_and_product (c : Store) (r : Ask) (a b : Server) (p : Purchase)
    (h : appleVerify c r a b = .ok p) :
    ∃ t, (a.last = some t ∨ b.last = some t) ∧ t.signed = true ∧ t.bundle = c.bundle ∧ p.product = t.product ∧
      p.product ∈ c.products := by
  rcases (apple_accepts c r a b p h).2 with ⟨_, k⟩ | ⟨_, k⟩ <;>
    obtain ⟨t, last, s, f, _, i, _, e, _⟩ := apple_reads _ _ _ _ _ k
  · exact ⟨t, .inl last, s, f, e, e ▸ i⟩
  · exact ⟨t, .inr last, s, f, e, e ▸ i⟩

/-- One App Store purchase never counts for two accounts, in whatever letter case Apple returns the binding. -/
@[rule "B-BR-STORE-04"]
theorem an_apple_purchase_has_one_account (c : Store) (r s : Ask) (live : Bool) (x : Server) (p q : Purchase)
    (h : readApple c r live x = .ok p) (k : readApple c s live x = .ok q) : r.account = s.account := by
  obtain ⟨t, last, _, _, _, _, b, _⟩ := apple_reads _ _ _ _ _ h
  obtain ⟨u, m, _, _, _, _, d, _⟩ := apple_reads _ _ _ _ _ k
  rw [last] at m; injection m with m; subst m; exact b.symm.trans d

/-- In production a sandbox purchase counts only while the review switch is on and only for a listed account. -/
@[rule "B-BR-STORE-16" "B-BR-STORE-03"]
theorem a_sandbox_purchase_needs_the_switch_and_the_list (c : Store) (r : Ask) (a b : Server) (p : Purchase)
    (live : c.live = true) (closed : c.review = false ∨ r.sandbox = false) (h : appleVerify c r a b = .ok p) :
    ∃ t, a.last = some t ∧ t.live = true := by
  rcases (apple_accepts c r a b p h).2 with ⟨_, k⟩ | ⟨may, _⟩
  · obtain ⟨t, last, _, _, e, _⟩ := apple_reads _ _ _ _ _ k
    exact ⟨t, last, e⟩
  · rcases closed with e | e <;> simp [mayUseSandbox, live, e] at may

/-- Leaving the list changes nothing for a purchase that production knows. -/
@[rule "B-BR-STORE-16"]
theorem real_purchases_do_not_need_the_list (c : Store) (r : Ask) (a b : Server) (live : c.live = true)
    (known : refused a.http = none) (s : Bool) :
    appleVerify c { r with sandbox := s } a b = appleVerify c r a b := by
  simp [appleVerify, live, known, readApple]

/-! ### Cases for the code -/

def purchaseJson : Except Refusal Purchase → Json
  | .error e => Json.mkObj [("refused", e.code)]
  | .ok p => Json.mkObj [("refused", ""), ("state", p.state.code), ("stop", toJson p.stop), ("product", p.product),
      ("plan", p.plan), ("acknowledged", p.acknowledged), ("linked", p.linked)]

def askJson (r : Ask) : Json :=
  Json.mkObj [("account", r.account), ("package", r.package), ("live", r.live), ("token", r.token),
    ("sandbox", r.sandbox)]

def Ack.code : Ack → String
  | .pending => "ACKNOWLEDGEMENT_STATE_PENDING" | .done => "ACKNOWLEDGEMENT_STATE_ACKNOWLEDGED"
  | .other => "ACKNOWLEDGEMENT_STATE_UNSPECIFIED"

def playCase (live : Bool) (r : Ask) (http : Nat) (a : PlayAnswer) : Json :=
  let c : Play := ⟨"app.example", live, [("premium", "monthly"), ("premium", "yearly"), ("other", "weekly")]⟩
  vector (Json.mkObj [("live", live), ("ask", askJson r), ("http", http), ("account", a.account), ("test", a.test),
      ("items", a.items), ("product", a.product), ("plan", a.plan), ("state", a.state), ("ack", a.ack.code),
      ("expiry", match a.expiry with | .missing => Json.null | .date t => toJson t | .malformed => "soon"),
      ("linked", a.linked)])
    (purchaseJson (playVerify c r http a))

def words : List String :=
  ["SUBSCRIPTION_STATE_PENDING", "SUBSCRIPTION_STATE_ACTIVE", "SUBSCRIPTION_STATE_CANCELED",
    "SUBSCRIPTION_STATE_IN_GRACE_PERIOD", "SUBSCRIPTION_STATE_ON_HOLD", "SUBSCRIPTION_STATE_PAUSED",
    "SUBSCRIPTION_STATE_EXPIRED", "SUBSCRIPTION_STATE_PENDING_PURCHASE_CANCELED", "SUBSCRIPTION_STATE_UNSPECIFIED",
    "subscription_state_active", ""]

def playCases : Array Json :=
  let r : Ask := ⟨"owner", "app.example", true, "token-one", false⟩
  let a : PlayAnswer :=
    ⟨"owner", false, 1, "premium", "monthly", "SUBSCRIPTION_STATE_ACTIVE", .date 1800000000, .done, ""⟩
  let both (live : Bool) := [playCase live { r with live := live } 200 { a with test := !live },
    playCase live { r with live := live } 200 { a with test := live },
    playCase live { r with live := !live } 200 { a with test := !live }]
  let asks := [{ r with account := "" }, { r with account := "other" }, { r with package := "app.other" },
    { r with token := "" }, { r with token := "token-two" }].map fun q => playCase true q 200 a
  let answers := [{ a with account := "" }, { a with account := "Owner" }, { a with account := "other" },
    { a with items := 0 }, { a with items := 2 }, { a with product := "gold" }, { a with product := "other" },
    { a with product := "other", plan := "weekly" }, { a with plan := "yearly" }, { a with plan := "weekly" },
    { a with plan := "" }, { a with expiry := .missing }, { a with expiry := .malformed }, { a with ack := .pending },
    { a with ack := .other }, { a with linked := "token-zero" }, { a with linked := "token-one" }].map
    fun b => playCase true r 200 b
  let empty := [playCase true { r with account := "" } 200 { a with account := "" }]
  let https := [199, 200, 201, 299, 300, 302, 400, 401, 403, 404, 410, 429, 500, 503].map fun h => playCase true r h a
  let states := words.flatMap fun w => [Expiry.missing, .date 1800000000].map fun e =>
    playCase true r 200 { a with state := w, expiry := e }
  (both true ++ both false ++ asks ++ answers ++ empty ++ https ++ states).toArray

def renewalJson (n : Renewal) : Json :=
  Json.mkObj [("signed", n.signed), ("original", n.original), ("live", n.live), ("renews", n.renews),
    ("grace", toJson n.grace)]

def serverJson (s : Server) : Json :=
  Json.mkObj [("http", s.http), ("live", s.live), ("bundle", s.bundle), ("last", match s.last with
    | none => Json.null
    | some t => Json.mkObj [("original", t.original), ("signed", t.signed), ("inner", t.inner), ("bundle", t.bundle),
        ("live", t.live), ("renewable", t.autoRenewable), ("product", t.product), ("expires", toJson t.expires),
        ("account", t.account), ("revoked", t.revoked), ("status", toJson t.status),
        ("renewal", match t.renewal with | none => Json.null | some n => renewalJson n)])]

def appleCase (live review : Bool) (r : Ask) (a b : Server) : Json :=
  let c : Store := ⟨"app.example", live, ["premium.monthly"], review⟩
  vector (Json.mkObj [("live", live), ("review", review), ("ask", askJson r), ("production", serverJson a),
    ("sandbox", serverJson b)]) (purchaseJson (appleVerify c r a b))

def appleCases : Array Json :=
  let id := "2000000000000001"
  let who := "6f1c2b8e-6d2a-8c3e-9a41-2b7d5e0c1f34"
  let r : Ask := ⟨who, "app.example", true, id, false⟩
  let n (live : Bool) : Renewal := ⟨true, id, live, true, none⟩
  let t (live : Bool) : Apple :=
    ⟨id, true, id, "app.example", live, true, "premium.monthly", 1800000000, who, false, 1, some (n live)⟩
  let good (live : Bool) : Server := ⟨200, live, "app.example", some (t live)⟩
  let away : Server := ⟨404, true, "", none⟩
  let doors := [true, false].flatMap fun live => [true, false].flatMap fun review => [true, false].flatMap fun listed =>
    [(good true, good false), (away, good false), (away, away), (good true, away), (⟨500, true, "", none⟩, good false),
      (⟨400, true, "", none⟩, good false), (good false, good true)].map fun (a, b) =>
        appleCase live review { r with live := live, sandbox := listed } a b
  let asks := [{ r with account := "" }, { r with account := "11111111-2222-8333-8444-555555555555" },
    { r with package := "app.other" }, { r with live := false }, { r with token := "" }, { r with token := "abc" },
    { r with token := "2000000000000002" }].map fun q => appleCase true false q (good true) away
  let x := t true
  let transactions := [{ x with original := "2000000000000002" }, { x with inner := "2000000000000002" },
    { x with signed := false }, { x with bundle := "app.other" }, { x with live := false },
    { x with autoRenewable := false }, { x with product := "premium.yearly" }, { x with expires := 0 },
    { x with expires := 1 }, { x with account := "" }, { x with account := who.toUpper },
    { x with account := "11111111-2222-8333-8444-555555555555" }, { x with revoked := true },
    { x with renewal := none }].map fun y => appleCase true false r { good true with last := some y } away
  let renewals := [{ n true with signed := false }, { n true with original := "2000000000000002" },
    { n true with live := false }, { n true with renews := false }].map fun m =>
      appleCase true false r { good true with last := some { x with renewal := some m } } away
  let states := [0, 1, 2, 3, 4, 5, 6].flatMap fun (s : Int) => [none, some 1799999999, some 1800000060].map fun g =>
    let y := { x with status := s, renewal := some { n true with grace := g } }
    appleCase true false r { good true with last := some y } away
  let servers := [{ good true with bundle := "app.other" }, { good true with last := none }].map fun s =>
    appleCase true false r s away
  let https := [200, 299, 300, 400, 401, 429, 500].map fun h => appleCase true false r { good true with http := h } away
  (doors ++ asks ++ transactions ++ renewals ++ states ++ servers ++ https).toArray

def vectors : List Vectors :=
  [ ⟨"coins/play-purchase", ["B-BR-STORE-03", "B-BR-STORE-04", "B-BR-STORE-06"], playCases⟩,
    ⟨"coins/apple-purchase", ["B-BR-STORE-03", "B-BR-STORE-04", "B-BR-STORE-16"], appleCases⟩ ]

end Abastevo.CoinsPurchase
