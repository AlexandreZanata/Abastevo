# Offline games

Five classic games for a break on the road: 2048, Carga Certa, Paciência, Damas
and Dominó. Entry: Profile → Games. The look and the picture masters are in
[road-classics-v1](../assets/games/road-classics-v1/README.md).

Android and iPhone play the same games: the same rules, numbers, texts and
pictures, each with its native screens.

| Part | Android | iPhone |
|---|---|---|
| Rules, no framework | `domain/.../domain/games` | `AnpFuelCore/*Game*.swift` |
| Screens | `app/.../app/games` | `AnpFuelShell/*Game*View.swift`, `GameTable`, `GameChrome` |
| Cases that both run | `contracts/testdata/games/*.psv` | the same files |
| Pictures, made by `kit/export.py` | `res/drawable-nodpi/game_*.webp` | the same files, bundled by `project.yml` |

## Rules of every game

**B-BR-GAME-01 · Offline and free.** The games run from the installed app without
network, account, location, ads, rewards or downloads. They never touch prices,
trust or coins. Records stay on the device and are never a ranking.

**B-BR-GAME-02 · One result for one start.** A game is a value: a seed and a list
of actions always give the same game on both apps. The random sequence is
xorshift32 with 32-bit wrap and a logical right shift; seed 0 starts as 1; `next(n)`
is the unsigned state modulo n. A shuffle goes from the last item down to the
second and swaps item `i` with item `next(i + 1)`. An action that the rules forbid
changes nothing.

**B-BR-GAME-03 · A game waits for the player.** Each game keeps its unfinished game
on the device after every action, so closing the app, a call or an empty battery
costs nothing; Carga Certa keeps it after every piece and when it pauses. The games
page offers the last unfinished game first. A saved text that is damaged, impossible
or of another version is dropped before the page can offer it, and a new game starts.
A finished game is not kept.

**B-BR-GAME-04 · New game asks first.** "Novo jogo" asks before it drops a game that
has at least one action. Ignore both answers for the first 700 milliseconds
after opening the question. The buttons of a result wait for as long, also at the
end of a Dominó round. A second tap on the same spot must never start a new game or
hide a result that nobody read. Leaving the page never asks because nothing is lost.

**B-BR-GAME-05 · Records.** One number for each game: best score (2048), most rows
(Carga Certa), best time in seconds (Paciência, lower is better), won games (Damas)
and won matches (Dominó). Zero means none yet. An undo never lowers a record.

**B-BR-GAME-06 · Made for tired eyes.** Every touch place is 48 dp or more where the
board allows it, every action has a word under its icon and nothing depends on colour
alone. The text on the table keeps the size of the drawing; the text around it follows
the font size of the phone. No word of a button breaks: two buttons of a panel stand one
under the other where they need it. No clock presses the player except in Carga Certa,
whose pace is calm until the player changes it. A resting finger on the table cannot
block another finger. Once another finger has played on the table or used a button of
the page, the resting finger adds no move when it lifts. In Carga Certa both hands may
play at the same time, so a tap of up to 400 milliseconds on the truck still turns the
piece while a button is used. At the end of 2048, the result includes the score. At a
Carga Certa pause, the screen reader can read the falling piece and all nine column
heights. The iPhone help and settings controls keep their 40-point artwork inside
a 48 by 48 point rectangular touch area. The 2048 screen check measures the
accessible frames and tests that both buttons are hittable.

**B-BR-GAME-07 · Table.** The table is drawn on a page 412 units wide and scaled to
the room it gets, at most 1.6 times. To keep the title it may shrink to 90 percent of
the full width; below that the title leaves and the line of instruction stays. When
the board alone still does not fit, everything gets smaller. The numbers and the
buttons follow the font size of the phone up to 1.3 times. On a phone that lies
down, from 520 dp of width and 296 dp of height on, all four controls of Carga
Certa and the main button of its pause stay in view without scrolling, also with
those largest letters.

## 2048

**B-BR-GAME-10.** 4 × 4 plates. A new game has two plates. A move slides every plate
as far as it goes; two equal plates that meet become their sum, once in that move,
starting at the side of the move, and add the sum to the score. After a move that
changed something, one plate enters an empty place: the place is `next(empty places)`
in reading order, then the value is 4 when `next(10)` is 0 and 2 otherwise. A move
that changes nothing is not a move.

**B-BR-GAME-11.** The game ends when no move changes anything. Reaching 2048 is told
once and the game goes on.

## Carga Certa

**B-BR-GAME-20.** Falling crates on a truck: a field of 9 columns and 14 rows and nine
pieces of three or four crates, each with its own colour and symbol. The next pieces
come from rounds that hold each of the nine pieces once. It is its own game: no name,
field, colours or pieces of any other falling-block game.

**B-BR-GAME-21.** 60 ticks a second. One row falls every 60 ticks (calm), 42 (normal)
or 27 (fast). Calm never speeds up; the other two lose one tick for every five closed
rows, down to 24 and 12. A piece that cannot fall at its turn stays there. Full rows
leave together and give 100, 250, 450 or 700 points for one to four rows.

**B-BR-GAME-22.** Left, right and turn act at once when there is room; a turn that
does not fit tries one place to the left, then one to the right. "Descer" takes the
piece to its landing place at once, and it can still slide until its next turn to
fall. The landing place is always drawn. The game ends when a new piece does not fit.
Leaving the app or the page pauses it.

## Paciência

**B-BR-GAME-30.** Klondike, one card at a time, any number of turns through the pile.
Kings go to empty columns. A run of open cards moves together. A card may come back
from its suit pile to a column.

**B-BR-GAME-31.** Points: 10 for a card that reaches a suit pile, 5 for a card that
goes from the turned cards to a column, 5 for a closed card that opens, 10 less for
a card that leaves a suit pile. Never below zero. Every action counts as one move,
turning the pile over too. The time counts only while the page is open.

**B-BR-GAME-32.** A touch sends a card to its best place: a suit pile first, then a
column where the move opens a closed card, then any other column. Dragging also works.
When every card is open, "Terminar" sends them all to the suit piles.

## Damas

**B-BR-GAME-40.** Brazilian rules on 8 × 8: men walk one square forward and capture
forward and backward; kings fly. Capturing is an obligation, and only the ways that
take the most pieces count. A piece is passed over once and leaves the board at the
end of the move. A man that ends its move on the last row becomes a king; one that
only passes there does not. A capture continues automatically while all paths
take the same pieces and end on the same square. At a choice the player can
touch the waiting piece to begin the capture again.

**B-BR-GAME-41.** A side without a move loses. The game is drawn after 20 moves of
each side with kings only and no capture, or when the same position with the same
side to move comes a third time.

**B-BR-GAME-42.** The player has the red caps, on the near side, and opens the first
game; after that the opening alternates. The phone plays at one of three levels, with
a limit of positions and not of time, so both apps play equally well. "Desfazer"
takes back the last move of the player and the answer of the phone.

## Dominó

**B-BR-GAME-50.** Double six, two players, seven tiles each and fourteen in the pile.
The first round of a match opens with the highest double in the two hands, or with the
heaviest tile when there is none; the winner of a round opens the next one with any
tile. Who cannot play draws until a tile fits; with an empty pile the turn passes.

**B-BR-GAME-51.** The round ends when a hand is empty: the winner gets the points left
in the other hand. When nobody can play, the hand with fewer points gets the
difference; a tie gives nothing and the same side opens again. The first to reach 100
wins the match. The phone plays only with what it may know: its hand, the table and
what the player drew or passed.

## Tests

`./gradlew :domain:test --tests 'com.anpfuel.domain.games.*'` proves the rules and
runs the shared cases; the `Game*Tests.swift` run the same files. A change of a rule
changes its case file in the same commit. The number of positions after each depth of
Damas is checked against the published counts for Brazilian draughts.
