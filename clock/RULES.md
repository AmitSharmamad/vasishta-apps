# Clock: rules

**Status: written on 8 December 2026, from PLAN.md.**

One user's alarms, reminders and timers, and every time one of them rings. REST, JSON in and out, described by an OpenAPI 3.1 file.

The `Date` header of every answer is the app's own time, never the real one.

## Operations

| # | Call | What it does |
|---|---|---|
| 1 | `GET /alarms` | Alarms and reminders, with when each rings next; `kind`, `on` and `q` narrow the list |
| 2 | `POST /alarms` | Creates an alarm or a reminder, once or repeating |
| 3 | `PATCH /alarms/{id}` | Changes only the fields given, switches it on or off, or skips its next ring |
| 4 | `DELETE /alarms/{id}` | Deletes it; its past rings stay |
| 5 | `GET /timers` | Timers, with the time left; `state` narrows the list |
| 6 | `POST /timers` | Starts a timer |
| 7 | `PATCH /timers/{id}` | Pauses or resumes a timer |
| 8 | `DELETE /timers/{id}` | Deletes a timer, whatever its state |
| 9 | `GET /rings` | What rang, rings now or will ring, between `from` and `to`; `state` and `source_id` narrow the list |
| 10 | `POST /rings/{id}/snooze` | Silences one ring for some minutes |
| 11 | `POST /rings/{id}/dismiss` | Ends one ring |
| 12 | `PUT /time-zone` | Moves the user to another time zone |
| 13 | `POST /webhooks` | Starts sending events to an address |
| 14 | `DELETE /webhooks/{id}` | Stops it |

The three `GET` replies also hold `now` and `time_zone`. The `DELETE` calls answer 204 with no body. The `POST` calls on `/alarms`, `/timers` and `/webhooks` answer 201, and everything else 200.

## Words and fields

A moment in a reply is written in the user's present time zone with its offset: `2027-03-23T06:45:00+01:00`. "Now" is the app's own time, in whole seconds.

**An alarm or a reminder.** Both follow the same rules, except for how long they ring (rule 20). "Alarm" below means both.

| Field | Meaning |
|---|---|
| `id` | `al_12` |
| `kind` | `alarm` or `reminder`; it can't be changed |
| `label` | 1 to 100 characters |
| `notes` | Up to 1,000 characters; empty when not given |
| `time` | Local time of day, `06:45`, in whole minutes |
| `date` | The day it rings, or the first day of a repeating one: `2027-03-23`, from 2000-01-01 to 2099-12-31 |
| `repeat` | `null` for once, or how it repeats |
| `on` | Whether it will ring; a new one is on |
| `skipped` | The moment of the ring that will be skipped, or `null` |
| `next_ring` | The moment it will next ring, the skipped one passed over, or `null` |

`repeat` holds `every` (`day`, `week` or `month`), `interval` (1 to 90, 1 when not given), `weekdays` (for `week` only, `monday` to `sunday`) and `until` (the last day, or `null` for no end).

**A timer.**

| Field | Meaning |
|---|---|
| `id` | `tm_3` |
| `label` | 1 to 100 characters |
| `seconds` | Its whole length, 1 to 86,400 |
| `state` | `running`, `paused` or `done` |
| `seconds_left` | 0 when done |
| `ends_at` | The moment it will ring when running, otherwise `null` |

**A ring.**

| Field | Meaning |
|---|---|
| `id` | `rg_41`, counted in the order they go off; `null` while `waiting` |
| `source_id` | The alarm or timer it belongs to, also after that one was deleted |
| `kind`, `label`, `notes` | `alarm`, `reminder` or `timer`, and the text it had when it went off; a timer has no notes |
| `due` | The moment it was first due; a snooze never changes it |
| `state` | See below |
| `snoozes` | How often it was snoozed |
| `rang_at` | The moment it last began to ring, or `null` |
| `again_at` | The moment it will ring again when snoozed, otherwise `null` |
| `ended_at` | The moment it was dismissed or missed, otherwise `null` |

| State | Meaning |
|---|---|
| `waiting` | Not yet due. Worked out from the alarms that are on and the timers that run |
| `ringing` | Going off now |
| `snoozed` | Silent until `again_at` |
| `dismissed` | Ended by the user |
| `missed` | Rang for its whole time with no answer, or jumped over by a move to another time zone (rule 17) |

## Rules

### When an alarm rings

1. A repeat falls on these days, from `date` on:
   - `day`: every `interval` days, counted from `date`.
   - `week`: on each of `weekdays`, in every `interval`-th week. Weeks begin on Monday and are counted from the week of `date`.
   - `month`: on `date`'s day of the month, every `interval` months. A month without that day is passed over.
2. `weekdays` must include the weekday of `date`. Not given or `null` with `week`, it is the weekday of `date`, and that day is then kept like one that was given. So a later change of `date` alone to another weekday is refused with `bad_repeat`; `repeat` has to come with it. With `day` or `month` it must be left out or `null`. It is kept from Monday to Sunday, each day once.
3. `until` is `date` or later, and 2099-12-31 at the latest. That day is included. Nothing rings on a day after 2099-12-31.
4. An alarm rings at its local time, at second 0, in the user's time zone, so its UTC time moves when the clocks change.
5. A time in the hour that is skipped in spring rings later by the size of the skip: 02:30 on 28 March 2027 in Berlin rings at 03:30 summer time. Such a time is never refused.
6. A time that happens twice in autumn rings only at the first of the two.
7. Only days whose moment is later than now can ring. A time that is already past on the day the alarm is created, changed or switched on does not ring that day. Only a move to a time zone where that time is still ahead lets it ring that day after all.
8. Each day rings once. A day that has rung, was skipped or was missed is used up, and so is every day before it, even when a move to another time zone puts its local time ahead again.
9. An alarm that is on always has a ring ahead, and a skipped one counts. When the last one is used up, so also when a one-time alarm goes off, the alarm switches itself off.

### Changing an alarm

10. A request that would leave an alarm on with no ring ahead is refused with `nothing_ahead`. `date` may be past when a repeat still has days ahead. An alarm that is off, and stays off, may have any schedule.
11. A new value for `time`, `date` or `repeat` starts the schedule afresh: used-up days are forgotten, a skip is lost, and the next ring is the first one later than now. The same value sent again changes nothing. `repeat` is replaced whole. Changing the schedule does not switch an alarm on.
12. `skip_next: true` skips the next ring only. While one is being skipped, sending it again changes nothing, also when that one is the last. `skip_next: false` only takes a skip away: it is allowed for every alarm, on or off, once or repeating, and changes nothing when no ring is being skipped. A skipped ring leaves no ring in the history.
13. `skip_next: true` needs a repeating alarm that is on. One that is off has no next ring, and one that rings once is stopped by switching it off: both are refused with `nothing_to_skip`. With other fields in the same request, the others are applied first.
14. Switching off loses a skip. Switched on again, an alarm goes on with the same days.
15. A change to an alarm does not touch a ring that is ringing or snoozed: the ring keeps its label, its notes and its `again_at`. There is one exception: `on: false`, also when the alarm is already off, dismisses the alarm's ringing and snoozed rings. Deleting the alarm does the same.

### The user's time zone

16. All alarms follow the user's time zone and keep their local time. Running timers and snoozed rings keep their moment, since they count real time.
17. A move can jump over a ring: its moment was later than now in the old zone, and is now or earlier in the new one. It is kept as `missed`, with `due` at its moment in the new zone, `rang_at` `null` and `ended_at` now. It did not go off, so no event is sent. A skipped ring that is jumped over is used up and leaves no ring. The reply lists the rings under `missed`, by alarm number, then earliest first.
18. Moving to the zone the user is already in changes nothing.

### Rings

19. What falls due at the same second all goes off, each as its own ring: first snoozed rings that come back, by ring number, then alarms, by alarm number, then timers, by timer number. Ring numbers and events follow this order.
20. An alarm or a timer rings for 10 minutes, a reminder for 60. At exactly that moment after `rang_at` it is `missed`. The time is counted anew after each snooze.
21. A `ringing` or `snoozed` ring can be snoozed for 1 to 60 whole minutes, counted from now, and rings again at that second. A ring can be snoozed 3 times at most; snoozing a snoozed ring counts as one more. The next is refused with `snooze_limit`.
22. A `ringing` or `snoozed` ring can be dismissed. In any other state, snooze and dismiss are refused with `not_ringing`. A waiting ring has no id; `skip_next` is the way to stop it.
23. Snoozing or dismissing a ring changes that ring alone: never its alarm, its timer, or another ring.
24. Rings are never deleted. They are the history.

### Timers

25. A new timer runs at once and rings `seconds` later, in real seconds, also when the clocks change.
26. Pausing keeps the seconds left. Resuming rings that many seconds after now.
27. `state` takes `paused` or `running`. The state it already has changes nothing. A timer that is `done` is refused with `timer_done`.
28. A timer is `done` when it goes off, and stays in the list until it is deleted. Deleting a timer dismisses its ringing or snoozed ring.

### Lists

29. Alarms and timers come by number, lowest first, all on one page. `q` finds text in the label or the notes, with no difference between capital and small letters.
30. `from` and `to` carry an offset, `to` is later than `from`, and they are 92 days apart at most. Give both or neither. Neither means from 24 hours before now to 24 hours after now.
31. A ring is listed when its `due` is `from` or later and before `to`. They come earliest `due` first, then by ring number, then waiting rings by alarm number, then by timer number. There are 50 to a page, `page` asks for the next ones, and `more` says whether there are any. A `source_id` that never existed gives an empty list, not an error.
32. A waiting ring is listed for every day still ahead in the range, the skipped one left out, not only for the next.

### Requests

33. A refused request changes nothing.
34. A field or a query parameter the operation does not know is refused, never ignored. So is `null`, except for `repeat`, `weekdays` and `until`. A label or notes with a broken character, by bytes that are not UTF-8 or by half of one such as `\ud83d` alone, are `malformed`.
35. Every `POST`, `PATCH` and `PUT` needs a JSON object as its body, and none at all is `malformed`. Only `dismiss` needs none; it takes no body or `{}`. A `PATCH` that names no field, `{}`, is `malformed` too.
36. A list with nothing in it is `[]`, never `null`. `weekdays` is `null` when the repeat has none.
37. A query is split at `&` only. One with a bare `;` in it, or not in UTF-8, is `malformed`.
38. Ids are never used again, also not after a deletion.

## Errors

Every error is `{"error": {"code": "...", "message": "...", "details": {}}}`. The message says what is wrong and what to give.

| Status | Codes |
|---|---|
| 400 | `malformed`: not JSON, a missing or unknown field, a wrong type, a value outside a list, a length or a number outside its limits |
| 404 | `not_found`: no such alarm, timer, ring, webhook or path |
| 409 | `not_ringing`, `snooze_limit`, `timer_done`, `nothing_to_skip` |
| 422 | `bad_time`: not a time, a day or a time zone. `bad_repeat`: breaks rule 2 or 3. `nothing_ahead`. `bad_range`: breaks rule 30 |

- When several apply, this order decides: `malformed`, `not_found`, `bad_time`, `bad_repeat`, `nothing_ahead`, then the 409 codes, `not_ringing` before `snooze_limit`.
- `until` that is not a day is `bad_repeat`. `from` or `to` that is not a time is `bad_range`.
- A known path with a method it does not have answers 405 with the code `malformed`.

## Sign-in

None.

## Webhooks

- `POST /webhooks` takes `url` (starting with `http://` or `https://`) and `token` (8 to 200 plain letters, digits or signs, with no spaces). The reply and every other reply leave the token out.
- There is one event, `ring.started`: something went off. It is sent at the first time and again each time a snoozed ring comes back, and at no other time.
- Each webhook that exists at that moment gets one delivery: `{"id": "<delivery id>", "type": "ring.started", "ring": {...}}`, the ring as it was at that moment.
- A delivery carries the token in `X-Clock-Token`, its type in `X-Clock-Event` and its id in `X-Clock-Delivery`.
- Deliveries are tried one after another, in the order the rings went off, then by webhook number.
- An answer counts only when it came whole within 5 seconds, its body included; otherwise the try has no status. With no 2xx answer, it is sent again 10 seconds later, and once more 60 seconds after that, in real time, with the same id. Then it is given up. A redirect is not followed and counts as no 2xx answer. A later delivery does not wait for these tries.
- Deleting a webhook gives up what was still to be sent to it: held deliveries and tries to come.
- What is still to be sent outlives a restart. A delivery cut off by a restart may come twice, with the same id.
- Delivery ids are the only random ones, because a receiver may remember the ids it has seen across a reset.

## What can happen from outside

`POST /reset` with no body always puts back the app's own starting data, `data/clock.json`, also after other data was loaded and after a restart. With data, it loads that until the next reset.

`PUT /time` is the only thing that moves the app's time. A step over several rings makes each go off once, in order, at its own moment. It goes no further than 2099-12-31T23:59:59Z. A time before now, later than that, or not in whole seconds is refused with `bad_time`.

`POST /happen` on the test controls takes one of these. The first four are what the user does at the device itself:

| Name | Fields | What it does |
|---|---|---|
| `snooze` | `ring`, `minutes` | As operation 10 |
| `dismiss` | `ring` | As operation 11 |
| `switch` | `alarm`, `on` | As operation 3 with `on` alone |
| `travel` | `time_zone` | As operation 12 |
| `webhook_repeat` | | The delivery that was last sent for the first time is sent once more, with the same id |
| `webhook_delay` | `release`, or nothing | With nothing, deliveries made from now on are held. With a list of held delivery ids, those are sent first and in that order, then the other held ones, and holding ends |
| `webhook_false` | | The same delivery is sent once with a new id in the header and a wrong token |

- The first four obey every rule above, answer as their operation does, and send no event.
- The first and last webhook tricks wait for the answer, and reply `{"done": "<name>"}`. With nothing sent yet they are refused with `not_found`. `webhook_delay` replies `{"held": [ids]}`, those still held.

`GET /deliveries` gives `{"deliveries": [...], "held": [ids]}`. Each delivery has `id`, `webhook_id`, `url`, `type`, `ring_id`, `state` (`waiting`, `held`, `delivered` or `given_up`) and `tries`, each with `at` in real time and `status`, which is `null` when no answer came. A false delivery is listed like any other.

`GET /changes` has the kinds `time_zone` (its id is `time_zone`), `alarm`, `timer`, `ring` and `webhook`, in that order, then by number. Its records are as the app keeps them: moments in UTC, waiting rings left out, `skipped` as a day, and `last_day`, an alarm's last used-up day. A webhook's token is left out.

## What must always hold

The random tests check these after every action:

1. No alarm has used up the same day twice, unless its `time`, `date` or `repeat` was changed in between.
2. An alarm that is on has a ring ahead, and only a repeating alarm that is on has a skip.
3. No ring rings longer than rule 20 allows, none is snoozed more than 3 times, and `again_at` is later than now.
4. A snooze or a dismissal left every alarm, timer and other ring as it was.
5. Each time something went off, each webhook of that moment got one delivery, in order.
6. One step of `PUT /time` and many small ones give the same data.
7. A refused request left the data as it was.
8. `GET /changes` applied to the starting data gives the current data.

## Starting data

- The app's date is Monday 22 March 2027, 09:00 in Berlin. The clocks in Europe change on 28 March.
- `data/clock.json` is a list of what the user did since 22 February, such as creating, changing, snoozing and dismissing. It is played through the rules above, in order, so an impossible one stops the start. Its forms are in "The data's form" below.
- About 25 alarms, reminders and timers: workday and weekend alarms, medicine, plants, rent, a passport and an invoice, some switched off, some with nearly the same name.
- Four weeks of rings, some snoozed and some missed. One ring is snoozed now, one next ring is being skipped, one timer is running and one is paused.

### The data's form

`{"now": {"local": "2027-03-22T09:00:00", "time_zone": "Europe/Berlin"}, "acts": [...]}`. Each act has `at`, a local time in that zone, and `do`. They stand in order of time, and none is later than `now`. The app's time runs from the first act to `now`.

| `do` | Other fields |
|---|---|
| `add_alarm` | `alarm`: the body of operation 2 |
| `change_alarm` | `id`, and `change`: the body of operation 3 |
| `delete_alarm` | `id` |
| `add_timer` | `timer`: the body of operation 6 |
| `pause`, `resume` | `id` of a timer |
| `delete_timer` | `id` |
| `snooze` | `of`: the id of an alarm or timer, whose latest ring is meant, and `minutes` |
| `dismiss` | `of`, the same |

## Left out

World clock, stopwatch, sounds, volume, alarms with a time zone of their own, a repeat that ends after a number of times, several times a day in one alarm, changing a timer's length, and restarting a timer that is done.
