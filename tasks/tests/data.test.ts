/** The app's own starting data loads, and has what RULES.md says of it. */
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { start } from "./app.ts";

const data: unknown = JSON.parse(
  readFileSync(new URL("../data/tasks.json", import.meta.url), "utf8"),
);

test("the starting data keeps every rule and is as rich as it should be", async (t) => {
  const app = await start(t, data);
  const { data: found } = await app.graphql(`{
    me { name } projects { totalCount } all: tasks { totalCount }
    overdue: tasks(filter: {overdue: true}) { totalCount }
    blocked: tasks(filter: {blocked: true}) { totalCount }
    nobody: tasks(filter: {hasOwner: false}) { totalCount }
  }`);
  const { me, projects, ...counts } = found as Record<string, { totalCount: number }>;
  assert.deepEqual([me, projects], [{ name: "Maya Lindqvist" }, { totalCount: 5 }]);
  for (const { totalCount } of Object.values(counts)) assert.ok(totalCount >= 5);
  assert.deepEqual(await app.changes(), []);

  await app.reset();
  assert.equal((await app.control("POST", "/reset")).status, 200);
  assert.equal((await app.sql("SELECT FROM projects")).length, 5);
});

test("a delay of the map view is taken up by the gaps until they are gone", async (t) => {
  const app = await start(t, data);
  const delayed = async (dueDate: string) => {
    const { moved } = await app.done("updateTask", { taskId: "task_12", dueDate });
    const all = moved as { task: { id: string }; to: string }[];
    return all.map((one) => [one.task.id, one.to]);
  };
  // Both worked out by hand from the work days. The first just fits, the second moves the launch.
  assert.deepEqual(await delayed("2027-04-07"), [
    ["task_11", "2027-04-14"],
    ["task_14", "2027-04-12"],
    ["task_32", "2027-04-16"],
    ["task_33", "2027-04-16"],
    ["task_55", "2027-04-12"],
  ]);
  const launch = new Map((await delayed("2027-04-08")) as [string, string][]);
  const wanted = { task_95: "2027-04-19", task_89: "2027-04-21", task_2: "2027-04-28" };
  for (const [id, day] of Object.entries(wanted)) assert.equal(launch.get(id), day);
  assert.equal(launch.get("task_104"), "2027-04-30");
  assert.ok(!launch.has("task_107"));
});
