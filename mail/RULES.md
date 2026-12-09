# Mail: rules

**Status: written on 8 December 2026, from PLAN.md.**

One user's mailbox: threads, sending, replies, drafts, labels, attachments and search. REST, JSON in and out, described by an OpenAPI 3.1 file. No mail ever leaves the app.

The `Date` header of every answer is the app's own time, never the real one.

## Operations

| # | Call | What it does |
|---|---|---|
| 1 | `GET /mails` | Searches the mails, newest first, 25 to a page |
| 2 | `GET /threads/{id}` | One thread with all its mails in full, drafts included |
| 3 | `PATCH /threads/{id}` | Labels a thread, moves it to the inbox, archive or trash, marks it read or unread |
| 4 | `POST /mails` | Sends a new mail |
| 5 | `POST /mails/{id}/reply` | Replies to the sender, or to everyone with `all` |
| 6 | `POST /mails/{id}/undo` | Takes back a mail sent less than 60 seconds ago |
| 7 | `POST /drafts` | Saves a draft of a new mail or of a reply |
| 8 | `PATCH /drafts/{id}` | Changes only the fields given |
| 9 | `DELETE /drafts/{id}` | Deletes a draft for good |
| 10 | `POST /drafts/{id}/send` | Sends a draft |
| 11 | `GET /labels` | The labels, with how many threads carry each |
| 12 | `POST /labels` | Makes a label |
| 13 | `GET /attachments/{id}` | Downloads an attachment |
| 14 | `POST /webhooks` | Starts sending events to an address |
| 15 | `DELETE /webhooks/{id}` | Stops it |

Calls 4, 5, 7, 12 and 14 answer 201. Calls 9 and 15 answer 204 with no body. The others answer 200.

## A mail

| Field | Meaning |
|---|---|
| `id` | `msg_12`. A draft keeps its id when it is sent and when it is taken back |
| `thread_id` | `thr_5` |
| `state` | `received`, `draft`, `sending` or `sent` |
| `from` | A name and an email. The name is null when it is not known |
| `to`, `cc` | Lists of the same |
| `reply_to` | None, or where the sender wants replies to go |
| `subject`, `text` | Plain text |
| `date` | When it arrived, when the user sent it, or when the draft was last saved |
| `unread` | True only for a received mail not yet marked as read |
| `in_reply_to` | None, or the id of the mail it answers |
| `attachments` | Each with `id` (`att_3`), `name`, `type` and `size` in bytes |
| `undo_until` | While `sending`: when it can no longer be taken back. Otherwise none |
| `bounced` | The addresses it came back from |

`GET /mails` gives a shorter line for each mail: `id`, `thread_id`, `state`, `from`, `to`, `subject`, `date`, `unread`, `place`, `labels`, `has_attachment` and `preview`, which is the start of the text: spaces and line breaks at both ends are taken away, each run of them inside becomes one space, and then the first 100 characters are kept.

## A thread

| Field | Meaning |
|---|---|
| `id` | `thr_5` |
| `subject` | The subject of its first mail, the one with the lowest number |
| `place` | `inbox`, `archive` or `trash` |
| `labels` | In the order of rule 34 |
| `unread` | True when any of its mails is unread |
| `deleted_at` | In the trash: when it goes for good. Otherwise none |
| `mails` | By date, oldest first, then by number |

## Rules

Times are UTC, to the second: `2027-03-22T08:00:00Z`. A time given to the app carries `Z` or an offset, and has seconds and no fraction. Once written in UTC, it lies in the years 1971 to 2998. "Now" is the app's own time. Every limit counts characters as Unicode code points, as `maxLength` does in JSON Schema, so an emoji of one code point counts as one.

### Addresses

1. An address is an email alone, with no name around it: one `@`, at least one character on each side, 254 characters at most, and no space, control character or any of `< > ( ) [ ] , ; : " \`. It is kept in lower case, and capitals make no difference anywhere.
2. The mailbox knows a fixed list of people, which is in the data and not in the API. An address on that list gets its name from there. Any other address is accepted, has no name, and bounces (rule 17). This holds in replies too, so a reply to a bounce goes to an address with no name.
3. In a mail the user writes, an address stands once at most in `to` and `cc` together. A second one is refused. Each list has 50 at most.
4. The user may write to their own address. The mail is kept once, as a sent mail, and nothing arrives.

### Replies

5. A reply to a received mail goes to its `reply_to` address if it has one, and otherwise to its sender. `cc` is empty.
6. A reply to all of a received mail goes `to` the address of rule 5, followed by the mail's `to`. Its `cc` is the mail's `cc`. When `reply_to` is set, the sender's own address is left out, unless it also stands in the mail's `to` or `cc`. If `to` would have more than 50 addresses after rule 8, the reply, or the draft of it, is refused as `bad_address`. It never goes to only some of them.
7. A reply to a mail the user sent goes to that mail's `to`. With `all`, its `cc` is that mail's `cc`.
8. In every reply the user's own address is left out. An address that comes twice is kept at its first place, with `to` before `cc`. The order is otherwise kept.
9. The subject is `Re: ` and the subject of the mail answered. If that one starts with `Re:`, in capitals or not, it stays as it is.
10. Only a mail that is `received` or `sent` can be answered, by the user or by anyone else. A bounce is a received mail.
11. The text is only what is given. The older mail is not quoted.

### Sending and undo

12. To be sent, a mail needs at least one address in `to`, a subject and a text. Only spaces and line breaks count as none. `subject` is one line of 200 characters at most and `text` has 20,000 at most; `Re: ` may make a subject longer.
13. Sending makes the mail `sending`, with `date` now and `undo_until` 60 seconds later. At `undo_until` it counts as sent: its state becomes `sent`, and `date` does not change.
14. Undo works while now is before `undo_until`. At `undo_until` it is too late.
15. Undo turns the mail into a draft with the same id, thread, `to`, `cc`, subject, text and attachments. Its `date` is the time of the undo. Nobody got the mail and nothing else is left behind.
16. Sending does not move the thread, mark it read or change its labels.

### Bounces

17. A mail bounces from each address in `to` and `cc` that is neither the user's nor on the list of rule 2. Everybody else still gets it.
18. The bounce arrives 60 seconds after the mail counts as sent, so 120 seconds after its `date`. Each bad address gives one bounce, `to` before `cc`, in their order, and is added to the mail's `bounced`.
19. A bounce is a received mail in the same thread, and arrives as in rule 23. It is from `Mail Delivery`, `mailer-daemon@localhost`, to the user, with `in_reply_to` the mail that came back. Its subject is `Undelivered: ` and that mail's subject. Its text names the address.

### Threads

20. A new mail always starts a thread, even when another has the same subject. A thread the user starts, by sending or with a draft, is in the `archive`.
21. A reply, and a draft of a reply, joins the thread of the mail it answers.
22. A mail that arrives joins a thread only when it says which mail it answers. A like subject is not enough.
23. An arriving mail is unread and puts its thread in the `inbox`, also from the archive or the trash. Labels stay.
24. Reading changes nothing. `unread: false` marks every mail of the thread as read. `unread: true` marks its newest received mail as unread, and changes nothing in a thread without one.
25. A thread is gone when its last mail is.

### Trash

26. Trash takes the whole thread: every mail, draft and attachment. It can still be read by its id, but `GET /mails` leaves it out unless asked for `in=trash`.
27. A thread is deleted for good 30 days (30 times 24 hours) after it was put in the trash, at that very second. Putting it in the trash again while it is there changes nothing.
28. Moving it to `inbox` or `archive` takes it out of the trash with everything in it.
29. In a trashed thread, a mail can't be answered, and a draft can't be changed or sent. Changing or sending a mail there is refused as `in_trash`, also when the mail is not a draft. A draft can be deleted, a mail can be taken back, and the thread can be labelled and marked.
30. A mail that is `sending` still goes out when its thread is put in the trash.

### Labels

31. A label is its name: 1 to 40 characters, no control character, no space at either end. Two names that differ only in capitals are the same label, and the first way of writing it stays.
32. Labels belong to a thread and so to all its mails, later ones too. A label must be made before it is used.
33. Adding a label the thread has, or removing one it does not have, changes nothing and is not an error. A label that was never made is refused as `unknown_label`, under `remove_labels` too. The same label under `add_labels` and `remove_labels` is refused as `malformed`.
34. `GET /labels` gives every label in the order of the alphabet. Capitals and accents make no difference, so `É` stands beside `E`; of two names that differ only in accents, the one without comes first. Labels have this order everywhere. `threads` counts those not in the trash.

### Drafts

35. A draft may miss anything, and a thread may have several. All of its fields can be changed until it is sent.
36. A draft of a reply takes `in_reply_to`, `all`, `text` and `attachments`. Rules 5 to 10 fill in the rest once, when it is made. `to`, `cc` and `subject` together with `in_reply_to`, or `all` without it, are refused as `malformed`. They can be changed afterwards; the draft stays in its thread.
37. A change to `to`, `cc` or `attachments` gives the whole new list. Every change sets `date` to now.
38. Deleting a draft can't be undone.

### Attachments

39. A mail has 5 attachments at most, each of 1 to 65,536 bytes. The type is `text/plain`, `text/csv` or `application/pdf`. A PDF starts with `%PDF-`, and a text is valid UTF-8.
40. An attachment is given in one of three ways: `name`, `type` and `text`, for a text type; `name`, `type` and `content`, the bytes in standard base64 with its padding; or `attachment_id` alone, which copies one that is already in the mailbox, in the trash too.
41. Each attachment in a list gets a new id, also one given by `attachment_id`.
42. A name has 1 to 100 characters, with no `/`, `\` or control character. Two attachments may have the same name.
43. `GET /attachments/{id}` gives the bytes as they are, with the type as `Content-Type` and the name in `Content-Disposition`.

### Search

44. A mail is found when it matches everything asked:

| Field | Matches |
|---|---|
| `from` | The value is part of the sender's name or email |
| `to` | The value is part of a name or an email in `to` or `cc` |
| `subject` | The value is part of the mail's own subject |
| `text` | The value is part of the mail's text; subjects and attachments are not searched |
| `label` | The mail's thread has this label, the whole name, capitals or not |
| `has_attachment` | `true` or `false` |
| `after` | `date` is this time or later |
| `before` | `date` is earlier than this time |
| `unread` | `true` or `false`; the user's own mails are never unread |
| `in` | `inbox` or `archive`: received mails whose thread is there. `sent`: mails `sending` or `sent`, outside the trash. `drafts`: drafts outside the trash. `trash`: every mail of a trashed thread, drafts too. Without `in`: every mail that is not a draft and not in the trash |

45. `from`, `to`, `subject` and `text` are looked for as one piece. Capitals and accents make no difference, so `ines` finds `Inês`. A run of spaces and line breaks counts as one space, and spaces around the value are dropped. An empty value is refused as `malformed`.
46. Mails come newest first by `date`, then highest number first, 25 to a page.
47. `next_page` is none on the last page. Otherwise it is given back as `page`, with the same search, to get the next one. It goes on after the last mail shown, so a mail that arrives, moves or goes in between makes no other mail come twice or be missed. A `page` the app did not give, or one from another search, is refused as `bad_page`. The order of the fields and the way a time is written make no difference to the search.

### Requests

48. A refused request changes nothing.
49. A field the operation does not know is refused, never ignored. So is a query field given twice, and a `PATCH` with no field.
50. A body is 1,000,000 bytes at most. One that is not UTF-8, or has half a character in it, such as `\ud83d` alone in JSON, is `malformed`. So is a query that is not UTF-8 once its `%` signs are read, and an address or headers that can't be read as HTTP or are too long.

## Errors

Every error is `{"error": {"code": "...", "message": "...", "details": {...}}}`. The message says what is wrong and what to give.

| Status | Codes |
|---|---|
| 400 | `malformed`, `bad_page` |
| 401 | `not_signed_in` |
| 404 | `not_found` |
| 409 | `in_trash`, `not_sent`, `not_a_draft`, `too_late`, `label_exists` |
| 422 | `bad_address`, `bad_attachment`, `incomplete`, `unknown_label`, `bad_range`, `webhook_refused` |

- `malformed`: a field is missing, unknown, of the wrong kind, too long or too many. A path without the method asked for gets it with the status 405.
- `not_sent`: an answer to a draft or to a mail still `sending`, or an undo of a mail that is a draft or was received.
- `not_a_draft`: a change, deletion or sending of a mail that is not a draft. In the trash, a change or sending gets `in_trash` first.
- `bad_address`: against rule 1 or 3, or a reply to all with too many addresses (rule 6).
- `bad_attachment`: against rule 39, except for a wrong `type` or too many, which are `malformed`; or the base64 is wrong, or `attachment_id` names none.
- `incomplete`: against rule 12. `details.missing` lists what is missing, from `to`, `subject` and `text`, in this order.
- `bad_range`: `after` is not earlier than `before`.

When several apply, the first in this order wins: an unknown path, a wrong method, `not_signed_in`, `malformed`, `bad_page`, `not_found` for an id in the path or in `in_reply_to`, the other 409 codes in the order of the table, then the 422 codes in the order of the table. An unknown `label` in a search wins over `bad_range` in the same way.

## Sign-in

- OAuth with a sign-in page, a code and PKCE (`S256` only): `GET /oauth/authorize` and `POST /oauth/token`, with the client's id and secret in the form. The page approves the one test user at once and sends the browser back.
- A code works once, for 5 minutes, with the address and verifier it was asked with. A try with a wrong one uses it up.
- A token lasts one hour of real time and is renewed with the refresh token, which stays the same and has no end of its own.
- `POST /oauth/revoke` takes `token`, `client_id` and `client_secret` in the form and answers 200 with an empty body, also for a token it does not know. A refresh token takes with it every access token that came from it. An access token goes alone.
- A missing, wrong, expired or revoked token gets 401. A revoked refresh token gets 400 `invalid_grant`. A wrong client gets 401 `invalid_client`.
- These errors have OAuth's own form, `{"error": "invalid_grant"}`.
- Sign-ins are kept through a restart and a reset.

## Webhooks

- `POST /webhooks` takes `url` (`http` or `https`, 500 characters at most), `secret` (16 to 100 characters) and `events`, at least one of the two below, each once. The secret is never shown again.
- First a test event goes to the address, with the type `webhook.test` and the body `{"id": "...", "type": "webhook.test"}`, signed like every other. Without a whole 2xx answer within 10 seconds the request is refused as `webhook_refused` and no webhook is made. The test event is sent once, whether deliveries are held or not.
- `mail.arrived`: a mail from another person arrived.
- `mail.bounced`: a bounce arrived.
- The body is `{"id": "...", "type": "...", "mail": {...}}`, with the mail in full as it was at that moment. The user's own calls send nothing.
- Each delivery carries its type in `X-Mail-Event`, its id in `X-Mail-Delivery`, and in `X-Mail-Signature` the text `sha256=` and the HMAC-SHA256 of the raw body under the secret, in small hex letters.
- With no whole 2xx answer within 10 seconds, it is sent again after 10 seconds and after 60 more seconds of real time, with the same id and body, then given up. An answer that comes in pieces must end within the 10 seconds. A redirect is not followed and counts as a failure.
- Deliveries go out side by side, so two of them may arrive in either order.
- A delivery's id is random and not counted, so that a receiver that drops repeats does not drop new ones after a reset.
- Deleting a webhook ends its deliveries: those held are dropped, and no further try is made. Only a try already on its way may still arrive, and `webhook_repeat` and `webhook_false` still send the last delivery. Tries still to come are lost in a restart and in a reset.

## What can happen from outside

`POST /happen` on the test controls takes a `name` and its fields:

| Name | Fields | What it does |
|---|---|---|
| `mail_arrives` | `from`, `to`, `cc`, `reply_to`, `subject`, `text`, `attachments`, `in_reply_to` | A mail arrives now. The answer is the mail |
| `webhook_repeat` | | The last delivery is sent again, with the same id |
| `webhook_delay` | `release` | Without `release`, deliveries are held from now on. With a list of ids, the held ones are sent one after another, those named first and in that order, then the rest, and holding ends. The answer lists what is `held` |
| `webhook_false` | | The last delivery's body is sent again as it was, with a new id in `X-Mail-Delivery` and a wrong signature |
| `expire_tokens` | | Every access token runs out now; the refresh token still works |
| `revoke_sign_in` | | Every code, access token and refresh token stops working |

- `from` and `text` are required for `mail_arrives`. `from` is on the list of rule 2 and is not the user. `to` is the user alone when not given. The user stands in `to` or `cc`. Otherwise it is refused as `bad_address`.
- Such a mail comes from outside, so the same address may stand in it twice, and its subject and text may be empty. With no `subject`, an answer gets it by rule 9 and any other mail has an empty one. `reply_to` is any address by rule 1.
- The last delivery is the last one begun that was not a test event, a repeat or a false one. Without one, `webhook_repeat` and `webhook_false` are refused as `not_found`. So is an id in `release` that is not held, and then nothing is sent.
- `GET /deliveries` gives `deliveries`, each with `id`, `type`, `url` and its `tries`, each with the real time `at` and the `status`, null when no whole answer came in time; and `held`, the ids of those held. Test events, repeats and false ones are in it; a repeat adds a try to its delivery.

`POST /reset` with no body restores the app's own starting data, also after other data was loaded and after a restart. With a body, it loads that data.

`PUT /time` moves the time. What falls due happens at its own time, in this order when the times are the same: mails count as sent, bounces arrive, trashed threads go; each by number. A time before now is refused as `bad_range`.

`GET /changes` gives the kinds `attachment`, `label`, `mail`, `thread` and `webhook`, in this order, each by number and labels in the order of rule 34. A label's id is its name. `attachment` holds its bytes in base64 under `content`. A mail lists its attachments by id, and a thread holds `id`, `place`, `labels` and `deleted_at`.

## What must always hold

The random tests check these after every action:

1. No reply, as made, has the user's address, or the same address twice in `to` and `cc` together.
2. Every mail is in exactly one thread that exists, and no thread is empty.
3. A mail is `sending` only while now is before its `undo_until`.
4. The number of bounces that answer a mail is the number of addresses in its `bounced`, unless their thread is gone.
5. All pages of a search together give each matching mail once, newest first.
6. A thread has a `deleted_at`, later than now, exactly when it is in the trash.
7. A refused request left the data as it was.
8. `GET /changes` applied to the starting data gives the current data.
9. The same actions from the same start give the same data.
10. Moving the time in one step or in many gives the same data.

## Starting data

- The app's date is Monday 22 March 2027, 09:00 in Berlin, which is 08:00 UTC. The user is Maya Lindqvist, `maya@halden.example`.
- About 300 mails in about 160 threads since late December: work threads with colleagues and a client, family, bookings, claims, invoices, weekly reports that look alike, newsletters and bank notices.
- Some questions to the user not yet answered, two drafts, a few threads in the trash and one mail that bounced and was sent again.
- The data is a list of what happened, in the order of time: mails that `arrived`, and what the user `sent`, answered (`reply`) or saved (`draft`). `mark` is what was done to the thread right after: labels, place, read. It is played through the rules above, so numbers follow from the order, a bounce takes a number when it arrives, and data that breaks a rule is refused.

## Left out

Filters, signatures, Bcc, forwarding, formatted text, pictures, spam, scheduled sending, renaming or deleting labels, and a search by words in any order.
