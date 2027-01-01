---
name: forum-editorial
description: Plan, research, write, check and schedule posts of the Abastevo forum. Use for any editorial post, data report, news item or agenda of posts for the forum.
---

# Forum editorial

One post answers one question of a driver, a family or a fleet manager, with
facts that anybody can check. The rules of the publication itself are in
[the forum contract](../../../docs/product/forum/contract.md) (B-BR-FOR-20). The
sentences, titles and closings follow [forum-copy](../forum-copy/SKILL.md).

## The steps

1. **Read the agenda first.** `python3 scripts/forum_agenda.py list` shows what is
   public and what waits. A theme already covered comes back only with a new
   question or new data.
2. **Write the question** in one sentence, and who asks it. Drop the theme when
   the answer is "it depends" and the text cannot say on what.
3. **Collect the facts** (see Sources). Write each number with its source, its
   date and its method before the first paragraph exists.
4. **Write** with the structure of the format.
5. **Check as a stranger.** Somebody who did not write the text redoes every
   calculation, opens every source and tries to prove a sentence wrong. A
   sentence without proof goes out.
6. **Validate**: `python3 scripts/forum_agenda.py validate posts.json`.
7. **Schedule**, then list again. Any later edit stops the publication until the
   post is scheduled again.

## Formats

| Format | Use | Structure |
|--------|-----|-----------|
| `REPORT` | A question answered with our own calculation | The finding, then the numbers in a list, what they mean in money for one tank or one month, what they do not show, method |
| `ARTICLE` | How to decide or do something | The mistake or doubt, the method in steps, one worked example, what people forget |
| `NEWS` | A rule or fact with a date | What changes and when, who is affected, what to do before, what is still open |

Categories: `FUELS`, `ELECTRIC`, `TRAFFIC_RULES`, `VEHICLES_TECH`,
`ROADS_MOBILITY`, `DRIVER_ECONOMY`, `ABASTEVO_DATA`.

## Sources

- A law, a tax or a deadline comes from the official text: Diário Oficial,
  Planalto, ANP, Confaz, ANEEL, Contran, Inmetro. A newspaper only helps to find
  it.
- The number of the act, its date and its present state (in force, changed,
  suspended) are checked on the day of the writing. When the fact can still
  change before the publication date, the text says on which day it was written
  and where the reader confirms it.
- A price comes from the ANP weekly survey in our database, read only. Say the
  week, the number of stations and that the calculation is ours. Compare the same
  station with itself when the question is a difference, and say when the
  sample of a state is small. Never publish a group with fewer than 30 stations as
  an average of that state.
- Average weights each station the same and is not the average that ANP
  publishes; the text says so.
- An example with invented numbers is called "exemplo ilustrativo".
- Never name a brand, a chain or a station to praise or accuse it. Never publish a
  person's data. Never promise savings.

## Limits of the product

Title up to 120 characters (aim at 75), summary up to 400 (aim at 150), body up to
4,000 in plain text. The app and the site turn a short line without final
punctuation into a subheading and lines that start with `- ` into a list. There
is no bold, link, table or picture. `landing_route` points at one guide or tool
of the site that continues the subject.

## The agenda

Posts leave at 09:00 of Brasília, on Mondays, Wednesdays and Fridays, at most one
per day. A data report leaves within five weeks of its survey week. A text about
a date leaves at least four days before it.
