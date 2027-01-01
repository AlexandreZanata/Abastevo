import Abastevo.Rules.Emp5Live

/-! What the module document says of the last known place, of how long a place is kept and of the alerts
(`docs/enterprise/modules/gps-navigation.md`, BR-GPS-030 to 032, 035, 036 and 038). The projection and the two
retention limits are the ones of `Emp5Live`. New here are the limits that a company may choose, the answer that the
panel receives and the two alerts about a silent phone and a long stop. Times are seconds and places are metres on one
line. -/

namespace Abastevo.TrackingLive

open Lean Emp5Live

/-! ### The place -/

theorem an_old_fix_changes_no_place (fixes : List Fix) (l : Live) (g : Fix) (is : l.fix = some g)
    (late : ∀ f ∈ fixes, f.collected ≤ g.collected) : (follow fixes l).fix = some g := by
  induction fixes generalizing l with
  | nil => exact is
  | cons f rest ih =>
    have : ¬ g.collected < f.collected := by have := late f (by simp); omega
    exact ih (advance l f) (by simp [advance, is, this]) fun h m => late h (List.mem_cons_of_mem _ m)

/-- The place of a trip is the one of the newest fix that arrived, in whatever order they came, and a batch that
arrives late moves it neither back nor forward, however many fixes it brings. -/
@[rule "BR-GPS-030"]
theorem a_late_batch_never_moves_the_place (seen late : List Fix) (some_ : seen ≠ [])
    (old : ∀ f ∈ late, ∃ g ∈ seen, f.collected ≤ g.collected) :
    ∃ g ∈ seen, (∀ f ∈ seen ++ late, f.collected ≤ g.collected) ∧ (follow (seen ++ late)).fix = some g := by
  obtain ⟨f, inside⟩ := List.exists_mem_of_ne_nil _ some_
  obtain ⟨g, mine, is, top⟩ := the_place_is_the_one_of_the_newest_fix seen f inside
  have below : ∀ f ∈ late, f.collected ≤ g.collected := fun f m => by
    obtain ⟨h, inSeen, le⟩ := old f m
    exact Nat.le_trans le (top h inSeen)
  refine ⟨g, mine, fun f m => ?_, ?_⟩
  · rcases List.mem_append.mp m with m | m
    · exact top f m
    · exact below f m
  · have : follow (seen ++ late) = follow late (follow seen) := List.foldl_append
    rw [this]
    exact an_old_fix_changes_no_place late _ g is below

/-! ### How fresh it is -/

/-- The heartbeat of a phone that stands still and the time after which it sends what it has, in both apps. -/
def heartbeat : Nat := 120
def upload : Nat := 60

/-- `FreshnessLimits.Validate`. -/
def allowed (fresh old : Nat) : Bool :=
  decide (heartbeat + upload ≤ fresh ∧ fresh ≤ 600 ∧ 300 ≤ old ∧ old ≤ 3600 ∧ fresh < old)

/-- A phone that works: in each stretch of `beat` seconds it wrote a fix, and each fix arrived within `send`. -/
def Working (fixes : List Fix) (beat send now : Nat) : Prop :=
  (∀ t, t + beat ≤ now → ∃ f ∈ fixes, t ≤ f.collected ∧ f.collected ≤ t + beat) ∧
    ∀ f ∈ fixes, f.received ≤ f.collected + send

/-- With a limit of at least the heartbeat plus the time to send, a phone that works is current at every instant. This
is why BR-GPS-031 forbids a lower limit. -/
theorem a_phone_that_works_is_current (fixes : List Fix) (beat send now fresh old : Nat)
    (works : Working fixes beat send now) (enough : beat + send ≤ fresh) (begun : beat + send ≤ now) :
    freshness (follow (fixes.filter (·.received ≤ now))) now fresh old = .current := by
  obtain ⟨f, inside, low, high⟩ := works.1 (now - (beat + send)) (by omega)
  have sent := works.2 f inside
  have arrived : f ∈ fixes.filter (·.received ≤ now) := List.mem_filter.mpr ⟨inside, by simp; omega⟩
  obtain ⟨g, _, is, top⟩ := the_place_is_the_one_of_the_newest_fix _ f arrived
  have := top f arrived
  have near : now - g.collected ≤ fresh := by omega
  simp [freshness, is, near]

/-- A place is current up to the first limit, out of date up to the second one, and without signal beyond it or when
no fix exists; three and fifteen minutes are allowed limits. Whatever limits a company has, none is so low that a
phone that stands still and sends every heartbeat in time is shown as out of date. -/
@[rule "BR-GPS-031"]
theorem freshness_is_the_age_at_the_reading (l : Live) (now fresh old : Nat) (ok : allowed fresh old = true) :
    (l.fix = none → freshness l now fresh old = .noSignal) ∧
      (∀ f, l.fix = some f →
        (freshness l now fresh old = .current ↔ now - f.collected ≤ fresh) ∧
        (freshness l now fresh old = .stale ↔ fresh < now - f.collected ∧ now - f.collected ≤ old) ∧
        (freshness l now fresh old = .noSignal ↔ old < now - f.collected)) ∧
      heartbeat + upload ≤ fresh ∧ allowed 180 900 = true ∧
      ∀ fixes, Working fixes heartbeat upload now → heartbeat + upload ≤ now →
        freshness (follow (fixes.filter (·.received ≤ now))) now fresh old = .current := by
  have limits := ok
  simp only [allowed, decide_eq_true_eq] at limits
  refine ⟨fun no => by simp [freshness, no], fun f is => ?_, limits.1, by decide, fun fixes works begun =>
    a_phone_that_works_is_current fixes heartbeat upload now fresh old works limits.1 begun⟩
  simp only [freshness, is]
  by_cases near : now - f.collected ≤ fresh <;> by_cases far : now - f.collected ≤ old <;>
    simp [near, far] <;> omega

/-- The least limit is the least that serves: one second less, and such a phone is shown as out of date just before
its next message arrives. -/
theorem a_lower_limit_would_show_a_working_phone_as_old :
    allowed 179 900 = false ∧
      freshness (follow ([⟨1, 0, 60⟩, ⟨1, 120, 180⟩, ⟨1, 241, 301⟩].filter (·.received ≤ 300))) 300 179 900 =
        .stale := by
  decide

/-! ### What the panel receives -/

/-- `LiveRecord`: the stored row of a trip. The accuracy is the one of its fix. -/
structure Row where
  fix : Option (Fix × Nat)
  contact : Option Nat
  suspended : Bool
  paused : Bool
  expires : Option Nat

/-- `LiveTripView`. -/
structure View where
  place : Option Nat
  collected : Option Nat
  received : Option Nat
  accuracy : Option Nat
  contact : Option Nat
  freshness : Freshness
  paused : Bool
  deriving DecidableEq

/-- `ProjectLiveView`: limits that are not allowed say that there is no signal. -/
def view (r : Row) (now fresh old : Nat) : Option View :=
  match r.expires with
  | some e => if e ≤ now then none else some seen
  | none => some seen
where
  seen : View :=
    ⟨r.fix.map (·.1.place), r.fix.map (·.1.collected), r.fix.map (·.1.received), r.fix.map (·.2), r.contact,
      if allowed fresh old then freshness { fix := r.fix.map (·.1) } now fresh old else .noSignal,
      r.suspended || r.paused⟩

theorem view_is (r : Row) (now fresh old : Nat) (v : View) (shown : view r now fresh old = some v) :
    v = view.seen r now fresh old := by
  unfold view at shown
  split at shown
  · split at shown
    · simp at shown
    · exact (Option.some.inj shown).symm
  · exact (Option.some.inj shown).symm

/-- A place never travels alone: with it go the instant and the accuracy of the same fix, the last contact and how
fresh it is, and it is current only inside a limit that the company may choose. While nothing new arrives the place
stays exactly where it was, and it only gets older. -/
@[rule "BR-GPS-032"]
theorem a_place_is_shown_with_its_time_and_never_moves_by_itself (r : Row) (now later fresh old : Nat) (v w : View)
    (after : now ≤ later) (shown : view r now fresh old = some v) (again : view r later fresh old = some w) :
    (∀ p, v.place = some p → ∃ f a, r.fix = some (f, a) ∧ f.place = p ∧ v.collected = some f.collected ∧
        v.accuracy = some a ∧ v.contact = r.contact ∧
        (v.freshness = .current → allowed fresh old = true ∧ now ≤ f.collected + fresh)) ∧
      (v.place = none → v.freshness = .noSignal) ∧
      w.place = v.place ∧ w.collected = v.collected ∧ v.freshness.age ≤ w.freshness.age := by
  have a := view_is r now fresh old v shown
  have b := view_is r later fresh old w again
  subst a; subst b
  cases is : r.fix with
  | none =>
    refine ⟨by simp [view.seen, is], fun _ => ?_, rfl, rfl, ?_⟩
    · simp [view.seen, is, freshness]
    · simp [view.seen, is, freshness]
  | some x =>
    obtain ⟨f, acc⟩ := x
    refine ⟨fun p has => ⟨f, acc, rfl, ?_⟩, by simp [view.seen, is], rfl, rfl, ?_⟩
    · refine ⟨by simpa [view.seen, is] using has, by simp [view.seen, is], by simp [view.seen, is], rfl, fun cur => ?_⟩
      by_cases ok : allowed fresh old = true
      · refine ⟨ok, ?_⟩
        by_cases near : now - f.collected ≤ fresh
        · omega
        · by_cases mid : now - f.collected ≤ old <;> simp [view.seen, is, ok, freshness, near, mid] at cur
      · simp [view.seen, ok] at cur
    · by_cases ok : allowed fresh old = true
      · simp only [view.seen, is, ok, freshness, Option.map_some, ite_true]
        repeat' split
        all_goals simp [Freshness.age]
        all_goals omega
      · simp [view.seen, ok]

/-! ### How long it is kept -/

/-- Once the period of a trip passed, a reader sees neither its last place nor its raw track, at that instant and at
every later one, with no purge in between. The last place always leaves first, and no company can keep either for more
than its limit. -/
@[rule "BR-GPS-035"]
theorem nothing_comes_back_after_its_period (l : Live) (e days now later fresh old : Nat) (after : now ≤ later)
    (kept : 30 ≤ days ∧ days ≤ 365) :
    (e + 86400 ≤ now → read l (some e) later fresh old = none) ∧
      (rawExpired (some e) days now = some true →
        read l (some e) later fresh old = none ∧ rawExpired (some e) days later = some true) ∧
      (e + 365 * day ≤ now → rawExpired (some e) days later = some true) := by
  have hidden : e + 86400 ≤ later → read l (some e) later fresh old = none := fun h => by simp [Emp5Live.read, gone, h]
  refine ⟨fun h => hidden (by omega), fun h => ?_, fun h => ?_⟩
  · obtain ⟨low, high, past⟩ := (gone_after ..).mp h
    have : 30 * day ≤ days * day := Nat.mul_le_mul_right day low
    exact ⟨hidden (by simp only [day] at *; omega), (gone_after ..).mpr ⟨low, high, by omega⟩⟩
  · have : days * day ≤ 365 * day := Nat.mul_le_mul_right day kept.2
    exact (gone_after ..).mpr ⟨kept.1, kept.2, by omega⟩

/-- However often the end of a trip is corrected, and in whatever order the corrections are applied, the track that
stays is the one of the earliest end: every fix up to it, none after it. A fix that left does not come back. -/
@[rule "BR-GPS-036"]
theorem the_track_ends_at_the_earliest_correction (fixes : List Nat) (first second : Nat) :
    (trim (trim fixes (some first)).1 (some second)).1 = (trim fixes (some (min first second))).1 ∧
      (trim fixes (some first)).2 + (trim (trim fixes (some first)).1 (some second)).2 =
        (trim fixes (some (min first second))).2 := by
  have same : (trim (trim fixes (some first)).1 (some second)).1 = (trim fixes (some (min first second))).1 := by
    simp only [trim, List.filter_filter]
    refine List.filter_congr fun f _ => ?_
    by_cases a : f ≤ first <;> by_cases b : f ≤ second <;> simp [a, b] <;> omega
  refine ⟨same, ?_⟩
  have a := halves first fixes
  have b := halves second (trim fixes (some first)).1
  have c := halves (min first second) fixes
  have d := congrArg List.length same
  simp only [trim] at a b c d ⊢
  omega

/-! ### Alerts -/

inductive Alert | refused | quiet | raised (anchor duration : Nat)
  deriving DecidableEq, Repr

/-- `EvaluateStaleTracker`: silence is counted from the later of the start of the session and the last fix. -/
def silence (progress recording : Bool) (opened latest : Option Nat) (now limit : Nat) : Alert :=
  if limit < 300 ∨ 7200 < limit then .refused else
  match opened with
  | none => .quiet
  | some o =>
    if progress = false ∨ recording = false then .quiet else
    let anchor := match latest with | some f => max o f | none => o
    if now ≤ anchor + limit then .quiet else .raised anchor (now - anchor)

/-- An alert of silence states only what happened: the trip was running, its session recorded, nothing arrived since
the instant that it names, and that lasted longer than the limit of the company. A phone that sends inside the limit
raises none, and neither does a trip that is paused or a session that does not record. -/
@[rule "BR-GPS-038" "B-BR-EMP-567"]
theorem an_alert_of_silence_states_what_happened (progress recording : Bool) (opened latest : Option Nat)
    (now limit anchor duration : Nat) :
    silence progress recording opened latest now limit = .raised anchor duration ↔
      (300 ≤ limit ∧ limit ≤ 7200) ∧ progress = true ∧ recording = true ∧ limit < duration ∧
        anchor + duration = now ∧ (∃ o, opened = some o ∧ o ≤ anchor ∧ (latest = none → anchor = o)) ∧
        (∀ f, latest = some f → f ≤ anchor) ∧ (opened = some anchor ∨ latest = some anchor) := by
  unfold silence
  by_cases bad : limit < 300 ∨ 7200 < limit
  · simp only [bad, ite_true]
    constructor
    · simp
    · omega
  · simp only [bad, ite_false]
    cases opened with
    | none => simp
    | some o =>
      cases progress <;> cases recording <;> simp
      cases latest with
      | none =>
        simp only [reduceCtorEq, false_implies, implies_true, or_false, true_and]
        by_cases q : now ≤ o + limit
        · simp only [q, ite_true, reduceCtorEq, false_iff]; omega
        · simp only [q, ite_false, Alert.raised.injEq]
          constructor
          · rintro ⟨rfl, rfl⟩; exact ⟨by omega, by omega, by omega, ⟨by omega, fun _ => rfl⟩, rfl⟩
          · rintro ⟨_, a, b, _, c⟩; omega
      | some f =>
        simp only [reduceCtorEq, false_implies, and_true, Option.some.injEq, forall_eq']
        by_cases q : now ≤ max o f + limit
        · simp only [q, ite_true, reduceCtorEq, false_iff]; omega
        · simp only [q, ite_false, Alert.raised.injEq]
          constructor
          · rintro ⟨rfl, rfl⟩; refine ⟨by omega, by omega, by omega, by omega, by omega, ?_⟩; omega
          · rintro ⟨_, a, b, c, d, e⟩; omega

/-- A stored fix of the stop: its place in metres on one line, its instant, whether it is coarse and its accuracy. -/
structure Stop where
  place : Int
  at_ : Nat
  coarse : Bool := false
  accuracy : Nat := 5
  deriving DecidableEq, Repr

def Stop.precise (s : Stop) : Bool := !s.coarse && decide (s.accuracy ≤ 50)

/-- Within 200 metres. -/
def near (a b : Stop) : Bool := decide ((a.place - b.place).natAbs ≤ 200)

/-- The second pass of `EvaluateLongStop`: a fix that is too far from the anchor becomes the anchor. -/
def settle (anchor : Stop) : List Stop → Stop
  | [] => anchor
  | f :: rest => if near anchor f then settle anchor rest else settle f rest

/-- `EvaluateLongStop`. The fixes are in the order of their instants. -/
def longStop (fixes : List Stop) (now limit : Nat) : Alert :=
  if limit < 3600 ∨ 43200 < limit then .refused else
  match (fixes.filter Stop.precise).reverse with
  | [] | [_] => .quiet
  | last :: before =>
    if last.at_ + 1800 < now then .quiet else
    match (before.takeWhile (near · last)).reverse ++ [last] with
    | [] => .quiet
    | first :: rest =>
      let anchor := settle first rest
      if last.at_ - anchor.at_ < limit then .quiet else .raised anchor.at_ (last.at_ - anchor.at_)

theorem settled (first : Stop) (rest : List Stop) :
    ∃ before after, first :: rest = before ++ settle first rest :: after ∧
      ∀ f ∈ after, near (settle first rest) f = true := by
  induction rest generalizing first with
  | nil => exact ⟨[], [], rfl, by simp⟩
  | cons f rest ih =>
    unfold settle
    by_cases close : near first f = true
    · simp only [close, ite_true]
      obtain ⟨before, after, is, all⟩ := ih first
      cases before with
      | nil =>
        obtain ⟨a, b⟩ : first = settle first rest ∧ rest = after := by simpa using is
        refine ⟨[], f :: after, by rw [← a, b]; rfl, fun g m => ?_⟩
        rcases List.mem_cons.mp m with rfl | m
        · rw [← a]; exact close
        · exact all g m
      | cons x more =>
        obtain ⟨a, b⟩ : first = x ∧ rest = more ++ settle first rest :: after := by simpa using is
        exact ⟨first :: f :: more, after, by simp [← b], all⟩
    · simp only [close, ite_false, Bool.false_eq_true]
      obtain ⟨before, after, is, all⟩ := ih f
      exact ⟨first :: before, after, by rw [is]; rfl, all⟩

/-- An alert of a long stop states only what the phone recorded: a run of consecutive precise fixes that begins at the
instant that the alert names, all within 200 metres of that first place, of at least the time that the company chose,
and whose last fix is not older than half an hour. A coarse fix proves no stop. -/
@[rule "BR-GPS-038" "B-BR-EMP-567"]
theorem an_alert_of_a_stop_states_what_was_recorded (fixes : List Stop) (now limit anchor duration : Nat)
    (is : longStop fixes now limit = .raised anchor duration) :
    (3600 ≤ limit ∧ limit ≤ 43200) ∧ limit ≤ duration ∧
      ∃ before first during last, fixes.filter Stop.precise = before ++ first :: during ∧
        (first :: during).getLast? = some last ∧ first.at_ = anchor ∧ (∀ f ∈ during, near first f = true) ∧
        duration = last.at_ - anchor ∧ now ≤ last.at_ + 1800 := by
  unfold longStop at is
  split at is
  · simp at is
  rename_i limits
  split at is
  · simp at is
  · simp at is
  rename_i last before _ whole
  split at is
  · simp at is
  rename_i recent
  split at is
  · simp at is
  rename_i first rest cluster
  simp only at is
  split at is
  · simp at is
  rename_i long
  simp only [Alert.raised.injEq] at is
  obtain ⟨rfl, rfl⟩ := is
  obtain ⟨early, after, split_, all⟩ := settled first rest
  have order : fixes.filter Stop.precise =
      (before.dropWhile (near · last)).reverse ++ ((before.takeWhile (near · last)).reverse ++ [last]) := by
    rw [← List.append_assoc, ← List.reverse_append, List.takeWhile_append_dropWhile]
    have := congrArg List.reverse whole
    simpa using this
  have ends : (settle first rest :: after).getLast? = some last := by
    have : (early ++ settle first rest :: after).getLast? = some last := by rw [← split_, ← cluster]; simp
    rw [List.getLast?_append] at this
    simpa using this
  refine ⟨by omega, by omega, (before.dropWhile (near · last)).reverse ++ early, settle first rest, after, last, ?_,
    ends, rfl, all, rfl, by omega⟩
  rw [order, cluster, split_, List.append_assoc]

/-! ### Cases for the code -/

def limitCases : Array Json := Id.run do
  let mut out := #[]
  for (fresh, old) in ([(60, 900), (179, 900), (180, 900), (600, 900), (601, 900), (180, 299), (180, 300), (180, 3600),
      (180, 3601), (299, 300), (300, 300), (301, 300), (600, 601), (600, 600)] : List (Nat × Nat)) do
    for age in [none, some 0, some fresh, some (fresh + 1), some old, some (old + 1)] do
      let l : Live := { fix := age.map fun _ => ⟨1, 1000, 1000⟩ }
      let now := 1000 + age.getD 0
      out := out.push (vector (Json.mkObj [("age", optional age), ("fresh", fresh), ("old", old)])
        (if allowed fresh old then (freshness l now fresh old).code else "REFUSED"))
  return out

def View.json (v : View) : Json :=
  Json.mkObj [("place", optional v.place), ("collected", optional v.collected), ("received", optional v.received),
    ("accuracy", optional v.accuracy), ("contact", optional v.contact), ("freshness", v.freshness.code),
    ("paused", v.paused)]

def viewCases : Array Json := Id.run do
  let mut out := #[]
  for fix in [none, some ((⟨7, 1000, 1005⟩ : Fix), 12)] do
    for (suspended, paused) in [(false, false), (true, false), (false, true), (true, true)] do
      for (now, expires) in ([(1000, none), (1180, none), (1181, none), (1900, none), (1901, none), (1180, some 1181),
          (1180, some 1180), (1180, some 1179)] : List (Nat × Option Nat)) do
        for (fresh, old) in ([(180, 900), (179, 900)] : List (Nat × Nat)) do
          let r : Row := ⟨fix, fix.map fun _ => 1100, suspended, paused, expires⟩
          out := out.push (vector (Json.mkObj [
              ("fix", (fix.map fun (f, _) => f.json).getD .null), ("accuracy", optional (fix.map (·.2))),
              ("contact", optional r.contact), ("suspended", suspended), ("paused", paused),
              ("expires", optional expires), ("now", now), ("fresh", fresh), ("old", old)])
            (((view r now fresh old).map View.json).getD .null))
  return out

def Alert.json : Alert → Json
  | refused => "REFUSED"
  | quiet => "QUIET"
  | raised anchor duration => Json.mkObj [("anchor", anchor), ("duration", duration)]

def silenceCases : Array Json := Id.run do
  let mut out := #[]
  for limit in ([299, 300, 900, 7200, 7201] : List Nat) do
    for (progress, recording) in [(true, true), (false, true), (true, false)] do
      for (opened, latest) in ([(none, none), (none, some 1500), (some 1000, none), (some 1000, some 1500),
          (some 1000, some 900), (some 1000, some 1000)] : List (Option Nat × Option Nat)) do
        let anchor := max (opened.getD 0) (latest.getD 0)
        for now in [anchor + limit, anchor + limit + 1, anchor - 10] do
          out := out.push (vector (Json.mkObj [("progress", progress), ("recording", recording),
              ("opened", optional opened), ("latest", optional latest), ("now", now), ("limit", limit)])
            (silence progress recording opened latest now limit).json)
  return out

def Stop.json (s : Stop) : Json :=
  Json.mkObj [("place", s.place), ("at", s.at_), ("coarse", s.coarse), ("accuracy", s.accuracy)]

def stopCases : Array Json := Id.run do
  let mut out := #[]
  let still : List Stop := [⟨0, 0, false, 5⟩, ⟨10, 1800, false, 50⟩, ⟨-10, 3600, false, 5⟩]
  let runs : List (List Stop) := [[], [⟨0, 0, false, 5⟩], [⟨0, 0, false, 5⟩, ⟨0, 3600, false, 5⟩],
    [⟨0, 0, false, 5⟩, ⟨0, 3599, false, 5⟩], still,
    [⟨0, 0, false, 5⟩, ⟨199, 1800, false, 5⟩, ⟨0, 3600, false, 5⟩],
    [⟨0, 0, false, 5⟩, ⟨201, 1800, false, 5⟩, ⟨0, 3600, false, 5⟩],
    [⟨0, 0, false, 5⟩, ⟨5000, 1800, true, 900⟩, ⟨0, 3600, false, 5⟩],
    [⟨0, 0, false, 5⟩, ⟨5000, 1800, false, 51⟩, ⟨0, 3600, false, 5⟩],
    [⟨0, 0, true, 5⟩, ⟨0, 3600, false, 5⟩],
    [⟨900, 0, false, 5⟩, ⟨0, 600, false, 5⟩, ⟨20, 4200, false, 5⟩],
    -- Slow drift: each step is close to the next one, not to the first.
    [⟨0, 0, false, 5⟩, ⟨150, 1800, false, 5⟩, ⟨300, 5400, false, 5⟩],
    -- The first fix is close to the last one and the middle one is not close to the first.
    [⟨100, 0, false, 5⟩, ⟨350, 600, false, 5⟩, ⟨200, 4200, false, 5⟩],
    [⟨100, 0, false, 5⟩, ⟨350, 601, false, 5⟩, ⟨200, 4200, false, 5⟩]]
  for fixes in runs do
    let last := (fixes.getLast?.map (·.at_)).getD 0
    for limit in ([3599, 3600, 14400, 43200, 43201] : List Nat) do
      for now in [last, last + 1800, last + 1801] do
        out := out.push (vector (Json.mkObj [("fixes", Json.arr (fixes.map Stop.json).toArray), ("now", now),
          ("limit", limit)]) (longStop fixes now limit).json)
  return out

def vectors : List Vectors :=
  [⟨"tracking/freshness-limits", ["BR-GPS-031"], limitCases⟩, ⟨"tracking/live-view", ["BR-GPS-032"], viewCases⟩,
    ⟨"tracking/stale-alert", ["BR-GPS-038"], silenceCases⟩, ⟨"tracking/long-stop", ["BR-GPS-038"], stopCases⟩]

end Abastevo.TrackingLive
