# Travel: rules

**Status: written on 8 December 2026, from PLAN.md.**

Skylark Travel, for one user: search flights and hotels, hold, book, change and cancel. REST, JSON in and out, described by an OpenAPI 3.1 file at `/openapi.json`.

The `Date` header of every answer is the app's own time, never the real one.

## Operations

| # | Call | What it does |
|---|---|---|
| 1 | `POST /flight-searches` | Starts a search for flights, one way or return |
| 2 | `POST /hotel-searches` | Starts a search for hotel rooms in a city |
| 3 | `POST /change-searches` | Starts a search for what one booking can be changed to, with the cost of each change |
| 4 | `GET /searches/{id}` | The search: still running, or done with its offers |
| 5 | `POST /bookings` | Books an offer and pays, or holds it without paying |
| 6 | `GET /bookings` | The user's bookings; `kind` and `status` narrow the list |
| 7 | `GET /bookings/{id}` | One booking |
| 8 | `POST /bookings/{id}/confirm` | Pays for a held booking |
| 9 | `POST /bookings/{id}/change` | Changes one flight, or the days of a hotel stay, to an offer from a change search |
| 10 | `POST /bookings/{id}/cancel` | Cancels a whole booking, held or confirmed |
| 11 | `POST /webhooks` | Starts sending events to an address |
| 12 | `DELETE /webhooks/{id}` | Stops it |

## Words

- Money is a whole number of cents, in euros. `23840` is €238.40.
- A day is `2027-04-07`. A local time has no offset, `2027-04-07T09:40:00`, and is the time at that airport or hotel. A field ending in `_utc` or named `at` is UTC, `2027-04-07T07:40:00Z`.
- A flight is its number and its day, `SL 412` on `2027-04-07`. Its day is the planned local day of departure, and stays so when it is delayed.
- A place is a city's name (`London`) or an airport's code (`LHR`), capitals or not. A city means all of its airports.
- Bookings are `SKY-48213`, counted up. A hold has such a number too. Searches are `search_3`, their offers `offer_3_1`, `offer_3_2` and so on, payments `pay_7`, webhooks `wh_1`.

A booking's fields:

| Field | Meaning |
|---|---|
| `id`, `kind` | `kind` is `flight` or `hotel` |
| `status` | `held`, `confirmed`, `cancelled` (by the user) or `expired` (a hold that ended unpaid) |
| `fare` | Decides the fees: see Fares |
| `travellers` | Names |
| `flights` | One or two, `out` then `home`, each with its times, its `status` (`on_time`, `delayed` or `cancelled`), its `delay_minutes` and its `cents_per_person`. Empty for a hotel |
| `stay` | The hotel, room, days, the price of each night, and until when it is free to cancel. Null for a flight |
| `total_cents` | The price of the flights or the stay it has now, without fees |
| `payment` | `card`, `at_hotel`, or null while nothing was chosen |
| `payments` | Every charge to the card and refund to it, oldest first |
| `paid_cents` | Charges less refunds |
| `due_at_hotel_cents` | What the guest pays at the hotel itself, not by card here. It stays after the stay, since the app is not told when the guest has paid |
| `held_until_utc` | When the hold is to end. For an `expired` one, when it really ended, which rule 47 can make sooner. It stays as it was after the hold is confirmed or cancelled. Null when it was never held |
| `if_cancelled_now` | What cancelling would cost or give back at this moment; null when it can't be cancelled |
| `history` | What happened to it, oldest first |

## Fares

A whole booking has one fare.

| Fare | For | Change | Cancel |
|---|---|---|---|
| `light` | Flights | 7500 per person and flight; a cheaper flight gives nothing back | Nothing back |
| `standard` | Flights | 4000 per person and flight | 6000 per person and flight |
| `flex` | Flights | Free | Free |
| `free_cancel` | Hotels | Free until the free time, then the first night | Free until the free time, then the first night |
| `prepaid` | Hotels | Not possible | Nothing back |

## Rules

### Times

1. Every limit in time ends at its moment: one second before it, the thing is still possible; at the moment itself it is over. This goes for offers, holds, closing and free cancelling.
2. A flight's departure is planned in the local time of its airport, so its UTC time moves when the clocks change. A local departure that the clocks skip in spring is refused in the starting data (`malformed`). One that happens twice in autumn means the first of the two. Its arrival is the departure plus the flight's length, shown in the local time of the other airport.
3. A flight **closes** 60 minutes before it leaves. A delayed flight closes 60 minutes before its new time, and so can be open again. A flight cancelled by the airline can't be booked, but for changing and cancelling a booking it never closes (rule 46).
4. A stay closes at 18:00 on its first day, in the hotel's local time.
5. `today` is the day it is now in the city of departure, or in the hotel's city.

### Searches

6. A search is answered at once with its id and the status `running`. It is `done` two seconds of real time later. Until then it has no offers, and using one is refused with `not_found`, as for an offer that does not exist.
7. The offers are worked out when the search starts and never change after that, whatever happens to seats, rooms or times.
8. Offers run out 30 minutes after the search started, by the app's own clock. They stay readable.
9. A flight search takes `from`, `to`, `day`, an optional `return_day` and `passengers` (1 to 9). It finds direct flights only. `from` and `to` are in different cities. `day` is today or later, and `return_day` is `day` or later.
10. A flight is offered when it is open, not cancelled, and has a free seat for every passenger. There is one offer for each flight and fare. For a return trip there is one for each pair of flights and fare, and the flight home leaves after the flight out has arrived, by their times with any delay.
11. A return trip is one offer and becomes one booking, with one fare for both flights. Its price is the sum of the two.
12. A hotel search takes `city` (any place), `check_in`, `check_out`, `guests` (1 to 9) and `rooms` (1 to 9, 1 if not given, and not more than `guests`). `check_in` is today or later, `check_out` is after `check_in`, and a stay is 28 nights at most.
13. A room type is offered when the stay is open, the rooms together sleep all guests, and that many are free on every night from `check_in` to the night before `check_out`. There is one offer for each room type and fare.
14. Offers come cheapest first by `total_cents`. Flights with the same total come by departure out, then departure home, then number out, then number home, then fare in the order of the table above. Rooms come by hotel name, then hotel id, then room type, then fare in that order.
15. A search that finds nothing is `done` with no offers. That is not an error.

### Seats and rooms

16. Held and confirmed bookings take their seats or rooms. `cancelled` and `expired` ones do not. A seat or room is never sold twice: the number taken never passes the number there is, on any flight or night.
17. All fares of a flight share its seats. Both fares of a room type share its rooms.
18. An offer keeps its price but no seat or room. If too few are free when it is used, the request is refused with `sold_out`.

### Booking

19. `POST /bookings` takes an `offer_id`, `travellers`, `payment` and a `request_id`. An offer can be used more than once while it is good; each time makes another booking.
20. A flight needs one name for each passenger. A hotel needs at least one name and at most one for each guest. No name is blank, and none is given twice; capitals and spaces around a name make no difference. Names have 1 to 100 characters.
21. `payment` is `card`, `at_hotel` or `hold`. `card` charges the total to the user's card at once. `at_hotel` is only for `free_cancel`: nothing is charged now, and the total is due at the hotel.
22. An offer that has run out is refused with `offer_expired`, even if the same flight or room still has the same price. A new search is needed.
23. A booking is made, changed and cancelled for all its travellers together. Names can't be changed.

### Holds

24. `hold` keeps the seats or rooms and the price, and nothing is paid. It lasts 24 hours by the app's own clock, or until the first flight or the stay closes, if that is sooner.
25. `POST /bookings/{id}/confirm` pays for a held booking with `card` or `at_hotel`, at the price that was held, and makes it `confirmed`. Rule 21 decides what is charged.
26. When a hold ends unpaid it becomes `expired`, its seats or rooms are free again, and it can't be confirmed, changed or cancelled.
27. Cancelling a hold costs nothing, whatever the fare. A hold can't be changed; cancel it and hold another offer.

### Changing a flight

28. A change search for a flight booking takes `booking_id`, `direction` (`out` or `home`; a one-way trip is `out`) and `day`, today or later. It offers the flights of that day between the same two cities, in the booking's own fare, with a seat for every traveller. It leaves out the flight the booking has now.
29. Only offers that keep the trip in order are given: the flight home leaves after the flight out has arrived. The other flight is not looked at when the airline has cancelled it.
30. One change replaces one flight. Changing both takes two changes, each with its fee.
31. The change costs the fare's fee for each person, plus the price difference: the new flight's price less the `cents_per_person` the booking has, for each person. If the new flight is cheaper, `light` counts the difference as 0. The sum is charged to the card at once, or refunded to it at once if it is below zero.
32. After the change the booking has the new flight's price, and `total_cents` follows. Fees are never part of the price and never come back.
33. A flight that is closed can't be changed. Neither can one that has left.

### Changing a stay

34. A change search for a hotel booking takes `booking_id`, `check_in` and `check_out`, under the limits of rule 12. It gives one offer, for the same hotel, room type, number of rooms, guests and fare, or none when a room is missing on any night. The booking's own rooms count as free. The days it has now are refused with `bad_day`.
35. The fee is 0 before the free time of the stay as it is now, and after that the price of its first night for all its rooms. The fee goes to the card. With `card` the price difference is added to it, and the sum is charged or refunded. With `at_hotel` only the amount due at the hotel changes.
36. A `prepaid` stay can't be changed. A closed stay can't be changed.

### Every change

37. `POST /bookings/{id}/change` takes an `offer_id` from a change search of that booking and a `request_id`. The fee and the difference are worked out when the change is made, by the same rules as in the search.
38. Once a booking has been changed, the offers from its earlier change searches are refused with `offer_expired`.

### Cancelling

39. A flight booking gives back, for each person and each flight still open, the flight's price less the fare's cancel fee, never below zero. A flight that is closed or has left gives nothing back. When no flight is open, the booking can't be cancelled.
40. A `free_cancel` stay is free to cancel until 18:00 in the hotel's local time, a number of days before `check_in` that each hotel sets. That moment is in `free_to_cancel_until`. After it, cancelling costs the first night for all rooms. A stay booked after that moment was never free to cancel.
41. With `card`, the total less the fee is refunded. With `at_hotel`, nothing is due at the hotel any more and the fee is charged to the card. A closed stay can't be cancelled.
42. Refunds go to the card at once. A charge or refund of 0 is not written down.

### When the airline cancels or delays a flight

43. A flight is **disrupted** when the airline has cancelled it, or has delayed it by 180 minutes or more against its plan. A delay of 179 minutes gives no rights.
44. A disrupted flight can be changed with no fee in any fare. If the new flight's day is at most 7 days before or after the day of the disrupted one, nothing is paid or given back, and the booking keeps the old price. Such offers show that old price in `cents_per_person` and `total_cents`, so they all have the same total and come by departure (rule 14). Beyond 7 days, the price difference of rule 31 is paid or given back, still with no fee. The booking's other flight keeps its normal fee.
45. While a confirmed booking has a disrupted flight that is still open, cancelling it gives back the full price of every flight that is open, in any fare. Fees and differences paid before do not come back.
46. A flight cancelled by the airline counts as open in rules 33, 39 and 45, with no time limit. A delayed one is open until it closes by its new time.
47. A hold on a flight that the airline cancels becomes `expired` at once, and its `held_until_utc` becomes that moment. A delay does not touch a hold.

### Requests

48. `POST /bookings` and `POST /bookings/{id}/change` need a `request_id` of 1 to 64 characters. The same id with the same body gives back that booking as it is now and does nothing new. The same id with another body, or for another booking, is refused. The order of fields does not matter; the order of names does.
49. A `request_id` whose request was refused can be used again. The two operations keep their ids apart.
50. A refused request changes nothing.
51. A field or query parameter the operation does not know is refused as `malformed`, never ignored. So is a query that can't be read, such as one with a bare `;`. An operation that takes no body accepts none, or `{}`; any other body is `malformed`. So is a body with half a character, such as `\ud800` alone.
52. `GET /bookings` lists every booking by the planned departure of its first flight or the closing time of its stay, earliest first, then by number.

### Prices

53. Each flight and room has a base price in whole euros for each fare. A percentage for the weekday and one for busy days are added to each other, then to the base price. `prepaid` takes 15 off that percentage. A price depends on the day of the flight or the night, never on when it is booked or how many seats are left.

## History

Each line has `at`, `what` and `about`.

| `what` | `about` |
|---|---|
| `held`, `confirmed`, `cancelled`, `expired` | An empty text |
| `changed` | `SL 233 on 2027-02-11 to SL 231 on 2027-02-12`, or `2027-04-07 to 2027-04-09 became 2027-04-07 to 2027-04-10` |
| `flight_delayed` | `SL 412 on 2027-04-07 by 95 minutes` |
| `flight_cancelled` | `SL 233 on 2027-02-11` |

A booking paid at once has `confirmed` only. The airline's lines are written to held and confirmed bookings that have the flight. A hold ended by rule 47 gets `flight_cancelled`, then `expired`.

## Errors

Every error is `{"error": {"code": "...", "message": "...", "details": {...}}}`. The message says what is wrong and what to give.

| Status | Codes |
|---|---|
| 400 | `malformed` |
| 401 | `not_signed_in` |
| 404 | `not_found` |
| 405 | `malformed` |
| 409 | `request_id_used`, `offer_expired`, `sold_out`, `closed`, `not_held`, `not_confirmed`, `already_cancelled`, `hold_expired` |
| 422 | `bad_place`, `bad_day`, `bad_guests`, `bad_travellers`, `bad_payment`, `wrong_offer`, `wrong_kind`, `not_changeable` |

The sign-in is checked first, then the path, then the shape of the request (`malformed`). After that the first fault in this order wins:

| Operation | Order |
|---|---|
| `POST /flight-searches` | `bad_place` (unknown, or both in one city), `bad_day` |
| `POST /hotel-searches` | `bad_place`, `bad_day`, `bad_guests` (more rooms than guests) |
| `POST /change-searches` | `not_found`, `already_cancelled`, `hold_expired`, `not_confirmed` (still held), `wrong_kind` (the fields do not fit the booking, or it has no flight home), `not_changeable`, `closed`, `bad_day` |
| `POST /bookings` | `request_id_used`, `not_found`, `offer_expired`, `wrong_offer` (from a change search), `bad_travellers`, `bad_payment`, `closed` (closed, or cancelled by the airline), `sold_out` |
| `POST /bookings/{id}/confirm` | `not_found`, `already_cancelled`, `hold_expired`, `not_held` (already confirmed), `bad_payment` |
| `POST /bookings/{id}/change` | `request_id_used`, `not_found` (the booking), `already_cancelled`, `hold_expired`, `not_confirmed`, `not_found` (the offer), `wrong_offer` (not from a change search of this booking), `offer_expired`, `closed` (the old one, then the new one), `sold_out` |
| `POST /bookings/{id}/cancel` | `not_found`, `already_cancelled`, `hold_expired`, `closed` |

A day that is not in the calendar, such as 2027-02-30, is `bad_day`. `bad_place` lists the known places in its details. `sold_out` says in its details how many are left, `left`.

## Sign-in

- Every request to the API but `GET /openapi.json` is signed with AWS Signature Version 4, in the `Authorization` header. The service is `skylark` and the region is `eu-1`. Any standard signer works.
- The access key id and its secret come from the environment.
- `host`, `x-amz-date` and every other `x-amz-` header of the request must be among the signed headers.
- The signature covers the SHA-256 of the body as it arrived. If `x-amz-content-sha256` is sent, it must be that same hash; an unsigned body is refused.
- `x-amz-date` must be within five minutes of the real time, before or after, five minutes included.
- A body over 1 MiB (1048576 bytes) is not read to its end, so its signature can't be checked: it gets 401, signed or not.
- A missing, wrong or too old signature, another key, region, service or date, gets 401.
- Signing in the query string is not offered.

## Webhooks

- `POST /webhooks` takes `url`, a `secret` of 8 to 200 characters and the `events` wanted.
- `flight.delayed`, `flight.cancelled`: the airline did this to a flight of a held or confirmed booking. One delivery for each booking.
- `hold.expired`: a hold ran out by time. A hold ended by a cancelled flight sends `flight.cancelled` only.
- The user's own calls send nothing.
- The body is `{"id", "type", "flight", "booking"}`. `booking` is as `GET /bookings/{id}` gives it just after the event. `flight` is that flight of it, and null for `hold.expired`.
- Each delivery carries its type in `X-Skylark-Event`, its id in `X-Skylark-Delivery`, and `X-Skylark-Signature: t=<seconds>,v1=<hex>`. `t` is the real time in whole seconds since 1970. `v1` is the HMAC-SHA256, under the secret, of `t`, a full stop and the raw body.
- With no 2xx answer within 10 seconds, it is sent again after 10 seconds and after 60 more seconds of real time, with the same id and body and a fresh signature, then given up. Deliveries held or still waiting do not outlive a restart.
- A delivery's id is `del_` and 32 random hexadecimal digits. It never comes again, not after a reset or a restart either. Only tries of one delivery share an id.
- Deleting a webhook stops its deliveries that are held or wait for a try: they become `stopped`. A try already on its way is not called back.
- An address that can't be reached or read counts as no answer, and the deliveries after it still go out.
- First tries go out one by one, in the order things happened.

## What can happen from outside

`POST /happen` on the test controls takes a `name` and its fields:

| Name | Fields | What it does |
|---|---|---|
| `flight_delayed` | `flight`, `day`, `minutes` (1 to 1440) | The flight now leaves and arrives this much later than planned. A second delay replaces the first and must be longer, or it is `malformed`. Refused with `closed` if the flight has left or was cancelled |
| `flight_cancelled` | `flight`, `day` | The airline cancels it. Refused with `closed` if it has left or was cancelled |
| `seats_sold` | `flight`, `day`, `seats` (1 or more) | Other travellers buy that many seats. Refused with `sold_out` if fewer are free, with `closed` if the flight can't be booked |
| `hotel_full` | `hotel` (its id), `check_in`, `check_out` | Others book every free room of the hotel on those nights. Refused with `sold_out` if none was free. The user's own rooms stay theirs |
| `webhook_repeat` | | The last delivery that was sent is sent again, also when its webhook is deleted |
| `webhook_delay` | `release`, optional | Without `release`, deliveries are held from now on. With it, the held ones are sent, those named first and in that order, then the others, and holding ends |
| `webhook_false` | | The last delivery's body is sent under a new id in the header, signed with a wrong secret |

`GET /deliveries` gives `{"deliveries": [...]}`, oldest first, each with `id`, `type`, `webhook`, `url`, `state` and `tries`. `state` is `held`, `waiting`, `delivered`, `given_up`, `stopped` or `false`. Each try has `at` in real time and `status`, null when no answer came. `PUT /time` to an earlier time, or past the year 9998, is `malformed`, and so is starting data with a day past that year. `POST /reset` with no body always loads the app's own starting data, also after other data was loaded and after a restart.

`GET /changes` gives the kinds `booking`, `flight` (delayed or cancelled), `sale` (seats or rooms bought by others) and `webhook` (without its secret), in that order and by number within each, flights by number and day. Searches and request ids are not in it: a search changes nothing.

## What must always hold

The random tests check these after every action:

1. On every flight, the seats taken by held and confirmed bookings and by others are at most the seats there are. The same for every room type on every night.
2. No booking is `held` at or after its `held_until_utc`.
3. `paid_cents` is the sum of the charges less the refunds, and is never below zero.
4. An `expired` booking has no payments. A `confirmed` one paid at the hotel has been charged fees only.
5. In a confirmed return booking whose flights are both on time, the flight home leaves after the flight out has arrived.
6. A refused request left the data as it was.
7. `GET /changes` applied to the starting data gives the current data.
8. The same actions from the same start give the same data, delivery ids aside.
9. Moving the time in one step or in many gives the same data.

## Starting data

- The app's date is Monday 22 March 2027, 09:00 in Berlin. Good Friday is 26 March and Easter Monday 29 March. The clocks in Europe change on 28 March; those in New York changed on 14 March; those in Bengaluru never do.
- 12 airports in 10 cities; London and New York have two each. Flights run from March to June 2027, some of them almost full.
- 25 hotels in those cities, some with names that are nearly the same, each with its own free time and rooms.
- Flights and rooms are written as patterns. `weekdays`, `first_day` and `last_day` say when a flight runs. `sold` is a list that repeats: for a day that is `n` days after 1970-01-01, the entry at `n` modulo the list's length is sold to others, unless `sold_on` names that day. The prices follow rule 53.
- `seats_sold_to_others` and `rooms_sold_to_others` add single sales with a name, and `busy_days` the percentages of rule 53.
- The user's bookings are steps in time (`book`, `confirm`, `change`, `cancel`, `flight_delayed`, `flight_cancelled`), run through the rules above, each at its own time. A `book` step may give its `total_cents`, which is then checked against the prices. Booking numbers only go up, and the next booking gets the number after the last one. With no booking in the data, the first is `SKY-10001`.
- Maya's bookings: Lisbon in April, London in February with the cancelled flight home, older trips in 2026, one hold that ran out and one that runs out today at 19:30 in Berlin.

## Left out

Trains, visas, seat maps, points, connecting flights, cars, bags, children, names changed after booking, cancelling for one traveller alone, vouchers, several cards and a card that is declined.
