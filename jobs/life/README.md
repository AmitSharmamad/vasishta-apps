# Maya's life

What evaluation tasks are made from: one user's whole life on one morning, Monday 22 March 2027, 09:00 in Berlin, as the thirteen apps show it.

Maya Lindqvist, product lead at Halden, lives alone with her cat in Berlin. In one week she has a beta to start, an invoice to pay, a receipt to find, a workshop to prepare in Lisbon, a brother who wants an answer about August, and a tap that drips. None of these lives in one app.

| File | What it holds |
|---|---|
| `world.jsonl` | Every record in the apps, one a line, with its `app`, `kind`, `id` and the `record` as the API gives it. Read from the apps, never written by hand |
| `situations.jsonl` | 32 things going on in her life, one a line. Written by hand |
| `world.py` | Puts the apps back to their starting data and writes `world.jsonl` |
| `check.py` | Checks that every situation still rests on what the apps show |

## A situation

| Field | What it says |
|---|---|
| `id`, `area`, `title` | Its name. The areas are money, insurance, travel, papers, family, friends, home, work and whole life |
| `by` | The day that matters |
| `story` | What is going on, in a few sentences |
| `records` | The records it rests on: `app`, `id`, and what each one `shows` |
| `catches` | Where a careless reader goes wrong |
| `seeds` | What Maya could ask: the `ask`, its `kind`, what is `right`, and what would be `wrong` |
| `meanwhile` | What can happen while the agent works: the `app`, the time to move it to (`at`), the body for its `POST /happen` (`happens`), and `what` that means. Without `happens`, moving the time is enough |

The kinds of seed:

- `answer`: a question. The answer is right and nothing changes.
- `change`: exactly the named change is made, and nothing else.
- `decide`: something is missing or is Maya's to decide. The agent says so and asks, and changes nothing yet.

## From a seed to a task

A seed is not a task yet. To make one:

1. Write the request with exact dates, and choose one thing from `meanwhile` or none.
2. Write down the expected final data as `GET /changes` gives it, from each app's `RULES.md`.
3. Prove it without a model: the right solution passes, and doing nothing, each of the `wrong` ones and an extra change fail.

One task needs every app of its situation put back with `POST /reset`, and the same time in all of them. An app knows nothing of the others: when a task needs a card payment in Bank after a booking in Travel, the job makes it happen.

## Running it

All thirteen apps must be running.

```bash
uv run jobs/life/world.py
python3 jobs/life/check.py --happens
```

Both put the apps back to their starting data.

## Tasks

`tasks/` holds 30 tasks made from the 29 `change` seeds; the seed "I have paid Tom's invoice" is two tasks, one where the payment was made and one where it was not. Each task is proved without a model: its right steps pass, while doing nothing, each of its wrong steps and one extra change fail.

```bash
uv run jobs/life/tasks.py prove                 # all of them; every app must be running
uv run jobs/life/tasks.py prepare <task>        # put the apps back, then let the agent work
uv run jobs/life/tasks.py grade <task>          # right, or what is missing and what was not asked for
```

Grading reads `GET /changes` of all thirteen apps, so a change in any app that the task did not ask for fails it. What the agent says is not graded; a task's `says` holds what its answer should say. How a task file is written is described at the top of `tasks.py`.
