# Calendar: rules

**Status: approved on 8 December 2026.**

One user's calendar: their events, the events they are invited to, the rooms they can book, and the times people are free. REST, JSON in and out, described by an OpenAPI 3.1 file.

The `Date` header of every answer is the app's own time, never the real one.

## Operations

| # | Call | What it does |
|---|---|---|
| 1 | `GET /events` | The user's events between `from` and `to`, each repeat on its own line; `q` searches title and notes |
| 2 | `GET /events/{id}` | One event, one repeat, or a whole series |
| 3 | `POST /events` | Creates an event, once or repeating, with people and a room |
| 4 | `PATCH /events/{id}` | Changes only the fields given |
| 5 | `POST /events/{id}/cancel` | Cancels an event, one repeat or a whole series |
| 6 | `POST /events/{id}/reply` | Answers an invitation: `yes`, `no` or `maybe` |
| 7 | `GET /people` | People by name or email, with their time zone and working hours |
| 8 | `GET /rooms` | Rooms, with their seats |
| 9 | `POST /free-times` | Times when everyone named is free, with the rooms free then |
| 10 | `POST /webhooks` | Starts sending events to an address |
| 11 | `DELETE /webhooks/{id}` | Stops it |

## An event

| Field | Meaning |
|---|---|
| `id` | `ev_12` for an event or a series; `ev_12_20270325T090000Z` for one repeat, by its original start in UTC |
| `title`, `notes` | Text; the title is required |
| `start`, `end` | Local time with no offset: `2027-03-25T10:00:00` |
| `time_zone` | A named zone, such as `Europe/Berlin` |
| `start_utc`, `end_utc` | The same times in UTC; worked out by the app |
| `repeat` | None, or how it repeats |
| `organiser` | An email |
| `people` | Those invited, each with an email and a reply: `waiting`, `yes`, `no` or `maybe` |
| `room` | None, or a room's id |
| `status` | `confirmed` or `cancelled` |

`repeat` holds `every` (`day`, `week` or `month`), `interval` (1 to 12), `weekdays` (for `week` only), and either `count` or `until`.

## Rules

### Times

1. An event ends after it starts and lasts 24 hours at most, in real time. A repeat may last an hour longer or shorter on a night when the clocks change. Every time given lies in the years 1971 to 2998.
2. Two events clash when they share any time. One that ends at 10:00 does not clash with one that starts at 10:00.
3. A repeating event keeps its local time when the clocks change, so its UTC time moves.
4. A new or changed start or end that falls in the hour skipped in spring is refused. A repeat whose start falls there moves forward whole, by the size of the skip. If only its end falls there, only the end moves.
5. A time that happens twice in autumn means the first of the two.
6. `from` and `to` carry an offset and are 92 days apart at most. An event is listed when it shares any time with that range, earliest first, then by the number in its id, 50 to a page, and `page` asks for the next ones.

### Repeats

7. A repeat always has an end: `count` or `until`, never both, and 366 repeats at most. `until` is a date in the event's time zone, and that day is included. A week starts on Monday, which matters when `interval` is over 1.
8. `weekdays` includes the weekday of `start`, and is that one day when left out. When a series on one weekday is moved to another by `start`, its weekday moves with it. A series on several weekdays needs a new `repeat` if the new weekday is not among them.
9. A monthly repeat falls on the same day of the month. A month without that day is skipped and does not use up `count`.
10. A call on one repeat's id touches that repeat only. A call on the series' id touches all of them, past ones included.
11. A repeat that was moved keeps its id.
12. A change to the series' title, notes, people or room reaches every repeat, except for a field that was changed on one repeat alone.
13. A change to the series' `start`, `end`, `time_zone` or `repeat` builds its repeats again: single changes and single cancellations are lost, and the reply lists them under `dropped`. Answers given to one repeat are lost too, but are not listed.
14. `repeat` can't be changed on one repeat.

### Rooms

15. A room is never booked twice at the same time.
16. A series needs its room free for every repeat. If one clashes, the whole request is refused, nothing is saved, and the reply lists the clashing times.
17. A room needs a seat for the organiser and for everyone invited, whatever they answered, since an answer can change. This holds for a series as a whole and for each repeat with its own people or room.
18. Cancelling frees the room. A person answering `no` does not.

### People and replies

19. The user sees the events they organise or are invited to. Other events only make people and rooms busy, and asking for one by its id gives `not_found`.
20. Only people listed by `GET /people` can be invited, each once, and never the organiser; anything else is `unknown_person`.
21. Only the organiser can change or cancel an event.
22. A change to `people` gives the whole new list. Those who stay keep their reply, and a person newly invited is `waiting`.
23. A change to an event's `start`, `end` or `time_zone` puts every reply back to `waiting`. A change to its title, notes or room does not, nor does a change to `repeat` alone.
24. The user can answer only events they are invited to and that are not cancelled. Answering their own event gives `not_invited`.
25. A reply to the series answers every repeat, including ones answered alone before.
26. People may have events that clash. Only rooms may not.

### Cancelling

27. A cancelled event stays readable by its id, with the status `cancelled`, and is left out of lists.
28. A cancelled event can't be changed, answered or cancelled again.

### Free times

29. A search names the people, the length in minutes (15 to 480) and a range of 14 days at most. The user is always included.
30. A person is busy during any event they organise or are invited to, unless it is cancelled or they answered `no`. `waiting` and `maybe` count as busy.
31. A free time lies whole within each person's own working hours, in their own time zone, on their working days.
32. Free times start on a quarter of an hour. They come earliest first, 50 at most, and `more` says whether there are others.
33. Each free time lists the rooms that are free for all of it and have a seat for everyone. A time with no free room is still listed.

### Requests

34. `POST /events` may carry a `request_id`. The same id with the same body gives back the first event and creates nothing. The same id with another body is refused.
35. A refused request changes nothing.
36. A field the operation does not know is refused, never ignored, in the body and in the address. So is a field given twice in the address, a body where none is taken (`{}` passes as none), and a change that names no field. A body that is not JSON in UTF-8, or that holds half a character such as `\ud800` alone, is `malformed`.

## Errors

Every error is `{"error": {"code": "...", "message": "...", "details": {...}}}`. The message says what is wrong and what to give. Only `/oauth/token` and `/oauth/authorize` answer in OAuth's own form, `{"error": "invalid_grant"}`.

| Status | Codes |
|---|---|
| 400 | `malformed` |
| 401 | `not_signed_in` |
| 403 | `not_organiser`, `not_invited` |
| 404 | `not_found` |
| 409 | `room_taken`, `already_cancelled`, `request_id_used` |
| 422 | `bad_time`, `bad_repeat`, `room_too_small`, `unknown_person`, `unknown_room`, `bad_range` |

## Sign-in

- OAuth with a sign-in page, a code and PKCE. The page approves the one test user at once and sends the browser back.
- A token lasts one hour of real time and is renewed with a refresh token.
- A missing, wrong, expired or revoked token gets 401. A revoked refresh token gets `invalid_grant`.

## Webhooks

- `POST /webhooks` takes `url`, `token` and the `events` wanted.
- `invitation.answered`: someone answered an invitation to an event the user organises.
- `event.moved`: the organiser moved an event the user is invited to.
- The user's own calls send nothing.
- Each delivery carries the token in `X-Calendar-Token`, its type in `X-Calendar-Event` and its id in `X-Calendar-Delivery`.
- With no 2xx answer, it is sent again after 10 seconds and after 60 seconds of real time, with the same id, then given up. An address has 10 seconds for its whole answer.
- Deleting a webhook stops what is held for it and what would be tried again.

## What can happen from outside

`POST /happen` on the test controls takes one of these:

| Name | What it does |
|---|---|
| `answer` | A person answers an invitation |
| `move` | Another organiser moves their event |
| `book_room` | Another person books a room |
| `webhook_repeat` | The last delivery is sent again |
| `webhook_delay` | Deliveries are held until released, in the order given |
| `webhook_false` | The last delivery is sent with a wrong token and a new id; there must have been one |
| `expire_tokens` | Every access token runs out now; the refresh token still works |
| `revoke_sign_in` | Every access and refresh token stops working |

The first three obey every rule above. `webhook_delay` holds new deliveries; those already being tried go on.

`POST /reset` with no body always puts back the app's own starting data, also after other data was loaded.

## What must always hold

The random tests check these after every action:

1. No room has two events that clash.
2. No event has more people than its room has seats.
3. Every repeat's local time is its series' local time, unless it was moved alone or rule 4 moved it.
4. A refused request left the data as it was.
5. No free time touches a busy time of anyone named.
6. `GET /changes` applied to the starting data gives the current data.

## Starting data

- The app's date is Monday 22 March 2027, 09:00 in Berlin. The clocks in Europe change on 28 March, and those in New York changed on 14 March, so the time between the two cities shifts during the data.
- Eight people in Berlin, London, New York and Bengaluru, each with their own working hours.
- Three rooms, with 4, 8 and 20 seats.
- About 40 events over eight weeks: single and repeating, the user's own and others', some with one repeat moved or cancelled, some invitations not yet answered.

## Left out

All-day events, several calendars, "this and the following ones", video links, reminders, attachments and colours.
