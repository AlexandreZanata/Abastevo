import Abastevo.Kernel.Contract

/-!
Fiscal operations (`docs/enterprise/fiscal/operations.md`): the switch, the places of a journal read, the
health signals, the operator process and the lookups that stay after a suspension.
-/

namespace Abastevo.Fis4Operations

open Lean

/-! ### The switch (B-BR-FIS-190) -/

/-- What an environment variable holds, without the spaces around it. -/
def trimmed (text : String) : String :=
  String.ofList ((text.toList.dropWhile Char.isWhitespace).reverse.dropWhile Char.isWhitespace).reverse

inductive Switch | opened | closed | refused
  deriving DecidableEq, Repr
def Switch.code : Switch → String | opened => "open" | closed => "closed" | refused => "refused"

inductive Env | development | staging | production
  deriving DecidableEq, Repr
namespace Env
def all : List Env := [.development, .staging, .production]
def code : Env → String | development => "development" | staging => "staging" | production => "production"
end Env

/-- `loadFiscalEnabled`. `named` is the environment as it was written, `env` is what the process understood: an absent
name also means development to everything else. An empty value is the same as an absent one. -/
def loadSwitch (raw named : String) (env : Env) (enterprise : Bool) : Switch :=
  if trimmed raw = "false" then .closed
  else if trimmed raw = "true" then if enterprise then .opened else .refused
  else if trimmed raw = "" then
    if enterprise && env = .development && trimmed named = "development" then .opened else .closed
  else .refused

/-- Absent: open only with development written out and Empresas on. An unnamed environment stays closed. -/
@[rule "B-BR-FIS-190"]
theorem absent_opens_only_named_development (named : String) (env : Env) (enterprise : Bool) :
    loadSwitch "" named env enterprise = .opened ↔
      enterprise = true ∧ env = .development ∧ trimmed named = "development" := by
  have e : trimmed "" = "" := by decide +kernel
  simp [loadSwitch, e, and_assoc]

@[rule "B-BR-FIS-190"]
theorem absent_never_stops_the_process (named : String) (env : Env) (enterprise : Bool) :
    loadSwitch "" named env enterprise ≠ .refused := by
  have e : trimmed "" = "" := by decide +kernel
  simp only [loadSwitch, e]; simp; split <;> simp

/-- An unnamed environment, staging and production are closed when nothing opens the switch. -/
@[rule "B-BR-FIS-190"]
theorem other_environments_stay_closed (env : Env) (enterprise : Bool) :
    loadSwitch "" "" .development enterprise = .closed ∧
      (env ≠ .development → ∀ named, loadSwitch "" named env enterprise = .closed) := by
  have e : trimmed "" = "" := by decide +kernel
  constructor
  · simp [loadSwitch, e]
  · intro h named; simp [loadSwitch, e, h]

/-- `false` closes everywhere, development included. -/
@[rule "B-BR-FIS-190"]
theorem false_closes_everywhere (named : String) (env : Env) (enterprise : Bool) :
    loadSwitch "false" named env enterprise = .closed := by
  have e : trimmed "false" = "false" := by decide +kernel
  simp [loadSwitch, e]

/-- `true` opens where Empresas is on and refuses to start without it. -/
@[rule "B-BR-FIS-190"]
theorem true_requires_the_company_surface (named : String) (env : Env) :
    loadSwitch "true" named env true = .opened ∧ loadSwitch "true" named env false = .refused := by
  have e : trimmed "true" = "true" := by decide +kernel
  simp [loadSwitch, e]

/-- Anything else stops the process, and nothing opens Fiscal without Empresas. -/
@[rule "B-BR-FIS-190"]
theorem anything_else_refuses_to_start (raw named : String) (env : Env) (enterprise : Bool)
    (h : trimmed raw ≠ "" ∧ trimmed raw ≠ "true" ∧ trimmed raw ≠ "false") :
    loadSwitch raw named env enterprise = .refused := by simp [loadSwitch, h]

@[rule "B-BR-FIS-190"]
theorem open_means_the_company_surface_is_on (raw named : String) (env : Env) (enterprise : Bool)
    (h : loadSwitch raw named env enterprise = .opened) : enterprise = true := by
  cases enterprise with
  | true => rfl
  | false =>
    exfalso; simp only [loadSwitch, Bool.false_and, Bool.false_eq_true, ↓reduceIte] at h
    split at h
    · contradiction
    · split at h
      · contradiction
      · split at h <;> contradiction

/-! ### Places of a journal read (B-BR-FIS-192) -/

def perCompany : Nat := 2
def inProcess : Nat := 6

/-- The company of each read in progress. -/
abbrev Held := List String

/-- `ReadSlots.enter` when nobody can wait any longer. -/
def enter (h : Held) (company : String) : Option Held :=
  if h.count company < perCompany ∧ h.length < inProcess then some (company :: h) else none
def leave (h : Held) (company : String) : Held := h.erase company

inductive Ask | enter (company : String) | leave (company : String)

def serve (h : Held) : Ask → Held
  | .enter c => (enter h c).getD h
  | .leave c => leave h c

def Bounded (h : Held) : Prop := h.length ≤ inProcess ∧ ∀ c, h.count c ≤ perCompany

theorem serve_bounded (h : Held) (a : Ask) (b : Bounded h) : Bounded (serve h a) := by
  cases a with
  | enter c =>
    by_cases ok : h.count c < perCompany ∧ h.length < inProcess
    · simp only [serve, enter, ok, and_self, ↓reduceIte, Option.getD_some]
      refine ⟨by simp only [List.length_cons]; omega, fun d => ?_⟩
      have := b.2 d
      by_cases e : c = d
      · subst e; simp only [List.count_cons_self]; omega
      · rw [List.count_cons_of_ne (by simpa using e)]; exact this
    · simp only [serve, enter, ok, ↓reduceIte, Option.getD_none]; exact b
  | leave c =>
    refine ⟨Nat.le_trans (List.length_erase_le ..) b.1, fun d => Nat.le_trans ?_ (b.2 d)⟩
    exact (List.erase_sublist ..).count_le d

/-- Whatever arrives and leaves, one company never holds more than two places and the process never more than six. -/
@[rule "B-BR-FIS-192"]
theorem places_are_bounded (asks : List Ask) : Bounded (asks.foldl serve []) := by
  have all (h : Held) (b : Bounded h) : Bounded (asks.foldl serve h) := by
    induction asks generalizing h with
    | nil => exact b
    | cons a rest ih => exact ih _ (serve_bounded h a b)
  exact all [] ⟨by simp, by simp⟩

/-- A company that uses all its places does not take those of another one, while the process has places. -/
@[rule "B-BR-FIS-192"]
theorem a_full_company_does_not_stop_another (h : Held) (c : String) (free : h.count c = 0)
    (room : h.length < inProcess) :
    enter h c = some (c :: h) := by simp [enter, free, room, perCompany]

/-- A read that ends gives its place back. -/
@[rule "B-BR-FIS-192"]
theorem a_finished_read_gives_the_place_back (h : Held) (c : String) (b : Bounded h) (m : c ∈ h) :
    (enter (leave h c) c).isSome = true := by
  have one := List.length_erase_of_mem m
  have pos : 0 < h.length := List.length_pos_of_mem m
  have cnt : (h.erase c).count c = h.count c - 1 := List.count_erase_self
  have some_ : 0 < h.count c := List.count_pos_iff.mpr m
  have := b.1; have := b.2 c
  have ok : (leave h c).count c < perCompany ∧ (leave h c).length < inProcess := by
    simp only [leave, cnt, one]; omega
  simp [enter, ok]

/-! ### Health signals (B-BR-FIS-195) -/

/-- Every signal in its order. Only an abandoned reservation calls nobody. -/
def signals : List (String × Bool) := [("nfe_review", true), ("nfe_stuck", true), ("dps_review", true),
    ("dps_stuck", true),
  ("event_review", true), ("event_stuck", true), ("billing_unmatched", true), ("billing_unsettled", true),
  ("billing_overdue", true), ("billing_rejected", true), ("billing_abandoned", false)]

inductive Verdict | quiet | alert (detail : List (String × Int)) | broken
  deriving DecidableEq, Repr

/-- The signals that need a person and have cases. -/
def openCases (found : List (String × Int)) : List (String × Int) :=
  (found.zip signals).filterMap fun (f, s) => if s.2 && 0 < f.2 then some f else none

def attention (enabled : Bool) (found : List (String × Int)) : Verdict :=
  if !enabled then .quiet
  else if found.map (·.1) = signals.map (·.1) ∧ found.all (0 ≤ ·.2) then
    if openCases found = [] then .quiet else .alert (openCases found)
  else .broken

@[rule "B-BR-FIS-195"]
theorem eleven_signals : signals.length = 11 ∧ (signals.map (·.1)).Nodup ∧
    signals.filter (!·.2) = [("billing_abandoned", false)] := by decide +kernel

/-- An answer with other signals, another order or fewer rows is a failed check, never a quiet one. -/
@[rule "B-BR-FIS-195"]
theorem other_signals_are_a_failed_check (found : List (String × Int)) (h : found.map (·.1) ≠ signals.map (·.1)) :
    attention true found = .broken := by simp [attention, h]

/-- An alert names only signals that need a person, each with its number of cases. -/
@[rule "B-BR-FIS-195"]
theorem an_alert_names_only_open_cases (found : List (String × Int)) (detail : List (String × Int))
    (h : attention true found = .alert detail) : detail ≠ [] ∧ ∀ d ∈ detail, d ∈ found ∧ 0 < d.2 := by
  simp only [attention, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
  split at h
  · split at h
    · contradiction
    · rename_i ne
      injection h with h; subst h
      refine ⟨ne, fun d m => ?_⟩
      simp only [openCases, List.mem_filterMap] at m
      obtain ⟨⟨f, s⟩, z, e⟩ := m
      split at e
      · rename_i c; injection e with e; subst e
        exact ⟨(List.of_mem_zip z).1, by simp at c; exact c.2⟩
      · contradiction
  · contradiction

/-- Abandoned reservations alone never call anybody. -/
@[rule "B-BR-FIS-195"]
theorem abandoned_never_alerts (cases_ : Nat) :
    attention true (signals.map fun s => (s.1, if s.2 then 0 else (cases_ : Int))) = .quiet := by
  simp [attention, signals, openCases]

/-! ### The operator command (B-BR-FIS-240) -/

/-- The three switches, exactly as they must be written. -/
def switched (mode env fiscal : String) : Bool :=
  mode = "synthetic-loopback" && env = "development" && fiscal = "true"

/-- A part of an IPv4 address: 0 to 255, without a leading zero. -/
def octet (part : List Char) : Option Nat :=
  if part = [] ∨ 3 < part.length ∨ !part.all Char.isDigit ∨ (part.length ≠ 1 ∧ part.head? = some '0') then none
  else
    let n := part.foldl (fun n c => n * 10 + (c.toNat - '0'.toNat)) 0
    if n ≤ 255 then some n else none

def cut (sign : Char) (text : List Char) : List (List Char) :=
  text.foldr (fun c parts => if c = sign then [] :: parts else match parts with
    | first :: rest => (c :: first) :: rest
    | [] => [[c]]) [[]]

/-- A literal loopback address, never a name or a socket. -/
def loopback (host : String) : Bool :=
  host = "::1" ||
    match (cut '.' host.toList).map octet with
    | [some 127, some _, some _, some _] => true
    | _ => false

/-- `localDatabase`: the host and every alternative. -/
def localDatabase (hosts : List String) : Bool := !hosts.isEmpty && hosts.all loopback

/-- Without the three exact switches the command only says that it is off: exit 3, whatever it was asked. -/
def exitCode (mode env fiscal : String) (args : List String) : Nat :=
  if args = ["-h"] ∨ args = ["-help"] then 0
  else if !switched mode env fiscal then 3
  else match args with
    -- no company, no address and no key was given in these cases
    | ["run"] | ["run", "-once"] => 1
    | ["authority", "-outcome", outcome] => if ["authorized", "rejected", "late", "lost"].contains outcome then 0 else 1
    | _ => 2

@[rule "B-BR-FIS-240"]
theorem off_unless_all_three_are_exact (mode env fiscal : String) (args : List String)
    (h : args ≠ ["-h"] ∧ args ≠ ["-help"])
    (off : mode ≠ "synthetic-loopback" ∨ env ≠ "development" ∨ fiscal ≠ "true") :
    exitCode mode env fiscal args = 3 := by
  have s : switched mode env fiscal = false := by
    simp only [switched, Bool.and_eq_false_iff, decide_eq_false_iff_not]
    rcases off with o | o | o <;> simp [o]
  simp [exitCode, h, s]

/-- One alternative that is not a loopback literal is enough to refuse the database. -/
@[rule "B-BR-FIS-240"]
theorem every_host_must_be_loopback (hosts : List String) (host : String) (m : host ∈ hosts)
    (h : loopback host = false) : localDatabase hosts = false := by
  simp only [localDatabase, Bool.and_eq_false_iff, List.all_eq_false]
  exact .inr ⟨host, m, by simp [h]⟩

/-- Names, sockets, private and public addresses are all refused. -/
@[rule "B-BR-FIS-240"]
theorem no_name_and_no_other_network : ["", "localhost", "db.example.com", "/run/postgresql", "10.0.0.1", "192.168.0.1",
    "0.0.0.0", "126.255.255.255", "128.0.0.1", "127.0.0", "127.0.0.01", "127.0.0.256",
        "::2"].all (!loopback ·) = true := by
  decide +kernel

/-! ### Bounded polling (B-BR-FIS-241) -/

/-- `ProcessJournal.Due`: open attempts after a cursor, in order, at most one page. Zero is no cursor. -/
def due (jobs : List Nat) (after limit : Nat) : List Nat := (jobs.filter (after < ·)).take limit

/-- The pages of `Process.Once`: the cursor is the last attempt of a full page. -/
def pages (jobs : List Nat) (limit : Nat) : Nat → Nat → List (List Nat)
  | 0, _ => []
  | rounds + 1, after =>
    let page := due jobs after limit
    if page.length < limit then [page] else page :: pages jobs limit rounds (page.getLastD after)

theorem sorted_filter_drop (v : List Nat) (sorted : v.Pairwise (· < ·)) (n : Nat) (hn : n < v.length) :
    v.filter (v[n] < ·) = v.drop (n + 1) := by
  induction v generalizing n with
  | nil => simp at hn
  | cons x rest ih =>
    have p := List.pairwise_cons.mp sorted
    cases n with
    | zero =>
      simp only [List.getElem_cons_zero, List.drop_succ_cons, List.drop_zero, List.filter_cons, Nat.lt_irrefl,
          decide_false,
        Bool.false_eq_true, ↓reduceIte]
      exact List.filter_eq_self.mpr fun y m => by simpa using p.1 y m
    | succ n =>
      have small : n < rest.length := by simpa using hn
      have low := p.1 rest[n] (List.getElem_mem small)
      have no : ¬rest[n] < x := by omega
      simp only [List.getElem_cons_succ, List.drop_succ_cons, List.filter_cons, no, decide_false, Bool.false_eq_true,
          ↓reduceIte]
      exact ih p.2 n small

theorem pages_cover (jobs : List Nat) (sorted : jobs.Pairwise (· < ·)) (limit : Nat) (l : 0 < limit)
    (rounds after : Nat)
    (enough : (jobs.filter (after < ·)).length < rounds) :
    (pages jobs limit rounds after).flatten = jobs.filter (after < ·) := by
  induction rounds generalizing after with
  | zero => omega
  | succ rounds ih =>
    simp only [pages]
    split
    · rename_i short
      simp only [due, List.length_take] at short
      simp only [due, List.flatten_cons, List.flatten_nil, List.append_nil]
      exact List.take_of_length_le (by omega)
    · rename_i full
      have s := sorted.filter (after < ·)
      have len : limit ≤ (jobs.filter (after < ·)).length := by simp only [due, List.length_take] at full; omega
      have small : limit - 1 < (jobs.filter (after < ·)).length := by omega
      have last : (due jobs after limit).getLastD after = (jobs.filter (after < ·))[limit - 1] := by
        rw [List.getLastD_eq_getLast?, due, List.getLast?_take, List.getElem?_eq_getElem small]
        simp [show limit ≠ 0 by omega]
      have beyond : jobs.filter ((jobs.filter (after < ·))[limit - 1] < ·) = (jobs.filter (after < ·)).drop limit := by
        have big := (List.mem_filter.mp (List.getElem_mem small)).2
        have a := sorted_filter_drop _ s (limit - 1) small
        rw [List.filter_filter, show limit - 1 + 1 = limit by omega] at a
        rw [← a]; apply List.filter_congr; intro x _
        simp only [decide_eq_true_eq] at big
        by_cases c : (jobs.filter (after < ·))[limit - 1] < x <;> simp [c]; omega
      rw [List.flatten_cons, last, ih _ (by rw [beyond, List.length_drop]; omega), beyond, due, List.take_append_drop]

/-- One pass visits every open attempt exactly once and in order, however many fail on the way. -/
@[rule "B-BR-FIS-241"]
theorem every_attempt_is_visited_once (jobs : List Nat) (sorted : jobs.Pairwise (· < ·)) (real : ∀ j ∈ jobs, 0 < j)
    (limit : Nat) (l : 0 < limit) : (pages jobs limit (jobs.length + 1) 0).flatten = jobs := by
  have all : jobs.filter (0 < ·) = jobs := List.filter_eq_self.mpr fun j m => by simpa using real j m
  rw [pages_cover jobs sorted limit l _ 0 (by rw [all]; omega), all]

/-- No round reads more than one page. -/
@[rule "B-BR-FIS-241"]
theorem a_round_is_bounded (jobs : List Nat) (limit rounds after : Nat) :
    ∀ page ∈ pages jobs limit rounds after, page.length ≤ limit := by
  induction rounds generalizing after with
  | zero => simp [pages]
  | succ rounds ih =>
    have short : (due jobs after limit).length ≤ limit := by simp only [due, List.length_take]; omega
    intro page m
    simp only [pages] at m; split at m
    · simp at m; exact m ▸ short
    · rcases List.mem_cons.mp m with rfl | m
      · exact short
      · exact ih _ page m

/-- What happened with one attempt. -/
inductive Fate
  | waiting | busy | conflict | denied | forbidden | failed | signed | matched | rejected | uncertain | review
  deriving DecidableEq, Repr
namespace Fate
def all : List Fate := [.waiting, .busy, .conflict, .denied, .forbidden, .failed, .signed, .matched, .rejected,
    .uncertain, .review]
def code : Fate → String
  | waiting => "waiting" | busy => "busy" | conflict => "conflict" | denied => "denied" | forbidden => "forbidden"
  | failed => "failed" | signed => "SIGNED" | matched => "MATCHED" | rejected => "REJECTED" | uncertain => "UNCERTAIN"
  | review => "REVIEW"
def stepped (f : Fate) : Bool := [signed, matched, rejected, uncertain, review].contains f
end Fate

structure Counts where
  (seen waiting busy stepped refused failed matched rejected uncertain review : Nat)
  deriving DecidableEq, Repr

def tally (fates : List Fate) : Counts where
  seen := fates.length
  waiting := fates.count .waiting
  busy := fates.countP fun f => f = .busy || f = .conflict
  stepped := fates.countP Fate.stepped
  refused := fates.countP fun f => f = .denied || f = .forbidden
  failed := fates.count .failed
  matched := fates.count .matched
  rejected := fates.count .rejected
  uncertain := fates.count .uncertain
  review := fates.count .review

/-- Every attempt that was seen is counted in exactly one way, so a failure hides nothing. -/
@[rule "B-BR-FIS-241"]
theorem every_attempt_is_counted_once (fates : List Fate) :
    let c := tally fates
    c.seen = c.waiting + c.busy + c.stepped + c.refused + c.failed := by
  induction fates with
  | nil => rfl
  | cons f rest ih =>
    simp only [tally, List.length_cons, List.count_cons, List.countP_cons] at *
    cases f <;> simp [Fate.stepped] at * <;> omega

/-! ### Lookup only (B-BR-FIS-243)

The three theorems of this part carry no mark: they are about what may happen to a sent document. Which company may
still do it, the heart of the rule, is decided in the database and held by a test there. -/

inductive Stage | reserved | signing | signed | sending | checking | uncertain | matched | rejected | review | abandoned
  deriving DecidableEq, Repr
namespace Stage
def all : List Stage := [.reserved, .signing, .signed, .sending, .checking, .uncertain, .matched, .rejected, .review,
    .abandoned]
def code : Stage → String
  | reserved => "RESERVED" | signing => "SIGNING" | signed => "SIGNED" | sending => "SENDING" | checking => "CHECKING"
  | uncertain => "UNCERTAIN" | matched => "MATCHED" | rejected => "REJECTED" | review => "REVIEW"
  | abandoned => "ABANDONED"
/-- The single submission was already committed. -/
def sent : Stage → Bool
  | sending | checking | uncertain | matched | rejected | review => true
  | _ => false
def index (s : Stage) : Nat := all.idxOf s
end Stage

def valid (s : Stage) (checks : Nat) : Bool :=
  checks ≤ 6 && match s with
    | .reserved | .signing | .signed | .sending | .rejected | .abandoned => checks = 0
    | .checking => 0 < checks
    | .matched | .uncertain => true
    | .review => 3 ≤ checks

/-- `dispatch.CanAppend`. -/
def canAppend (s t : Stage) (checks : Nat) : Bool :=
  valid s checks && match s, t with
    | .reserved, .signing | .reserved, .abandoned | .signing, .signing | .signing, .signed | .signing, .abandoned
    | .signed, .sending | .signed, .abandoned => true
    | .sending, .matched | .sending, .rejected | .sending, .uncertain | .sending, .checking => true
    | .checking, .matched | .checking, .uncertain => true
    | .checking, .checking | .uncertain, .checking => checks < 3
    | .checking, .review | .uncertain, .review => 3 ≤ checks
    | .review, .checking => checks < 6
    | _, _ => false

inductive Next | sign | submit | lookup | escalate | stop | wait | refused
  deriving DecidableEq, Repr
def Next.code : Next → String
  | sign => "SIGN" | submit => "SUBMIT" | lookup => "LOOKUP" | escalate => "ESCALATE" | stop => "STOP" | wait => "WAIT"
  | refused => "refused"

/-- `dispatch.Next`, in seconds since the last step. -/
def next (s : Stage) (checks waited : Nat) : Next :=
  if !valid s checks then .refused
  else match s with
    | .reserved => .sign
    | .signed => .submit
    | .matched | .rejected | .review | .abandoned => .stop
    | s => if waited < 60 * 2 ^ min checks 3 then .wait
      else if s = .signing then .sign
      else if 3 ≤ checks then .escalate else .lookup

/-- After the submission nothing that the journal accepts signs, sends or abandons again, in any number of steps. -/
theorem a_sent_document_stays_sent (start : Stage) (h : start.sent = true) (path : List (Stage × Nat))
    (ok : (path.foldl (fun (r : Stage × Bool) (e : Stage × Nat) => (e.1, r.2 && canAppend r.1 e.1 e.2)) (start,
        true)).2 = true) :
    ∀ e ∈ path, e.1.sent = true := by
  have false_stays (path : List (Stage × Nat)) (s : Stage) :
      (path.foldl (fun (r : Stage × Bool) (e : Stage × Nat) => (e.1, r.2 && canAppend r.1 e.1 e.2)) (s,
          false)).2 = false := by
    induction path generalizing s with
    | nil => rfl
    | cons e rest ih => simpa using ih e.1
  induction path generalizing start with
  | nil => simp
  | cons e rest ih =>
    obtain ⟨t, k⟩ := e
    simp only [List.foldl_cons, Bool.true_and] at ok
    by_cases c : canAppend start t k = true
    · have s : t.sent = true := by
        cases start <;> simp [Stage.sent] at h <;> cases t <;> simp [canAppend, Stage.sent] at c ⊢
      rw [c] at ok
      intro x m
      rcases List.mem_cons.mp m with rfl | m
      · exact s
      · exact ih t s ok x m
    · rw [Bool.not_eq_true] at c; rw [c, false_stays] at ok; contradiction

/-- The next action of a sent document is a lookup, a person or nothing: never a signature and never a submission. -/
theorem a_sent_document_is_only_looked_up (s : Stage) (checks waited : Nat) (h : s.sent = true) :
    next s checks waited ≠ .sign ∧ next s checks waited ≠ .submit := by
  simp only [next]
  split
  · simp
  · cases s <;> simp only [Stage.sent, Bool.false_eq_true] at h ⊢ <;> try decide
    all_goals
      simp only [reduceCtorEq, ↓reduceIte]
      by_cases w : waited < 60 * 2 ^ min checks 3 <;> by_cases c : 3 ≤ checks <;>
        simp only [w, c, ↓reduceIte] <;> decide

/-- A document that was not sent has no lookup to finish. -/
theorem an_unsent_document_has_no_lookup (s : Stage) (checks waited : Nat) (h : s.sent = false) :
    next s checks waited ≠ .lookup ∧ ∀ k, canAppend s .checking k = false := by
  constructor
  · simp only [next]
    split
    · simp
    · cases s <;> simp [Stage.sent] at h ⊢; split <;> simp
  · intro k; cases s <;> simp [Stage.sent, canAppend] at h ⊢

/-! ### Cases -/

def switchCases : Array Json := Id.run do
  let mut out := #[]
  for raw in ["", " ", "true", "false", " true\t", "false\n", "TRUE", "1", "yes", "tru e"] do
    for (env, named) in ([(.development, ""), (.development, "development"), (.development, " development "),
        (.staging, "staging"),
        (.production, "production"), (.staging, "development")] : List (Env × String)) do
      for enterprise in [true, false] do
        out := out.push (vector
          (Json.mkObj [("raw", raw), ("named", named), ("env", env.code), ("enterprise", enterprise)])
          (loadSwitch raw named env enterprise).code)
  return out

/-- Scripts of `+company` and `-company`. A read that did not enter does not leave. -/
def slotCases : Array Json := Id.run do
  let mut out := #[]
  let scripts : List (List String) := [["+a", "+a", "+a"], ["+a", "+a", "+b", "+c", "+d", "+e", "+f"],
    ["+a", "+a", "+b", "+b", "+c", "+c", "+d", "-a", "+d", "+a", "+d"], ["+a", "-a", "+a", "+a", "+a", "-a", "+a"],
    ["+a", "+b", "+c", "+d", "+e", "+f", "+g", "-c", "+g", "+a"], ["+a", "+a", "-a", "-a", "+b", "+a", "+a", "+a"]]
  let extra := (List.range 40).map fun i => (List.range 24).map fun k =>
    let n := (i * 7919 + k * k * 31 + k * 17 + i * k * 13) % 100
    (if n % 3 = 2 then "-" else "+") ++ ["a", "b", "c", "d"].getD (n / 3 % 4) "a"
  for script in scripts ++ extra do
    let mut h : Held := []
    let mut answers : List String := []
    for ask in script do
      let c := (ask.drop 1).toString
      if ask.startsWith "+" then
        match enter h c with
        | some n => h := n; answers := answers ++ ["in"]
        | none => answers := answers ++ ["busy"]
      else if h.contains c then
        h := leave h c; answers := answers ++ ["out"]
      else answers := answers ++ ["none"]
    out := out.push (vector (Json.mkObj [("asks", toJson script)]) (Json.mkObj [("answers", toJson answers),
        ("held", h.length)]))
  return out

def verdictJson : Verdict → Json
  | .quiet => Json.mkObj [("firing", false), ("detail", ""), ("broken", false)]
  | .alert d => Json.mkObj [("firing", true), ("detail", ",".intercalate (d.map fun x => s!"{x.1}={x.2}")),
      ("broken", false)]
  | .broken => Json.mkObj [("firing", false), ("detail", ""), ("broken", true)]

def healthCases : Array Json := Id.run do
  let mut out := #[]
  let names := signals.map (·.1)
  let zero := names.map fun n => (n, (0 : Int))
  let mut answers : List (List (String × Int)) := [zero, [], zero.take 10, zero.reverse, zero ++ [("other", 0)],
    names.map fun n => (n, 1), names.map fun n => (n, -1)]
  for i in List.range 11 do
    let more : List (List (String × Int)) := [names.zipIdx.map fun (n, k) => (n, if k = i then 3 else 0),
      names.zipIdx.map fun (n, k) => (n, if k = i then -1 else 2),
          names.zipIdx.map fun (n, k) => (if k = i then "new" else n, 1),
      names.zipIdx.map fun (n, k) => (n, if k ≤ i then 0 else (k : Int) * 7)]
    answers := answers ++ more
  for found in answers do
    for enabled in [true, false] do
      out := out.push (vector
        (Json.mkObj [("enabled", enabled), ("names", toJson (found.map (·.1))), ("cases", toJson (found.map (·.2)))])
        (verdictJson (attention enabled found)))
  return out

def commandCases : Array Json := Id.run do
  let mut out := #[]
  let on := ("synthetic-loopback", "development", "true")
  for (mode, env, fiscal) in [on, ("", "development", "true"), ("true", "development", "true"),
      ("synthetic-loopback ", "development", "true"),
      ("synthetic-loopback", "", "true"), ("synthetic-loopback", "staging", "true"),
          ("synthetic-loopback", "production", "true"),
      ("synthetic-loopback", "Development", "true"), ("synthetic-loopback", "development", ""),
          ("synthetic-loopback", "development", "false"),
      ("synthetic-loopback", "development", "1"), ("", "", "")] do
    for args in [["run"], ["run", "-once"], [], ["run", "-x"], ["authority"], ["authority", "-outcome", "odd"],
        ["reserve"], ["-h"],
        ["authority", "-outcome"], ["authority", "-listen", "127.0.0.1:0"],
            ["authority", "-outcome", "late", "-outcome", "late"],
        ["authority", "-outcome", "late", "-listen", "0.0.0.0:0"]] do
      out := out.push (vector (Json.mkObj [("mode", mode), ("env", env), ("fiscal", fiscal), ("args", toJson args)])
        (exitCode mode env fiscal args))
  return out

def hostCases : Array Json := Id.run do
  let mut out := #[]
  for hosts in [["127.0.0.1"], ["::1"], ["127.255.0.9"], ["127.0.0.1", "::1"], ["localhost"], ["db.example.com"],
      ["/run/postgresql"],
      ["10.0.0.1"], ["192.168.0.1"], ["0.0.0.0"], ["126.255.255.255"], ["128.0.0.1"], ["127.0.0"], ["127.0.0.01"],
          ["127.0.0.256"],
      ["::2"], ["127.0.0.1", "10.0.0.1"], ["10.0.0.1", "127.0.0.1"], ["127.0.0.1", "127.0.0.2", "localhost"],
          ["127.0.0.0"], ["127.1"]] do
    out := out.push (vector (Json.mkObj [("hosts", toJson hosts)]) (localDatabase hosts))
  return out

def countsJson (c : Counts) : Json := toJson [c.seen, c.waiting, c.busy, c.stepped, c.refused, c.failed, c.matched,
    c.rejected,
  c.uncertain, c.review]

def processCases : Array Json := Id.run do
  let mut out := #[]
  for n in [0, 1, 2, 3, 4, 5, 7, 19, 20, 21, 40, 41] do
    for limit in [1, 2, 3, 20, 100] do
      let jobs := (List.range n).map fun i => 3 * i + 1
      let fates := jobs.map fun j => Fate.all.getD ((j * 5 + n + limit) % 11) .waiting
      out := out.push (vector (Json.mkObj [("jobs", toJson jobs), ("fates", toJson (fates.map Fate.code)),
          ("batch", limit)])
        (Json.mkObj [("pages", toJson (pages jobs limit (n + 1) 0)), ("counts", countsJson (tally fates))]))
  return out

/-- The waits around each limit of the automatic lookups. -/
def lookupCases : Array Json := Id.run do
  let mut out := #[]
  for s in Stage.all do
    for checks in ([0, 1, 2, 3, 6, 7] : List Nat) do
      for waited in ([0, 59, 60, 119, 120, 239, 240, 479, 480] : List Nat) do
        if s.sent || waited == 0 || waited == 60 then
          out := out.push (vector (Json.mkObj [("stage", s.code), ("checks", checks), ("waited", waited)])
            (Json.mkObj [("sent", s.sent), ("next", (next s checks waited).code),
              ("to", toJson ((Stage.all.filter (canAppend s · checks)).map Stage.code))]))
  return out

def vectors : List Vectors := [
  ⟨"fis4/fiscal-switch", ["B-BR-FIS-190"], switchCases⟩,
  ⟨"fis4/read-slots", ["B-BR-FIS-192"], slotCases⟩,
  ⟨"fis4/fiscal-health", ["B-BR-FIS-195"], healthCases⟩,
  ⟨"fis4/operator-command", ["B-BR-FIS-240"], commandCases⟩,
  ⟨"fis4/operator-database", ["B-BR-FIS-240"], hostCases⟩,
  ⟨"fis4/operator-process", ["B-BR-FIS-241"], processCases⟩,
  ⟨"fis4/lookup-only", ["B-BR-FIS-243"], lookupCases⟩]

end Abastevo.Fis4Operations
