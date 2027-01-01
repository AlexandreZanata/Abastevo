import Abastevo.Kernel.Contract

/-! Usage counters: what counts, how long it waits and what the report shows (`docs/product/usage-funnel.md`). -/

namespace Abastevo.CommunityUsage

open Lean

/-! ### The table of steps (B-BR-USAGE-01, B-BR-USAGE-02) -/

abbrev Request := String × String

/-- The table of the document, one row for each request. -/
def table : List (Request × String) :=
  [ (("GET", "/v1/stations/nearby"), "price_reads"), (("GET", "/v1/stations/{station_id}"), "price_reads"),
    (("GET", "/v1/stations/{station_id}/prices"), "price_reads"),
    (("GET", "/v1/stations/{station_id}/official-prices"), "price_reads"),
    (("GET", "/v1/prices/ranking"), "price_reads"), (("POST", "/v1/premium/status"), "premium_status_checks"),
    (("GET", "/v1/premium/catalog"), "premium_catalog_reads"),
    (("POST", "/v1/premium/purchases/verify"), "purchase_verifications") ]

/-- `domain.StepFor`. -/
def step (method route : String) (status : Int) : Option String :=
  if 200 ≤ status ∧ status ≤ 299 then (table.find? (·.1 == (method, route))).map (·.2) else none

/-- Only a successful answer to a listed request counts, and only toward its own row. -/
@[rule "B-BR-USAGE-02"]
theorem only_listed_successful_requests_count (method route name : String) (status : Int)
    (h : step method route status = some name) :
    200 ≤ status ∧ status ≤ 299 ∧ ((method, route), name) ∈ table := by
  unfold step at h
  split at h
  · next ok =>
    obtain ⟨row, found, rfl⟩ := Option.map_eq_some_iff.mp h
    have same : row.1 = (method, route) := by simpa using List.find?_some found
    exact ⟨ok.1, ok.2, by rw [← same]; exact List.mem_of_find?_eq_some found⟩
  · simp at h

/-- No request counts twice: a request has one step. -/
@[rule "B-BR-USAGE-02"]
theorem a_request_has_one_step : ∀ a ∈ table, ∀ b ∈ table, a.1 = b.1 → a = b := by decide

/-! ### Counts that wait in memory (B-BR-USAGE-01, B-BR-USAGE-03)

Days are numbers here; a key is a day and the position of a step. -/

abbrev Key := Nat × Nat

/-- What waits, what the table holds, and the day of the last clean-up. -/
structure Recorder where
  day : Nat
  pending : Key → Nat := fun _ => 0
  stored : Key → Nat := fun _ => 0
  purged : Option Nat := none

inductive Event
  | count (step : Nat)
  /-- A periodic write; the database may be away. -/
  | write (works : Bool)
  | tomorrow
  deriving Repr

def kept : Nat := 400

def bump (f : Key → Nat) (k : Key) : Key → Nat := fun j => if j = k then f j + 1 else f j

/-- `Recorder.Count` and `Recorder.Flush`. Rows older than the retention leave with the first write of a day. -/
def move (r : Recorder) : Event → Recorder
  | .count s => { r with pending := bump r.pending (r.day, s) }
  | .write true =>
    { r with
        pending := fun _ => 0
        stored := fun k => if r.purged ≠ some r.day ∧ k.1 + kept < r.day then 0 else r.stored k + r.pending k
        purged := some r.day }
  | .write false => { r with pending := fun k => if r.day ≤ k.1 + kept then r.pending k else 0 }
  | .tomorrow => { r with day := r.day + 1 }

def run (r : Recorder) (events : List Event) : Recorder := events.foldl move r

def total (r : Recorder) (k : Key) : Nat := r.pending k + r.stored k

def happened (k : Key) (day : Nat) : List Event → Nat
  | [] => 0
  | .count s :: rest => (if (day, s) = k then 1 else 0) + happened k day rest
  | .tomorrow :: rest => happened k (day + 1) rest
  | _ :: rest => happened k day rest

def tomorrows : List Event → Nat
  | [] => 0
  | .tomorrow :: rest => tomorrows rest + 1
  | _ :: rest => tomorrows rest

/-- Outages, retries and the change of day never lose a count nor add one, as long as the day is kept. -/
@[rule "B-BR-USAGE-01" "B-BR-USAGE-03"]
theorem every_count_of_a_kept_day_is_there_once (events : List Event) (r : Recorder) (k : Key)
    (recent : r.day + tomorrows events ≤ k.1 + kept) :
    total (run r events) k = total r k + happened k r.day events := by
  induction events generalizing r with
  | nil => simp [run, happened]
  | cons e rest ih =>
    cases e with
    | count s =>
      have := ih (move r (.count s)) (by simpa [move, tomorrows] using recent)
      simp only [run, List.foldl_cons] at this ⊢
      rw [this]
      simp only [move, total, bump, happened]
      by_cases same : k = (r.day, s)
      · simp [same]; omega
      · have : ¬ (r.day, s) = k := fun h => same h.symm
        simp [same, this]
    | write works =>
      have near : r.day ≤ k.1 + kept := by simp only [tomorrows] at recent; omega
      have := ih (move r (.write works)) (by cases works <;> simpa [move, tomorrows] using recent)
      simp only [run, List.foldl_cons] at this ⊢
      rw [this]
      have old : ¬ (k.1 + kept < r.day) := by omega
      cases works <;> simp [move, total, happened, near, old] <;> omega
    | tomorrow =>
      have := ih (move r .tomorrow) (by simp only [move, tomorrows] at recent ⊢; omega)
      simp only [run, List.foldl_cons] at this ⊢
      rw [this]; simp [move, total, happened]

/-- After a write that works, no day beyond the retention is left, however long the database was away. -/
@[rule "B-BR-USAGE-03"]
theorem a_write_leaves_nothing_older_than_the_retention (r : Recorder) (k : Key) (old : k.1 + kept < r.day)
    (clean : r.purged ≠ some r.day) : total (move r (.write true)) k = 0 := by
  simp [move, total, old, clean]

/-- The memory of an outage is bounded: a failed write keeps only days that the table would keep. -/
@[rule "B-BR-USAGE-03"]
theorem an_endless_outage_keeps_only_recent_days (r : Recorder) (k : Key) (old : k.1 + kept < r.day) :
    (move r (.write false)).pending k = 0 := by
  have : ¬ r.day ≤ k.1 + kept := by omega
  simp [move, this]

/-! ### The report (B-BR-USAGE-04) -/

/-- `Service.Report`: the days of the window, today first. -/
def window (today days : Int) : Option (List Int) :=
  if 1 ≤ days ∧ days ≤ 400 then some ((List.range days.toNat).map fun i : Nat => today - (i : Int)) else none

/-- Every day of the window has its row, and no other day has one. -/
@[rule "B-BR-USAGE-04"]
theorem the_window_has_every_day_once (today days : Int) (rows : List Int) (h : window today days = some rows) :
    (rows.length : Int) = days ∧ rows.Nodup ∧ ∀ day, day ∈ rows ↔ today - days < day ∧ day ≤ today := by
  unfold window at h
  split at h
  · next ok =>
    cases h
    refine ⟨by simp; omega, ?_, fun day => ?_⟩
    · rw [List.Nodup, List.pairwise_map]
      exact List.pairwise_lt_range.imp fun less same => by omega
    · simp only [List.mem_map, List.mem_range]
      constructor
      · rintro ⟨i, small, rfl⟩; omega
      · intro inside; exact ⟨(today - day).toNat, by omega, by omega⟩
  · simp at h

/-- The newest day comes first. -/
@[rule "B-BR-USAGE-04"]
theorem the_newest_day_comes_first (today days : Int) (rows : List Int) (h : window today days = some rows) :
    rows.Pairwise (· > ·) := by
  unfold window at h
  split at h
  · cases h
    rw [List.pairwise_map]
    exact List.pairwise_lt_range.imp fun less => by omega
  · simp at h

/-! ### Regions with few people (B-BR-USAGE-07) -/

/-- `application.suppress` over the states of one indicator: what is shown for each one, and what is pooled. -/
def pool (totals : List Nat) : List Nat × Nat :=
  (totals.map fun n => if n < 5 then 0 else n, (totals.filter (· < 5)).sum)

/-- A state with fewer than five never appears with its number. -/
@[rule "B-BR-USAGE-07"]
theorem a_small_total_is_never_shown (totals : List Nat) (n : Nat) (shown : n ∈ (pool totals).1) : n = 0 ∨ 5 ≤ n := by
  simp only [pool, List.mem_map] at shown
  obtain ⟨m, _, rfl⟩ := shown
  split <;> omega

/-- Pooling moves the small totals and loses none. -/
@[rule "B-BR-USAGE-07"]
theorem pooling_keeps_the_sum (totals : List Nat) : (pool totals).1.sum + (pool totals).2 = totals.sum := by
  induction totals with
  | nil => rfl
  | cons n rest ih =>
    simp only [pool, List.map_cons, List.sum_cons, List.filter_cons, decide_eq_true_eq] at ih ⊢
    by_cases small : n < 5
    · simp only [small, ite_true, List.sum_cons]; omega
    · simp only [small, ite_false]; omega

/-! ### Events of the website (B-BR-USAGE-06) -/

def pages : List String := ["home", "pauta", "prices", "guide", "other"]

inductive Reply | counted | silent | badRequest | forbidden
  deriving DecidableEq, Repr

def Reply.status : Reply → Nat | counted | silent => 204 | badRequest => 400 | forbidden => 403

/-- `Traffic.Web`: the origins of the request, its two privacy signals, the event and the page. -/
def web (origins : List String) (optOut : Bool) (event page : String) : Reply :=
  if origins ≠ ["https://abastevo.com.br"] then .forbidden
  else if (event = "visit" ∨ event = "play_click") ∧ pages.contains page = true then
    if optOut then .silent else .counted
  else .badRequest

/-- What counts comes from our own pages, belongs to one of five families and respects the privacy signals. -/
@[rule "B-BR-USAGE-06"]
theorem only_our_own_pages_count_and_never_an_opted_out_visitor (origins : List String) (optOut : Bool)
    (event page : String) (h : web origins optOut event page = .counted) :
    origins = ["https://abastevo.com.br"] ∧ optOut = false ∧ page ∈ pages := by
  unfold web at h
  split at h
  · simp at h
  · next own =>
    split at h
    · next known => cases optOut <;> simp_all
    · simp at h

/-- The visitor who opted out gets the same answer as everybody: the page cannot tell. -/
@[rule "B-BR-USAGE-06"]
theorem the_answer_does_not_tell_who_opted_out (origins : List String) (event page : String) :
    (web origins true event page).status = (web origins false event page).status := by
  by_cases own : origins ≠ ["https://abastevo.com.br"]
  · rw [web, web, ite_eq_left own, ite_eq_left own]
  · rw [web, web, ite_eq_right own, ite_eq_right own]
    split <;> rfl

/-! ### Cases -/

def stepCases : Array Json :=
  let routes := (table.map (·.1.2)).eraseDups ++ ["/v1/forum/posts", "/v1/stations/{id}", "/v1/stations/nearby/", ""]
  ((routes.flatMap fun r => ["GET", "POST", "HEAD"].flatMap fun m => ([200, 299] : List Int).map fun s => (m, r, s)) ++
    (table.flatMap fun t => ([199, 204, 300, 304, 400, 500, 0] : List Int).map fun s => (t.1.1, t.1.2, s))).map
    (fun c => vector (Json.mkObj [("method", c.1), ("route", c.2.1), ("status", c.2.2)])
      (toJson ((step c.1 c.2.1 c.2.2).getD ""))) |>.toArray

def eventJson : Event → Json
  | .count s => toJson s
  | .write true => 10
  | .write false => 11
  | .tomorrow => 12

def recorderCases : Array Json :=
  let c := Event.count
  let days (n : Nat) : List Event := List.replicate n .tomorrow
  let lists : List (List Event) :=
    [ [], [c 0], [c 0, .write true], [c 0, .write true, .write true], [c 0, .write false, c 0, .write true],
      [c 0, c 1, .write false, .write false, c 1, .write true, c 1], [c 0, .tomorrow, c 0, .write true],
      [c 2, .write false, .tomorrow, .write true, c 2, .write true], [c 0, .write true] ++ days 400 ++ [.write true],
      [c 0, .write true] ++ days 401 ++ [.write true], [c 0] ++ days 400 ++ [.write false, .write true],
      [c 0] ++ days 401 ++ [.write false, .write true],
      [c 0, .write true] ++ days 401 ++ [c 1, .write false, c 1, .write true],
      [c 3, .write true, .tomorrow, c 3, .write true, .write true, c 3, .write false] ]
  let keys : List Key := (List.range 403).flatMap fun d => (List.range 4).map fun s => (1000 + d, s)
  let left (f : Key → Nat) : Json :=
    Json.arr ((keys.filter fun k => f k != 0).map fun k => toJson [k.1 - 1000, k.2, f k]).toArray
  (lists.map fun events =>
    let r := run { day := 1000 } events
    vector (Json.mkObj [("events", Json.arr (events.map eventJson).toArray)])
      (Json.mkObj [("pending", left r.pending), ("stored", left r.stored)])).toArray

def windowCases : Array Json :=
  (([-1, 0, 1, 2, 3, 30, 400, 401] : List Int).map fun (days : Int) =>
    vector (Json.mkObj [("days", days)]) (toJson (((window 0 days).getD []).map fun d : Int => -d))).toArray

def poolCases : Array Json :=
  (([[], [0], [4], [5], [4, 5], [5, 4], [1, 1, 1, 1, 1], [4, 4, 4], [100, 3, 7, 0, 5, 4]] : List (List Nat)).map
    fun totals => vector (Json.mkObj [("totals", toJson totals)])
      (Json.mkObj [("shown", toJson (pool totals).1), ("pooled", (pool totals).2)])).toArray

def webCases : Array Json :=
  let own := "https://abastevo.com.br"
  let one (origins : List String) (optOut : Bool) (event page : String) : Json :=
    let r := web origins optOut event page
    vector (Json.mkObj [("origins", toJson origins), ("opt_out", optOut), ("event", event), ("page", page)])
      (Json.mkObj [("status", r.status), ("counted", decide (r = .counted))])
  ((["visit", "play_click", "purchase", "accounts", ""].flatMap fun e =>
      (pages ++ ["MT", "/secret", ""]).flatMap fun p => [true, false].map fun o => one [own] o e p) ++
    ([[], ["null"], [own, own], [own ++ "/"], ["http://abastevo.com.br"], ["https://www.abastevo.com.br"], [""]] :
      List (List String)).map fun o => one o false "visit" "home").toArray

def vectors : List Vectors :=
  [ ⟨"community/usage-step", ["B-BR-USAGE-02"], stepCases⟩,
    ⟨"community/usage-recorder", ["B-BR-USAGE-01", "B-BR-USAGE-03"], recorderCases⟩,
    ⟨"community/usage-window", ["B-BR-USAGE-04"], windowCases⟩,
    ⟨"community/usage-pool", ["B-BR-USAGE-07"], poolCases⟩,
    ⟨"community/usage-web", ["B-BR-USAGE-06"], webCases⟩ ]

end Abastevo.CommunityUsage
