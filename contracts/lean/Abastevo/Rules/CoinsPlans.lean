import Abastevo.Kernel.Contract

/-! The Premium plans on Android: the free month of Google Play, how often Explorar may offer Premium
(`docs/product/payments/store-billing.md`, B-BR-STORE-12, -15) and who may see the offer of an ad
(`docs/product/payments/rewarded-ads.md`, B-BR-ADS-01). -/

namespace Abastevo.CoinsPlans

open Lean

/-! ### The free month (B-BR-STORE-12) -/

/-- One price phase as Google Play lists it. An empty price is a missing text. -/
structure Phase where
  price : String
  period : String
  recurring : Bool
  micros : Option Int
  cycles : Option Int
  deriving DecidableEq, Repr

/-- One offer that Google Play returns for the account of this phone; the base plan has no offer name. -/
structure Offer where
  plan : String
  name : Option String
  token : String
  phases : List Phase
  deriving DecidableEq, Repr

structure Plan where
  token : String
  price : String
  period : String
  freeMonth : Bool
  deriving DecidableEq, Repr

/-- The period that a plan of the campaign renews with. -/
def periodOf (plan : String) : Option String :=
  if plan = "monthly" then some "P1M" else if plan = "yearly" then some "P1Y" else none

/-- The exact terms of the campaign: one free month, then the paid plan without an end. -/
def Terms (period : String) (intro renewal : Phase) : Prop :=
  intro.micros = some 0 ∧ intro.period = "P1M" ∧ intro.recurring = false ∧
  (intro.cycles = some 0 ∨ intro.cycles = some 1) ∧
  renewal.recurring = true ∧ renewal.period = period ∧ 0 < renewal.micros.getD 0 ∧ renewal.price ≠ ""

instance (p : String) (i r : Phase) : Decidable (Terms p i r) := by unfold Terms; infer_instance

/-- `oneMonthTrial`: the offer and its renewal, or none. -/
def freeMonth (product plan period : String) (offers : List Offer) : Option (Offer × Phase) :=
  if product ≠ "abastevo_premium" ∨ periodOf plan ≠ some period then none
  else match offers.filter fun o => o.plan = plan ∧ o.name = some "mes-gratis" with
  | [o] => match o.phases with
    | [intro, renewal] => if o.token ≠ "" ∧ Terms period intro renewal then some (o, renewal) else none
    | _ => none
  | _ => none

/-- `selectStorePlans` for one plan of the server catalog. -/
def select (play : Bool) (product plan : String) (offers : List Offer) : Option Plan :=
  match offers.find? fun o => o.plan = plan ∧ o.name = none with
  | none => none
  | some base => match (base.phases.filter (·.recurring)).getLast? with
    | none => none
    | some paid =>
      if base.token = "" ∨ paid.price = "" then none
      else match (if play then freeMonth product plan paid.period offers else none) with
      | some (o, renewal) => some ⟨o.token, renewal.price, renewal.period, true⟩
      | none => some ⟨base.token, paid.price, paid.period, false⟩

theorem free_month_terms (product plan period : String) (offers : List Offer) (o : Offer) (r : Phase)
    (h : freeMonth product plan period offers = some (o, r)) :
    product = "abastevo_premium" ∧ periodOf plan = some period ∧ o ∈ offers ∧ o.plan = plan ∧
    o.name = some "mes-gratis" ∧ ∃ intro, o.phases = [intro, r] ∧ Terms period intro r := by
  unfold freeMonth at h
  split at h
  · contradiction
  · rename_i ask
    simp only [not_or, Decidable.not_not] at ask
    split at h
    · rename_i x only
      split at h
      · rename_i intro renewal phases
        split at h
        · rename_i t
          injection h with h; injection h with a b; subst a; subst b
          have m : x ∈ offers.filter fun o => decide (o.plan = plan ∧ o.name = some "mes-gratis") := by
            rw [only]; simp
          simp only [List.mem_filter, decide_eq_true_eq] at m
          exact ⟨ask.1, ask.2, m.1, m.2.1, m.2.2, intro, phases, t.2⟩
        · contradiction
      · contradiction
    · contradiction

/-- A free month is promised only when Google Play returned it for this account: one month at zero, once, and then the
paid plan of the same period. The promise always carries the full renewal price. -/
@[rule "B-BR-STORE-12"]
theorem a_free_month_is_a_real_offer (play : Bool) (product plan : String) (offers : List Offer) (p : Plan)
    (h : select play product plan offers = some p) (free : p.freeMonth = true) :
    play = true ∧ product = "abastevo_premium" ∧ (plan = "monthly" ∨ plan = "yearly") ∧ p.price ≠ "" ∧
    ∃ o ∈ offers, o.name = some "mes-gratis" ∧ o.token = p.token ∧ ∃ intro renewal, o.phases = [intro, renewal] ∧
      Terms p.period intro renewal ∧ renewal.price = p.price := by
  unfold select at h
  split at h
  · contradiction
  · split at h
    · contradiction
    · split at h
      · contradiction
      · split at h
        · rename_i paid _ _ _ o r t
          injection h with h; subst h
          cases play with
          | false => simp at t
          | true =>
            simp only [ite_true] at t
            obtain ⟨a, b, c, _, e, intro, f, g⟩ := free_month_terms _ _ _ _ _ _ t
            have period : r.period = paid.period := g.2.2.2.2.2.1
            have which : plan = "monthly" ∨ plan = "yearly" := by
              unfold periodOf at b
              split at b
              · exact .inl ‹_›
              · split at b
                · exact .inr ‹_›
                · contradiction
            exact ⟨rfl, a, which, g.2.2.2.2.2.2.2, o, c, e, rfl, intro, r, f, by rw [period]; exact g, rfl⟩
        · injection h with h; subst h; simp at free

/-- Without the exact offer the ordinary plan stays for sale, with its own price: another offer never hides it and
never changes what it costs. -/
@[rule "B-BR-STORE-12"]
theorem without_the_offer_the_ordinary_plan_stays (play : Bool) (product plan : String) (offers : List Offer)
    (base : Offer) (paid : Phase) (b : offers.find? (fun o => o.plan = plan ∧ o.name = none) = some base)
    (r : (base.phases.filter (·.recurring)).getLast? = some paid) (t : base.token ≠ "") (w : paid.price ≠ "")
    (n : ∀ o ∈ offers, o.name ≠ some "mes-gratis") :
    select play product plan offers = some ⟨base.token, paid.price, paid.period, false⟩ := by
  have none_ : freeMonth product plan paid.period offers = none := by
    cases k : freeMonth product plan paid.period offers with
    | none => rfl
    | some x =>
      obtain ⟨_, _, m, _, e, _⟩ := free_month_terms _ _ _ _ _ _ k
      exact absurd e (n _ m)
  unfold select
  rw [b]
  simp only [r, t, w, or_self, ite_false]
  cases play <;> simp [none_]

/-! ### How often Explorar offers Premium (B-BR-STORE-15). Days are numbered. -/

structure Engagement where
  visitDays : Nat
  offerDays : Nat
  last : Option Int
  closed : Option Int
  deriving DecidableEq, Repr

/-- `DriverEngagementRule.mayOfferPremium`. -/
def may (e : Engagement) (today : Int) : Bool :=
  if e.visitDays < 4 ∨ e.closed = some today then false
  else match e.last with
  | none => true
  | some last => if last = today then true else decide (e.offerDays < 3 ∧ 30 ≤ today - last)

/-- `recordPremiumOfferShown`. -/
def shown (e : Engagement) (today : Int) : Engagement :=
  if e.last = some today then e else { e with offerDays := e.offerDays + 1, last := some today }

/-- `closePremiumOffer`. -/
def close (e : Engagement) (today : Int) : Engagement := { e with closed := some today }

/-- Before the fourth day with a visit there is no offer, and on the fourth there is. -/
@[rule "B-BR-STORE-15"]
theorem the_offer_waits_for_the_fourth_day (e : Engagement) (today : Int) :
    (may e today = true → 4 ≤ e.visitDays) ∧
    (4 ≤ e.visitDays → e.last = none → e.closed = none → may e today = true) := by
  constructor
  · intro h; unfold may at h; split at h
    · contradiction
    · omega
  · intro a b c; simp [may, b, c]; omega

/-- Closing the card hides it for that day, and changes nothing for the other days. -/
@[rule "B-BR-STORE-15"]
theorem closing_hides_it_for_that_day (e : Engagement) (today other : Int) (n : other ≠ today) :
    may (close e today) today = false ∧ may (close e today) other = may { e with closed := none } other := by
  constructor
  · simp [may, close]
  · cases k : e.last <;> by_cases v : e.visitDays < 4 <;> simp [may, close, k, v, Ne.symm n]

/-- One visit to Explorar: the day of the phone, and whether the driver closed the card. -/
structure Opening where
  day : Int
  closes : Bool

/-- The card shows whenever it may. The days on which it showed are kept, newest first. -/
def openIt (s : Engagement × List Int) (o : Opening) : Engagement × List Int :=
  if may s.1 o.day = true then
    let next := shown s.1 o.day
    (if o.closes then close next o.day else next, if s.1.last = some o.day then s.2 else o.day :: s.2)
  else s

/-- The days are at least thirty apart, newest first. -/
def Rested : List Int → Prop
  | a :: b :: rest => b + 30 ≤ a ∧ Rested (b :: rest)
  | _ => True

/-- Whatever the driver does and whatever the clock of the phone says, the card shows on three days at most, and
thirty days pass between two of them. -/
@[rule "B-BR-STORE-15"]
theorem the_card_shows_on_three_days_thirty_days_apart (visits : Nat) (openings : List Opening) :
    let after := openings.foldl openIt (⟨visits, 0, none, none⟩, [])
    after.2.length ≤ 3 ∧ Rested after.2 := by
  have keep : ∀ (l : List Opening) (s : Engagement × List Int), s.2.length = s.1.offerDays → s.1.offerDays ≤ 3 →
      s.2.head? = s.1.last → Rested s.2 →
      (l.foldl openIt s).2.length ≤ 3 ∧ Rested (l.foldl openIt s).2 := by
    intro l
    induction l with
    | nil => intro s a b _ d; exact ⟨by simp only [List.foldl_nil]; omega, d⟩
    | cons o rest ih =>
      intro ⟨e, days⟩ a b c d
      rw [List.foldl_cons]
      simp only at a b c d
      by_cases m : may e o.day = true
      · by_cases same : e.last = some o.day
        · have : openIt (e, days) o = (if o.closes then close e o.day else e, days) := by
            simp [openIt, m, shown, same]
          rw [this]
          refine ih _ ?_ ?_ ?_ d
          all_goals cases o.closes <;> simpa [close] using by assumption
        · have new : days.length < 3 ∧ Rested (o.day :: days) := by
            cases days with
            | nil => exact ⟨by simp, trivial⟩
            | cons x more =>
              have l : e.last = some x := by simpa using c.symm
              unfold may at m
              split at m
              · contradiction
              · simp only [l] at m
                split at m
                · rename_i k; exact absurd (by rw [l, k]) same
                · simp only [decide_eq_true_eq] at m
                  exact ⟨by omega, by omega, d⟩
          have : openIt (e, days) o = (if o.closes then close (shown e o.day) o.day else shown e o.day,
              o.day :: days) := by simp [openIt, m, same]
          rw [this]
          refine ih _ ?_ ?_ ?_ new.2
          all_goals cases o.closes <;> simp [close, shown, same] <;> omega
      · have : openIt (e, days) o = (e, days) := by simp [openIt, m]
        rw [this]; exact ih _ a b c d
  exact keep openings _ rfl (by simp) rfl trivial

/-! ### Cases for the code -/

def phaseJson (p : Phase) : Json :=
  Json.mkObj [("price", p.price), ("period", p.period), ("recurring", p.recurring), ("micros", toJson p.micros),
    ("cycles", toJson p.cycles)]

def planCase (play : Bool) (product plan : String) (offers : List Offer) : Json :=
  vector (Json.mkObj [("play", play), ("product", product), ("plan", plan), ("offers", Json.arr
      (offers.map fun o => Json.mkObj [("plan", o.plan), ("name", toJson o.name), ("token", o.token),
        ("phases", Json.arr (o.phases.map phaseJson).toArray)]).toArray)])
    (match select play product plan offers with
      | none => Json.null
      | some p => Json.mkObj [("token", p.token), ("price", p.price), ("period", p.period), ("free", p.freeMonth)])

def planCases : Array Json :=
  let paid : Phase := ⟨"10,00", "P1M", true, some 10000000, none⟩
  let year : Phase := ⟨"99,00", "P1Y", true, some 99000000, none⟩
  let zero : Phase := ⟨"0,00", "P1M", false, some 0, some 1⟩
  let base : Offer := ⟨"monthly", none, "base", [paid]⟩
  let promised : Phase := { paid with price := "10,50" }
  let free : Offer := ⟨"monthly", some "mes-gratis", "free", [zero, promised]⟩
  let one := planCase true "abastevo_premium" "monthly"
  let intros := [{ zero with micros := none }, { zero with micros := some 1 }, { zero with period := "P2M" },
    { zero with period := "P7D" }, { zero with recurring := true }, { zero with cycles := none },
    { zero with cycles := some 0 }, { zero with cycles := some 2 }].map fun i =>
      one [base, { free with phases := [i, promised] }]
  let renewals := [{ promised with micros := none }, { promised with micros := some 0 },
    { promised with micros := some (-1) }, { promised with micros := some 1 }, { promised with period := "P1Y" },
    { promised with recurring := false }, { promised with price := "" }].map fun r =>
      one [base, { free with phases := [zero, r] }]
  let offers := [[], [free], [base], [base, free], [free, base], [base, free, free],
    [base, { free with token := "" }], [base, { free with name := some "volta" }],
    [base, { free with plan := "yearly" }],
    [base, { free with phases := [promised] }], [base, { free with phases := [zero, zero, promised] }],
    [base, { free with phases := [] }], [{ base with token := "" }, free], [{ base with phases := [] }, free],
    [{ base with phases := [{ paid with recurring := false }] }, free],
    [{ base with phases := [{ paid with price := "" }] }, free], [{ base with phases := [year, paid] }, free],
    [{ base with phases := [paid, year] }, free]].map one
  let annual := [{ base with plan := "yearly", phases := [year] },
    { free with plan := "yearly", phases := [zero, { year with price := "99,90" }] }]
  let plans := [planCase true "abastevo_premium" "yearly" annual,
    planCase true "abastevo_premium" "yearly" [base, free],
    planCase true "outro" "monthly" [base, free], planCase false "abastevo_premium" "monthly" [base, free],
    planCase true "abastevo_premium" "weekly" [{ base with plan := "weekly" }, { free with plan := "weekly" }]]
  (intros ++ renewals ++ offers ++ plans).toArray

def stateJson (e : Engagement) : List (String × Json) :=
  [("visits", toJson e.visitDays), ("days", toJson e.offerDays), ("last", toJson e.last), ("closed", toJson e.closed)]

def engagementCases : Array Json :=
  let today : Int := 20800
  let lasts := [none, some today, some (today - 1), some (today - 29), some (today - 30), some (today - 31),
    some (today + 1)]
  ([0, 3, 4, 40].flatMap fun v => [0, 1, 2, 3, 4].flatMap fun n => lasts.flatMap fun l =>
    (if v = 4 then [none, some today, some (today - 30)] else [none, some today]).map fun c =>
      let e : Engagement := ⟨v, n, l, c⟩
      vector (Json.mkObj (stateJson e ++ [("today", toJson today)]))
        (Json.mkObj [("may", may e today), ("shown", Json.mkObj (stateJson (shown e today))),
          ("closed", Json.mkObj (stateJson (close e today)))])).toArray

/-! ### Who may see the offer of an ad (B-BR-ADS-01) -/

/-- What the server says about the subscription. -/
inductive Status | none | pending | active | canceled | grace | hold | paused | expired | revoked | unknown
  deriving DecidableEq, Repr

/-- Where Premium comes from. `other` is a source that this app does not know. -/
inductive Source | play | appStore | web | admin | ads | coins | other
  deriving DecidableEq, Repr

structure Viewer where
  signedIn : Bool
  buildHasAds : Bool
  /-- `none` when the app has no verified status, for example without a connection. -/
  status : Option Status
  capable : Bool
  sources : List Source
  /-- `none` when the server did not answer the offer. -/
  enabled : Option Bool

/-- Access that somebody paid for or that the team granted. Time earned with ads or coins is not that. -/
def Source.paid : Source → Bool
  | .ads | .coins => false
  | _ => true

/-- `PremiumStatus.canUsePaidCapabilities`. -/
def open_ (s : Status) (capable : Bool) : Bool := capable && (s == .active || s == .canceled || s == .grace)

/-- `AdRewardRules.offerVisible`. Active access without a source counts as paid. -/
def offered (v : Viewer) : Bool :=
  match v.status with
  | none => false
  | some s => v.signedIn && v.buildHasAds && v.enabled == some true &&
      !(open_ s v.capable && (v.sources.isEmpty || v.sources.any Source.paid))

/-- Who pays for Premium, or has it from the team, never sees an offer of an ad, whatever else gives access too. -/
@[rule "B-BR-ADS-01"]
theorem premium_that_is_paid_shows_no_ad (v : Viewer) (s : Status) (h : v.status = some s)
    (a : open_ s v.capable = true) (x : Source) (m : x ∈ v.sources) (p : x.paid = true) : offered v = false := by
  have q : v.sources.any Source.paid = true := List.any_eq_true.mpr ⟨x, m, p⟩
  simp [offered, h, a, q]

/-- The offer needs an account, a build with ads, a verified status and the word of the server. -/
@[rule "B-BR-ADS-01"]
theorem the_offer_needs_an_account_and_the_server (v : Viewer) (h : offered v = true) :
    v.signedIn = true ∧ v.buildHasAds = true ∧ v.status.isSome ∧ v.enabled = some true := by
  unfold offered at h
  split at h
  · contradiction
  · rename_i s k
    simp only [Bool.and_eq_true, beq_iff_eq] at h
    exact ⟨h.1.1.1, h.1.1.2, by simp [k], h.1.2⟩

/-- Time earned with ads or coins does not close the offer: the reader may still earn more. -/
@[rule "B-BR-ADS-01"]
theorem earned_time_keeps_the_offer (v : Viewer) (s : Status) (h : v.status = some s) (a : v.signedIn = true)
    (b : v.buildHasAds = true) (e : v.enabled = some true) (n : v.sources ≠ [])
    (q : ∀ x ∈ v.sources, x.paid = false) : offered v = true := by
  have w : v.sources.any Source.paid = false := by
    rw [List.any_eq_false]; intro x m; simp [q x m]
  simp [offered, h, a, b, e, w, n]

def Status.code : Status → String
  | .none => "NONE" | .pending => "PENDING" | .active => "ACTIVE" | .canceled => "CANCELED" | .grace => "GRACE"
  | .hold => "HOLD" | .paused => "PAUSED" | .expired => "EXPIRED" | .revoked => "REVOKED" | .unknown => "UNKNOWN"

def Source.code : Source → String
  | .play => "PLAY" | .appStore => "APP_STORE" | .web => "WEB" | .admin => "ADMIN" | .ads => "ADS"
  | .coins => "COINS" | .other => "UNKNOWN"

def viewerCase (v : Viewer) : Json :=
  vector (Json.mkObj [("signed_in", v.signedIn), ("build_has_ads", v.buildHasAds),
      ("status", (v.status.map fun s => toJson s.code).getD Json.null), ("capable", v.capable),
      ("sources", toJson (v.sources.map Source.code)),
      ("enabled", (v.enabled.map (toJson : Bool → Json)).getD Json.null)])
    (Json.mkObj [("offered", offered v)])

def viewerCases : Array Json :=
  let states := [Status.none, .pending, .active, .canceled, .grace, .hold, .paused, .expired, .revoked, .unknown]
  let sources : List (List Source) := [[], [.play], [.appStore], [.web], [.admin], [.ads], [.coins], [.other],
    [.ads, .coins], [.ads, .play], [.coins, .web], [.ads, .other]]
  let known := states.flatMap fun s => [true, false].flatMap fun c => sources.map fun x =>
    viewerCase ⟨true, true, some s, c, x, some true⟩
  let gates := [true, false].flatMap fun a => [true, false].flatMap fun b => [none, some true, some false].flatMap
    fun e => [none, some Status.none].map fun s => viewerCase ⟨a, b, s, false, [], e⟩
  (known ++ gates).toArray

def vectors : List Vectors :=
  [⟨"coins/play-plan", ["B-BR-STORE-12"], planCases⟩, ⟨"coins/premium-offer-day", ["B-BR-STORE-15"], engagementCases⟩,
    ⟨"coins/ad-visibility", ["B-BR-ADS-01"], viewerCases⟩]

end Abastevo.CoinsPlans
