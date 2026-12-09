# Tasks: rules

**Status: written on 8 December 2026, from PLAN.md.**

A team's work tracker: projects, tasks with an owner and a due date, comments, and which task waits for which. GraphQL over HTTP at `POST /graphql`, described by its own introspection. The same data can be read, never changed, with SQL in its Postgres database.

The `Date` header of every answer is the app's own time, never the real one. While the database can't be reached there is none.

A page in a browser may call from any origin: `OPTIONS` is answered with 204 and the CORS headers, which every answer carries. It still needs the sign-in.

## Operations

| # | Field | What it does |
|---|---|---|
| 1 | `me` | The person this sign-in acts for |
| 2 | `people` | The team, found by name or email |
| 3 | `projects` | Projects, found by name or description |
| 4 | `tasks` | Tasks, found by words, project, owner, state, due date, blocked or overdue |
| 5 | `task` | One task, with its comments, its blockers and the tasks it blocks |
| 6 | `createProject` | Creates a project |
| 7 | `createTask` | Creates a task, with its blockers if wanted |
| 8 | `updateTask` | Changes only the fields given |
| 9 | `moveTask` | Moves a task to another state |
| 10 | `addBlocker` | Makes a task wait for another one |
| 11 | `removeBlocker` | Ends that |
| 12 | `addComment` | Writes a comment on a task |

1 to 5 are queries, 6 to 12 are mutations. Every mutation takes one argument, `input`. Numbers 7 to 11 answer with `task` and `moved`, the list of tasks whose due date the app moved.

## A task

| Field | In the database | Meaning |
|---|---|---|
| `id` | `id` | `task_12`, counted |
| `project` | `project_id` | The project it belongs to; required |
| `title`, `description` | the same | Text; the title is required |
| `owner` | `owner_email` | None, or one person |
| `state` | `state` | `TODO`, `IN_PROGRESS`, `IN_REVIEW`, `DONE` or `CANCELLED` |
| `dueDate` | `due_date` | None, or a day: `2027-04-07` |
| `workDays` | `work_days` | How many working days the task takes, 1 to 60; 1 if not given |
| `blockedBy`, `blocks` | table `blockers` | The tasks it waits for, and those that wait for it |
| `blocked`, `overdue` | worked out | See rules 8 and 20 |
| `createdBy`, `createdAt` | `created_by`, `created_at` | Who made it, and when |
| `changedBy`, `changedAt` | `changed_by`, `changed_at` | Who changed it last, and when |

A project has an `id` (`project_3`), a `name`, a `description`, a `lead` (none, or one person), `createdBy` and `createdAt`. A comment has an `id` (`comment_7`), its `task`, an `author`, a `text` and `createdAt`. A person has a `name`, an `email`, a `role` and a `timeZone`.

A task is **open** in `TODO`, `IN_PROGRESS` and `IN_REVIEW`. It is **closed** in `DONE` and `CANCELLED`.

## Rules

### States

1. A new task is `TODO`.
2. The steps are `TODO`, `IN_PROGRESS`, `IN_REVIEW`, `DONE`, in this order. A task moves one step at a time, forward or back. So a `DONE` task is opened again by moving it to `IN_REVIEW`.
3. Any open task can be moved to `CANCELLED`. A `DONE` task can't. A `CANCELLED` task can only be moved to `TODO`.
4. Every other move, also one to the state the task is in, is refused with `WRONG_STEP`. The error lists the `allowed` states, in the order of the table above, whether or not the task is blocked.
5. A closed task takes only comments and a move. `updateTask`, `addBlocker` and `removeBlocker` on it are refused with `TASK_CLOSED`.
6. No task is ever deleted.

### Blocked by

7. A link says that one task waits for another, its blocker. Both can be in different projects.
8. A task is blocked while it is open and at least one of its blockers is open. A `DONE` blocker and a `CANCELLED` blocker no longer block. The link stays.
9. A blocked task can't be moved to `DONE`: `BLOCKED`, and the error lists the open blockers as `openBlockers`, lowest task number first. Every other move is free.
10. A closed task can't be opened again while a task that it blocks is `DONE`: `FOLLOWER_DONE`, and the error lists those as `doneTasks`, lowest task number first.
11. Blockers never form a circle, whatever states the tasks are in. A link that would close one is refused with `CIRCLE`. The error lists the shortest `circle`, from the task through the new blocker back to the task; of two equally short ones, the one through lower task numbers, compared from the start. A task that waits for itself is a circle, `["task_1", "task_1"]`.
12. The task that waits must be open to get or lose a blocker. The blocker can be in any state.
13. A link that is there already is refused with `ALREADY_LINKED`; one that is not there can't be removed: `NOT_LINKED`. In `createTask`, the same blocker named twice counts once.

### Days

14. Working days are Monday to Friday, except for the bank holidays of Berlin in the table `holidays`. They are the same for everyone, wherever a person lives.
15. A due date is a working day from 2026-01-01 to 2028-12-31, both included. It may be in the past. Any other day is refused with `BAD_DATE`. For a day in that range that is not a working day, the error gives the nearest working days as `before` and `after`, null where there is none in the range.
16. "N working days after a day" is the Nth working day that follows it. One working day after Thursday 2027-03-25 is Tuesday 2027-03-30.
17. Nothing happens by itself when time passes, and finishing a task late or early moves no date.

### Delays

18. The **earliest due date** of a task is its own `workDays` working days after the due date of its blocker. With several blockers, the latest of these days counts. Only open blockers with a due date count. With none, there is no earliest due date.
19. An open task with a due date is never due before its earliest due date. After every change, the app keeps it so:
    - A due date given in the request is never moved. If it is too early, the request is refused with `TOO_EARLY`, and the error gives the `earliest` day allowed. If that day would be after 2028-12-31, no date fits, and the error is `BAD_DATE` with nothing beside the code.
    - Any other due date that is now too early moves to the task's earliest due date, not further. This goes on from task to task, also into other projects.
    - So a gap between two tasks is used up first, and a delay that fits into the gap moves nothing.
    - A due date only ever moves later. Bringing a task forward, finishing or cancelling it, taking its date away or removing a link moves nothing.
    - A closed task and a task without a due date do not move, and no delay passes through them.
20. A task is overdue when it is open and its due date is before today. Today is the app's own date in Berlin. A task due today is not overdue.
21. What can move dates: a later `dueDate`, a first `dueDate`, more `workDays`, a new blocker, and opening a closed task again. With the last three, the task itself moves too if it is now too early and the request gave it no date.
22. `moved` lists each task the app moved, lowest task number first, with the due dates `from` and `to`. A task whose new date was given in the request is not in it.
23. If a date would move past 2028-12-31, the whole request is refused with `BAD_DATE`.

### Changes

24. `updateTask` changes only the fields given: `projectId`, `title`, `description`, `ownerEmail`, `dueDate`, `workDays`. With none of them it is refused with `MALFORMED`.
25. In `updateTask`, null takes away the owner or the due date. Null for another of these fields is refused with `MALFORMED`. In `createTask` and `createProject`, null for a field that is not required means the same as leaving it out.
26. The sign-in belongs to an app, not to a person, and acts for the user, `me`. All it makes or changes shows the user as `createdBy`, `changedBy` or `author`. A task that the app moved shows the person whose change moved it.
27. `changedBy` and `changedAt` change when a field of the table `tasks` or a blocker of the task changes. A comment, a change that leaves everything as it was, and a new link on the blocker's side do not count. A new task has the same person and time for created and changed.
28. An owner or lead is a person from `people`, named by the email exactly as listed there. Anyone else is refused with `UNKNOWN_PERSON`.
29. Two projects never have the same name, ignoring case and accents: `NAME_TAKEN`. Tasks may share a title. Projects can't be changed. Comments can't be changed or deleted.

### Text

30. White space at both ends of a text is taken off, and accents are stored in their composed form (NFC). Then the length is counted in Unicode code points.

| Text | Length | Line breaks |
|---|---|---|
| Task title | 1 to 200 | no |
| Project name | 1 to 100 | no |
| Description, of a task or a project | 0 to 10,000 | yes |
| Comment | 1 to 5,000 | yes |
| `requestId` | 1 to 100 | no |
| `search` | 0 to 200 | no |

31. Control characters (below U+0020, and U+007F) are refused, except for tab, line feed and carriage return where line breaks are allowed. So are halves of surrogate pairs. Another length or character is `MALFORMED`.

### Lists

32. Every list is a connection with `nodes`, `edges`, `pageInfo` and `totalCount`, except for `moved`. `first` is 1 to 100, and 25 if not given or null. `after` takes the `endCursor` or a `cursor` from a list of the same kind of thing in the same order. A cursor counts only exactly as the app gave it. Anything else is `MALFORMED`.
33. A cursor marks a place in the order, not a page. If that task has moved meanwhile, the list goes on from the old place.
34. The orders:

| List | Order |
|---|---|
| `tasks` with `DUE_DATE`, the normal order; `blockedBy`; `blocks` | Earliest due date first, tasks without one last, then the lowest task number |
| `tasks` with `LAST_CHANGED` | Latest `changedAt` first, then the highest task number |
| `comments` | Oldest first, then the lowest comment number |
| `people`, `projects` | By name, ignoring case and accents, then by email or project number |

35. `search` is split at spaces. Every word must be found, in any order, also inside a longer word, ignoring case and accents: `atlantico` finds `Atlântico`. It looks in the title and description of tasks, the name and description of projects, and the name and email of people. It does not look in comments. With no words it finds everything.

    "Ignoring case and accents" means the same everywhere in these rules: both texts are folded, then compared. Folding takes these steps: letters are split from their accents (NFD); each character in the list of Postgres's `unaccent` is replaced, which drops accents and turns `ß` into `ss`, `ø` into `o`, `ł` into `l` and `æ` into `ae`; capitals become small; what is left is composed again (NFC). It works for every alphabet that writes accents apart in NFD: `й` folds to `и`, `ё` to `е`, `ά` to `α`.
36. Filters of `tasks` are combined: a task must fit them all. A filter that is null or not given does not count. `states` fits any state listed, and an empty list fits nothing. With no `states`, closed tasks are listed too. `dueFrom` and `dueTo` are included, take any day, and leave out tasks without a due date. `hasOwner`, `blocked` and `overdue` take true or false. An unknown `projectId` or `ownerEmail` finds nothing and is no error.

### Requests

37. Every mutation may carry a `requestId`. The same id with the same mutation and the same input does nothing and answers with the same task, project or comment as it is now, and the same `moved`. The same id with another mutation or input is refused with `REQUEST_ID_USED`. A field left out and a field that is null are different inputs, unless the schema gives a default; the order of fields does not matter. A refused request does not use up its id. There is one set of ids for the whole app: for all mutations, all tokens, and what other people do from outside. The same request by another person is another request.
38. Each mutation is saved whole or not at all, together with its answer. If the client closes its connection before the answer is worked out, the mutation is undone; sent again with the same `requestId`, it is made once in any case. An error anywhere in the answer asked for, such as `comments(first: 0)` on the changed task, refuses the mutation: nothing is changed, its field is null, its `requestId` is not used up, and `errors` has one error for it. Several mutations in one request run in the order written, and each stands alone: one that is refused undoes none before it and stops none after it, and each sees what those before it changed.
39. Changes at the same time run one after the other. Each changes only its own fields, so two people who change different fields of a task both succeed. For the same field, the last one stands.
40. One query sees the data of one moment, however many fields it asks for.
41. An argument or field that the schema does not know is refused, never ignored.

## Errors

Errors stand in `errors`, as in all GraphQL. Each has a `message`, which says what is wrong and what to give, and a code under `extensions.code`. What the rules above call "the error lists" or "gives" stands beside the code in `extensions`.

| Status | When | `data` |
|---|---|---|
| 200 | The operation ran, also if a field of it was refused | See below |
| 400 | The request, its document or its variables are malformed, the body is not UTF-8, or it is a `subscription`; nothing ran | Missing |
| 401 | `NOT_SIGNED_IN` | Missing |
| 404 | No such path: `NOT_FOUND` | Missing |
| 405 | Another method than `POST`: `MALFORMED` | Missing |
| 413 | The body is over 1,000,000 bytes: `MALFORMED` | Missing |

A refused field is null. Where the schema allows no null, the nearest field above it that may be null is null instead, and if there is none, `data` itself is. So a refused mutation is null and the others keep their answers, a refused `task` is null alone, and a refused `tasks`, `people` or `projects` makes the whole `data` null. `path` names the field that was refused.

A document may have 10,000 tokens, as GraphQL counts them, and 50 brackets of any kind inside each other. One more of either is `MALFORMED`, with status 400. So is a selection that repeats one field about a thousand times or more, which the GraphQL library gives up on.

The sign-in is checked before the body is looked at. If several things are wrong with one mutation, the first of this list is the answer:

1. `MALFORMED`: the document and the types, checked for the whole request before anything runs, then the `requestId`
2. `REQUEST_ID_USED`
3. `MALFORMED`: text, `workDays`, null or no field
4. `NOT_FOUND`: no task with that id; `taskId` first, then `blockerId`
5. `TASK_CLOSED`
6. `NOT_FOUND`: no project with that id, then no task for one of the `blockedByIds`, in their order
7. `UNKNOWN_PERSON`, then `NAME_TAKEN`
8. `BAD_DATE`, for a day given
9. `WRONG_STEP`, `BLOCKED`, `FOLLOWER_DONE`
10. `CIRCLE`, then `ALREADY_LINKED` or `NOT_LINKED`
11. `TOO_EARLY`
12. `BAD_DATE`, for a day worked out

`INTERNAL` means a fault of the app itself.

## Sign-in

- App-to-app OAuth: `POST /oauth/token` with the form fields `grant_type=client_credentials`, `client_id` and `client_secret`. The id and secret may come as HTTP Basic instead, each in the encoding of a form. A `scope` is ignored.
- The answer is `access_token`, `token_type` `Bearer` and `expires_in` 3600. There is no refresh token: ask for a new token in the same way. Older tokens keep working until they run out.
- A token lasts one hour of real time. At exactly one hour it no longer works.
- Errors are `{"error": "..."}`: `invalid_request` (400) for a field missing, given twice, or a client named both ways; `invalid_client` (401) for a wrong id or secret; `unsupported_grant_type` (400). They are checked in this order.
- `POST /graphql` needs `Authorization: Bearer <token>`, also for introspection. A missing, wrong or expired token gets 401, and so does anything after the token.

## The database

- Postgres at `127.0.0.1:4308`, database `tasks`, with the role `tasks_reader` and its own password, apart from the app's sign-in.
- The role can select from `people`, `holidays`, `projects`, `tasks`, `blockers`, `comments` and `app_time`. Every table and column has a comment.
- `app_time` has one row with the app's own time, `now`, and its date in Berlin, `today`. Postgres's own `now()` is not the app's time.
- `fold(text)` gives a text without capitals and accents, as `search` compares it.
- The role can write nothing, make no table, not even a temporary one, run no `DO` block, and see no sign-ins, request ids or starting data.
- A statement is cut off after 10 seconds. This is Postgres's `statement_timeout`, which counts each of several statements sent together by itself. The app also cuts off whatever was sent in one go when all of it together has run for more than 10 seconds, within 2 seconds more. This holds for every session, also one that raised its own limit. So two statements of 4 seconds sent together finish, and two of 7 do not. Statements sent one after the other are counted apart.
- The role has 10 connections at most.
- The role can change its own password and settings. Start and reset put back the password, and every setting of the role, also those made for one database. Sessions that are open keep theirs, but one in the middle of a transaction that changed the role is ended.

## What can happen from outside

`POST /happen` on the test controls takes `name` and the fields below. `person` is the email of someone other than the user.

| Name | Fields | What it does |
|---|---|---|
| `create_task` | `person` and the input of `createTask` | Another person creates a task |
| `update_task` | `person` and the input of `updateTask` | Another person changes a task, such as a delay |
| `move_task` | `person` and the input of `moveTask` | Another person moves a task |
| `add_blocker`, `remove_blocker` | `person` and the input of `addBlocker` or `removeBlocker` | Another person changes what waits for what |
| `add_comment` | `person` and the input of `addComment` | Another person comments |
| `expire_tokens` | none | Every token runs out now |

All but the last obey every rule above and answer with the `id` of the task or comment, and `moved` with `id`, `from` and `to`. `expire_tokens` answers `{"done": "expire_tokens"}`. The test controls answer a refusal with status 400 and `{"error": {"code", "message", "details"}}`. `person` is checked before the rest: the user is `MALFORMED`, a stranger is `UNKNOWN_PERSON`.

## The other test controls

- `POST /reset` with no body always loads the app's own starting data, also after a reset with other data. It clears the request ids. Tokens outlive it.
- `PUT /time` takes a UTC time with whole seconds. The time the app has already is allowed; an earlier one is `MALFORMED`.
- `GET /changes` lists projects, then tasks, then comments, each by number. A record has the names of the database columns, and a task also has `blocked_by`, its blockers' ids by number.

## What must always hold

The random tests check these after every action:

1. No `DONE` task has an open blocker.
2. Blockers form no circle.
3. Every due date is a working day, and no open task is due before its earliest due date.
4. A refused request left the data as it was.
5. No due date moved earlier, and none moved by the app is later than its earliest due date.
6. `GET /changes` applied to the starting data gives the current data.
7. The API and the database say the same.

## Starting data

- The app's date is Monday 22 March 2027, 09:00 in Berlin. Good Friday and Easter Monday are four days ahead.
- The eight people of Halden. The user is Maya Lindqvist.
- Five projects: Compass 2.0 launch, Atlântico workshop, Team offsite, Website and Support rota.
- About 110 tasks in every state: chains of blockers within and across projects, some with gaps and some with none, overdue ones, some without an owner or a due date, and some with nearly the same title.
- About 120 comments. Some tell of facts that no field holds.
- `data/tasks.json` has the form that `POST /reset` takes: `now`, `user`, `people`, `holidays`, `projects`, `tasks` and `comments`, with the names of the database columns. The exact shape is in `src/data.graphql`. Ids are given there and may have gaps; new ids go on from the highest. Data that breaks a rule is refused whole, and so are a time after `now`, a change before its creation, a comment before its task and an id given twice: `MALFORMED`.

## Left out

Sprints, boards, approvals, subtasks, labels, priorities, attachments, watchers, notifications, several owners, start dates, changing or closing a project, and webhooks, which are decided later.
