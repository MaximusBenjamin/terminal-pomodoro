# tpom widgets for iPhone (Scriptable)

Home-screen and lock-screen widgets for tpom that never expire. They run in
[Scriptable](https://apps.apple.com/app/scriptable/id1405459188), a free App
Store app, so there is no sideloading, no 7-day re-signing and no paid Apple
developer account.

The widgets read your public page, so you must be on the public board: in tpom,
on the Settings tab, press `v`. While you are not, the answer is `not found`.

What they show:

- today's hours against a daily goal (bar or ring, turns green at the goal)
- the streak (flame) and leeway left this week
- per-category hours today, with optional per-category goals
- the live timer from the terminal or the app: it counts down (or up in
  overtime) on its own between refreshes
- this week's hours, and on the large widget a Monday-to-Sunday bar chart
- with `view=total`, lifetime study hours and a level per 100 hours (below)

| Size | Where | Content |
|---|---|---|
| Small | home screen | goal ring with today's hours; streak chip and the timer pill (or week chip) |
| Medium | home screen | goal ring, streak and week chips; timer pill and per-category bars in each category's colour |
| Large | home screen | ring, "1.4h to go", chips, timer pill, all categories in two columns, the week chart with a goal line |
| Circular | lock screen | gauge of today against the goal |
| Rectangular | lock screen | one of five panels, picked with `view=` (below) |
| Inline | lock screen (above the clock) | `⏱ 2.4h/4h · 🔥12` |

### Lock screen: two panels side by side

A rectangular widget takes half the lock-screen row, so two fit side by side.
Give each one a different panel in its **Parameter** field:

| Parameter | Panel |
|---|---|
| `view=today` | gauge with today's hours, "1.4h to go", streak in days |
| `view=timer` | the live timer large (`Maths · paused`, `17:43`) with its progress; the top categories when nothing runs |
| `view=categories` | the top three categories today with bars and hours |
| `view=total` | lifetime hours large, the level, a bar towards the next one |
| (empty) | everything in one: today / goal, streak, bar, and the timer or top categories |

A good pair is `view=today` on the left and `view=timer` on the right.
Lock-screen widgets are tinted by iOS, so they use weight, size and symbols
rather than colour.

### Lifetime total: `view=total`

Put `view=total` in a widget's **Parameter** field to show all study hours ever
logged (the sum of the categories' all-time hours) instead of today. Every 100
hours is a level: 283.4 h is level 2, 83.4 % of the way to level 3.

| Size | Shows |
|---|---|
| Circular | gauge through the current level, rounded hours in the middle, `Lv 2` |
| Rectangular | `283.4h`, `Level 2`, a progress bar |
| Inline | `283h · Lv 2` |
| Small | `283.4h`, level, progress bar, hours to the next level |
| Medium | the same, plus today and this week |

The large widget has no total layout and looks as it does without the
parameter. Categories archived in tpom are not in the endpoint's per-category
list, so their hours are not counted here.

## Install (about 3 minutes, once)

1. Install **Scriptable** from the App Store.
2. Open `tpom-widget.js` from this folder and copy the whole file. (Updating:
   replace the script's whole text in Scriptable; the widgets keep their
   settings.) The easiest
   way to get it on the phone: open the file on GitHub in Safari on the phone,
   tap **Raw**, select all, copy. (Or AirDrop / Notes from the Mac.)
3. In Scriptable tap **+**, paste, tap the title at the top and rename the
   script to `tpom`. Tap **Done**.
4. Tap the script once to run it: a medium preview with your numbers appears.
   This also checks the connection.
5. Home screen: long-press an empty spot, **Edit**, **Add Widget**, pick
   **Scriptable**, choose a size, add it. Long-press the new widget, **Edit
   Widget**, set **Script** to `tpom`. Leave **When Interacting** at **Run
   Script** (tap opens the preview) or set it to **Open URL** with your web
   dashboard address.
6. Lock screen: long-press the lock screen, **Customize**, **Lock Screen**, tap
   the widget row (or the date line for inline), add **Scriptable**, tap the
   placeholder and set **Script** to `tpom`.

Repeat step 5 or 6 for more sizes; each widget is a separate instance of the
same script.

## Settings

Per widget, in its **Parameter** field (long-press, Edit Widget):

```
goal=5
goal=4;mathematics=2;programming=1.5
view=timer;goal=5
view=total
```

`goal` is the daily goal in hours (default 4). Any other `name=hours` entry is
a daily goal for that category (names as in tpom, case does not matter). Use a
dot for decimals; `;` or `,` separates entries. `view=` picks the lock-screen
panel, or `view=total` for the lifetime layout (above). `handle=...` reads another public profile.

For defaults that apply to every widget, edit the constants at the top of the
script in Scriptable: `DAILY_GOAL_HOURS`, `CATEGORY_GOALS`, `TAP_URL`.

## How it works

The script makes one plain `GET` to the stats endpoint,
`https://dqnvsgtksqhbrmqchlds.supabase.co/functions/v1/stats?handle=maximus`
(the Supabase Edge Function `stats`, the same one the web dashboard and the
knowledge hub read). No key is stored on the phone: the endpoint only answers
for people on the public board, and it
is read-only.

The last good response is cached in Scriptable's local documents folder. When
the phone is offline or the Supabase project is paused, the widget keeps the
last numbers and marks them `offline HH:MM`; a cached response from an earlier
tpom day (4 AM boundary) shows today as 0 rather than yesterday's hours.

iOS decides when widgets refresh (typically every 15 to 30 minutes, less often
on low battery). The script asks for 15 minutes, or for the end of a running
timer if that is sooner. A running timer's clock ticks live regardless.

The streak shown is the endpoint's streak with one correction: leeway days at
the old end of the run that never bridged a studied day are not counted (the
shared streak code counts a run of pure leeway days as a streak).

## If something is wrong

- **"Cannot reach the stats endpoint"** and no numbers: the Supabase project
  is probably paused (free projects pause after a week without activity).
  Restore it in the Supabase dashboard; the widget recovers on its next
  refresh.
- **`not found`**: the handle is wrong, or that person is not on the public board
  (`v` on the Settings tab). A widget that has numbers already keeps showing the
  last ones, marked `offline HH:MM`.
- **A paused timer that never goes away**: tpom still has a paused timer.
  Stop or reset it in tpom (`s` or `r`) and the widget clears.

## Tests

The data logic (goal, per-category today, streak correction, stale cache,
total and level) and the `view=total` layout selection have
tests that run without Scriptable:

```bash
node --test widgets/scriptable/
```
