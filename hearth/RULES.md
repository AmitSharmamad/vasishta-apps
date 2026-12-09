# Hearth: rules

**Status: written on 9 December 2026, from PLAN.md.**

One flat and its devices: what they report, commands to them, heating while nobody is home, and alerts. REST, JSON in and out, described by an OpenAPI 3.1 file. Everything the devices send can also be read in Kafka, described by an AsyncAPI 3.0 file.

The `Date` header of every answer of the API is the app's own time, never the real one.

## Operations

| # | Call | What it does |
|---|---|---|
| 1 | `GET /home` | The home: the time, the electricity contract, the away period, every device, the alert rules and the webhooks |
| 2 | `GET /devices/{id}` | One device |
| 3 | `POST /devices/{id}/commands` | Asks a device to do something |
| 4 | `GET /commands` | Past and waiting commands; `device_id` and `status` narrow the list |
| 5 | `GET /devices/{id}/history` | One measure of a device over a period, as it was measured, per hour or per day |
| 6 | `GET /events` | What the devices told of; `from`, `to`, `type` and `device_id` narrow the list |
| 7 | `PUT /away` | Sets or changes the away period |
| 8 | `DELETE /away` | Ends it, or drops it before it began |
| 9 | `POST /rules` | Adds an alert rule |
| 10 | `DELETE /rules/{id}` | Deletes one; its past alerts stay |
| 11 | `GET /alerts` | Alerts that went off; `seen` narrows the list |
| 12 | `POST /alerts/{id}/seen` | Marks one as seen |
| 13 | `POST /webhooks` | Starts sending alerts to an address |
| 14 | `DELETE /webhooks/{id}` | Stops it |

The `DELETE` calls answer 204 with no body. `POST` on `/devices/{id}/commands`, `/rules` and `/webhooks` answers 201, and everything else 200. `GET /openapi.json` and `GET /asyncapi.json` give the two files.

## Words and fields

"Now" is the app's own time, in whole seconds. Every time in a reply, in Kafka and in a webhook is written as Berlin shows it, with its offset: `2027-03-22T09:00:00+01:00`. A time that is given carries any offset or `Z`, has whole seconds and no fraction, and lies in the years 2000 to 2099. Hours and days are those of Berlin.

A temperature is in °C with at most one decimal. Humidity is in whole percent. Energy is the meter's count in whole Wh.

**A device.**

| Field | Meaning |
|---|---|
| `id` | `dv_3` |
| `name`, `room`, `kind` | The kind is one of those below |
| `online`, `offline_since` | Whether it can be reached; `offline_since` is `null` when it can |
| `battery` | Percent, or `null` for one on the mains. 15 or less is low |
| `reported_at` | When it last sent anything |
| `state` | What it last reported, see below. For an offline device this may be out of date |
| `commands` | The actions it can do |
| `waiting_command` | The command that waits for it, or `null` |

| Kind | `state` | Actions | Measures |
|---|---|---|---|
| `thermostat` | `target`, `temperature`, `humidity`, `measured_at` | `set_target` | `temperature`, `humidity` |
| `light` | `on`, `brightness` (1 to 100, also kept while off) | `set_light` | |
| `lock` | `locked`, `door_open` | `lock`, `unlock` | |
| `water_sensor` | `water` | | |
| `window_contact` | `open` | | |
| `washing_machine` | `washing` (`idle`, `running` or `paused`), `started_at`, `ends_at`, `seconds_left` | `pause`, `resume` | |
| `meter` | `energy_wh`, `measured_at` | | `energy_wh` |

`ends_at` is there only while it runs, `seconds_left` only while it is paused, and `started_at` in both; otherwise they are `null`.

**A command.** `id` (`cm_12`), `device_id`, `device` (its name), `action`, the values given with it (`target`, `on`, `brightness`, each `null` when it has none), `by` (`user` or `away`), `status`, `asked_at`, `waits_until` (only while waiting), `ended_at` and `reason` (only when failed).

| Status | Meaning |
|---|---|
| `waiting` | The device is offline |
| `done` | The device has carried it out and reported it |
| `failed` | The device was not back in time, or could not do it when it was back |
| `replaced` | A newer command to the same device took its place |

**An event.** `id` (`ev_40`), `type`, `device_id`, `device`, `room`, `at`, `by` and `state`, the device's state after it. `by` is `command`, `hand`, or `device` when nobody did it.

| Type | Kind of device |
|---|---|
| `opened`, `closed` | `lock` (its door), `window_contact` |
| `locked`, `unlocked` | `lock` |
| `target_changed` | `thermostat` |
| `light_changed` | `light` |
| `water_found`, `water_gone` | `water_sensor` |
| `washing_started`, `washing_paused`, `washing_resumed`, `washing_done` | `washing_machine` |
| `battery_low` | Any with a battery |
| `device_lost`, `device_back` | Any |

**A reading.** `id` (`rd_912`), `device_id`, `device`, `room`, `measured_at`, and the device's measures.

**An alert rule.** `id` (`ru_2`), `name` (1 to 100 characters), `device_id`, and either `measure`, `above` or `below`, and `minutes`, or `event`. Those it does not have are `null`. `device_id` is `null` for a rule on every device that has this measure or event, each judged by itself.

**An alert.** `id` (`al_3`), `rule_id`, `rule` (its name), `device_id`, `device`, `room`, `at`, `text`, `cause` (the id of the reading or the event) and, in the API only, `seen_at`, which is `null` until it was marked.

**The away period.** `from`, `until`, `target`, `state` (`planned` or `running`) and `back_to`: while it runs, each thermostat's `device_id`, `device` and the `target` it goes back to; before that, an empty list.

## Rules

### Devices and commands

1. What a device reports is the truth, and a command is a request. `state` changes only when the device reports.
2. An online device carries out a command at once and reports. The reply then already has the status `done`.
3. A command to an offline device is `waiting`, for 60 minutes of the app's time. If the device is back before that moment, it carries the command out then. At that moment, `asked_at` and 60 minutes exactly, the command has `failed`.
4. A newer command to the same device replaces one that waits: that one is `replaced`, whatever it asked for, and the 60 minutes are counted from the new one.
5. Each kind can do only its own actions; any other is refused with `cannot_do`.
   - `set_target` needs `target`: 5 to 30, in steps of 0.5.
   - `set_light` needs `on`, `brightness` or both. Only what is given changes: a brightness alone does not switch a light on.
   - `lock`, `unlock`, `pause` and `resume` take no value.
   - A value that the action does not take is `malformed`.
6. A door that is open can't be locked. Only a washing machine that runs can be paused, and only a paused one resumed, so pausing a paused one or resuming a running one is refused too. An online device refuses such a command with `not_now`, and no command is kept. For an offline device the command is taken; if it can't be done when the device is back, it has `failed`.
7. Any other command for what the device already has is `done`, changes nothing and makes no event.
8. The washing machine's one programme takes 90 minutes. A pause stops the count and resuming goes on with it. At its end it is `idle` and `washing_done` is told.

### Offline devices

9. When a device goes offline, `device_lost` is told at that moment. It goes on working and can be used by hand, but nothing of that is known until it is back.
10. When it is back, this happens at that moment and in this order: `device_back`; the readings it kept, oldest first; one event for each thing that is not as it last reported; then the command that waits.
11. These events carry the time the device was back, not the time it happened. What was undone in between, such as a door opened and closed again, is never known.
12. A device keeps its last 48 readings while offline. Older ones are lost and never come.
13. Events told together come in this order: `battery_low`; then `unlocked`, `opened`; or `closed`, `locked`. Each of them shows the state after all of them. So when a locked door is opened, `unlocked` already shows `door_open` as `true`.

### Readings

14. Every thermostat and the meter measure at each full and half hour. They are numbered when they are measured, by device number, so a lost reading leaves a gap in the numbers.
15. A reading can come late, twice with the same `id`, or never. The history has each once, by `measured_at`. Kafka has them as they came.
16. In `GET /devices/{id}/history`, `per` is `reading`, `hour` or `day`. A period goes from `from`, included, to `to`, not included.
   - `from` is before `to` and before now. `to` may lie ahead; what is after now is left out, and the last point then ends now. A reading of now belongs to the hour or day that goes on or begins now. So when now is a full hour (per `hour`) or midnight (per `day`), the last point of a temperature or humidity holds only that reading, and its `from` and `to` are both now; energy has no such point.
   - `reading`: at most 7 days. `hour`: at most 31 days, `from` and `to` on full hours. `day`: at most 366 days, both at midnight in Berlin. "Days" in these limits are 24 hours, and one hour more is allowed, since the clocks may change in between.
   - Readings begin at `2027-03-08T00:00:00+01:00` in the starting data; a `from` before that is refused. Only the meter per `day` goes back further, to 2026-12-01, from daily counts.
17. `points` are in order of time. Per `reading`, a point has `reading_id`, `measured_at`, `received_at` and `value`. Per `hour` and `day`, a point has `from`, `to`, `readings`, `missing`, and for a temperature or humidity `average`, `lowest` and `highest`, or for energy `used_wh`. `whole` is the same for the whole period, for every `per`. A point with no reading has `null` for its three values.
18. `average` is rounded to one decimal, a half upwards. It is taken over the readings, not over other averages.
19. `used_wh` is the meter's count at the end less the count at the beginning. The count at a moment is that of the last reading measured then or before. So a missing reading moves use to a later point, but never loses any.
20. `missing` says how many readings there should be up to now but are not, not yet or never. For a temperature or humidity those at `from` or later and before `to` count; for energy the one at `to` counts too, since its count is needed. `readings` counts the others in the same way. Daily counts from before the readings began are never missing and are not counted as readings.

### How the home moves

21. At each full and half hour, before the readings are taken, the air at every thermostat moves once:
   - A window contact in the same room is open: 1.0 °C towards the temperature outside.
   - Otherwise below its target: 0.4 °C up. The pump then used 10 Wh.
   - Otherwise above its target: 0.2 °C down.
   - It never moves past where it goes.
22. Outside it is, by the hour in Berlin from 0 to 23: 5, 5, 4, 4, 4, 4, 4, 5, 6, 7, 9, 10, 11, 12, 12, 12, 11, 10, 9, 8, 7, 6, 6, 5 °C, every day.
23. Humidity is the thermostat's own number in the starting data, and from 0 to 23 hours: 0, 0, 0, 0, 0, 0, 4, 8, 5, 2, 0, 0, 0, 0, 0, 0, 0, 1, 3, 4, 3, 2, 1, 0 more; 100 at most.
24. The meter counts, all the time:
   - the rest of the flat, by the hour: 60 W from 0 to 7, 250 W from 7 to 9, 90 W from 9 to 18, 330 W from 18 to 21, 150 W from 21 to 24;
   - 0.1 W for each percent of brightness of a light that is on;
   - 600 W while the washing machine runs.
   - It counts what the devices do, also while they are offline. The part of a Wh not yet full is kept, and the count is always rounded down.
25. At one moment, things come in this order: the air moves and the readings are taken, by device number; commands that waited 60 minutes fail, by number; the washing machine is done; the away period ends or begins. A request comes after all that is due at its moment.

### Away

26. There is one away period at most. `from` is now or later, `until` is later than `from`, and they are 366 days apart at most. Anything else is `bad_time`. `target` is as in rule 5.
27. At `from`, each thermostat's last reported target is remembered, and each gets a command to go to the away target, by device number, with `by` `away`. At `until` each gets a command to go back to the remembered one, whatever was changed in between, and the period is gone. These commands follow rules 2 to 7, so an offline thermostat can miss one.
28. `PUT /away` before the period began replaces it. While it runs, `from` must be the same moment as before and `until` later than now; the remembered targets stay, and only a `target` that is different is sent to the thermostats, at once.
29. `DELETE /away` while it runs sends the thermostats back at once. Before it began, it is only dropped. With no period it is `not_found`.

### Alerts

30. A rule on a measure is judged at each reading that comes on time, which means at the moment it was measured. It is true when this reading and all those before it, back to one measured at least `minutes` earlier, are above `above` or below `below`. Equal is neither. Only readings that came count. None is missing in that stretch, since an offline device keeps its last 48 (rule 12) and `minutes` can't be more than 24 hours; only when the device comes back at the very moment of a reading, that one is among the 48, and the one 24 hours before it may be lost. `minutes` is 0 to 1440; 0 asks for this reading alone.
31. Such a rule goes off once when it becomes true. It can go off again only after a reading, on time or late, was not beyond the limit.
32. A late reading or one sent twice never sets an alert off. Late readings fill the stretch of rule 30 for the next reading that comes on time.
33. A rule on an event goes off each time that event is told, once for each event.
34. A new rule is first judged at the next reading or event. Readings from before it was added count for its stretch.
35. Alerts caused by one reading or event go off by rule number. Deleting a rule keeps its alerts.
36. Marking a seen alert as seen again changes nothing: `seen_at` stays.
37. `above` and `below` are from -50 to 1,000,000,000 with at most one decimal, and a rule has exactly one of them. A device that does not have the measure or the event is `cannot_do`.

### Lists and requests

38. Commands, events and alerts come newest first, by number. There are 50 to a page, `page` asks for the next ones, from 1 to 1,000,000, and `more` says whether there are any. A page after the last is empty.
39. In `GET /events`, an event is listed when its `at` is `from` or later and before `to`. Each may be left out. When both are given, `from` is before `to`.
40. A `device_id` that does not exist is `not_found`, in the address, in a query and in a body.
41. A refused request changes nothing, except for `kafka_behind` (see below).
42. A field or query parameter that the operation does not know is refused, never ignored. So are `null`, a query parameter given twice, and text that is not UTF-8 or holds half a character such as `\ud83d` alone. `GET`, `DELETE` and `seen` take no body or `{}`. Every other call needs a JSON object.
43. Ids are never used again.

## Kafka

| Topic | One record for |
|---|---|
| `home.readings` | Each reading as it came: late ones late, and one sent twice twice, with the same value |
| `home.events` | Each event |
| `home.alerts` | Each alert, when it went off |

- The key is the device's id, the value is the JSON named above, in UTF-8. Each topic has one partition, so one order.
- A record's own time is the app's time when it was published. So reading from a time gives what came since then. A late reading has an old `measured_at` and a new record time.
- Nothing is thrown away.
- A change and its records are saved in one step, and then published in order. An answer, also from the test controls, comes only when its records are in Kafka.
- A read never waits for Kafka. It gives what was last saved, so a change that still waits for its answer may already be seen.
- After a crash of the app or the broker, the app compares each topic's end with what it has saved and publishes the rest. Nothing is lost, and nothing comes twice as long as only the app writes: the place of every record in its topic is fixed when it is saved. One gap is left: if the app dies while the broker still works on its last request, and the app is back before the broker has finished, that request's records could come twice. The next reset clears it.
- If the topics are gone, or hold more than was saved, they are made anew and filled from the first record.
- `POST /reset` deletes the topics and makes them anew with exactly the starting records, from offset 0. The positions kept for consumer groups are gone too. A reader that was connected has to connect again and read from the beginning or from a time; a position it noted before the reset means nothing.

## Errors

Every error is `{"error": {"code": "...", "message": "...", "details": {}}}`. The message says what is wrong and what to give.

| Status | Codes |
|---|---|
| 400 | `malformed`: not JSON, a missing or unknown field, a wrong type, a value outside its list or limits, a time that can't be read |
| 401 | `not_signed_in` |
| 404 | `not_found`: no such device, rule, alert, webhook, away period or path |
| 409 | `not_now`: the device's state does not allow it |
| 422 | `cannot_do`: this kind of device does not have the action, measure or event. `bad_time`: breaks rule 26 or 28. `bad_range`: breaks rule 16 or 39 |
| 503 | `kafka_down`: nothing was changed, try again later. `kafka_behind`: the change was made, but its records are not in Kafka yet; they will follow, so don't send it again |

- When several apply, this order decides: `not_signed_in`, `malformed`, `not_found`, `cannot_do`, `bad_time` or `bad_range`, `not_now`.
- A known path with a method it does not have answers 405 with the code `malformed`.
- A request that is not HTTP, or whose address can't be read, is answered 400 by the server itself, in plain text.

## Sign-in

- REST: the key in the header `X-Hearth-Key`. A missing or wrong one gets 401. The two files need none.
- Kafka: SASL with SCRAM-SHA-256, without TLS. The user `hearth-reader` can list, describe and read the three topics, and use consumer groups of any name. It can't write or change anything.

## Webhooks

- `POST /webhooks` takes `url` (starting with `http://` or `https://`, 2,000 characters at most) and `secret` (8 to 200 plain letters, digits or signs, with no spaces). No reply holds the secret.
- There is one event, `alert.raised`: an alert went off. Each webhook that exists at that moment gets one delivery: `{"id": "<delivery id>", "type": "alert.raised", "alert": {...}}`, the alert as in Kafka.
- A delivery carries its type in `X-Hearth-Event`, its id in `X-Hearth-Delivery`, and `X-Hearth-Signature: t=<seconds>,v1=<hex>`. `t` is the real time in whole seconds since 1970. `v1` is the HMAC-SHA256, under the secret, of `t`, a full stop and the raw body.
- An answer counts only when it came whole within 10 seconds. With no 2xx answer, it is sent again 10 seconds later, and once more 60 seconds after that, in real time, with the same id and body and a fresh signature. Then it is given up. A redirect is not followed and counts as no 2xx.
- First tries of one webhook go out one after another, in the order the alerts went off. Webhooks do not wait for each other, also not two with the same address. A later delivery does not wait for another try of an earlier one.
- Deleting a webhook gives up what was still to be sent to it.
- What is still to be sent outlives a restart. A delivery cut off by a restart may come twice, with the same id.
- Delivery ids are the only random ones, because a receiver may remember the ids it has seen across a reset.

## What can happen from outside

`POST /reset` with no body always puts back the app's own starting data, `data/hearth.json`, also after other data was loaded and after a restart. With data, it loads that until the next reset. Bad data changes nothing.

`PUT /time` is the only thing that moves the app's time. Everything due in between happens, in order, each at its own time. A time before now, more than 366 days after it, or after 2099-12-31T22:59:59Z is refused with `bad_time`. One written with a year before 2000 or after 2099 is `malformed`, as everywhere.

`POST /happen` takes a `name`, for the first twelve a `device` (its id), and:

| Name | Kind | What happens |
|---|---|---|
| `water`, `dry` | `water_sensor` | There is water at the sensor, or no longer |
| `opened`, `closed` | `lock`, `window_contact` | The door or the window is opened or closed. A locked door is first unlocked with a key, so `unlocked` and `opened` are told |
| `locked`, `unlocked` | `lock` | Somebody turns the lock by hand or with a key. An open door can't be locked |
| `turned` | `thermostat` | Somebody sets `target` at the thermostat itself |
| `washing_started` | `washing_machine` | Somebody starts the programme; it must be idle |
| `offline`, `online` | Any | The device is lost, or back |
| `battery_low` | Any with a battery | The battery falls to 10 percent |
| `reading_twice` | `thermostat`, `meter` | The device sends its last reading again; it must be online |
| `webhook_repeat` | | The delivery that was last sent for the first time is sent once more, with the same id |
| `webhook_delay` | | With nothing more, deliveries made from now on are held. With `release`, a list of held delivery ids, those are sent first and in that order, then the other held ones, and holding ends |
| `webhook_false` | | The same delivery is sent once with a new id, in the header and the body, signed with a wrong secret |

- In events these are `by` `hand`, but `device` for `water_found`, `water_gone`, `battery_low`, `device_lost` and `device_back`, and for `washing_done`.
- What already is so is refused with `not_now`: water where there is water, a closed door closed, an offline device offline, a battery at 15 percent or less. Setting `turned` to the same target is allowed and tells nothing. A kind that can't is `cannot_do`.
- All but `offline`, `online` and `reading_twice` can happen to an offline device too; it tells of them when it is back.
- The reply is `{"device": {...}}`, as the API shows it. The webhook tricks reply `{"done": "<name>"}`, and `webhook_delay` `{"held": [ids]}`. With nothing sent yet, `webhook_repeat` and `webhook_false` are `not_found`; both wait for the answer.

`GET /deliveries` gives `{"deliveries": [...], "held": [ids]}`. Each delivery has `id`, `webhook_id`, `url`, `type`, `alert_id`, `state` (`waiting`, `held`, `delivered` or `given_up`) and `tries`, each with `at` in real time and `status`, which is `null` when no answer came.

`GET /changes` has the kinds `away` (its id is `away`), `device`, `command`, `rule`, `alert`, `webhook`, `event` and `reading`, in that order, then by number. A device there has two more fields: `really`, its `battery` and `state` as they are and not as they were reported, and `unsent`, the readings it keeps. A webhook's secret is left out.

## What must always hold

The tests check these. Numbers 1, 2, 5, 6 and 7 are checked over random days:

1. An online device's `state` is what it really is, apart from what it measures between two readings.
2. Only offline devices have a command that waits, one at most, and none has waited 60 minutes.
3. The history has no reading twice, and every reading in it is in Kafka at least once.
4. `home.readings`, `home.events` and `home.alerts` hold exactly what the app saved, in that order, and no record's time is before that of the one before it.
5. Between two alerts of one rule on a measure for one device, there is a reading that was not beyond the limit.
6. The use of all points adds up to the use of the whole period.
7. One step of `PUT /time` and many small ones give the same data and the same records.
8. A refused request left the data and the topics as they were.
9. `GET /changes` applied to the starting data gives the current data.

## Starting data

- The app's date is Monday 22 March 2027, 09:00 in Berlin. The clocks change on 28 March.
- Flat 14 with 14 devices: thermostats in the living room, kitchen, bedroom and bathroom; lights in the hallway, living room, kitchen and bedroom; the front door lock with its door contact; water sensors under the kitchen sink and beside the washing machine; the electricity meter; the washing machine; and the contact on the bedroom window.
- Readings since 8 March, with some that came late, some twice and some never. The meter's use per day since 1 December 2026: December and January together are exactly 224 kWh.
- Two weeks of daily life at the door, the window, the lights and the thermostats. Some commands failed or were replaced.
- The washing machine ran on 14 March and runs now, until 09:45. The bedroom light is offline since last night. The battery of the sensor under the kitchen sink is low.
- Three alert rules and three old alerts, one of them not seen. There is no away period and there was no leak.

### The data's form

`{"start", "now", "name", "electricity", "devices", "days", "acts"}`. `start` is a full or half hour, not later than `now`. The home begins there with the devices given, all online, and takes its first readings. Then the acts are played through the rules above, in order, and its time moves on to `now`, 366 days after `start` at most. So an impossible act is refused.

| Field | Form |
|---|---|
| `electricity` | `supplier`, `customer`, `monthly_cents`, `cents_per_kwh` |
| `devices` | Each has `name`, `room`, `kind` and, when it has one, `battery` (1 to 100). They are numbered in their order. A thermostat also has `temperature`, `target` and `humidity` (rule 23), a light `on` and `brightness`, a lock `locked`, and the meter `energy_wh`; there is one meter at most. Doors and windows are closed, sensors dry and washing machines idle |
| `days` | The meter's use in Wh for each day before `start`, oldest first, the last one for the day before; it may be empty. When it is not, `start` is midnight in Berlin |
| `acts` | Each has `at`, a time, and `do`; see below |

| `do` | Other fields |
|---|---|
| The first names of `POST /happen`, down to `reading_twice` | As there |
| `command` | `device`, and the body of operation 3 |
| `away` | The body of operation 7 |
| `end_away` | |
| `add_rule` | The body of operation 9 |
| `delete_rule` | `id` |
| `seen` | `id` of an alert |

## Left out

Cameras, scenes, schedules, several homes, adding or renaming devices, changing a rule, new batteries, other washing programmes, and starting the washing machine from afar.
