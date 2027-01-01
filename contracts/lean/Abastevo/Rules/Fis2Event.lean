import Abastevo.Kernel.Contract

/-! Events of a goods document: cancellation, correction letter, substitution, and the disposal of unused
numbers (`docs/enterprise/fiscal/nfe-events.md`). Model of `event.Admit` and `event.Dispose`.
Times are Unix seconds. The issuer lives at UTC-4 the whole year. -/

namespace Abastevo.Fis2Event

open Lean

/-! ### The civil month in Mato Grosso -/

def day : Int := 86400
def offset : Int := 4 * 3600

/-- Months since year 0 of the local day of an instant. -/
def monthOf (t : Int) : Nat :=
  let z := ((t - offset) / day + 719468).toNat
  let doe := z % 146097
  let yoe := (doe - doe / 1460 + doe / 36524 - doe / 146096) / 365
  let doy := doe - (365 * yoe + yoe / 4 - yoe / 100)
  let mp := (5 * doy + 2) / 153
  let m := if mp < 10 then mp + 3 else mp - 9
  (yoe + z / 146097 * 400 + (if m ≤ 2 then 1 else 0)) * 12 + (m - 1)

/-- The first instant of a local month. -/
def monthStart (m : Nat) : Int :=
  let mo := m % 12 + 1
  let y := if mo ≤ 2 then m / 12 - 1 else m / 12
  let doy := (153 * (if 2 < mo then mo - 3 else mo + 9) + 2) / 5
  let doe := y % 400 * 365 + y % 400 / 4 - y % 400 / 100 + doy
  ((y / 400 * 146097 + doe : Nat) - 719468 : Int) * day + offset

/-! ### Rules, facts and texts -/

inductive Fact | unknown | yes | no
  deriving DecidableEq, Repr

inductive Kind | letter | cancel | replace | other
  deriving DecidableEq, Repr

def Kind.code : Kind → String
  | letter => "110110" | cancel => "110111" | replace => "110112" | other => "110140"

inductive Doc | goods | retail
  deriving DecidableEq, Repr

def Doc.code : Doc → String
  | goods => "55" | retail => "65"

/-- What is not admitted, in the words of the code. -/
inductive Refusal
  | unreviewed | badKey | badState | badTime | late | badSequence | badText | forbidden | unreviewedField
  | lost | badSubstitute | badRange
  deriving DecidableEq, Repr

def Refusal.code : Refusal → String
  | unreviewed => "NO_REVIEWED_RULE" | badKey => "IDENTITY" | badState => "STATE_NOT_CONFIRMED" | badTime => "TIME"
  | late => "TERM_EXPIRED" | badSequence => "SEQUENCE" | badText => "TEXT" | forbidden => "FORBIDDEN_FIELD"
  | unreviewedField => "FIELD_NOT_REVIEWED" | lost => "EARLIER_CORRECTION_MISSING" | badSubstitute => "SUBSTITUTE"
  | badRange => "NUMBER_RANGE"

/-- The human decision behind a rule. -/
structure Review where
  named : Bool
  reviewed : Int
  from_ : Int
  until_ : Int
  deriving Repr

def Review.active (r : Review) (now : Int) : Bool :=
  r.named && decide (r.reviewed ≤ now) && decide (r.from_ ≤ now) && decide (now < r.until_)

abbrev Path := List String

structure Rule where
  kind : Kind
  doc : Doc
  window : Int
  maxSequence : Int
  fields : List Path
  review : Review
  deriving Repr

/-- `limit`: the national term in seconds and the highest sequence. No entry means never. -/
def ceiling : Kind → Doc → Option (Int × Int)
  | .cancel, .goods => some (24 * 3600, 1)
  | .cancel, .retail => some (30 * 60, 1)
  | .replace, .retail => some (168 * 3600, 1)
  | .letter, .goods => some (720 * 3600, 20)
  | _, _ => none

def Rule.valid (r : Rule) (k : Kind) (now : Int) : Bool :=
  match ceiling k r.doc with
  | none => false
  | some (window, sequence) =>
    decide (r.kind = k) && decide (0 < r.window) && decide (r.window ≤ window) && decide (0 < r.maxSequence) &&
      decide (r.maxSequence ≤ sequence) && r.review.active now

/-- `Text`: printable Latin-1 without outer spaces, from `low` to `high` characters. -/
def printable (c : Char) : Bool :=
  let n := c.toNat
  decide (32 ≤ n) && decide (n ≤ 126) || decide (161 ≤ n) && decide (n ≤ 255) && n != 173

def text (s : String) (low high : Nat) : Bool :=
  let l := s.toList
  l.all printable && l.head? != some ' ' && l.getLast? != some ' ' && decide (low ≤ l.length) &&
    decide (l.length ≤ high)

/-- The parts of an access key that a decision reads. -/
structure Key where
  issuer : Nat
  doc : Doc
  /-- Month of the issue inside the century. -/
  month : Nat
  number : Nat
  /-- `false` is the offline contingency. -/
  normal : Bool
  deriving DecidableEq, Repr

structure Item where
  sku : String
  ncm : String
  quantity : Int
  price : String
  amount : Int
  inTotal : Bool
  deriving DecidableEq, Repr

structure Substance where
  total : Int
  icms : Int
  recipient : String
  items : List Item
  deriving DecidableEq, Repr

def Substance.same (s o : Substance) : Bool :=
  decide (0 < s.total) && decide (0 ≤ s.icms) && s.recipient != "" && !s.items.isEmpty && decide (s = o)

/-- A document as its last confirmed state shows it. -/
structure Document where
  key : Option Key
  protocol : Bool
  issued : Int
  authorizedAt : Int
  authorized : Fact
  substance : Substance
  deriving Repr

structure Original extends Document where
  circulated : Fact
  receivable : Fact
  blocked : Fact
  unanswered : Fact
  last : Int
  corrected : List Path
  deriving Repr

structure Request where
  kind : Kind
  sequence : Int
  at_ : Int
  /-- A whole second in the local offset. -/
  local_ : Bool
  reason : String
  corrections : List (Path × String)
  substitute : Option Document
  deriving Repr

/-! ### Correction letter -/

/-- Fields that no letter may touch. -/
def forbiddenPaths : List Path :=
  [["emit"], ["dest"], ["avulsa"], ["total"], ["cobr"], ["pag"], ["exporta"], ["det", "imposto"], ["det",
    "impostoDevol"],
   ["det", "prod", "detExport"], ["det", "prod", "qCom"], ["det", "prod", "vUnCom"], ["det", "prod", "vProd"],
   ["det", "prod", "qTrib"], ["det", "prod", "vUnTrib"], ["det", "prod", "vFrete"], ["det", "prod", "vSeg"],
   ["det", "prod", "vDesc"], ["det", "prod", "vOutro"], ["det", "prod", "indTot"], ["transp", "retTransp"],
   ["ide", "cUF"], ["ide", "cNF"], ["ide", "mod"], ["ide", "serie"], ["ide", "nNF"], ["ide", "dhEmi"], ["ide",
     "dhSaiEnt"],
   ["ide", "tpNF"], ["ide", "tpEmis"], ["ide", "cDV"], ["ide", "tpAmb"], ["ide", "finNFe"]]

def letterOf (c : Char) : Bool := 'a' ≤ c && c ≤ 'z' || 'A' ≤ c && c ≤ 'Z'

def segment (s : String) : Bool :=
  match s.toList with
  | [] => false
  | c :: rest => letterOf c && rest.all fun d => letterOf d || '0' ≤ d && d ≤ '9'

def wellFormed (p : Path) : Bool := decide (2 ≤ p.length) && decide (p.length ≤ 6) && p.all segment

def forbiddenPath (p : Path) : Bool :=
  !wellFormed p || forbiddenPaths.any fun f => f.isPrefixOf p || p.isPrefixOf f

/-- The corrected paths of a letter, or the first reason against it. -/
def readLetter (reviewed : List Path) : List Path → List (Path × String) → Except Refusal (List Path)
  | seen, [] => .ok seen
  | seen, (p, t) :: rest =>
    if forbiddenPath p then .error .forbidden
    else if ¬ p ∈ reviewed then .error .unreviewedField
    else if p ∈ seen ∨ ¬ text t 1 1000 then .error .badText
    else readLetter reviewed (seen ++ [p]) rest

def written (c : Path × String) : String := "/".intercalate c.1 ++ ": " ++ c.2

def letter (o : Original) (r : Request) (rule : Rule) : Except Refusal String :=
  if r.reason ≠ "" ∨ r.substitute.isSome ∨ r.corrections.isEmpty then .error .badText
  else match readLetter rule.fields [] r.corrections with
    | .error e => .error e
    | .ok fields =>
      if (o.last = 0) ≠ (o.corrected = []) ∨ ∃ p ∈ o.corrected, p ∉ fields then .error .lost
      else
        let all := "; ".intercalate (r.corrections.map written)
        if text all 15 1000 then .ok all else .error .badText

/-! ### Admission -/

def tolerance : Int := 5 * 60
def century : Nat := 1200

def ready (o : Original) (k : Kind) (d : Doc) : Bool :=
  decide (o.authorized = .yes) && o.protocol &&
    match k with
    | .cancel => decide (o.circulated = .no) && decide (o.blocked = .no) &&
        (decide (d = .retail) || decide (o.receivable = .no))
    | .replace => decide (o.unanswered = .yes) && decide (o.blocked = .no)
    | .letter => true
    | .other => false

/-- `covers`: the contingency document that takes the place of the original. -/
def covers (o : Original) (key : Key) (r : Request) : Bool :=
  match r.substitute with
  | none => false
  | some s =>
    match s.key with
    | none => false
    | some other =>
      decide (monthOf s.issued % century = other.month) && key.normal && !other.normal && decide (other ≠ key) &&
        decide (other.issuer = key.issuer) && decide (other.doc = key.doc) &&
        (decide (other.month = key.month) || decide (other.month = (monthOf o.issued - 1) % century)) &&
        decide (s.issued - o.issued ≤ 2 * 3600) && decide (o.issued - s.issued ≤ 2 * 3600) &&
        decide (s.authorized = .yes) && s.protocol && decide (s.issued - tolerance ≤ s.authorizedAt) &&
        decide (s.authorizedAt ≤ r.at_) && o.substance.same s.substance

/-- `Admit`: the text of the admitted event, or the first reason against it. -/
def admit (o : Original) (r : Request) (rule : Rule) (now : Int) : Except Refusal String :=
  if ¬ rule.valid r.kind now ∨ (∃ k, o.key = some k ∧ k.doc ≠ rule.doc) then .error .unreviewed
  else match o.key with
    | none => .error .badKey
    | some key =>
      if monthOf o.issued % century ≠ key.month then .error .badKey
      else if ¬ ready o r.kind key.doc then .error .badState
      else if ¬ r.local_ ∨ o.authorizedAt < o.issued - tolerance ∨ r.at_ < o.issued ∨ r.at_ < o.authorizedAt ∨
        now < r.at_ then
        .error .badTime
      else if rule.window < now - o.authorizedAt then .error .late
      else if o.last < 0 ∨ r.sequence ≠ o.last + 1 ∨ rule.maxSequence < r.sequence then .error .badSequence
      else if r.kind = .letter then letter o r rule
      else if ¬ text r.reason 15 255 ∨ r.corrections ≠ [] ∨ (r.kind = .cancel ∧
        r.substitute.isSome) then .error .badText
      else if r.kind = .replace ∧ ¬ covers o key r then .error .badSubstitute
      else .ok r.reason

/-- What every admitted event passed, step by step. -/
structure Passed (o : Original) (r : Request) (rule : Rule) (now : Int) (key : Key) : Prop where
  keyed : o.key = some key
  reviewed : rule.valid r.kind now = true
  doc : key.doc = rule.doc
  month : monthOf o.issued % century = key.month
  ready_ : ready o r.kind key.doc = true
  clock : r.local_ = true ∧ o.issued - tolerance ≤ o.authorizedAt ∧ o.issued ≤ r.at_ ∧ o.authorizedAt ≤ r.at_ ∧
    r.at_ ≤ now
  term : now - o.authorizedAt ≤ rule.window
  order : 0 ≤ o.last ∧ r.sequence = o.last + 1 ∧ r.sequence ≤ rule.maxSequence

theorem admitted (o : Original) (r : Request) (rule : Rule) (now : Int) (t : String) (h : admit o r rule now = .ok t) :
    ∃ key, Passed o r rule now key ∧
      (r.kind = .letter ∧ letter o r rule = .ok t ∨
       r.kind ≠ .letter ∧ text r.reason 15 255 = true ∧ (r.kind = .replace → covers o key r = true)) := by
  unfold admit at h
  split at h
  · exact absurd h (by simp)
  · rename_i first
    simp only [not_or, not_exists, not_and, Decidable.not_not] at first
    split at h
    · exact absurd h (by simp)
    · rename_i key keyed
      iterate 5 (split at h; (exact absurd h (by simp)))
      rename_i a b c d e
      simp only [not_or, Decidable.not_not, Int.not_lt] at a b c d e
      have p : Passed o r rule now key := ⟨keyed, first.1, first.2 key keyed, a, by simpa using b, by simpa using c,
        d, e⟩
      split at h
      · rename_i f
        exact ⟨key, p, .inl ⟨f, h⟩⟩
      · rename_i f
        iterate 2 (split at h; (exact absurd h (by simp)))
        rename_i g i
        simp only [not_or, Decidable.not_not, not_and] at g i
        exact ⟨key, p, .inr ⟨f, by simpa using g.1, fun k => by simpa using i k⟩⟩

/-- A rule never extends a national term, and an event after the reviewed one is refused. -/
@[rule "B-BR-FIS-160"]
theorem never_after_the_national_term (o : Original) (r : Request) (rule : Rule) (now : Int) (t : String)
    (h : admit o r rule now = .ok t) :
    ∃ window sequence, ceiling r.kind rule.doc = some (window, sequence) ∧ now ≤ o.authorizedAt + rule.window ∧
      now ≤ o.authorizedAt + window ∧ r.sequence ≤ sequence := by
  obtain ⟨key, p, _⟩ := admitted o r rule now t h
  have v := p.reviewed
  unfold Rule.valid at v
  split at v
  · exact absurd v (by simp)
  · rename_i window sequence c
    simp only [Bool.and_eq_true, decide_eq_true_eq] at v
    have := p.term; have := p.order
    exact ⟨window, sequence, c, by omega, by omega, by omega⟩

/-- Without a named, current and exact rule nothing is admitted: the code has no default. -/
@[rule "B-BR-FIS-160" "BR-FIS-009"]
theorem needs_a_current_reviewed_rule (o : Original) (r : Request) (rule : Rule) (now : Int) (t : String)
    (h : admit o r rule now = .ok t) :
    rule.kind = r.kind ∧ rule.review.named = true ∧ rule.review.reviewed ≤ now ∧ rule.review.from_ ≤ now ∧
      now < rule.review.until_ := by
  obtain ⟨key, p, _⟩ := admitted o r rule now t h
  have v := p.reviewed
  unfold Rule.valid at v
  split at v
  · exact absurd v (by simp)
  · simp only [Review.active, Bool.and_eq_true, decide_eq_true_eq] at v
    exact ⟨v.1.1.1.1.1, v.2.1.1.1, v.2.1.1.2, v.2.1.2, v.2.2⟩

/-- A letter of a consumer document and a substitution of a goods document do not exist. -/
@[rule "B-BR-FIS-160"]
theorem impossible_events_are_refused (o : Original) (r : Request) (rule : Rule) (now : Int)
    (h : r.kind = .letter ∧ rule.doc = .retail ∨ r.kind = .replace ∧ rule.doc = .goods ∨ r.kind = .other) :
    admit o r rule now = .error .unreviewed := by
  have : rule.valid r.kind now = false := by
    unfold Rule.valid
    rcases h with ⟨a, b⟩ | ⟨a, b⟩ | a
    · simp [a, b, ceiling]
    · simp [a, b, ceiling]
    · rw [a]; cases rule.doc <;> simp [ceiling]
  simp [admit, this]

/-- A fact that nobody knows refuses the event, and so does an original without its protocol. -/
@[rule "B-BR-FIS-160" "B-BR-FIS-161" "B-BR-FIS-163" "BR-FIS-009"]
theorem unknown_is_refused (o : Original) (r : Request) (rule : Rule) (now : Int) (t : String)
    (h : admit o r rule now = .ok t) :
    o.authorized = .yes ∧ o.protocol = true ∧
      (r.kind = .cancel → o.circulated = .no ∧ o.blocked = .no ∧ (rule.doc = .goods → o.receivable = .no)) ∧
      (r.kind = .replace → o.unanswered = .yes ∧ o.blocked = .no) := by
  obtain ⟨key, p, _⟩ := admitted o r rule now t h
  have s := p.ready_
  rw [p.doc] at s
  unfold ready at s
  simp only [Bool.and_eq_true, decide_eq_true_eq] at s
  refine ⟨s.1.1, s.1.2, fun k => ?_, fun k => ?_⟩ <;> rw [k] at s <;>
    simp only [Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq] at s
  · refine ⟨s.2.1.1, s.2.1.2, fun g => ?_⟩
    rcases s.2.2 with x | x
    · rw [g] at x; exact absurd x (by simp)
    · exact x
  · exact s.2

/-- An event is not older than the document or its authorization, nor from the future. -/
@[rule "B-BR-FIS-161" "BR-FIS-009"]
theorem event_time_is_between (o : Original) (r : Request) (rule : Rule) (now : Int) (t : String)
    (h : admit o r rule now = .ok t) :
    o.issued ≤ r.at_ ∧ o.authorizedAt ≤ r.at_ ∧ r.at_ ≤ now ∧ o.issued - 300 ≤ o.authorizedAt := by
  obtain ⟨key, p, _⟩ := admitted o r rule now t h
  have := p.clock
  simp only [tolerance] at this
  exact ⟨this.2.2.1, this.2.2.2.1, this.2.2.2.2, by omega⟩

/-! ### What a letter may say -/

theorem readLetter_ok (reviewed seen : List Path) (cs : List (Path × String)) (fields : List Path)
    (h : readLetter reviewed seen cs = .ok fields) :
    fields = seen ++ cs.map (·.1) ∧ ∀ c ∈ cs, forbiddenPath c.1 = false ∧ c.1 ∈ reviewed := by
  induction cs generalizing seen with
  | nil => simp only [readLetter, Except.ok.injEq] at h; simp [h]
  | cons c rest ih =>
    obtain ⟨p, t⟩ := c
    simp only [readLetter] at h
    split at h
    · exact absurd h (by simp)
    · split at h
      · exact absurd h (by simp)
      · split at h
        · exact absurd h (by simp)
        · rename_i a b _
          have := ih _ h
          refine ⟨by simp [this.1], ?_⟩
          intro c m
          rcases List.mem_cons.1 m with e | e
          · subst e; exact ⟨by simpa using a, by simpa using b⟩
          · exact this.2 c e

theorem letter_ok (o : Original) (r : Request) (rule : Rule) (t : String) (h : letter o r rule = .ok t) :
    ∃ fields, readLetter rule.fields [] r.corrections = .ok fields ∧ ∀ p ∈ o.corrected, p ∈ fields := by
  unfold letter at h
  split at h
  · exact absurd h (by simp)
  · split at h
    · exact absurd h (by simp)
    · rename_i fields e
      split at h
      · exact absurd h (by simp)
      · rename_i k
        refine ⟨fields, e, fun p m => ?_⟩
        rcases Decidable.em (p ∈ fields) with y | n
        · exact y
        · exact absurd (Or.inr ⟨p, m, n⟩) k

/-- A letter never touches a forbidden field, nor its parent, nor its child, and only reviewed ones. -/
@[rule "B-BR-FIS-162"]
theorem letter_never_touches_a_forbidden_field (o : Original) (r : Request) (rule : Rule) (now : Int) (t : String)
    (k : r.kind = .letter) (h : admit o r rule now = .ok t) (c : Path × String) (m : c ∈ r.corrections) :
    c.1 ∈ rule.fields ∧ ∀ f ∈ forbiddenPaths, ¬ f <+: c.1 ∧ ¬ c.1 <+: f := by
  obtain ⟨key, _, l | l⟩ := admitted o r rule now t h
  · obtain ⟨fields, e, _⟩ := letter_ok o r rule t l.2
    have := (readLetter_ok _ _ _ _ e).2 c m
    refine ⟨this.2, fun f g => ?_⟩
    have n := this.1
    unfold forbiddenPath at n
    simp only [Bool.or_eq_false_iff, List.any_eq_false] at n
    have := n.2 f g
    simp only [Bool.or_eq_true, not_or, List.isPrefixOf_iff_prefix] at this
    exact this
  · exact absurd k l.1

/-- The last letter replaces the earlier ones, so it repeats every field that they corrected. -/
@[rule "B-BR-FIS-162"]
theorem letter_repeats_the_earlier_ones (o : Original) (r : Request) (rule : Rule) (now : Int) (t : String)
    (k : r.kind = .letter) (h : admit o r rule now = .ok t) :
    r.sequence = o.last + 1 ∧ ∀ p ∈ o.corrected, p ∈ r.corrections.map (·.1) := by
  obtain ⟨key, q, l | l⟩ := admitted o r rule now t h
  · obtain ⟨fields, e, all⟩ := letter_ok o r rule t l.2
    have := (readLetter_ok _ _ _ _ e).1
    refine ⟨q.order.2.1, fun p m => ?_⟩
    have := all p m
    simp_all
  · exact absurd k l.1

/-! ### Substitution -/

/-- A substitution needs an authorized contingency document of the same sale, issued within two hours. -/
@[rule "B-BR-FIS-163"]
theorem substitute_covers_the_same_sale (o : Original) (r : Request) (rule : Rule) (now : Int) (t : String)
    (k : r.kind = .replace) (h : admit o r rule now = .ok t) :
    ∃ key s other, o.key = some key ∧ r.substitute = some s ∧ s.key = some other ∧ key.doc = .retail ∧
      key.normal = true ∧ other.normal = false ∧ other ≠ key ∧ other.issuer = key.issuer ∧ other.doc = key.doc ∧
      s.authorized = .yes ∧ s.issued ≤ o.issued + 7200 ∧ o.issued ≤ s.issued + 7200 ∧
      s.substance = o.substance ∧ 0 < s.substance.total ∧ s.substance.recipient ≠ "" ∧
      (other.month = key.month ∨ other.month = (monthOf o.issued - 1) % century) := by
  obtain ⟨key, p, l | l⟩ := admitted o r rule now t h
  · exact absurd l.1 (by simp [k])
  · have c := l.2.2 k
    have retail : key.doc = .retail := by
      have v := p.reviewed
      rw [k, Rule.valid, ← p.doc] at v
      cases d : key.doc <;> simp [d, ceiling] at v ⊢
    unfold covers at c
    split at c
    · exact absurd c (by simp)
    · rename_i s e
      split at c
      · exact absurd c (by simp)
      · rename_i other f
        simp only [Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq, Substance.same, Bool.not_eq_true',
          bne_iff_ne] at c
        obtain ⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨_, a⟩, b⟩, n⟩, i⟩, d⟩, m⟩, g⟩, g'⟩, au⟩, _⟩, _⟩, _⟩, ⟨⟨⟨tot, _⟩, rec⟩, _⟩, same⟩ := c
        exact ⟨key, s, other, p.keyed, e, f, retail, a, b, n, i, d, au, by omega, by omega, same.symm,
          same ▸ tot, same ▸ rec, m⟩

/-! ### Disposal of unused numbers -/

structure DisposalRule where
  doc : Option Doc
  lastDay : Int
  maxRange : Int
  review : Review
  deriving Repr

structure Gap where
  issuer : Bool
  doc : Doc
  series : Int
  first : Int
  last : Int
  broken : Int
  unused : Fact
  reason : String
  deriving Repr

/-- The first instant after the last reviewed day of the following month. -/
def deadline (broken lastDay : Int) : Int := monthStart (monthOf broken + 1) + lastDay * day

/-- `Dispose`: no answer when it is admitted. -/
def dispose (g : Gap) (rule : DisposalRule) (now : Int) : Option Refusal :=
  if rule.doc ≠ some g.doc ∨ rule.lastDay < 1 ∨ 10 < rule.lastDay ∨ rule.maxRange < 1 ∨ 10000 < rule.maxRange ∨
      ¬ rule.review.active now then some .unreviewed
  else if ¬ g.issuer then some .badKey
  else if g.unused ≠ .yes then some .badState
  else if g.series < 1 ∨ 889 < g.series ∨ g.first < 1 ∨ g.last < g.first ∨ 999999999 < g.last ∨
      rule.maxRange ≤ g.last - g.first then some .badRange
  else if now < g.broken then some .badTime
  else if deadline g.broken rule.lastDay ≤ now then some .late
  else if ¬ text g.reason 15 255 then some .badText
  else none

/-- Only numbers proved unused, in one ordered range of at most ten thousand inside one ordinary series. -/
@[rule "B-BR-FIS-164"]
theorem disposes_only_unused_numbers (g : Gap) (rule : DisposalRule) (now : Int) (h : dispose g rule now = none) :
    g.unused = .yes ∧ 1 ≤ g.series ∧ g.series ≤ 889 ∧ 1 ≤ g.first ∧ g.first ≤ g.last ∧
      g.last - g.first + 1 ≤ 10000 := by
  unfold dispose at h
  repeat (split at h; (exact absurd h (by simp)))
  rename_i a b c d e f i
  simp only [not_or, Decidable.not_not, Int.not_lt, Int.not_le] at a c d
  exact ⟨c, by omega, by omega, by omega, by omega, by omega⟩

/-- Disposal ends with the tenth local day of the month after the gap, or earlier when the rule says so. -/
@[rule "B-BR-FIS-164"]
theorem disposal_ends_on_the_tenth (g : Gap) (rule : DisposalRule) (now : Int) (h : dispose g rule now = none) :
    g.broken ≤ now ∧ now < deadline g.broken rule.lastDay ∧ now < monthStart (monthOf g.broken + 1) + 10 * day := by
  unfold dispose at h
  repeat (split at h; (exact absurd h (by simp)))
  rename_i a b c d e f i
  simp only [not_or, Int.not_lt, Int.not_le] at a e f
  refine ⟨e, f, ?_⟩
  unfold deadline at f
  have : rule.lastDay * day ≤ 10 * day := by simp only [day]; omega
  omega

/-! ### Cases for the code -/

def Fact.code : Fact → Nat
  | unknown => 0 | yes => 1 | no => 2

def path (p : String) : Path := p.splitOn "/"

def Review.json (r : Review) : Json :=
  Json.mkObj [("named", r.named), ("reviewed", r.reviewed), ("from", r.from_), ("until", r.until_)]

def Key.json (k : Key) : Json :=
  Json.mkObj [("issuer", k.issuer), ("model", k.doc.code), ("month", k.month), ("number", k.number), ("normal",
    k.normal)]

def Substance.json (s : Substance) : Json :=
  Json.mkObj [("total", s.total), ("icms", s.icms), ("recipient", s.recipient),
    ("items", Json.arr (s.items.map fun i => Json.mkObj [("sku", i.sku), ("ncm", i.ncm), ("quantity", i.quantity),
      ("price", i.price), ("amount", i.amount), ("inTotal", i.inTotal)]).toArray)]

def Document.json (d : Document) : Json :=
  Json.mkObj [("key", match d.key with | some k => k.json | none => Json.null), ("protocol", d.protocol),
    ("issued", d.issued), ("authorizedAt", d.authorizedAt), ("authorized", d.authorized.code), ("substance",
      d.substance.json)]

def pathsJson (ps : List Path) : Json := Json.arr (ps.map fun p => Json.str ("/".intercalate p)).toArray

structure Case where
  o : Original
  r : Request
  rule : Rule
  now : Int

def Case.vector (c : Case) : Json :=
  Abastevo.vector
    (Json.mkObj [("document", c.o.toDocument.json), ("circulated", c.o.circulated.code), ("receivable",
      c.o.receivable.code),
      ("blocked", c.o.blocked.code), ("unanswered", c.o.unanswered.code), ("last", c.o.last),
      ("corrected", pathsJson c.o.corrected), ("kind", c.r.kind.code), ("sequence", c.r.sequence), ("at", c.r.at_),
      ("local", c.r.local_), ("reason", c.r.reason),
      ("corrections", Json.arr (c.r.corrections.map fun x => Json.arr #["/".intercalate x.1, x.2]).toArray),
      ("substitute", match c.r.substitute with | some s => s.json | none => Json.null),
      ("ruleKind", c.rule.kind.code), ("ruleModel", c.rule.doc.code), ("window", c.rule.window),
      ("maxSequence", c.rule.maxSequence), ("fields", pathsJson c.rule.fields), ("review", c.rule.review.json),
        ("now", c.now)])
    (match admit c.o c.r c.rule c.now with
      | .ok t => Json.mkObj [("refusal", ""), ("text", t)]
      | .error e => Json.mkObj [("refusal", e.code), ("text", "")])

/-- 2026-12-22 11:00 in Mato Grosso. -/
def issue : Int := 1797951600

def sale : Substance :=
  { total := 12345, icms := 0, recipient := "NONE"
    items := [{ sku := "A1", ncm := "94033000", quantity := 2500, price := "49.3800000000", amount := 12345
                inTotal := true }] }

def base (k : Kind) (d : Doc) : Case :=
  let doc : Document :=
    { key := some { issuer := 0, doc := d, month := monthOf issue % century, number := 7, normal := true }
      protocol := true, issued := issue, authorizedAt := issue + 60, authorized := .yes, substance := sale }
  let cover : Document :=
    { doc with
      key := some { issuer := 0, doc := d, month := monthOf issue % century, number := 8, normal := false }
      issued := issue + 300, authorizedAt := issue + 540 }
  { o := { toDocument := doc, circulated := .no, receivable := .no, blocked := .no, unanswered := .yes, last := 0
           corrected := [] }
    r := { kind := k, sequence := 1, at_ := issue + 660, local_ := true
           reason := if k = .letter then "" else "Synthetic sale undone"
           corrections := if k = .letter then [(path "transp/vol/nVol", "Volume 7 corrected")] else []
           substitute := if k = .replace then some cover else none }
    rule := { kind := k, doc := d, window := 1200, maxSequence := if k = .letter then 20 else 1
              fields := if k = .letter then [path "transp/vol/nVol", path "infAdic/infCpl"] else []
              review := { named := true, reviewed := issue - 3600, from_ := issue - 3600, until_ := issue + 86400 } }
    now := issue + 661 }

/-- The time of the request, one second before the decision. -/
def Case.at' (c : Case) (now : Int) : Case := { c with now := now, r := { c.r with at_ := now - 1 } }

def Case.facts (c : Case) : List Case :=
  [.unknown, .yes, .no].flatMap fun (f : Fact) =>
    [{ c with o := { c.o with circulated := f } }, { c with o := { c.o with receivable := f } },
     { c with o := { c.o with blocked := f } }, { c with o := { c.o with unanswered := f } },
     { c with o := { c.o with authorized := f } }]

def Case.common (c : Case) : List Case :=
  let window (w : Int) := { c with rule := { c.rule with window := w, maxSequence := c.rule.maxSequence } }
  let review (f : Review → Review) := { c with rule := { c.rule with review := f c.rule.review } }
  let top := match ceiling c.r.kind c.rule.doc with | some (w, _) => w | none => 60
  let turn := match ceiling c.r.kind c.rule.doc with | some (_, n) => n | none => 1
  let long := review fun r => { r with until_ := issue + 40 * day }
  [c, window 0, window 1, window top, window (top + 1),
   ({ long with rule := { long.rule with window := top } }).at' (issue + 60 + top),
   ({ long with rule := { long.rule with window := top } }).at' (issue + 61 + top),
   c.at' (issue + 1260), c.at' (issue + 1261),
   { c with rule := { c.rule with maxSequence := 0 } }, { c with rule := { c.rule with maxSequence := turn } },
   { c with rule := { c.rule with maxSequence := turn + 1 } },
   { c with rule := { c.rule with kind := .other } },
   review fun r => { r with named := false }, review fun r => { r with reviewed := c.now },
   review fun r => { r with reviewed := c.now + 1 }, review fun r => { r with from_ := c.now },
   review fun r => { r with from_ := c.now + 1 }, review fun r => { r with until_ := c.now },
   review fun r => { r with until_ := c.now + 1 },
   { c with o := { c.o with protocol := false } }, { c with o := { c.o with key := none } },
   { c with o := { c.o with issued := issue + 10 * day } },
   { c with r := { c.r with local_ := false } }, { c with r := { c.r with at_ := c.now } },
   { c with r := { c.r with at_ := c.now + 1 } }, { c with r := { c.r with at_ := issue + 60 } },
   { c with r := { c.r with at_ := issue + 59 } },
   { c with o := { c.o with authorizedAt := issue - 300 } }, { c with o := { c.o with authorizedAt := issue - 301 } },
   { c with o := { c.o with authorizedAt := issue - 300 }, r := { c.r with at_ := issue - 1 } },
   { c with r := { c.r with sequence := 0 } }, { c with r := { c.r with sequence := 2 } },
   { c with o := { c.o with last := -1 }, r := { c.r with sequence := 0 } },
   { c with o := { c.o with last := 1 }, r := { c.r with sequence := 2 } }]

def Case.said (c : Case) (reason : String) : Case := { c with r := { c.r with reason := reason } }

def reasons (c : Case) : List Case :=
  [c.said "", c.said "Fourteen chars", c.said "Fifteen letters", c.said (String.ofList (List.replicate 255 'a')),
   c.said (String.ofList (List.replicate 256 'a')), c.said " Leading space is refused",
     c.said "Trailing space is refused ",
   c.said "One\nmore line is refused", c.said "Operação desfeita ñ", c.said "Beyond Latin-1 is refused €",
   { c with r := { c.r with corrections := [(path "transp/vol/nVol", "Volume 7 corrected")] } }]

def Case.wrote (c : Case) (cs : List (String × String)) : Case :=
  { c with r := { c.r with corrections := cs.map fun x => (path x.1, x.2) } }

def letters : List Case :=
  let c := base .letter .goods
  let after (last : Int) (corrected : List String) (cs : List (String × String)) : Case :=
    let n := c.wrote cs
    { n with o := { n.o with last := last, corrected := corrected.map path }, r := { n.r with sequence := last + 1 } }
  let open_ (p : String) : Case :=
    let n := c.wrote [(p, "Synthetic text of a letter")]
    { n with rule := { n.rule with fields := [path p] } }
  let vol := ("transp/vol/nVol", "Volume 7 corrected")
  let inf := ("infAdic/infCpl", "Synthetic note")
  forbiddenPaths.map (fun f => open_ ("/".intercalate f)) ++
  (["emit/xNome", "det", "det/prod", "det/prod/qCom/x", "det/prod/xProd", "det/prod/qComercial", "det/infAdProd",
    "ide", "ide/natOp",
    "transp", "transp/transporta", "transp/transporta/xNome", "total/ICMSTot/vNF", "a/b/c/d/e/f", "a/b/c/d/e/f/g",
      "infAdic", "",
    "infAdic/", "/infAdic", "infAdic/9x", "infAdic/x9", "infAdic/x-y", "infAdic//x"].map open_) ++
  [c.said "Synthetic reason", c.wrote [], c.wrote [vol, inf], c.wrote [inf, vol], c.wrote [vol, vol],
   c.wrote [("infAdic/obsCont", "Synthetic note")], c.wrote [vol, ("dest/xNome", "Another name")],
   c.wrote [("infAdic/infCpl", "")], c.wrote [("infAdic/infCpl", " spaced")], c.wrote [("infAdic/infCpl", "a")],
   c.wrote [("infAdic/infCpl", String.ofList (List.replicate 984 'a'))],
   c.wrote [("infAdic/infCpl", String.ofList (List.replicate 985 'a'))],
   { c with r := { c.r with substitute := some c.o.toDocument } },
   after 1 ["transp/vol/nVol"] [vol], after 1 ["transp/vol/nVol"] [inf], after 1 ["transp/vol/nVol"] [vol, inf],
   after 2 ["transp/vol/nVol", "infAdic/infCpl"] [vol], after 2 ["transp/vol/nVol", "infAdic/infCpl"] [inf, vol],
   after 1 [] [vol], { c with o := { c.o with corrected := [path "transp/vol/nVol"] } },
   after 19 ["transp/vol/nVol"] [vol], after 20 ["transp/vol/nVol"] [vol]]

/-- 2027-01-01 00:10 in Mato Grosso. -/
def newYear : Int := 1798776600

def substitutions : List Case :=
  let c := base .replace .retail
  let cover (f : Document → Document) : Case := { c with r := { c.r with substitute := c.r.substitute.map f } }
  let keyed (f : Key → Key) : Case := cover fun s => { s with key := s.key.map f }
  let content (f : Substance → Substance) : Case := cover fun s => { s with substance := f s.substance }
  let both (f : Substance → Substance) : Case :=
    let n := content f
    { n with o := { n.o with substance := f n.o.substance } }
  let item (f : Item → Item) : Case := content fun s => { s with items := s.items.map f }
  let moved (gap : Int) : Case :=
    let n := cover fun s => { s with issued := issue + gap, authorizedAt := issue + gap }
    ({ n with rule := { n.rule with window := 168 * 3600 } }).at' (issue + 3 * 3600)
  let turn (original other : Int) : Case :=
    let at_ (d : Document) (t : Int) : Document :=
      { d with issued := t, authorizedAt := t, key := d.key.map fun k => { k with month := monthOf t % century } }
    let n := cover fun s => at_ s other
    let r := n.rule.review
    ({ n with
      o := { n.o with toDocument := at_ n.o.toDocument original }
      rule := { n.rule with window := 168 * 3600, review := { r with until_ := newYear + day } } }).at' (newYear + 7200)
  [{ c with r := { c.r with substitute := none } }, cover fun s => { s with key := none },
   keyed fun k => { k with number := 7 }, keyed fun k => { k with number := 7, normal := true },
     keyed fun k => { k with normal := true },
   keyed fun k => { k with issuer := 1 }, keyed fun k => { k with doc := .goods },
     keyed fun k => { k with month := k.month - 1 },
   { c with o := { c.o with key := c.o.key.map fun k => { k with normal := false } } },
   cover fun s => { s with authorized := .unknown }, cover fun s => { s with authorized := .no },
   cover fun s => { s with protocol := false }, cover fun s => { s with authorizedAt := issue },
   cover fun s => { s with authorizedAt := issue - 1 }, cover fun s => { s with authorizedAt := issue + 660 },
   cover fun s => { s with authorizedAt := issue + 661 },
   moved 7200, moved 7201, moved (-7200), moved (-7201), moved 0,
   content fun s => { s with total := 12346 }, content fun s => { s with icms := 1 },
   content fun s => { s with recipient := "11222333000181" }, both fun s => { s with recipient := "11222333000181" },
   both fun s => { s with recipient := "" }, both fun s => { s with total := 0 }, both fun s => { s with total := 1 },
   both fun s => { s with icms := -1 }, both fun s => { s with icms := 700 }, both fun s => { s with items := [] },
   content fun s => { s with items := s.items ++ s.items }, both fun s => { s with items := s.items ++ s.items },
   item fun i => { i with sku := "A2" }, item fun i => { i with ncm := "94033001" },
     item fun i => { i with quantity := 2501 },
   item fun i => { i with price := "49.3800000001" }, item fun i => { i with amount := 12344 },
   item fun i => { i with inTotal := false },
   turn newYear (newYear - 1200), turn (newYear - 1200) newYear, turn (newYear - 1200) (newYear - 1300),
     turn newYear (newYear + 60)]

def admitCases : Array Json :=
  let kinds := [base .cancel .goods, base .cancel .retail, base .letter .goods, base .replace .retail]
  ((kinds.flatMap fun c => c.common ++ c.facts) ++
    [base .letter .retail, base .replace .goods, base .other .goods, base .other .retail,
     { base .cancel .goods with
       r := { (base .cancel .goods).r with substitute := (base .replace .retail).r.substitute } },
     { base .cancel .goods with rule := (base .cancel .retail).rule }] ++
    reasons (base .cancel .goods) ++ letters ++ substitutions).map Case.vector |>.toArray

def disposeCases : Array Json :=
  let g : Gap := { issuer := true, doc := .goods, series := 1, first := 7, last := 9, broken := issue, unused := .yes
                   reason := "Synthetic gap in the numbers" }
  let r : DisposalRule :=
    { doc := some .goods, lastDay := 10, maxRange := 10000
      review := { named := true, reviewed := issue - 10, from_ := issue - 10, until_ := issue + 90 * day } }
  let now : Int := issue + day
  let answer (g : Gap) (r : DisposalRule) (now : Int) : Json :=
    vector
      (Json.mkObj [("issuer", g.issuer), ("model", g.doc.code), ("series", g.series), ("first", g.first), ("last",
        g.last),
        ("broken", g.broken), ("unused", g.unused.code), ("reason", g.reason),
        ("ruleModel", match r.doc with | some d => d.code | none => "57"), ("lastDay", r.lastDay), ("maxRange",
          r.maxRange),
        ("review", r.review.json), ("now", now)])
      (match dispose g r now with | none => "" | some e => e.code)
  let end_ (broken lastDay : Int) : List Json :=
    let wide : DisposalRule := { r with lastDay := lastDay, review := { r.review with reviewed := 1, from_ := 1
                                                                                      until_ := 4102444800 } }
    [deadline broken lastDay - 1, deadline broken lastDay].map fun t => answer { g with broken := broken } wide t
  ([answer g r now, answer { g with doc := .retail } { r with doc := some .retail } now,
    answer { g with doc := .retail } r now,
    answer g { r with doc := none } now, answer { g with issuer := false } r now,
    answer { g with unused := .unknown } r now, answer { g with unused := .no } r now,
    answer g r (issue - 1), answer { g with reason := "Too short" } r now, answer g { r with maxRange := 3 } now,
    answer g { r with maxRange := 2 } now] ++
   ([-1, 0, 1, 9, 10, 11].map fun d => answer g { r with lastDay := d } now) ++
   ([0, 1, 10000, 10001].map fun m => answer { g with last := g.first } { r with maxRange := m } now) ++
   ([0, 1, 889, 890].map fun n => answer { g with series := n } r now) ++
   (([(0, 5), (1, 1), (5, 4), (1, 10000), (1, 10001), (999999999, 999999999), (999999999,
     1000000000)] : List (Int × Int)).map fun ((a, b) : Int × Int) =>
      answer { g with first := a, last := b } r now) ++
   -- The month changes at midnight in Mato Grosso, also in a leap year and at the end of a year.
   end_ issue 10 ++ end_ issue 1 ++ end_ (newYear - 601) 10 ++ end_ (newYear - 600) 10 ++ end_ 1772337599 10 ++
   end_ 1772337600 10 ++ end_ 1835495999 5 ++ end_ 1835496000 5).toArray

def vectors : List Vectors :=
  [ ⟨"fis2/event-admit", ["B-BR-FIS-160", "B-BR-FIS-161", "B-BR-FIS-162", "B-BR-FIS-163"], admitCases⟩,
    ⟨"fis2/number-disposal", ["B-BR-FIS-164"], disposeCases⟩ ]

end Abastevo.Fis2Event
