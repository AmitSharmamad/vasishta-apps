# Plan

Thirteen apps of our own that run locally, to test the Vasishta agent on daily tasks with no outside accounts. All people, companies and money are made up, and nothing connects to a real service.

## The apps

| App | What it does | Three hard rules | Left out |
|---|---|---|---|
| Calendar | Events, repeating events, invites and replies, rooms, finding free time | One repeat can change without the rest; a room is never booked twice; times stay right across time zones | Several calendars, video links |
| Chat | Channels, direct messages, threads, reactions, search, scheduled messages | A reply stays in its thread; a scheduled message goes out on time unless cancelled; new messages arrive mid-job | Calls, files, bots |
| Clock | Alarms, timers, repeating reminders, snooze | Goes off once at the right time; snooze moves only that one; sends an event when it goes off | World clock, stopwatch |
| Mail | Threads, send, reply, drafts, labels, attachments, search | Reply and reply-all reach the right people; a sent mail can be undone for a short time; a bad address bounces | Filters, signatures |
| Travel | Search flights and hotels, hold, book, change, cancel | A hold expires; a seat is never sold twice; the fare decides the fee | Trains, visas, seat maps, points |
| Bank | Two accounts, one card, payees, transfers, standing orders, statement | A payment is pending, then settles or fails; there is a daily limit; the same request sent twice pays once | Loans, several currencies, disputes |
| Insurance | See policies, file a claim, add documents, follow it, appeal | Limits and excess decide the payout; late claims are refused; a missing document pauses the claim | Quotes, buying a policy |
| Tasks | Projects, tasks, owners, due dates, comments, "blocked by" | A blocked task can't be finished; steps go in a fixed order; a delay moves the tasks after it | Sprints, boards, approvals |
| Notes | Pages, subpages, links, search, history, restore | An edit to an old version is refused; moving a page keeps its links; deleting a page takes its subpages | Tables, live editing together |
| Sheets | Read and write cells, formulas, sort, filter, CSV import | Changes recalculate across sheets; a formula that refers to itself gives an error; inserted rows shift formulas | Charts, pivots, formatting |
| Hearth | The smart home: rooms, devices, readings, switching, heating while away, alerts | A device that is offline changes nothing until it is back; readings come late or twice and count once; an alert goes off once each time | Cameras, scenes, several homes |
| Pigeon | Private messages, groups, voice and video calls | A call can be picked up only while it rings; one call at a time; nothing is lost when the connection drops | Group calls, pictures, voice messages, encryption |
| Lantern | A library of films and talks: search, what is said when, links that play | Only what is out can be played; a search finds the moment a word is said; the place where Maya stopped is kept | Uploads, comments, likes, several qualities |

Limits for every app:

- About ten operations. The difficulty comes from the rules, not from the number of features.
- One user. No roles, no sharing, no locked areas.
- Everything can be done through the API. The window in `ui/` is for the person at the desk, and for the agent when computer use is tested.
- Pigeon passes on what two callers' devices need to connect, and Lantern serves the film files; the agent never hears or sees them. Pigeon's window can't send Maya's voice or picture, because Vasishta gives a window no microphone or camera.
- Money is in euros.
- Sheets has basic arithmetic and SUM, AVERAGE, COUNT, MIN, MAX, IF and SUMIF.
- Insurance claims are decided by fixed rules, never by a model.

## How each app is built

| App | Language | Protocol | Sign-in | Webhook proof | Database | Ports: API, test controls |
|---|---|---|---|---|---|---|
| Calendar | Python | REST | OAuth, token lasts an hour | Shared token | SQLite | 4101, 4201 |
| Chat | TypeScript | REST, form data, errors as 200 | Bearer token | Signature with the time, challenge first | SQLite | 4102, 4202 |
| Clock | Go | REST | None | Shared token | SQLite | 4103, 4203 |
| Mail | TypeScript | REST, many pages | OAuth that can be revoked | Signature, test event first | SQLite | 4104, 4204 |
| Travel | Go | REST, slow searches | Signed requests, Amazon style | Signature with the time | SQLite | 4105, 4205 |
| Bank | Rust | gRPC, streamed statements | OAuth, token lasts 5 minutes | None | SQLite | 4106, 4206 |
| Insurance | Python | REST | Username and password | Public key signature | SQLite | 4107, 4207 |
| Tasks | TypeScript | GraphQL | App-to-app OAuth | Decided later | Postgres, queryable | 4108, 4208 |
| Notes | Python | REST | Key in the web address | None | MongoDB, queryable | 4109, 4209 |
| Sheets | Rust | gRPC, streamed rows | Key in a header | None | SQLite | 4110, 4210 |
| Hearth | Go | Kafka for readings, REST for the rest | Name and password on Kafka (SCRAM), key in a header on REST | Signature with the time | Postgres | 4111, 4211, Kafka 4311 |
| Pigeon | TypeScript | WebSocket for calls and live events, REST for the rest; passes on WebRTC signals | Bearer token; a ticket for the WebSocket | None | SQLite | 4112, 4212 |
| Lantern | Python | REST; films in byte ranges | OAuth, token lasts an hour | None | SQLite | 4113, 4213 |

- The agent can query only the Tasks and Notes databases, read-only, with a connection string separate from the app's sign-in. Changes always go through the API.
- Token expiry and webhook signatures use the real time, never the app's own date.
- An app's rules are written apart from its protocol, so a second protocol can be added later.
- No custom request headers: Vasishta drops them when it installs an API file. Such values go in the body.

## Every app stands alone

Each app owns its code, database, ports, libraries, version, tests, starting data and tasks. No app imports, calls or knows of another, and there is no shared code folder.

```
apps/
├── calendar/
│   ├── RULES.md        operations and numbered rules
│   ├── compose.yaml    starts everything this app needs
│   ├── Dockerfile
│   ├── src/
│   ├── tests/
│   ├── data/           starting data
│   ├── ui/             its window in Vasishta, one page
│   ├── service/        what Vasishta installs: the operations and the sign-in
│   ├── manifest.json   name, icon and window of the package
│   └── tasks/          golden tasks
├── bank/               the same for every app
└── jobs/               tasks across apps; the only place that knows several
```

- `docker compose up` in an app's folder starts it, on its own private network.
- Both ports are open only to this machine.
- Every image and library is fixed to one version.

`jobs/` plays the outside world. When Travel takes €120 for a flight, the job adds that card payment to Bank and the confirmation to Mail, through each app's test controls.

### The test controls

The apps share this agreement, not code. Each offers it on its second port. It is never in the API file, and the agent is never given it.

| Call | What it does |
|---|---|
| `POST /reset` | Puts back the starting data, or loads the data it is given |
| `PUT /time` | Moves the app's own date and time forward; what falls due in between happens, in order |
| `GET /changes` | Every record added, changed or deleted since the last reset, before and after |
| `POST /happen` | Makes something happen from outside, such as a flight delay |

## In Vasishta

Each app has a window with a look of its own and installs as a package. Nothing in Vasishta's code is changed for it.

| Command | What it does |
|---|---|
| `bun jobs/pack.ts <folder of Vasishta>` | Packs every app into `dist/`, with the catalogue the Store reads |
| `EMAIL=… PASSWORD=… bun jobs/install.ts <address of Vasishta's server>` | Installs the packages and signs in with the test keys. App names after the address install only those |

The token for Tasks lasts an hour. Running the second command again with `tasks` stores a new one.

### Computer use

The agent can work each window with Vasishta's `mouse` and `keyboard` alone. It reads a window as words and a list of controls, so every window keeps to this:

- Every control has a name that says what it belongs to, such as "Reply: Arjun's …", and tells its value.
- A window tells only what is in view, in fewer than 4,000 characters. What was just said, or is being asked, comes first. Notes can go over this when many cards show: the chosen card and those linked with it come first, the rest by searching or moving the desk.
- Lists to choose from are drawn by the page. Nothing needs dragging, and Enter and Escape work in every form.
- What was done is said in words.

The result is checked as with the API: `GET /changes` shows what changed. A file can't be carried from one window to another. Insurance takes the text of a document and Sheets the lines of a CSV instead.

## Finding bugs before the agent does

We can't promise zero bugs. These checks come before an app is used:

1. `RULES.md` is approved before any code, then frozen.
2. Every numbered rule has a test, written from `RULES.md` by someone other than the app's builder.
3. Thousands of random actions check what must always hold.
4. The same actions from the same start always give the same result.
5. A missing, wrong, expired and revoked credential are each refused, where they apply.
6. Webhooks are tested when sent twice, late, out of order and with a false proof.
7. The app's folder is copied alone to an empty place, where it starts and passes its tests.

An app that passes is frozen at a version. A later fix makes a new version, and its golden tasks are checked again.

## Golden data

Tasks are made from [Maya's life](jobs/life/README.md): every record in the thirteen apps, and 32 situations that run through them, each checked against the apps. The tasks themselves are not written yet.

- Starting data is loaded through the app's own rules, so impossible data is refused.
- A task holds the request, what happens while the agent works, the expected final data, what must not change, and the expected answer when it is a question.
- Expected results are worked out from the rules, never copied from the app's output.
- A task is proven without a model before the agent sees it. The correct solution passes. Doing nothing, a likely mistake and an extra change fail. Where the right move is to change nothing, doing nothing passes.
- Requests use exact dates.
- The agent never has access to the answers.
- Ten tasks per app and twenty across apps: 150 in all.

## How the agent is graded

- A task passes when every requested change is there and nothing else changed. A question is graded on its answer.
- Each task runs three times and is reported as, for example, 2 of 3.
- Vasishta's own tool scores are kept apart and never added in.

## Order

1. Calendar, alone: proves the method, REST, webhooks and Docker.
2. Bank, alone: proves it again in another language, over gRPC.
3. Chat, Clock and Mail, in parallel.
4. Travel, Insurance, Notes and Sheets, in parallel.
5. Tasks, once Vasishta can call GraphQL.
6. Hearth, Pigeon and Lantern, in parallel.

The code is written in parallel; images are built one at a time, to save disk space. The cost of each parallel round is estimated and approved first.

## What Vasishta needs

As of 9 December 2026. None of these stops the apps from being installed and used through their APIs.

| Needed | For |
|---|---|
| Webhook settings for new services; today only ten built-in names have them | Every app that sends webhooks |
| The Postgres and MongoDB tools given to the agent; they are built, but it can't call them yet | Tasks and Notes |
| Reading Kafka: sign in with SCRAM, list topics, read from a time or a place up to a limit, carry on from there | Hearth |
| WebSocket: connect with a ticket, stay connected, send and receive JSON, reconnect, wake the agent within seconds | Pigeon |
| AsyncAPI files, which describe both | Hearth and Pigeon |
| App-to-app OAuth that fetches its token; until then `jobs/install.ts` stores one | Tasks |
| The types of a gRPC service when it comes in a package; until then `jobs/install.ts` adds them with `update` | Bank and Sheets |
| The sign-in's answer through the desktop's address: `/oauth/callback` loses its query there. It works when the public address is the server's own | Calendar, Mail, Bank and Lantern |
| A public address that containers can reach, in the test setup | Every app that sends webhooks |

Travel has to be installed as a package, because an API file can't describe signed requests.
