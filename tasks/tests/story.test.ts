/** The app's own starting data: the facts that RULES.md states, worked out again from the file. */
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { type Data } from "../src/start.ts";
import { type App, start } from "./app.ts";
import { movedIn, NOW, reader, stored } from "./ask.ts";
import { byNumber, dayAfter, isOpen, Model } from "./model.ts";

const data = JSON.parse(
  readFileSync(new URL("../data/tasks.json", import.meta.url), "utf8"),
) as Data;
const model = new Model(data, NOW);
const { tasks } = data;

async function loaded(app: App): Promise<void> {
  assert.deepEqual((await app.control("GET", "/health")).body, { now: NOW });
}

test("starting_data_is stored as the file has it", async (t) => {
  const app = await start(t, data);
  await loaded(app);
  const { projects, comments } = data;
  const sorted = tasks.map((one) => ({ ...one, blocked_by: one.blocked_by.toSorted(byNumber) }));
  assert.deepEqual(await stored(await reader(t, app)), { projects, tasks: sorted, comments });
  const found = await app.graphql(`{ me { name } people { totalCount }
    projects { nodes { name } totalCount } tasks { totalCount } }`);
  assert.deepEqual(found.data, {
    me: { name: "Maya Lindqvist" },
    people: { totalCount: 8 },
    projects: {
      nodes: [
        "Atlântico workshop",
        "Compass 2.0 launch",
        "Support rota",
        "Team offsite",
        "Website",
      ].map((name) => ({ name })),
      totalCount: 5,
    },
    tasks: { totalCount: tasks.length },
  });
});

test("starting_data_has about 110 tasks and 120 comments of every sort", () => {
  assert.ok(Math.abs(tasks.length - 110) <= 10, String(tasks.length));
  assert.ok(Math.abs(data.comments.length - 120) <= 12, String(data.comments.length));
  assert.equal(new Set(tasks.map((one) => one.state)).size, 5);
  const links = tasks.flatMap((one) => one.blocked_by.map((id) => [one, model.task(id)] as const));
  const gaps = links.flatMap(([one, blocker]) =>
    isOpen(one) && isOpen(blocker) && one.due_date && blocker.due_date
      ? [one.due_date > model.workingAfter(blocker.due_date, one.work_days)]
      : [],
  );
  const sorts = {
    within: links.some(([one, blocker]) => one.project_id === blocker.project_id),
    across: links.some(([one, blocker]) => one.project_id !== blocker.project_id),
    withGap: gaps.includes(true),
    withoutGap: gaps.includes(false),
    overdue: tasks.some((one) => isOpen(one) && one.due_date && one.due_date < "2027-03-22"),
    noOwner: tasks.some((one) => !one.owner_email),
    noDate: tasks.some((one) => !one.due_date),
  };
  for (const [sort, there] of Object.entries(sorts)) assert.ok(there, sort);
});

test("starting_data_keeps what must always hold", () => {
  for (const one of tasks) {
    if (one.due_date) assert.ok(model.isWorking(one.due_date), one.id);
    if (one.state === "DONE") assert.deepEqual(model.openBlockers(one), [], one.id);
    const earliest = isOpen(one) && one.due_date ? model.earliest(one) : null;
    if (earliest) assert.ok((one.due_date ?? "") >= earliest, one.id);
  }
});

test("rule_14_the holidays are the bank holidays of Berlin", () => {
  const easters = ["2026-04-05", "2027-03-28", "2028-04-16"];
  const wanted = easters.flatMap((easter) => [
    ...[-2, 1, 39, 50].map((step) => dayAfter(easter, step)),
    ...["01-01", "03-08", "05-01", "10-03", "12-25", "12-26"].map(
      (day) => `${easter.slice(0, 4)}-${day}`,
    ),
  ]);
  // Berlin's one more, 75 years after the uprising of 1953.
  wanted.push("2028-06-17");
  assert.deepEqual(data.holidays.map((one) => one.day).sort(), wanted.sort());
});

test("rule_19_a week's delay of any open task moves what the rules say", async (t) => {
  const app = await start(t, data);
  let moves = 0;
  for (const { id, due_date, state } of tasks.filter((one) => isOpen(one) && one.due_date)) {
    assert.equal((await app.control("POST", "/reset")).status, 200);
    const fresh = new Model(data, NOW);
    const input = { taskId: id, dueDate: fresh.workingAfter(due_date ?? "", 5) };
    const wanted = fresh.act(data.user, "updateTask", input).moved;
    const moved = movedIn(await app.done("updateTask", input));
    assert.deepEqual(
      moved,
      wanted.map((one) => [one.id, one.from, one.to]),
      `${id} ${state}`,
    );
    moves += moved.length;
  }
  assert.ok(moves > 100, String(moves));
});
