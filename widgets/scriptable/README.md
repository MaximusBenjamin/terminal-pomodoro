# tpom widgets for iPhone (Scriptable)

Home-screen and lock-screen widgets for tpom that never expire. They run in
[Scriptable](https://apps.apple.com/app/scriptable/id1405459188), a free App
Store app, so there is no sideloading, no 7-day re-signing and no paid Apple
developer account.

What they show:

- today's hours against a daily goal (bar or ring, turns green at the goal)
- the streak (flame) and leeway left this week
- per-category hours today, with optional per-category goals
- the live timer from the terminal or the app: it counts down (or up in
  overtime) on its own between refreshes
- this week's hours, and on the large widget a Monday-to-Sunday bar chart

| Size | Where | Content |
|---|---|---|
| Small | home screen | today / goal, streak, live timer or week |
| Medium | home screen | the small widget plus the top categories |
| Large | home screen | everything, plus the week chart |
| Circular | lock screen | ring with today's hours |
| Rectangular | lock screen | today / goal, streak, live timer or top categories |
| Inline | lock screen (above the clock) | `⏱ 2.4h/4h · 🔥12` |

## Install (about 3 minutes, once)

1. Install **Scriptable** from the App Store.
2. Open `tpom-widget.js` from this folder and copy the whole file. The easiest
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
```

`goal` is the daily goal in hours (default 4). Any other `name=hours` entry is
a daily goal for that category (names as in tpom, case does not matter). Use a
dot for decimals; `;` or `,` separates entries. `handle=...` reads another
public profile.

For defaults that apply to every widget, edit the constants at the top of the
script in Scriptable: `DAILY_GOAL_HOURS`, `CATEGORY_GOALS`, `TAP_URL`.

## How it works

The script makes one plain `GET` to the stats endpoint,
`https://dqnvsgtksqhbrmqchlds.supabase.co/functions/v1/stats?handle=maximus`
(the Supabase Edge Function `stats`, the same one the web dashboard and the
knowledge hub read). No key is stored on the phone: the endpoint only answers
for profiles that opted into public sharing (`user_settings.is_public`), and it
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
- **`not found`**: the handle is wrong or public sharing is off for it.
- **A paused timer that never goes away**: tpom still has a paused timer.
  Stop or reset it in tpom (`s` or `r`) and the widget clears.

## Tests

The data logic (goal, per-category today, streak correction, stale cache) has
tests that run without Scriptable:

```bash
node --test widgets/scriptable/
```
