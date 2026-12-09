# Insurance: rules

**Status: written on 8 December 2026, from PLAN.md.**

One user's side of an insurer, Harbour Insurance: their policies, their claims, the documents they send, and one appeal a claim. REST, JSON in and out, described by an OpenAPI 3.1 file.

The `Date` header of every answer is the app's own time, never the real one.

## Operations

| # | Call | What it does |
|---|---|---|
| 1 | `GET /policies` | The user's policies, with their dates and the names of their covers |
| 2 | `GET /policies/{id}` | One policy, with each cover's limits, excess, deadline and needed documents, and what is left of each year |
| 3 | `GET /claims` | Claims, the last one filed first; `policy`, `status` and `q` narrow the list |
| 4 | `GET /claims/{id}` | One claim: its status, what comes next, its documents, its sum, its payments and all its steps |
| 5 | `POST /claims` | Files a claim |
| 6 | `POST /claims/{id}/documents` | Adds one document to a claim |
| 7 | `POST /claims/{id}/withdraw` | Withdraws a claim that is not decided |
| 8 | `POST /claims/{id}/appeal` | Appeals against a decision, once |
| 9 | `POST /webhooks` | Starts sending events to an address |
| 10 | `DELETE /webhooks/{id}` | Stops it |
| 11 | `GET /webhook-key` | The public key that proves a delivery; needs no sign-in |

## Words

- Money is a whole number of cents, in euros. `33900` is €339.00.
- Days are `2027-02-11` and are days in Berlin. Times are UTC, as `2027-03-22T08:00:00Z`.
- Claims are `CLM-7305`. A new one gets the highest number so far plus 1, and `CLM-1001` when there is none. Documents are `doc_12`, counted over all claims. Webhooks are `wh_2`. A number is never used again.
- **Today** is the day in Berlin by the app's own clock.
- A **working day** is Monday to Friday, except 1 January, Good Friday, Easter Monday, 1 May, 25 December and 26 December.
- "3 working days after" a day is the third working day that comes later than that day. The day itself never counts, whether it is a working day or not. Three working days after Saturday 20 February 2027 is Wednesday 24 February.
- "30 days after" a day counts every day. Thirty days after 24 February 2027 is 26 March. It does not move when it falls on a weekend or a holiday.
- A **last day** is included, to its end at midnight in Berlin.

A policy has `id`, `name`, `starts`, `ends` (both days included), a `status` (`not_started`, `active` or `ended`, by today) and covers. A cover has:

| Field | Meaning |
|---|---|
| `id`, `name`, `what` | Its id within the policy, its name, and what it is for |
| `limit_per_claim_cents` | The most that counts for one claim |
| `limit_per_year_cents` | The most that counts for all claims of one insurance year |
| `excess_cents` | What the user bears of each claim |
| `filing_days` | How many days after the event a claim can be filed |
| `documents` | The kinds of document each claim needs; `receipt` is always one |
| `years` | Each insurance year with its first and last day, `used_cents` and `left_cents` |

### The policies in the starting data

| Policy and cover | Per claim | Per year | Excess | Days to file | Needs |
|---|---|---|---|---|---|
| **POL-20385** Personal liability, 2025-01-01 to 2026-12-31 | | | | | |
| `damage_to_others` | 5,000.00 | 10,000.00 | 100.00 | 90 | `receipt`, `damage_report` |
| `lost_keys` | 500.00 | 500.00 | 50.00 | 30 | `receipt`, `damage_report` |
| **POL-21740** Home contents, 2024-11-01 to 2027-10-31 | | | | | |
| `water_damage` | 5,000.00 | 10,000.00 | 150.00 | 14 | `receipt`, `photo` |
| `burglary` | 3,000.00 | 3,000.00 | 150.00 | 7 | `receipt`, `loss_report` |
| `bicycle_theft` | 800.00 | 800.00 | 80.00 | 14 | `receipt`, `loss_report` |
| **POL-22918** Travel, 2025-08-01 to 2027-07-31 | | | | | |
| `extra_costs` | 300.00 | 600.00 | 25.00 | 30 | `receipt`, `cancellation_notice` |
| `baggage` | 1,500.00 | 3,000.00 | 75.00 | 21 | `receipt`, `loss_report` |
| `medical_abroad` | 10,000.00 | 20,000.00 | 0.00 | 90 | `receipt`, `medical_report` |
| **POL-22964** Gadget, 2025-07-15 to 2027-07-14 | | | | | |
| `repair` | 400.00 | 600.00 | 50.00 | 30 | `receipt`, `repair_report` |
| `theft` | 1,000.00 | 1,000.00 | 100.00 | 14 | `receipt`, `loss_report` |

### A claim's status

| Status | Meaning | What comes next |
|---|---|---|
| `checking` | Filed; the documents are not checked yet | The check |
| `waiting_for_documents` | A needed document is missing; the claim stands still | The documents, or the refusal |
| `in_review` | Every needed document is there | The decision |
| `approved` | Something will be paid | The payment |
| `paid` | Paid | Nothing, or an appeal |
| `refused` | Nothing is paid; `refusal` says why | Nothing, or an appeal |
| `appealed` | An appeal is being looked at | The appeal's decision |
| `withdrawn` | Taken back by the user | Nothing, ever |

`next` gives the step that will happen by itself and its day: `document_check`, `refusal`, `decision`, `payment` or `appeal_decision`.

## Rules

### Filing

1. A claim names a `policy`, a `cover` of it, the `event_date`, the `amount_cents` claimed (1 to 10,000,000) and a `description` (1 to 2,000 characters, not blank). These five never change afterwards.
2. The event is today or earlier.
3. The event's day lies within the policy's dates, both included. Only the event's day counts: a policy that has ended still pays for what happened before its end.
4. The last day to file is `filing_days` days after the event. A later claim is refused with `too_late`, and no claim is made. With 30 days, an event on 11 February 2027 can be claimed until 13 March 2027.
5. One event is claimed once. A claim with the same policy, cover and `event_date` as another one is refused with `already_claimed`, whatever the status, amount or description of the other, unless that one is `withdrawn`.
6. When several of these are broken, the first in this order is the error: `request_id_used`, `unknown_policy`, `unknown_cover`, `event_in_future`, `outside_policy`, `too_late`, `already_claimed`.

### Steps and their days

7. The check comes 3 working days after the day of filing. If every needed document is there, the claim becomes `in_review`. If not, it becomes `waiting_for_documents`, and `documents_due` is 30 days after the day of the check.
8. The decision comes 3 working days after the day the claim became `in_review`.
9. The payment comes 1 working day after the day of the approval.
10. These steps, and an appeal's decision, happen at 08:00 in Berlin on their day. Rule 13's refusal happens at 00:00. A step due at exactly the app's time has happened.
11. Steps due at the same moment happen in the order in which the claims were filed, and for the same time of filing, the lower number first.

### Missing documents

12. While a claim waits, no decision comes. When the last missing document is added, the claim becomes `in_review` at once, on any day of the week, and rule 8 counts from that day.
13. `documents_due` is the last day for them. If one is still missing then, the claim is `refused` with `documents_missing` at 00:00 on the day after.
14. Some of the missing documents are not enough, and do not move `documents_due`.
15. A document the insurer can't use is `rejected` and counts for nothing. If a needed kind is then missing from a claim that was `in_review`, the claim goes back to `waiting_for_documents`, with a new `documents_due` 30 days after that day. A claim that was `checking` or `waiting_for_documents` keeps its status and its days.

### Documents

16. A document has a `kind`, a `file_name` and its content.

| Kind | What it is |
|---|---|
| `receipt` | A receipt or bill that shows what something cost. It needs `amount_cents`, its total, 1 to 10,000,000 |
| `cancellation_notice` | The airline's or railway's word that the trip was cancelled or delayed |
| `loss_report` | The report of a loss or theft to the police or the carrier |
| `medical_report` | The doctor's report |
| `repair_report` | The repairer's word on what was broken |
| `damage_report` | The word of the person whose things were damaged |
| `photo` | A picture of the damage |

17. Only a `receipt` has an `amount_cents`. A receipt without one, and any other kind with one, is `bad_document`. An amount out of its range is `malformed`.
18. `file_name` has 1 to 100 characters; none or more is `malformed`. It ends with `.pdf`, `.jpg`, `.jpeg`, `.png` or `.txt`, in small letters or capitals; any other ending is `bad_document`.
19. The content is given in exactly one of two fields: `text`, for a `.txt` file only, as plain text; or `base64`, for any file, in the standard alphabet, padded, with no line breaks.
20. A file has 1 to 2,000,000 bytes after decoding, text being UTF-8. It must be what its name says: a PDF starts with `%PDF-`, a JPEG with the bytes `FF D8 FF`, a PNG with the eight bytes of its signature, and a text is valid UTF-8 and not blank.
21. The app keeps a file's size and SHA-256, not its content. It never reads what the content says: the sum uses the `amount_cents` that was given.
22. The same content can't be on one claim twice, even under another name or kind, and even when the first was rejected. It is refused with `already_sent`.
23. A claim holds 10 documents at most. Rejected ones and the appeal's count.
24. Documents can be added while a claim is `checking`, `waiting_for_documents` or `in_review`. A kind the cover does not need is accepted too. A document added in review does not move the decision. In any other status the error is `claim_closed`.
25. When several are broken, the first in this order is the error: `not_found`, `claim_closed`, `too_many_documents`, `bad_document`, `already_sent`.

### The sum

26. At the decision the payout is worked out in this order:
    1. **Covered amount:** the smaller of the amount claimed and the total of the claim's receipts that are not rejected.
    2. **Limit per claim:** not more than the cover's limit per claim.
    3. **What is left of the year:** not more than that.
    4. **Excess:** less the excess. The result is the payout.
27. Result 3 is the claim's `counted_cents`. An approved claim uses that much of the year, not the payout and not the amount claimed.
28. If nothing is left of the year, the claim is `refused` with `year_used_up`. If something is left but the counted amount is not more than the excess, it is `refused` with `below_excess`. Otherwise it is `approved`. A refused claim uses nothing of the year. Its `sum` shows how the payout came to 0, or is null when the reason is `documents_missing`, since no sum is worked out then.

Two examples with the cover `repair`:

| | CLM-7288 | A later claim in the same year |
|---|---|---|
| Amount claimed | 339.00 | 500.00 |
| Receipts | 339.00 | 480.00 |
| 1. Covered | 339.00 | 480.00 |
| 2. Limit per claim, 400.00 | 339.00 | 400.00 |
| Left of the year | 429.00 | 90.00 |
| 3. Counted | 339.00 | 90.00 |
| 4. Payout, less 50.00 | **289.00** | **40.00** |
| Left of the year afterwards | 90.00 | 0.00 |

### Insurance years

29. An insurance year starts on the day and month of the policy's `starts` and ends the day before the next one starts, or on the policy's `ends` if that is sooner. No policy starts on 29 February.
30. A claim belongs to the year of its `event_date`, not of its filing or decision. Each cover has its own yearly limit, and what is left of a year is not carried over.
31. Claims use the year in the order in which they are approved, not filed. A claim that waits holds nothing back for itself. On the same morning, rule 11 gives the order.

### Withdrawing

32. A claim can be withdrawn while it is `checking`, `waiting_for_documents` or `in_review`. In any other status the error is `claim_closed`. Withdrawing can't be undone.
33. The same event can be claimed again afterwards, as a new claim with no documents, if rule 4 still allows it.

### The appeal

34. A claim that is `refused` or `paid` can be appealed once. Its last day is 28 days after the day of the claim's decision. For a claim refused by rule 13 that is the day of the refusal; for a paid one it is the day of the approval. `appeal_until` shows that last day on a claim that is `refused` or `paid` and was never appealed, also after the day has passed. On any other claim it is null.
35. An appeal has a `reason` (1 to 2,000 characters, not blank) and 0 to 10 `documents`, each by rules 16 to 23. More than 10 in one appeal are `malformed`. They are taken one by one in the order given, each by the order of rule 25, and the first one refused gives the error and refuses the whole appeal. So with 9 documents on the claim and 2 in the appeal, a bad first one gives `bad_document`, and a good first one and a bad second one give `too_many_documents`.
36. The decision comes 10 working days after the day of the appeal. Until then the claim is `appealed`. It can't be withdrawn, and nothing can be added.
37. The decision looks at the documents again, the old and the new ones, and works out the sum again. The part of the year that this claim itself has used counts as left for it. The `reason` is kept but changes nothing.
38. An appeal can only raise the payout. If every needed document is there and the new payout is higher than the old one (0 for a refused claim), the appeal is `accepted`: the claim is `approved` with the new sum, and what was not yet paid is paid by rule 9.
39. Otherwise the appeal is `turned_down`. A paid claim is `paid` again and keeps its sum. A refused claim is `refused` again, with the reason that holds now, `documents_missing`, else rule 28's, and with the `sum` that goes with it by rule 28. Whatever the result, `decided_on` becomes the day of the appeal's decision. Until then `decided_on`, `refusal` and `sum` stay as the first decision left them.
40. An appeal can't change the event's day, the cover or the amount claimed, and it can't bring back a claim that was never made because it was too late.
41. When several are broken, the first in this order is the error: `not_found`, `already_appealed`, `claim_closed` (withdrawn), `not_decided` (`checking`, `waiting_for_documents`, `in_review` or `approved`), `appeal_too_late`, then those of rule 25 for the documents.

### Lists

42. `GET /claims` lists the claims filed last first, and for the same time the higher number first, 20 to a page. `page` asks for the next ones, from 1, and `more` says whether there are any. `policy` and `status` must match exactly; an unknown policy gives an empty list. `q` is found in the claim's id, description or cover name, capitals or not. Filters given together must all match.

### Requests

43. `POST /claims` may carry a `request_id` of 1 to 100 characters. The same id with the same five fields gives back the first claim as it is now and makes nothing new. The same id with another field changed is refused with `request_id_used`. An id whose request was refused can be used again.
44. A refused request changes nothing.
45. A field in the body or in the query that the operation does not know is refused with `malformed`, never ignored. Only `GET /claims` takes query fields. One given twice there is `malformed` too. An operation that takes no body accepts none or an empty object, `{}`, and refuses any other.
46. Half of a character, such as `"\ud800"` alone, anywhere in a body is `malformed`. So is a query that is not in UTF-8.
47. A body needs the header `Content-Type: application/json`. With another type or none it is `malformed`, and the message names the header. An operation that takes no body refuses one by rule 45, whatever its type. Both hold on the test controls too.

## Errors

Every error is `{"error": {"code": "...", "message": "...", "details": {...}}}`. The message says what is wrong and what to give. `not_signed_in` wins over every other error, then `malformed`, then the orders above.

| Status | Codes |
|---|---|
| 400 | `malformed`: a field is missing, unknown, of the wrong type, too long, too short or out of its range, or a day is not a real day |
| 401 | `not_signed_in` |
| 404 | `not_found`: the policy, claim, document or webhook in the address is not there |
| 409 | `request_id_used`, `already_claimed`, `already_sent`, `already_appealed`, `claim_closed`, `not_decided` |
| 422 | `unknown_policy`, `unknown_cover`, `event_in_future`, `outside_policy`, `too_late`, `bad_document` (rules 17 to 20), `too_many_documents`, `appeal_too_late`, `bad_time` (test controls only) |

A known address with a method it does not have gets 405 with the code `malformed`.

## Sign-in

- HTTP basic, with one username and one password from the environment.
- A missing or wrong one gets 401 at every address, even one that does not exist, except `/openapi.json` and `/webhook-key`.

## Webhooks

- `POST /webhooks` takes a `url` (`http` or `https`) and the `events` wanted, one at least.
- The user's own calls send nothing. These are sent when the insurer or somebody else acts:

| Event | When |
|---|---|
| `documents.needed` | The claim became `waiting_for_documents` |
| `document.received` | Somebody else sent a document to the claim |
| `document.rejected` | The insurer can't use a document |
| `claim.approved` | The claim, or its appeal, was approved |
| `claim.refused` | The claim was refused, by rule 13 or 28 |
| `claim.paid` | Money was paid |
| `appeal.turned_down` | The appeal changed nothing |

- The body is `{"id", "type", "happened_at", "claim", "document"}`: the delivery's id, the event, the app's own time, the whole claim as it was right after, and the document's id for the two document events, else null.
- When one act causes two events, `document.rejected` goes before `documents.needed`.
- Headers: `X-Harbour-Event` has the event and `X-Harbour-Delivery` the delivery's id. `X-Harbour-Time` has the real time in whole seconds since 1970. `X-Harbour-Signature` has an Ed25519 signature, in hex, of the text of `X-Harbour-Time` followed directly by the raw body.
- The key pair is made once, at the first start, and outlives resets and restarts. `GET /webhook-key` gives `{"algorithm": "ed25519", "public_key": "..."}`, the 32 bytes in hex.
- First tries go out one after another, in the order in which things happened. A try has 10 seconds for the whole answer, to its last byte. With no 2xx answer in that time, or with an address that can't be reached for any reason, a delivery is sent again after 10 seconds and after 60 more seconds of real time, with the same id and body and a new time and signature, then given up.
- Deleting a webhook stops its deliveries: those held, in line or waiting for another try become `given_up` and are not sent. A try already under way ends by itself. A reset stops all deliveries in the same way.
- A delivery's id is random, not counted, so that a receiver never takes one after a reset for one it already had. Deliveries are not part of the data, and those not yet sent are lost when the app restarts.

## What can happen from outside

`POST /happen` on the test controls takes a `name` and its fields:

| Name | Fields | What it does |
|---|---|---|
| `send_document` | `claim`, `sender`, and the fields of a document | Somebody else, such as the repairer, sends a document to a claim, by rules 12 to 25 |
| `reject_document` | `document`, `problem` | The insurer can't use a document; `problem` says why, such as "The scan is unreadable". Rule 15 decides the rest |
| `pay` | `claim` | The payment of an `approved` claim is made today instead of on its day |
| `webhook_repeat` | | The last delivery sent is sent again, with the same id |
| `webhook_delay` | `release` | With no `release`, deliveries are held from now on. With a list of held ids, those are sent first, in that order, then the other held ones in their own order, and holding ends |
| `webhook_false` | | The last delivery's body is sent under a new id, signed with a wrong key. Only `X-Harbour-Delivery` has the new id; the `id` in the body stays that of the last delivery |

- `reject_document` works while the claim is `checking`, `waiting_for_documents` or `in_review`. While it is `appealed`, it works only for a document that came with the appeal: the status stays, and the document does not count in the decision. Otherwise the error is `claim_closed`. A document already rejected gives `claim_closed` too.
- `pay` on a claim that is not `approved` gives `claim_closed`.
- `POST /reset` with no body always puts back the app's own starting data below, also after other data was loaded and after a restart.
- `GET /deliveries` gives `deliveries`, in the order they arose, each with its `id`, `webhook`, `url`, `type`, `claim`, `false`, `status` (`held`, `sending`, `delivered` or `given_up`) and `tries`, each with the real time `at` and the `status` answered, or null for no answer. `held` lists the ids now held.
- `webhook_repeat` and `webhook_false` make one try each, and give `not_found` when nothing has been sent since the reset. They still work when the webhook of the last delivery has been deleted.

## What must always hold

The random tests check these after every action:

1. For each cover and insurance year, the counted amounts of its approved and paid claims add up to the yearly limit at most. A paid claim under appeal still counts.
2. No claim's payout is more than its amount claimed, its receipts, or the limit per claim less the excess.
3. A `paid` claim's payments add up to its payout. A claim that was never approved has none.
4. A claim that is `in_review`, `approved` or `paid` has every needed document, not rejected.
5. No two claims that are not withdrawn have the same policy, cover and event day.
6. Each claim's status is the status of its last step, and its steps are in the order of time.
7. A refused request left the data as it was.
8. The same actions from the same start give the same data.
9. Moving the time in one step or in many gives the same data.
10. `GET /changes` applied to the starting data gives the current data.

## Starting data

- The app's date is Monday 22 March 2027, 09:00 in Berlin. Good Friday, 26 March, and Easter Monday, 29 March, are not working days.
- The four policies above. Liability has ended, but two claims for events before its end are open.
- 16 claims from May 2025 to March 2027, in every status. The data holds what was done and when: filing, documents, rejections, withdrawals and appeals. Each entry of `history` has a local time `at`, oldest first, and a `do`: `file`, `add_document`, `reject_document`, `withdraw` or `appeal`. The app plays it through the rules above, so every status, sum and payment is worked out. `outcomes` says what some claims must come to, and data that comes to anything else is refused.
- `CLM-7305` waits for its receipt until 26 March. `CLM-7288` was approved on 12 March and paid 289.00 on 15 March, which leaves 90.00 of the year for `repair`.
- `CLM-7241` is refused and can be appealed until 27 March. `CLM-6588` and `CLM-6641` are refused and can't be appealed any more. `CLM-7203` is under appeal. `CLM-7311` was approved this morning and is paid tomorrow.

## Left out

Quotes, buying or ending a policy, changing a filed claim, reading a document back, several people on a policy, the account that is paid into, and any judgement that is not a rule above.
