import Abastevo.Rules.CommunitySafety

/-! Help reports: states, text, attachments, addresses and retention (`docs/product/helpdesk.md`). -/

namespace Abastevo.CommunityHelpdesk

open Lean
open Abastevo.CommunitySafety (oneLine oneLine_is_clean trim isSpace isControl text many code)

def day : Nat := 24 * 3600
def mib : Nat := 1024 * 1024

/-! ### States (B-BR-HELP-06) -/

inductive Status | waitingSupport | waitingUser | resolved | closed
  deriving DecidableEq, Repr

namespace Status
def all : List Status := [.waitingSupport, .waitingUser, .resolved, .closed]
def code : Status → String
  | waitingSupport => "WAITING_SUPPORT" | waitingUser => "WAITING_USER"
  | resolved => "RESOLVED" | closed => "CLOSED"
end Status

inductive Event | userReplied | supportReplied | supportResolved | userClosed | supportClosed
  deriving DecidableEq, Repr

namespace Event
def all : List Event := [.userReplied, .supportReplied, .supportResolved, .userClosed, .supportClosed]
def code : Event → String
  | userReplied => "USER_REPLIED" | supportReplied => "SUPPORT_REPLIED"
  | supportResolved => "SUPPORT_RESOLVED" | userClosed => "USER_CLOSED" | supportClosed => "SUPPORT_CLOSED"
end Event

/-- `domain.Next`; `none` is a refusal. -/
def next : Status → Event → Option Status
  | .closed, _ => none
  | _, .userReplied => some .waitingSupport
  | _, .supportReplied => some .waitingUser
  | .resolved, .supportResolved => none
  | _, .supportResolved => some .resolved
  | _, .userClosed | _, .supportClosed => some .closed

/-- What a report becomes after any events; a refused one changes nothing. -/
def after (s : Status) (events : List Event) : Status := events.foldl (fun s e => (next s e).getD s) s

/-- A closed report is final, whoever writes and however often. -/
@[rule "B-BR-HELP-06"]
theorem closed_is_final (events : List Event) : after .closed events = .closed := by
  induction events with
  | nil => rfl
  | cons e rest ih => simpa [after, next] using ih

/-- The person and support can close at any time. -/
@[rule "B-BR-HELP-06"]
theorem both_sides_can_always_close (s : Status) (h : s ≠ .closed) :
    next s .userClosed = some .closed ∧ next s .supportClosed = some .closed := by
  cases s <;> simp_all [next]

/-- A reply reopens what support marked as solved. -/
@[rule "B-BR-HELP-06"]
theorem reply_reopens_a_resolved_report : after .resolved [.userReplied] = .waitingSupport := by decide

/-- A report waits for the person only because support answered. -/
@[rule "B-BR-HELP-06"]
theorem waits_for_the_person_only_after_an_answer (s : Status) (e : Event) (h : next s e = some .waitingUser) :
    e = .supportReplied := by cases s <;> cases e <;> simp_all [next]

/-- `domain.DueToClose`, in seconds of silence. -/
def quietCloses (s : Status) (silence : Nat) : Bool :=
  match s with
  | .resolved => decide (7 * day ≤ silence)
  | .waitingUser => decide (30 * day ≤ silence)
  | _ => false

/-- Only an answered report closes by itself: not in the first seven days, and an unsolved one not in the first
thirty. One that waits for support never does. -/
@[rule "B-BR-HELP-06"]
theorem closes_alone_only_when_answered_and_after_its_term (s : Status) (silence : Nat)
    (h : quietCloses s silence = true) :
    (s = .resolved ∨ s = .waitingUser) ∧ 7 * day ≤ silence ∧ (s ≠ .resolved → 30 * day ≤ silence) := by
  cases s <;> simp_all [quietCloses] <;> simp only [day] at * <;> omega

/-! ### Text (B-BR-HELP-02) -/

/-- Characters that reorder or hide their neighbours. -/
def disguises (c : Char) : Bool :=
  let n := c.toNat
  [0x200B, 0x200E, 0x200F, 0xFEFF].contains n || (decide (0x202A ≤ n) && decide (n ≤ 0x202E)) ||
    (decide (0x2060 ≤ n) && decide (n ≤ 0x2069))

/-- One character of `domain.clean`. -/
def keep (c : Char) : Option Char :=
  if c = '\n' then some c else if c = '\t' then some ' ' else if isControl c || disguises c then none else some c

/-- Bytes of the longest valid body, with room for what is removed. -/
def rawBytes : Nat := 4 * 4000 + 1024

def clean (raw : List Char) : Option (List Char) :=
  if rawBytes < (text raw).utf8ByteSize then none else some (trim (raw.filterMap keep))

def within (low high : Nat) (t : List Char) : Option (List Char) :=
  if low ≤ t.length ∧ t.length ≤ high then some t else none

/-- `domain.CleanBody`. -/
def body (raw : List Char) : Option (List Char) := (clean raw).bind (within 1 4000)

/-- `domain.CleanSubject`. -/
def subject (raw : List Char) : Option (List Char) := (clean raw).bind fun t => within 4 120 (oneLine isSpace false t)

theorem mem_trim {c : Char} {t : List Char} (h : c ∈ trim t) : c ∈ t := by
  unfold trim at h
  have := (List.dropWhile_sublist _).subset (List.mem_reverse.mp h)
  exact (List.dropWhile_sublist _).subset (List.mem_reverse.mp this)

theorem clean_has_no_disguise (raw t : List Char) (h : clean raw = some t) :
    ∀ c ∈ t, disguises c = false ∧ (isControl c = true → c = '\n') := by
  unfold clean at h
  split at h
  · simp at h
  · cases h
    intro c member
    obtain ⟨d, _, kept⟩ := List.mem_filterMap.mp (mem_trim member)
    unfold keep at kept
    split at kept
    · next line => cases kept; subst line; decide
    · split at kept
      · cases kept; decide
      · split at kept
        · simp at kept
        · next plain =>
          cases kept
          simp only [Bool.or_eq_true, not_or, Bool.not_eq_true] at plain
          exact ⟨plain.2, by simp [plain.1]⟩

/-- An accepted message has 1 to 4000 characters and nothing that disguises text. -/
@[rule "B-BR-HELP-02"]
theorem message_is_plain_and_bounded (raw t : List Char) (h : body raw = some t) :
    1 ≤ t.length ∧ t.length ≤ 4000 ∧ ∀ c ∈ t, disguises c = false ∧ (isControl c = true → c = '\n') := by
  obtain ⟨u, cleaned, bounded⟩ := Option.bind_eq_some_iff.mp h
  unfold within at bounded
  split at bounded
  · next size => cases bounded; exact ⟨size.1, size.2, clean_has_no_disguise raw _ cleaned⟩
  · simp at bounded

/-- An accepted subject is one line of 4 to 120 characters. -/
@[rule "B-BR-HELP-02"]
theorem subject_is_one_bounded_line (raw t : List Char) (h : subject raw = some t) :
    4 ≤ t.length ∧ t.length ≤ 120 ∧ '\n' ∉ t := by
  obtain ⟨u, _, bounded⟩ := Option.bind_eq_some_iff.mp h
  unfold within at bounded
  split at bounded
  · next size =>
    cases bounded
    refine ⟨size.1, size.2, fun member => ?_⟩
    rcases oneLine_is_clean isSpace _ _ _ member with h | h <;> revert h <;> decide
  · simp at bounded

/-- `domain.Preview` of a message that is already clean. -/
def preview (t : List Char) : List Char :=
  let line := oneLine isSpace false t
  if line.length ≤ 120 then line else ((line.take 120).reverse.dropWhile (· == ' ')).reverse

/-- A summary shows one line of at most 120 characters. -/
@[rule "B-BR-HELP-06"]
theorem summary_is_one_short_line (t : List Char) : (preview t).length ≤ 120 ∧ '\n' ∉ preview t := by
  have clean_ : '\n' ∉ oneLine isSpace false t := fun member => by
    rcases oneLine_is_clean isSpace _ _ _ member with h | h <;> revert h <;> decide
  unfold preview
  simp only
  split
  · next short => exact ⟨short, clean_⟩
  · refine ⟨?_, fun member => clean_ ?_⟩
    · have := (List.dropWhile_sublist (l := ((oneLine isSpace false t).take 120).reverse) (· == ' ')).length_le
      simp only [List.length_reverse, List.length_take] at this ⊢
      omega
    · have := (List.dropWhile_sublist _).subset (List.mem_reverse.mp member)
      exact List.mem_of_mem_take (List.mem_reverse.mp this)

/-! ### Attachments (B-BR-HELP-03, B-BR-HELP-05) -/

inductive Kind | picture | recording | other
  deriving DecidableEq, Repr

def Kind.code : Kind → String | picture => "PICTURE" | recording => "RECORDING" | other => "DOCUMENT"

def largest : Kind → Nat | .picture => 3 * mib | .recording => 20 * mib | .other => 0

/-- `domain.CheckDeclaration`: the kind first, then the size, then the hash. -/
def declaration (k : Kind) (size : Nat) (hashOk : Bool) : String :=
  if k = .other then "kind" else if size < 1 ∨ largest k < size then "size"
  else if hashOk then "accepted" else "hash"

/-- `domain.HeldSize`: what an unprocessed file counts in the limits. -/
def held (k : Kind) (size : Nat) : Nat := if k = .picture then 3 * mib else size

/-- Two kinds and nothing else, each within its size. -/
@[rule "B-BR-HELP-03"]
theorem only_pictures_and_recordings_within_their_size (k : Kind) (size : Nat) (hash : Bool)
    (h : declaration k size hash = "accepted") :
    hash = true ∧ 1 ≤ size ∧ ((k = .picture ∧ size ≤ 3 * mib) ∨ (k = .recording ∧ size ≤ 20 * mib)) := by
  unfold declaration at h
  split at h
  · simp at h
  · next known =>
    split at h
    · simp at h
    · next size_ =>
      split at h
      · next ok =>
        refine ⟨ok, by omega, ?_⟩
        cases k
        · exact Or.inl ⟨rfl, by simp [largest] at size_; omega⟩
        · exact Or.inr ⟨rfl, by simp [largest] at size_; omega⟩
        · simp at known
      · simp at h

/-- Processing never goes over a limit: a file counts from the start at least what it declared. -/
@[rule "B-BR-HELP-05"]
theorem unprocessed_file_counts_enough (k : Kind) (size : Nat) (h : declaration k size true = "accepted") :
    size ≤ held k size ∧ held k size ≤ 20 * mib := by
  have := only_pictures_and_recordings_within_their_size k size true h
  rcases this.2.2 with ⟨rfl, small⟩ | ⟨rfl, small⟩
  · simp only [held, ite_true]; simp only [mib] at *; omega
  · simp only [held]; simp; exact small

/-- The parts of a file when each carries at most `unit` bytes. -/
def partsOf (unit size : Nat) : List Nat :=
  (List.range ((size + unit - 1) / unit)).map fun index => min unit (size - index * unit)

/-- `domain.PartCount` and `domain.PartLength` for each index. -/
def parts (size : Nat) : List Nat := partsOf mib size

theorem first_parts (unit size n : Nat) (h : n * unit ≤ size + unit - 1) (positive : 0 < unit) :
    ((List.range n).map fun index => min unit (size - index * unit)).sum = min size (n * unit) := by
  induction n with
  | zero => simp
  | succ n ih =>
    have grow : (n + 1) * unit = n * unit + unit := Nat.succ_mul n unit
    rw [List.range_succ, List.map_append, List.sum_append, ih (by omega)]
    simp only [List.map_cons, List.map_nil, List.sum_cons, List.sum_nil]
    omega

theorem partsOf_sum (unit size : Nat) (positive : 0 < unit) : (partsOf unit size).sum = size := by
  have low := Nat.div_mul_le_self (size + unit - 1) unit
  have high := Nat.lt_div_mul_add (a := size + unit - 1) positive
  rw [partsOf, first_parts unit size _ low positive]
  omega

theorem partsOf_bounds (unit size : Nat) (positive : 0 < unit) :
    ∀ part ∈ partsOf unit size, 1 ≤ part ∧ part ≤ unit := by
  intro part member
  simp only [partsOf, List.mem_map, List.mem_range] at member
  obtain ⟨index, below, rfl⟩ := member
  have low := Nat.div_mul_le_self (size + unit - 1) unit
  have grow : (index + 1) * unit = index * unit + unit := Nat.succ_mul index unit
  have := Nat.mul_le_mul_right unit (Nat.succ_le_of_lt below)
  simp only [Nat.succ_eq_add_one] at this
  omega

/-- The parts carry the file exactly: nothing is missing and nothing is sent twice. -/
@[rule "B-BR-HELP-05"]
theorem parts_carry_the_file_exactly (size : Nat) : (parts size).sum = size := partsOf_sum mib size (by decide)

/-- No part is empty or larger than 1 MiB. -/
@[rule "B-BR-HELP-05"]
theorem no_part_is_empty_or_above_one_mebibyte (size : Nat) : ∀ part ∈ parts size, 1 ≤ part ∧ part ≤ mib :=
  partsOf_bounds mib size (by decide)

/-- The loop of `application.fileIDs`: a file that was already kept refuses the whole message. -/
def keepsEach (kept : List Nat) : List Nat → Bool
  | [] => true
  | file :: rest => !kept.contains file && keepsEach (file :: kept) rest

/-- `application.fileIDs`: the files of one message, by number. -/
def attached (files : List Nat) : Bool := decide (files.length ≤ 5) && keepsEach [] files

theorem keepsEach_nodup (files kept : List Nat) (h : keepsEach kept files = true) :
    files.Nodup ∧ ∀ file ∈ files, file ∉ kept := by
  induction files generalizing kept with
  | nil => simp
  | cons file rest ih =>
    simp only [keepsEach, Bool.and_eq_true, Bool.not_eq_true', List.contains_eq_mem, decide_eq_false_iff_not] at h
    obtain ⟨once, others⟩ := ih (file :: kept) h.2
    refine ⟨List.nodup_cons.mpr ⟨fun again => others file again List.mem_cons_self, once⟩, ?_⟩
    intro f member
    rcases List.mem_cons.mp member with rfl | later
    · exact h.1
    · exact fun seen => others f later (List.mem_cons_of_mem _ seen)

/-- A message carries at most five files, each one once: refusing each repeated file is enough. -/
@[rule "B-BR-HELP-03"]
theorem message_has_at_most_five_different_files (files : List Nat) (h : attached files = true) :
    files.length ≤ 5 ∧ files.Nodup := by
  simp only [attached, Bool.and_eq_true, decide_eq_true_eq] at h
  exact ⟨h.1, (keepsEach_nodup files [] h.2).1⟩

/-! ### Transfers (B-BR-HELP-05) -/

/-- Transfers in progress: the account and the client address of each, 0 when it is not known. -/
abbrev Lane := List (Nat × Nat)

inductive Step
  | start (account address : Nat)
  /-- The transfer at this place ends. -/
  | leave (place : Nat)

def ofAccount (l : Lane) (a : Nat) : Nat := (l.filter fun t => t.1 == a).length
def ofAddress (l : Lane) (a : Nat) : Nat := (l.filter fun t => t.2 == a).length

/-- The shares of `http.lane.take`. -/
def mayStart (perAccount perAddress : Nat) (l : Lane) (account address : Nat) : Bool :=
  (account == 0 || decide (ofAccount l account < perAccount)) &&
    (address == 0 || decide (ofAddress l address < perAddress))

def step (perAccount perAddress : Nat) (l : Lane) : Step → Lane
  | .start a b => if mayStart perAccount perAddress l a b then l ++ [(a, b)] else l
  | .leave n => l.eraseIdx n

def lane (perAccount perAddress : Nat) (steps : List Step) : Lane := steps.foldl (step perAccount perAddress) []

def fair (perAccount perAddress : Nat) (l : Lane) : Prop :=
  ∀ holder, holder ≠ 0 → ofAccount l holder ≤ perAccount ∧ ofAddress l holder ≤ perAddress

theorem step_is_fair (m n : Nat) (l : Lane) (s : Step) (h : fair m n l) : fair m n (step m n l s) := by
  intro holder named
  have ⟨x, y⟩ := h holder named
  cases s with
  | leave place =>
    have less := List.eraseIdx_sublist l place
    exact ⟨Nat.le_trans (less.filter _).length_le x, Nat.le_trans (less.filter _).length_le y⟩
  | start a b =>
    simp only [step]
    split
    · next ok =>
      simp only [mayStart, Bool.and_eq_true, Bool.or_eq_true, beq_iff_eq, decide_eq_true_eq] at ok
      simp only [ofAccount, ofAddress, List.filter_append, List.length_append] at *
      constructor
      · by_cases same : a = holder
        · subst same; rcases ok.1 with zero | less
          · exact absurd zero named
          · simp; omega
        · simp [same]; exact x
      · by_cases same : b = holder
        · subst same; rcases ok.2 with zero | less
          · exact absurd zero named
          · simp; omega
        · simp [same]; exact y
    · exact ⟨x, y⟩

/-- No account and no address ever holds more than its share, in any order of transfers. -/
@[rule "B-BR-HELP-05"]
theorem no_sender_takes_more_than_its_share (steps : List Step) (holder : Nat) (named : holder ≠ 0) :
    ofAccount (lane 2 8 steps) holder ≤ 2 ∧ ofAddress (lane 2 8 steps) holder ≤ 8 := by
  have : ∀ (steps : List Step) (l : Lane), fair 2 8 l → fair 2 8 (steps.foldl (step 2 8) l) := by
    intro steps
    induction steps with
    | nil => exact fun _ h => h
    | cons s rest ih => exact fun l h => ih _ (step_is_fair 2 8 l s h)
  exact this steps [] (by intro _ _; simp [ofAccount, ofAddress]) holder named

/-- `http.ContentDeadline`, in seconds. -/
def deadline (length : Nat) : Nat := 60 + length / (64 * 1024)

/-- A line of 64 KiB a second always finishes its download, however long the file. -/
@[rule "B-BR-HELP-05"]
theorem slow_line_finishes (length : Nat) : length < (64 * 1024) * deadline length := by
  unfold deadline
  have := Nat.lt_div_mul_add (a := length) (b := 64 * 1024) (by decide)
  omega

/-! ### Addresses (B-BR-HELP-04) -/

inductive Door | part | file | smallCopy | support
  deriving DecidableEq, Repr

namespace Door
def all : List Door := [.part, .file, .smallCopy, .support]
def code : Door → String | part => "part" | file => "file" | smallCopy => "small-copy" | support => "support"
/-- The part number or the administrator, where the address is bound to one. -/
def bound (d : Door) (detail : Nat) : Nat := if d = .part ∨ d = .support then detail else 0
def lasts (d : Door) : Nat := if d = .part then 15 * 60 else 5 * 60
end Door

inductive FileState | reserved | uploaded | ready | refused | removed
  deriving DecidableEq, Repr

namespace FileState
def all : List FileState := [.reserved, .uploaded, .ready, .refused, .removed]
def code : FileState → String
  | reserved => "RESERVED" | uploaded => "UPLOADED" | ready => "READY" | refused => "REFUSED" | removed => "REMOVED"
end FileState

/-- What a signature covers. Forging one is out of the model: HMAC-SHA-256 is assumed. -/
structure Address where
  door : Door
  file : Nat
  detail : Nat
  expires : Nat
  deriving DecidableEq

def issue (d : Door) (file detail now : Nat) : Address := ⟨d, file, d.bound detail, now + d.lasts⟩

/-- `Service.Content`, `ThumbnailContent`, `AdminContent` and `Part`: the signature first, then the file. -/
def use (a : Address) (d : Door) (file detail now : Nat) (state : FileState) : String :=
  if a.door ≠ d ∨ a.file ≠ file ∨ a.detail ≠ d.bound detail ∨ a.expires ≤ now then "forbidden"
  else if d = .part then (if state = .reserved then "opened" else "conflict")
  else if state = .ready then "opened" else "missing"

/-- An address opens the one file and door it was made for, and only until it expires. -/
@[rule "B-BR-HELP-04"]
theorem address_opens_only_what_it_names (d e : Door) (file other detail person made now : Nat) (s : FileState)
    (h : use (issue d file detail made) e other person now s = "opened") :
    e = d ∧ other = file ∧ e.bound person = d.bound detail ∧ now < made + d.lasts := by
  unfold use at h
  split at h
  · simp at h
  · next ok =>
    simp only [issue, not_or, Decidable.not_not, Nat.not_le] at ok
    exact ⟨ok.1.symm, ok.2.1.symm, ok.2.2.1.symm, ok.2.2.2⟩

/-- Bytes that were not processed are served to nobody, support included. -/
@[rule "B-BR-HELP-04"]
theorem unprocessed_bytes_are_never_served (a : Address) (d : Door) (file detail now : Nat) (s : FileState)
    (reading : d ≠ .part) (h : use a d file detail now s = "opened") : s = .ready := by
  unfold use at h
  split at h
  · simp at h
  · by_cases ready : s = .ready
    · exact ready
    · simp [ready] at h

/-- An address to read is good for five minutes. -/
@[rule "B-BR-HELP-04"]
theorem reading_address_lasts_five_minutes (d e : Door) (file other detail person made now : Nat) (s : FileState)
    (reading : d ≠ .part) (h : use (issue d file detail made) e other person now s = "opened") :
    now < made + 300 := by
  have := (address_opens_only_what_it_names d e file other detail person made now s h).2.2.2
  simpa [Door.lasts, reading] using this

/-! ### Retention (B-BR-HELP-10) -/

/-- The dates that one sweep gives to the store: what is older than each goes. -/
structure Cuts where
  uploadedBefore : Nat
  filesOfReportsClosedBefore : Nat
  textOfReportsClosedBefore : Nat
  unfinishedCreatedBefore : Nat

/-- `application.Sweeper.Sweep`. -/
def cuts (now : Nat) : Cuts := ⟨now - 180 * day, now - 30 * day, now - 365 * day, now - day⟩

def fileGoes (now uploaded : Nat) (closed : Option Nat) : Bool :=
  decide (uploaded < (cuts now).uploadedBefore) ||
    match closed with | some c => decide (c < (cuts now).filesOfReportsClosedBefore) | none => false

/-- A file of an open report stays 180 days; after that it goes even if the report is still open. -/
@[rule "B-BR-HELP-10"]
theorem file_of_an_open_report_goes_after_180_days (now uploaded : Nat) :
    fileGoes now uploaded none = true ↔ uploaded + 180 * day < now := by
  simp only [fileGoes, Bool.or_false, decide_eq_true_eq]; simp only [cuts]; omega

/-- A file goes 30 days after its report closed, and never while both terms still run. -/
@[rule "B-BR-HELP-10"]
theorem file_goes_thirty_days_after_the_report_closed (now uploaded closed : Nat) :
    fileGoes now uploaded (some closed) = true ↔ uploaded + 180 * day < now ∨ closed + 30 * day < now := by
  simp only [fileGoes, Bool.or_eq_true, decide_eq_true_eq]; simp only [cuts]; omega

/-- The text outlives the files: one sweep never deletes a report whose files must still stay. -/
@[rule "B-BR-HELP-10"]
theorem text_outlives_the_files (now closed uploaded : Nat) (h : closed < (cuts now).textOfReportsClosedBefore) :
    fileGoes now uploaded (some closed) = true := by
  rw [file_goes_thirty_days_after_the_report_closed]
  simp only [cuts, day] at *; omega

/-! ### Cases for the code -/

def stateCases : Array Json :=
  (Status.all.flatMap fun s => Event.all.map fun e =>
    vector (Json.mkObj [("from", s.code), ("event", e.code)]) (((next s e).map Status.code).getD "")).toArray

def quietCases : Array Json :=
  (Status.all.flatMap fun s =>
    [0, 7 * day - 1, 7 * day, 7 * day + 1, 30 * day - 1, 30 * day, 30 * day + 1, 400 * day].map fun (silence : Nat) =>
      vector (Json.mkObj [("status", s.code), ("silence", silence)]) (quietCloses s silence)).toArray

def texts : List (List Char) :=
  [ [], [' ', '\n', '\t'], "abc".toList, "abcd".toList, " a b ".toList, "two\nlines".toList, "a\t\tb  c d".toList,
    "  first \n\n second line ".toList, many 119 'x', many 120 'x', many 121 'x', many 119 'x' ++ " y z".toList,
    many 120 'x' ++ " y".toList, many 120 '你', many 121 '⛽', many 3999 'x', many 4000 'x', many 4001 'x', many 4000 '⛽',
    many 4001 '⛽', many 17020 ' ' ++ "abcd".toList, many 17021 ' ' ++ "abcd".toList,
    ['a', code 0, 'b', code 0x1B, 'c', code 0x7F, 'd', code 0x9F], ['a', code 0x0D, '\n', 'b', 'c', 'd'] ] ++
  [0x200B, 0x200E, 0x200F, 0xFEFF, 0x2029, 0x202A, 0x202E, 0x202F, 0x205F, 0x2060, 0x2066, 0x2069, 0x206A,
    0x200D].map fun n => ['a', 'b', code n, 'c', 'd']

def answer (t : Option (List Char)) : Json := match t with
  | some t => Json.mkObj [("accepted", true), ("text", text t)]
  | none => Json.mkObj [("accepted", false), ("text", "")]

/-- 0x2029, 0x202F and 0x205F are spaces that this model does not know, so they are only cases of the message. -/
def forOneLine : List (List Char) :=
  texts.filter fun raw => raw.length < 300 && raw.all fun c => ![0x2029, 0x202F, 0x205F].contains c.toNat

def bodyCases : Array Json :=
  (texts.map fun raw => vector (Json.mkObj [("raw", text raw)]) (answer (body raw))).toArray

def subjectCases : Array Json :=
  (forOneLine.map fun raw => vector (Json.mkObj [("raw", text raw)]) (answer (subject raw))).toArray

def previewCases : Array Json :=
  ((forOneLine.filterMap body).map fun t =>
    vector (Json.mkObj [("body", text t)]) (text (preview t))).toArray

def declarationCases : Array Json :=
  ([Kind.picture, .recording, .other].flatMap fun k => [true, false].flatMap fun (hash : Bool) =>
    [0, 1, mib, 3 * mib - 1, 3 * mib, 3 * mib + 1, 20 * mib - 1, 20 * mib, 20 * mib + 1].map fun (size : Nat) =>
      vector (Json.mkObj [("kind", k.code), ("size", size), ("hash", hash)])
        (Json.mkObj [("answer", declaration k size hash), ("held", held k size)])).toArray

def partCases : Array Json :=
  ([0, 1, mib - 1, mib, mib + 1, 2 * mib, 3 * mib - 1, 3 * mib, 19 * mib + 1, 20 * mib - 1, 20 * mib].map
    fun (size : Nat) => vector (Json.mkObj [("size", size)]) (toJson (parts size))).toArray

def attachedCases : Array Json :=
  (([[], [1], [1, 2], [1, 1], [1, 2, 3, 4, 5], [5, 4, 3, 2, 1], [1, 2, 3, 4, 5, 6], [1, 2, 3, 4, 1],
    [1, 1, 1, 1, 1, 1]] : List (List Nat)).map fun files =>
      vector (Json.mkObj [("files", toJson files)]) (attached files)).toArray

def laneCases : Array Json :=
  let run (steps : List Step) : List Bool × Lane := steps.foldl (fun (answers, l) s => match s with
    | .start a b => (answers ++ [mayStart 2 8 l a b], step 2 8 l s)
    | .leave _ => (answers, step 2 8 l s)) ([], [])
  let named : Step → Json
    | .start a b => Json.mkObj [("account", a), ("address", b), ("leave", (-1 : Int))]
    | .leave n => Json.mkObj [("account", 0), ("address", 0), ("leave", (n : Int))]
  let start := Step.start
  let lists : List (List Step) :=
    [ [start 1 1, start 1 1, start 1 1], [start 1 1, start 1 2, start 1 3, start 2 1],
      [start 1 1, start 1 1, .leave 0, start 1 1, start 1 1], [start 0 0, start 0 0, start 0 0, start 0 0],
      [start 1 0, start 1 0, start 1 0], (List.range 10).map (fun n => start (n + 1) 1),
      (List.range 9).map (fun n => start (n + 1) 1) ++ [.leave 3, start 9 1, start 10 1],
      (List.range 9).map (fun n => start (n / 2 + 1) 1) ++ [start 5 2, start 5 2, start 6 0],
      (List.range 9).map (fun _ => start 0 7) ++ [.leave 7, .leave 0, start 0 7, start 1 7, start 1 7] ]
  (lists.map fun steps => vector (Json.mkObj [("steps", Json.arr (steps.map named).toArray)])
    (toJson (run steps).1)).toArray

def deadlineCases : Array Json :=
  ([0, 1, 65535, 65536, 65537, 3 * mib, 20 * mib - 1, 20 * mib].map fun (length : Nat) =>
    vector (Json.mkObj [("length", length)]) (deadline length : Nat)).toArray

def addressCases : Array Json :=
  let one (d e : Door) (file detail now : Nat) (s : FileState) : Json :=
    vector (Json.mkObj [("issued", d.code), ("used", e.code), ("same_file", file == 1), ("same_detail", detail == 1),
      ("now", now), ("state", s.code)]) (use (issue d 1 1 0) e file detail now s)
  let right (d : Door) : FileState := if d = .part then .reserved else .ready
  ((Door.all.flatMap fun d => Door.all.flatMap fun e => [1, 2].flatMap fun file => [1, 2].map fun detail =>
      one d e file detail 0 (right e)) ++
    (Door.all.flatMap fun d => FileState.all.flatMap fun s =>
      [299, 300, 301, 899, 900].map fun now => one d d 1 1 now s)).toArray

def cutCases : Array Json :=
  ([1900000000, 1900000001, 2000000000].map fun (now : Nat) =>
    let c := cuts now
    vector (Json.mkObj [("now", now)]) (Json.mkObj [("uploaded_before", c.uploadedBefore),
      ("files_closed_before", c.filesOfReportsClosedBefore), ("text_closed_before", c.textOfReportsClosedBefore),
      ("unfinished_before", c.unfinishedCreatedBefore)])).toArray

def vectors : List Vectors :=
  [ ⟨"community/helpdesk-state", ["B-BR-HELP-06"], stateCases⟩,
    ⟨"community/helpdesk-quiet", ["B-BR-HELP-06"], quietCases⟩,
    ⟨"community/helpdesk-preview", ["B-BR-HELP-06"], previewCases⟩,
    ⟨"community/helpdesk-message", ["B-BR-HELP-02"], bodyCases⟩,
    ⟨"community/helpdesk-subject", ["B-BR-HELP-02"], subjectCases⟩,
    ⟨"community/helpdesk-declaration", ["B-BR-HELP-03", "B-BR-HELP-05"], declarationCases⟩,
    ⟨"community/helpdesk-parts", ["B-BR-HELP-05"], partCases⟩,
    ⟨"community/helpdesk-attached", ["B-BR-HELP-03"], attachedCases⟩,
    ⟨"community/helpdesk-shares", ["B-BR-HELP-05"], laneCases⟩,
    ⟨"community/helpdesk-deadline", ["B-BR-HELP-05"], deadlineCases⟩,
    ⟨"community/helpdesk-address", ["B-BR-HELP-04"], addressCases⟩,
    ⟨"community/helpdesk-retention", ["B-BR-HELP-10"], cutCases⟩ ]

end Abastevo.CommunityHelpdesk
