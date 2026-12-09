# Pigeon: rules

**Status: written on 9 December 2026, from PLAN.md.**

One user's private messages and calls: the people they know, chats with one person or a group, and voice and video calls. REST, JSON in and out, described by an OpenAPI 3.1 file, and a WebSocket for what happens now and for acting on calls, described by an AsyncAPI 3.0 file. Sound and picture go between two clients of one's choice, and the app only brings them together.

The `Date` header of every answer of the API is the app's own time, never the real one. Only a request that can't be read as HTTP gets an answer with no date.

## Operations

| # | Call | What it does |
|---|---|---|
| 1 | `GET /contacts` | Everyone the user knows, with phone number and note |
| 2 | `GET /chats` | Every chat, with its last message and unread count |
| 3 | `GET /chats/{id}/messages` | The messages of one chat, newest first |
| 4 | `POST /chats/{id}/messages` | Sends a message |
| 5 | `POST /chats/{id}/read` | Marks a chat as read |
| 6 | `GET /messages` | Searches the messages of all chats, or of one |
| 7 | `GET /messages/{id}` | One message, with how far it got with each person |
| 8 | `DELETE /messages/{id}` | Deletes a message of the user's for everyone |
| 9 | `GET /calls` | The calls, newest first; `contact_id` and `missed` narrow it |
| 10 | `GET /calls/{id}` | One call |
| 11 | `POST /live-ticket` | A ticket for one WebSocket connection |

`GET /openapi.json` and `GET /asyncapi.json` need no sign-in. Calls are started, picked up, declined and ended only over the WebSocket.

A field marked with a star is required.

| Call | Fields |
|---|---|
| 3 | in the address: `before` (a message's id) |
| 4 | in the body: `text`*, `answers_id` (a message's id), `request_id` |
| 6 | in the address: `q`*, `chat_id`, `before` (a message's id) |
| 9 | in the address: `contact_id`, `missed` (`true` or `false`), `before` (a call's id) |

The others take no fields.

| Call | What comes back |
|---|---|
| 1, 2 | `contacts` or `chats`, a list of all |
| 3, 6 | `messages`, a list, and `next_before` |
| 9 | `calls`, a list, and `next_before` |
| 4 | The message, with status 201 |
| 5 | The chat |
| 7 | The message, and `people` |
| 8 | The message, as it is after it was deleted |
| 10 | The call |
| 11 | `ticket`, `url` (the whole address to connect to) and `expires_in`, 30; status 201 |

## Words

Every time is in UTC to the second, such as `2027-03-22T08:00:00Z`, and is the app's own time.

A contact has `id` (`con_3`), `name`, `phone`, `note` (who it is to the user, such as `Mum`) and `chat_id` (the chat with that person alone).

A chat has `id` (`chat_3`), `kind` (`direct` or `group`), `name` (the person's or the group's), `members` (each with `id` and `name`, the user left out), `unread` (how many) and `last_message` (a message, or null).

A message:

| Field | Meaning |
|---|---|
| `id` | `msg_12` |
| `chat_id`, `chat_name` | Where it is |
| `from_user` | Whether the user wrote it |
| `from_id`, `from_name` | Who wrote it; `from_id` is null when the user did |
| `text` | Exactly as given; empty once deleted |
| `answers` | Null, or the earlier message it answers, with `id`, `from_name` and `text` (empty once that one is deleted) |
| `sent_at` | When it was sent |
| `deleted_at` | Null, or when it was deleted |
| `tick` | For the user's own: `sent`, `delivered` or `read`; null for a received one |
| `delivered_at` | For the user's own: null, or when the last of the others had it; null for a received one |
| `read_at` | For the user's own: null, or when the last of the others had read it. For a received one: null, or when the user had read it |
| `unread` | True for a received message that the user has not read |

`people`, only in `GET /messages/{id}`, is a list in the order of the chat's members, each with `id`, `name`, `delivered_at` and `read_at`. It is empty for a received message.

A call:

| Field | Meaning |
|---|---|
| `id` | `call_12` |
| `contact_id`, `contact_name`, `chat_id` | The other person, and the chat with them |
| `kind` | `voice` or `video` |
| `direction` | `incoming` when the contact rang, `outgoing` when the user did |
| `state` | `ringing`, `connected` or `ended` |
| `started_at` | When it began to ring |
| `rings_until` | When the ringing ends by the app's time; null for a call that was busy |
| `answered_at`, `ended_at` | Null until then |
| `ending` | Null until it ended, then how; see rule 25 |
| `missed` | Whether the user missed it; see rule 26 |
| `seconds` | From answered to ended; null for a call that was not answered or goes on |

## Rules

### Chats

1. Each contact has exactly one chat with the user alone. A group has the user and two or more contacts. Chats are not made, renamed or left.
2. `GET /contacts` goes by id. `GET /chats` goes by the last message, newest first, and chats without any come last, by id. Ids go by their number, so `chat_2` comes before `chat_10`.
3. `unread` counts the received messages the user has not read.
4. `POST /chats/{id}/read` reads every received message of the chat, at the app's time. If all are read already, it succeeds and changes nothing. Nothing else marks a message as read: not listing it, not searching, not answering it.

### Messages

5. A text has 1 to 4,000 characters (Unicode code points), and at least one that is not white space. It is kept exactly as given.
6. Ids count up in the order of sending, over all chats, and that is the order everywhere, also for messages of the same second.
7. `answers_id` names a message of the same chat, the user's own or a received one. One of another chat is `wrong_chat`, a deleted one `already_deleted`.
8. A message may carry a `request_id` of 1 to 100 characters. The same id with the same chat, text and `answers_id` gives back the first message as it is now, with 201, and sends nothing. This comes before every other check on the message. With anything else different it is `request_id_used`. A reset forgets them all, except those that a `send` in its `history` gives: they count as if the user had sent them now.
9. A list gives 50 messages at most. `next_before` is the id of the last one given when there are more, else null; give it as `before` to get the next ones. `before` takes the id of any message, also of another chat, and gives only earlier ones. An unknown one is `not_found`.
10. A search finds messages whose text holds every word of `q`. Words are what white space separates. A word may be any part of the text, so `hik` finds `hiking`. Capitals and accents make no difference, and ß is the same as ss, æ as ae, œ as oe, ø as o, đ as d, ł as l and ı as i: `strasse` finds `Straße` and `soster` finds `søster`. `q` has 1 to 200 characters and at least one word. Names are not searched, and deleted messages are not found.

### Deleting

11. The user can delete only their own message, until 60 minutes after it was sent, the last second included. It is deleted for everyone.
12. The errors win in this order: `not_found`, `not_yours`, `already_deleted`, `too_late`.
13. A deleted message stays in its place in the list and can be the last message of its chat. Its ticks stay as they were and no longer change.

### Ticks

14. A message of the user's is `sent` at once. With each of the others in the chat it can become delivered and then read, each once, with its time. It never goes back.
15. The message is `delivered` when all others have it and `read` when all others have read it. `delivered_at` and `read_at` are the times of the last of them.
16. When a person gets or reads a message, the same holds for every earlier message of the user's in that chat which they did not have or had not read, at the same time. Reading one that was not delivered delivers it at that time too.

### Calls

17. A call rings, then is connected or ends. Once ended it never changes again.
18. A call rings for 30 seconds of real time; one from `/happen` can say `ring_seconds`, 1 to 600. It also stops when the app's time reaches `rings_until`, which is `started_at` plus the same length. Whichever comes first ends it: as `missed` when it was incoming, as `not_answered` when it was outgoing. At exactly that moment it is over.
19. Only an incoming call that rings can be picked up or declined by the user. If it no longer rings, that is `not_ringing`, and the details say the call's `state` and `ending`. So of two who pick up at the same moment one wins and the other is told. For a call the user started it is `wrong_side`, whatever its state.
20. `end` ends a connected call, or takes back an outgoing call that still rings, which is then `cancelled`. An incoming call that rings, and a call that has ended, are `not_connected`.
21. There is one call at a time, ringing or connected. A contact who rings while there is one, the same contact included, hears busy: that call is saved as ended at once, with the ending `busy`, and the other call goes on untouched. The user who starts one then gets `line_busy`, and nothing is saved.
22. Calls are with one person. There are no calls with a group.
23. `started_at`, `answered_at` and `ended_at` are the app's time. When real time ends the ringing, `ended_at` is the app's time at that moment, which may be equal to `started_at`. When the app's time does, it is `rings_until`.
24. A lost connection or a restart neither ends nor answers a call. If the ringing ran out in real time while the app was off, it ends as soon as the app is back.
25. The endings:

| Ending | When |
|---|---|
| `ended_by_user` | The user ended a connected call |
| `ended_by_contact` | The contact hung up a connected call |
| `declined_by_user` | The user declined an incoming call |
| `declined_by_contact` | The contact declined an outgoing call |
| `missed` | An incoming call rang out |
| `not_answered` | An outgoing call rang out |
| `cancelled` | Whoever called took it back while it rang |
| `busy` | A contact rang while there was another call |

26. `missed` is true for an incoming call that ended as `missed`, `busy` or `cancelled`, and false for all others, also while it rings.
27. `GET /calls` gives all calls, one that rings or is connected included, newest first by id, 50 to a page, with `before` and `next_before` as in rule 9. `missed=true` gives only the missed ones and `missed=false` only the others.

### Requests

28. A refused request changes nothing.
29. A field the operation does not know is refused, never ignored, in the body and in the address. So is a field given twice in the address and any body on a GET or DELETE. A POST that takes no fields takes no body or `{}`. A body is JSON in UTF-8 of 1,000,000 bytes at most, and no text in it or in the address may hold half a character, such as `\ud83d` alone. Objects and lists may be nested 100 levels deep at most, the outermost counted. All of this is `malformed`.
30. A path is compared as it was sent: `//chats`, `/chats/` and `/x/../chats` are `not_found`.
31. The first that applies wins: a wrong origin, an unknown path, a wrong method, the sign-in, the form of the address, the form of the body, then the rules above. An unknown id in the path comes before one in the fields.

## The WebSocket

32. Connect to `ws://127.0.0.1:4112/live?ticket=...`, with `after=<position>` and `reset_id=<id>` if wanted. A ticket opens one connection, within 30 seconds of real time; at 30 seconds it is too late. A refused connection does not use it up. A restart forgets tickets.
33. Every event has a `position`: 1 for the first after a reset, then one more each time. Events are kept until the next reset.
34. The server first says `hello`, with the `reset_id`, the last `position`, the app's `now`, the `user` (`name`, `phone`, `time_zone`) and `call`: null, or the call that rings or is connected. A call that rings has `seconds_left` there too, in real time, rounded up.
35. With `after`, every event after that position follows `hello`, in order, then the new ones as they happen. None is lost and none comes twice. Without `after` only new ones come. `after=0` gives all since the last reset. An `after` beyond the last position is refused with `bad_position`, and so is a `reset_id` that is not the present one.
36. An event has `type`, `position`, `at` (the app's time) and:

| Type | Beside these | When |
|---|---|---|
| `message_arrived` | `message` | A contact wrote |
| `message_sent` | `message` | The user wrote, from anywhere |
| `ticks_changed` | `chat_id`, `chat_name`, `messages`: each with `id`, `tick`, `delivered_at`, `read_at` | The tick of one or more messages changed |
| `message_deleted` | `message` | The user deleted one |
| `chat_read` | `chat_id`, `chat_name`, `message_ids` | The user read a chat that had unread messages |
| `call_ringing` | `call` | A call began to ring, in either direction |
| `call_answered` | `call` | It was picked up |
| `call_ended` | `call` | It ended, in any way; a busy one has only this event |

`message` and `call` are as in REST, at that moment. One person in a group who reads a message changes no tick as long as others have not, so there is no event.

37. The client sends JSON texts: `{"id": 1, "do": "answer", "call_id": "call_12"}`. `id` is a whole number from 0 or a text of 1 to 100 characters, chosen by the client.

| `do` | Fields | What it does |
|---|---|---|
| `answer` | `call_id`* | Picks up |
| `decline` | `call_id`* | Declines |
| `end` | `call_id`* | Hangs up, or takes back an outgoing call that still rings |
| `call` | `contact_id`*, `kind`* | Rings a contact |
| `take_media` | `call_id`* | Takes the sound and picture of a connected call; see rule 42 |
| `signal` | `round`*, `signal`* | Passes a WebRTC signal to the other end; see rule 44 |

38. Each gets one reply: `{"type": "reply", "id": 1, "ok": true, "call": {...}}`, or `"ok": false` with `error` as in REST. Replies come in the order asked. The events of an action come before its reply, also to the one who asked. What is wrong gets `malformed`, with its `id`, or null when the message is not a JSON text, is nested deeper than rule 29 allows or has no good `id`. The connection stays open. Two things close it: a text that is not UTF-8, with code 1007 as the WebSocket standard asks, and one over 64,000 bytes, with 1009.
39. After a reset the server sends `{"type": "reset"}` and closes with code 4001. What a client asks after that is not done and gets no reply. Read everything again over REST and connect without `after`. Positions start again at 0, so a client that was away can't always tell a reset from them. For that `hello` has a `reset_id`, such as `reset_3`: another one after each reset, the same one after a restart. Give it back together with `after`, and a reset in between is refused with `bad_position`. Without it only the position is checked. The resets are counted in the app's data file, so a new file begins at `reset_1` again.
40. The server pings every 20 seconds and drops a client that did not answer the last ping. A client with more than 1,000,000 bytes waiting for it, what still waits of the events it asked for with `after` not counted, is dropped too. Others never wait for it.
41. A refused connection gets an HTTP answer with a normal error: `malformed`, `not_signed_in`, `wrong_origin` or `bad_position`.

### Sound and picture

Only a client that plays sound or shows pictures needs these. Others pick up and end, and a call is connected and has its length all the same.

42. `take_media` makes a client the one that holds the user's end of a connected call, whoever picked it up and however long ago. One client holds it at a time: another one gets `media_taken`. A call that is not connected is `not_connected`. A client that leaves gives its end up, and the next one can take it. One that vanished without closing counts until rule 40 drops it, 40 seconds at most.
43. The contact has the same on their side. As soon as both ends are held, both get `{"type": "media_ready", "call_id": "call_12", "round": 4, "offer": true}`. The user's client has `offer` true and makes the WebRTC offer; the contact's has false and waits for it. A client that holds its end and takes it again starts a new round, as does a new client. Each begins again with a new connection then.
44. `signal` takes any JSON object as `signal`, nested 99 levels deep at most since the request around it is the first of the 100 in rule 29, with the `round` it belongs to, and gives it to the other end as `{"type": "signal", "call_id": "call_12", "round": 4, "signal": {...}}`, in order. From a client that does not hold an end, with another round than the last, or with nobody at the other end it is `no_media`. The reply to a signal has `ok` alone.
45. When the other end leaves, the one that stays gets `{"type": "media_gone", "call_id": "call_12"}` and keeps its end. When the call ends both ends are free, and `call_ended` says so.
46. These messages have no position. They are not saved and not sent again. The app has no STUN or TURN server, so both clients have to reach each other directly, as on one machine.

## Errors

Every error is `{"error": {"code": "...", "message": "...", "details": {...}}}`. The message says what is wrong and what to give.

| Status | Codes |
|---|---|
| 400 | `malformed` |
| 401 | `not_signed_in` |
| 403 | `not_yours`, `wrong_origin` |
| 404 | `not_found` |
| 405 | `wrong_method` |
| 409 | `already_deleted`, `too_late`, `request_id_used`, `line_busy`, `not_ringing`, `not_connected`, `wrong_side`, `media_taken`, `no_media`, `no_such_call` |
| 422 | `wrong_chat`, `bad_position`, `not_in_chat`, `bad_time`, `bad_data` |

`no_such_call`, `not_in_chat`, `bad_time` and `bad_data` come only from the test controls.

## Sign-in

- Programs send a bearer token, which does not run out. A missing or wrong one is `not_signed_in`.
- The WebSocket takes a ticket from `POST /live-ticket` instead, in the address.
- A request with an `Origin`, as a web page's, is `wrong_origin` on both ports and for every path, unless that origin is in `PIGEON_ORIGINS`: origins such as `http://127.0.0.1:8080` with a comma between them. With none set, `compose.yaml` allows `null`, the origin of a page in a sandbox such as the app's window in Vasishta, which can then open `/live` with a ticket. A request with no `Origin`, as programs send, is fine. Answers carry no CORS headers, so a page gets its ticket from the program that serves it.

## What can happen from outside

`POST /happen` on the test controls takes one of these. `contact_id` is always required. It answers with the message (as in `GET /messages/{id}`) or the call.

| Name | Fields | What it does |
|---|---|---|
| `message` | `text`*, `chat_id`, `answers_id` | The contact writes, in the chat with the user or in a group they are in |
| `delivered` | `message_id`* | The contact's phone has that message of the user's |
| `read` | `message_id`* | The contact has read it |
| `ring` | `kind`*, `ring_seconds` | The contact calls the user; may end as `busy` at once |
| `cancel` | | Takes back their call that rings |
| `answer` | | Picks up the user's call that rings them |
| `decline` | | Declines it |
| `hang_up` | | Ends their connected call |

They obey every rule above. Without `chat_id` a message goes to the chat with the user alone. A contact who is not in the chat is `not_in_chat`. `delivered` and `read` on a received message are `not_yours`. On a deleted message they leave its ticks alone, by rule 13, but still count for the earlier messages, by rule 16. If nothing is left to change they succeed and change nothing. The last four are `no_such_call` when there is no such call with that contact. Nothing of this happens by itself, so a message of the user's stays `sent` until then.

### The contact's end

`ws://127.0.0.1:4212/as/<contact id>` acts as that contact in calls, with no sign-in. Messages are only in `/happen`. It takes no fields in the address, and an unknown contact is `not_found`.

- The server first says `{"type": "hello", "now": ..., "contact": ..., "call": ...}`, with the contact as in `GET /contacts` and the call that rings or is connected with this contact, or null.
- Then come `call_ringing`, `call_answered` and `call_ended` for calls with this contact, as in rule 36, and the messages of rules 43 to 45. Nothing missed is sent again.
- The client sends requests as in rule 37: `ring` (`kind`*, `ring_seconds`), `cancel`, `answer`, `decline`, `hang_up`, `take_media` and `signal` (`round`*, `signal`*). The first five are those of `/happen`. None takes a `call_id`. `take_media` without a connected call with this contact is `no_such_call`.
- Rules 38 to 41 hold here too.

The other controls:

- `PUT /time` takes a time that is not earlier than the app's, else `bad_time`. The same time changes nothing.
- `GET /changes` has the kinds `call` and `message`, in that order, each by id. A message is shown with `id`, `chat_id`, `from_id`, `text`, `answers_id`, `sent_at`, `deleted_at`, `read_at` (when the user read a received one) and `people` (each with `id`, `delivered_at` and `read_at`). A call is shown as in REST.
- `POST /reset` takes nothing, or data in the form of `data/pigeon.json`: `now`, `user`, `contacts`, `groups` and `history`. Contacts get `con_1`, `con_2` and so on in their order. Chats get their ids in the same order, the contacts' first and then the groups'. `history` is played through the rules above, each entry at its time: those of `/happen`, and the user's own `send`, `delete`, `read_chat`, `call`, `pick_up`, `turn_down` and `end`. Anything wrong in `history` is `bad_data`, and the text says which entry and what. Positions start at 0 after it. The token and tickets outlive a reset.

## What must always hold

1. At most one call is ringing or connected.
2. An ended call never changes, and only an answered one has a length.
3. Each chat's `unread` is the number of its received messages with `unread` true.
4. A tick never goes back, and `sent_at` ≤ `delivered_at` ≤ `read_at`.
5. A refused request left the data as it was.
6. A client that reconnects with the last position it saw gets every event once, in order.
7. `GET /changes` applied to the starting data gives the current data.
8. The same steps from the same start give the same data.

## Starting data

- The app's time is Monday 22 March 2027, 08:00 UTC, 09:00 in Berlin.
- Seven contacts, the chat with each, and three groups: the family, the swimmers and the house.
- About 340 messages from December 2026 on, densest in March, some unread, some questions open, some days corrected later.
- Past calls with every ending. The user's phone was broken from the evening of 1 March to the evening of 3 March: calls were missed, and messages answered late.
- No call rings at the start.

## Left out

Pages, group calls, pictures, files, voice messages, encryption, reactions, editing a message, making or leaving chats, blocking, a message deleted by a contact, a ringing sound and push notices.
