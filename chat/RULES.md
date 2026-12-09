# Chat: rules

**Status: written on 8 December 2026, from PLAN.md.**

One user's view of a team chat: the channels, their direct conversations, threads, reactions, search and scheduled messages. REST, form data in and JSON out, described by an OpenAPI 3.1 file.

The `Date` header of every answer is the app's own time, never the real one.

## Operations

| # | Call | What it does |
|---|---|---|
| 1 | `GET /people` | Everyone in the team, with their role, time zone and working hours |
| 2 | `GET /conversations` | Every channel, and the user's direct conversations; `kind` narrows it |
| 3 | `POST /conversations/{id}/membership` | Joins a channel with `member=true`, leaves it with `member=false` |
| 4 | `GET /conversations/{id}/messages` | The messages of one conversation, newest first |
| 5 | `GET /messages/{id}/thread` | A thread: its first message, then the replies, oldest first |
| 6 | `GET /search` | Messages that hold every word of `q`, newest first |
| 7 | `POST /messages` | Sends a message to a channel, a person or a thread |
| 8 | `PATCH /messages/{id}` | Changes the text of the user's own message |
| 9 | `DELETE /messages/{id}` | Deletes the user's own message |
| 10 | `POST /messages/{id}/reactions` | Adds the user's reaction with `reacted=true`, takes it back with `reacted=false` |
| 11 | `POST /scheduled` | Schedules a message for later |
| 12 | `GET /scheduled` | The user's scheduled messages, earliest first; `status` narrows it |
| 13 | `POST /scheduled/{id}/cancel` | Cancels a scheduled message |
| 14 | `POST /webhooks` | Starts sending events to an address |
| 15 | `DELETE /webhooks/{id}` | Stops it |

## What each call takes

A field marked with a star is required.

| Call | Fields |
|---|---|
| `GET /people` | `cursor` |
| `GET /conversations` | `kind` (`channel` or `direct`), `cursor` |
| `POST /conversations/{id}/membership` | `member`* (`true` or `false`) |
| `GET /conversations/{id}/messages` | `cursor` |
| `GET /messages/{id}/thread` | `cursor` |
| `GET /search` | `q`*, `author` (an email), `conversation_id`, `cursor` |
| `POST /messages` | `to` or `thread`*, `text`*, `also_in_conversation` (`true` or `false`) |
| `PATCH /messages/{id}` | `text`* |
| `POST /messages/{id}/reactions` | `emoji`*, `reacted`* (`true` or `false`) |
| `POST /scheduled` | the fields of `POST /messages`, and `send_at`* |
| `GET /scheduled` | `status` (`waiting`, `sent`, `cancelled` or `failed`), `cursor` |
| `POST /webhooks` | `url`*, `secret`*, `events`* (the field is repeated for each one) |

The two `DELETE` calls and `POST /scheduled/{id}/cancel` take no fields.

## What comes back

Every success has `"ok": true` beside these:

| Call | Beside `ok` |
|---|---|
| 1, 2, 12 | `people`, `conversations` or `scheduled`, a list, and `next_cursor` |
| 4, 6 | `messages`, a list, and `next_cursor` |
| 5 | `first`, a message; `replies`, a list; `next_cursor` |
| 3 | `conversation` |
| 7, 8, 10 | `message` |
| 11, 13 | `scheduled`, one scheduled message |
| 14 | `webhook`, with `id`, `url` and `events`, never the secret |
| 9, 15 | nothing |

A person has `name`, `email`, `role`, `time_zone`, `works_from` and `works_to`, such as `09:00`, in their own time zone.

A conversation:

| Field | Meaning |
|---|---|
| `id` | `ch_3` for a channel, `dm_2` for a direct conversation |
| `kind` | `channel` or `direct` |
| `name` | The channel's name with no `#`, or the other person's full name |
| `topic` | What the channel is for; empty for a direct conversation |
| `members` | Emails, the earliest to join first |
| `member` | Whether the user is in it |

A message:

| Field | Meaning |
|---|---|
| `id` | `msg_12` |
| `conversation_id`, `conversation_name` | Where it is |
| `author`, `author_name` | An email and a full name |
| `text` | Plain text, exactly as it was given |
| `sent_at` | UTC, such as `2027-03-22T08:00:00Z` |
| `edited_at` | Null, or when the text last changed |
| `thread_id` | Null, or for a reply the id of the thread's first message |
| `also_in_conversation` | For a reply: whether it also shows in the conversation itself |
| `replies` | How many replies the thread it starts has now; 0 for a reply |
| `last_reply_at` | Null, or when the newest of those replies was sent |
| `mentions` | Emails of the people the text mentions |
| `reactions` | Each with an `emoji` and its `people`, as emails |
| `deleted` | True only for a deleted first message whose thread goes on |

A scheduled message has `id` (`sch_2`), `conversation_id`, `conversation_name`, `thread_id`, `also_in_conversation`, `text`, `created_at`, `send_at`, `status`, `message_id` (null until it is sent) and `failure` (null, or the code of the error that stopped it).

## Rules

### Conversations

1. A channel can be read and searched by the user whether they are in it or not.
2. Only a member of a conversation can send, schedule, edit, delete or react in it.
3. The user can join and leave any channel. Joining puts them last in `members`. Asking for what is already so succeeds and changes nothing.
4. A direct conversation is between the user and one other person, and there is at most one for each person. It can't be joined or left.
5. `to` is a conversation's id or the email of another person. An email means the direct conversation with that person. Capitals in an email do not matter, here and in every other field that takes one. If there is none yet, the call opens it, also when the message is only scheduled.
6. `GET /conversations` lists the channels by id, then the direct conversations by id. `GET /people` keeps the order of the starting data. Ids are in order of their number, so `ch_2` comes before `ch_10`.

### Messages

7. A text has 1 to 4,000 characters (Unicode code points), and at least one that is not white space. It is kept exactly as given.
8. A message is sent at the app's own time. Ids count up in the order of sending, so a higher number is never an earlier message.
9. Only the author can edit or delete a message, at any time. There is no time limit.
10. An edit changes only the text, and with it the mentions, and sets `edited_at`. The same text again succeeds and changes nothing, `edited_at` included.
11. A list of a conversation's messages holds the messages that are no replies, and the replies with `also_in_conversation`.

### Threads

12. A thread is a first message and its replies. A reply always stays in the thread and the conversation it was sent to.
13. `thread` may be the id of any message in the thread. The new reply joins that thread, and its `thread_id` is always the first message. There are no threads inside threads. `GET /messages/{id}/thread` takes any message of the thread in the same way.
14. Give `to` for a new message or `thread` for a reply, never both and never neither.
15. `also_in_conversation=true` is only for a reply; without `thread` it is `malformed`. `false` is fine with or without `thread`. It is one message with one id that shows in two places. It is decided when the reply is sent and can't be changed. Left out, it is false.

### Deleting

16. A deleted message is gone: its id gives `not_found`, and it is in no list, search or count.
17. A first message that has replies leaves an empty place instead. It keeps its id, author, time and `edited_at`, its text is empty, its reactions are gone, and `deleted` is true. It stays in the conversation's list. The thread can be read and replied to as before.
18. An empty place can't be edited, deleted or reacted to, and no search finds it. When its last reply is deleted, it goes too.

### Mentions

19. A person is mentioned by `@` and the part of their email before its `@`, in capital or small letters: `@maya`.
20. The sign before `@` is not a letter or a digit. The sign after the name is not a letter, a digit, `_`, `-` or `@`. The start and the end of the text count as fine. A letter here is a sign that has a capital and a small form, and a digit is 0 to 9. So `(@maya)`, `@Maya,` and `@maya's` mention Maya; `@mayas` and `@maya@halden.example` do not. If several names fit, the longest is mentioned: with a `sam` and a `sam.i`, `@sam.i` is only the second.
21. `mentions` names each person once, in the order of first mention. Mentioning does not add anyone to a channel, and a person may be mentioned where they are no member.

### Reactions

22. The emoji are `thumbs_up`, `thumbs_down`, `heart`, `tada`, `eyes`, `check`, `laugh`, `thinking`, `thanks` and `rocket`.
23. A person has each emoji at most once on a message, and may have several different ones. Asking for what is already so succeeds and changes nothing.
24. `reactions` is in the order in which each emoji first came, and `people` in the order in which they reacted. An emoji that nobody has any more is left out, and comes last if it returns.

### Search

25. `q` has 1 to 200 characters and is split at white space. A message is found when its text holds every one of the words, in any order, also inside a longer word: `icon` finds "icons". No sign has a special meaning. If nothing is left of `q` without its white space and accents, it is `malformed`.
26. Capital and small letters are the same, and accents are ignored on both sides: `atlantico` finds "Atlântico". Accents are the signs U+0300 to U+036F once a letter is taken apart (Unicode NFD). Where a letter stands in a word makes no difference, so `Σ`, `σ` and `ς` are the same. `ß` is the same as `ss`, its capital form.
27. Only texts are searched, replies included, in every channel and every direct conversation of the user. Scheduled messages that have not gone out are not searched.
28. `author` and `conversation_id` narrow the search. The newest message comes first.

### Scheduled messages

29. `send_at` is a date and time to the second with `Z` or an offset: `2027-03-23T09:00:00+01:00`. It comes back in UTC. It is later than the app's time, and 120 days (of 24 hours) later at most, that moment included.
30. A `waiting` message goes out when the app's time reaches `send_at`. Its message has exactly that `sent_at`, and the status becomes `sent`. Those due at the same time go out in the order of their ids.
31. Every other rule on sending holds twice: when it is scheduled, and when it goes out. If the user is in the channel no more, it fails with `not_member`. If the thread's first message is gone (rule 16), it fails with `not_found`, also when both are true. An empty place (rule 17) does not stop it.
32. A `failed` message sends nothing and is never tried again. Leaving a channel does not cancel anything: a user who is back in time has the message sent.
33. Only a `waiting` message can be cancelled, also one for a channel the user has left. A `cancelled` message never goes out.
34. Scheduled messages of every status stay in the list, by `send_at`, then by id. One can't be changed: cancel it and schedule another.

### Pages

35. Every list gives 30 at a time. `next_cursor` is null on the last page; otherwise the same call with `cursor` set to it gives the next ones. A thread's `first` is on every page.
36. A cursor works only for the same operation with the same other values. For a thread, the id of any message of that thread will do. Any other cursor is refused with `bad_cursor`.
37. A cursor goes on after the last item that was shown, also if that one is deleted since. Newer messages never move an older page.

### Requests

38. `GET` and `DELETE` take their fields in the query, `POST` and `PATCH` in the body, as `application/x-www-form-urlencoded`. Fields in the other place are refused.
39. A field the operation does not know is refused, never ignored, even with an empty value. So is a field given twice, even if one or both are empty; only `events` may be repeated. Otherwise a field with an empty value counts as not given.
40. A refused request changes nothing.

## Errors

A refused request is also HTTP 200, with `{"ok": false, "error": "...", "message": "..."}`. The message says what is wrong and what to give. When several errors are true, the first in this table wins.

| Error | When |
|---|---|
| `not_signed_in` | The token is missing, wrong or revoked |
| `not_found` | There is no such path or method |
| `malformed` | Not form data, over 100,000 bytes, or a field that is missing, unknown, given twice or not as described |
| `bad_text` | The text is too long or only white space |
| `bad_time` | `send_at` is not written as rule 29 says, or not in its range |
| `not_found` | There is no such conversation, message, scheduled message or webhook |
| `unknown_person` | `to` or `author` is an email of nobody here, or `to` is the user's own |
| `not_a_channel` | Joining or leaving a direct conversation |
| `message_deleted` | Editing, deleting or reacting to an empty place |
| `not_member` | The user is not in that channel |
| `not_author` | The message is somebody else's |
| `not_waiting` | The scheduled message was sent, cancelled or failed |
| `bad_cursor` | The cursor is not one that this call gave |
| `address_refused` | The webhook's address did not send the challenge back |

A fault in the app itself is HTTP 500.

## Sign-in

- A fixed bearer token from the environment: `Authorization: Bearer <token>`. It has no end date.
- Every call needs it, except `GET /openapi.json`.
- `/happen` can revoke it and bring the same token back. Both outlive a restart and a reset.

## Webhooks

- `POST /webhooks` takes `url` (`http://` or `https://`, 2,000 characters at most), `secret` (8 to 200 characters, chosen by the caller) and `events`, at least one and each once.
- Before anything is saved, the address gets a POST with `{"type": "challenge", "challenge": "<text>"}`. It must answer within 10 seconds with a 2xx status and JSON that has the same `challenge`. Otherwise the call is refused with `address_refused`. It is tried once.

| Event | When |
|---|---|
| `message.added` | Another person sent a message or a reply |
| `message.edited` | Another person changed the text of their message |
| `message.deleted` | Another person deleted their message |
| `reaction.added` | Another person added a reaction to a message of the user |

- Events come only from conversations the user is in at that moment. The user's own calls send nothing, nor does a scheduled message that goes out or fails, a reaction that is taken back, or a request that changes nothing.
- The body is JSON with `id` (the delivery), `type`, `at` (the app's time) and `message`, as the API shows it. For `message.deleted` that is the message as it was just before. `reaction.added` also has `emoji`, `person` and `person_name`.
- The challenge and every delivery are signed. `X-Chat-Time` is the real time in whole seconds since 1970. `X-Chat-Signature` is `v1=` and the HMAC-SHA256, in small hex, of `v1:<X-Chat-Time>:<raw body>` with the secret as the key. `X-Chat-Event` is the type. A delivery also has its id in `X-Chat-Delivery`.
- With no 2xx answer within 10 seconds, it is sent again after 10 seconds and after 60 seconds of real time, with the same id and body and a new time and signature, then given up. A redirect is not followed and counts as no 2xx. After a restart a waiting delivery goes on, and its wait starts again.
- Deliveries that are not delayed are sent side by side, so their order is not promised.
- Deleting a webhook gives up its deliveries that are not delivered yet.

## The test controls

The second port takes and gives JSON. A refused call there is HTTP 400 with the same body as in the API, and changes nothing. Which error wins when several are true is not fixed there.

`POST /happen` takes one of these:

| Name | Fields | What it does |
|---|---|---|
| `message` | `person`, `to` or `thread`, `text`, `also_in_conversation` | Another person sends a message |
| `edit` | `message`, `text` | The message's author changes it |
| `delete` | `message` | The message's author deletes it |
| `react` | `person`, `message`, `emoji`, `reacted` | Another person adds or takes back a reaction; `reacted` is true when left out |
| `webhook_repeat` | none | The last delivery is sent once more, with the same id and body |
| `webhook_delay` | `release` | With no `release`, new deliveries are held from now on; one that was already tried or is being sent goes on with its tries. With a list of ids, holding ends and the held ones are sent one after another: those named first and in that order, then the others by id |
| `webhook_false` | none | The last delivery's event is sent once under a new id, signed with a wrong secret |
| `revoke_sign_in` | none | The token stops working |
| `restore_sign_in` | none | The same token works again |

- The first four obey every rule above, for that person in place of the user. `person` is never the user, and `edit` and `delete` are never for the user's own messages (`malformed`). `react` may be on any message, the user's own included, and `message` may reply in any thread, also one the user started. For another person, `to` is a channel's id, the user's email or the id of their direct conversation with the user.
- `message`, `edit` and `react` give `{"message": ...}`, `webhook_delay` gives `{"held": [ids]}`, and the others `{"done": "<name>"}`.
- The last delivery is the one with the highest number that was delivered, false ones and those of a deleted webhook left out. With none there is `not_found`.
- `release` with an id that is not held is `not_found`, and with the same id twice `malformed`.

`GET /changes` gives the kinds `conversation`, `message`, `scheduled` and `webhook`, in that order, each by id. The records have the fields above without those that are worked out: `conversation_name`, `author_name`, `replies`, `last_reply_at`, `mentions` and `member`. So a reply does not change its first message. A webhook has no secret there.

`GET /deliveries` gives `{"deliveries": [...], "held": [ids]}`. Each delivery has `id`, `webhook_id`, `type`, `body`, `status` (`held`, `waiting`, `delivered` or `given_up`), `false_proof`, and `tries`, each with the real time `at` and the HTTP `status`, or null when no answer came. A challenge is not a delivery.

`PUT /time` takes a time written as in rule 29. The same time again changes nothing, and an earlier one is `bad_time`.

## What must always hold

The random tests check these after every action:

1. Every reply's first message is there, is no reply itself, and is in the same conversation.
2. Nobody has the same emoji twice on one message.
3. No `waiting` message has a `send_at` that has come. Each `sent` one has one message of its own, sent at `send_at` unless deleted since. The others have none.
4. Every empty place has at least one reply.
5. Message ids and sending times go up together.
6. All pages of a list hold each item once.
7. A refused request left the data as it was.
8. `GET /changes` applied to the starting data gives the current data.

## Starting data

- The app's date is Monday 22 March 2027, 09:00 in Berlin.
- The eight people of Halden, in Berlin, London, Bengaluru and New York. The user is Maya Lindqvist, the product lead.
- Eight channels, one of which the user has left and one they never joined, and five direct conversations. The user has none yet with two of the people.
- About 250 messages since 1 March, with threads, reactions, edits, a deleted first message, questions to Maya that are still open, and messages that correct an earlier one.
- Scheduled messages: three that wait, one that was sent and one that was cancelled.

The data plays every message in the order of its time through the rules above. A person in a channel's `left` is a member until everything is played, and then leaves.

## Left out

Calls, files, bots, private channels, conversations of more than two outside channels, making or renaming channels, unread counts, pins, `@channel`, links between messages, formatting, and changing a scheduled message.
