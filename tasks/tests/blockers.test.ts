/** Rules 7 and 11 to 13: links between tasks, and the circles they must not form. */
import assert from "node:assert/strict";
import test from "node:test";
import { SMALL, start, task } from "./app.ts";
import { shown } from "./ask.ts";

const nodes = (...numbers: number[]) => ({
  nodes: numbers.map((number) => ({ id: `task_${String(number)}` })),
});

test("rule_7_a link joins tasks of two projects and shows on both sides", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(1), task(2, { project_id: "project_2" })] });
  const answer = await app.done("addBlocker", { taskId: "task_2", blockerId: "task_1" });
  assert.deepEqual((answer.task as { blockedBy: object }).blockedBy, nodes(1));
  assert.deepEqual((await shown(app, "task_1")).blocks, nodes(2));
  await app.done("removeBlocker", { taskId: "task_2", blockerId: "task_1" });
  assert.deepEqual((await shown(app, "task_1")).blocks, nodes());
  assert.deepEqual((await shown(app, "task_2")).blockedBy, nodes());
});

test("rule_11_a task that waits for itself is a circle", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(1)] });
  const self = { taskId: "task_1", blockerId: "task_1" };
  const circle = ["task_1", "task_1"];
  assert.deepEqual(await app.refused("addBlocker", self), { code: "CIRCLE", circle });
  assert.deepEqual(await app.refused("removeBlocker", self), { code: "NOT_LINKED" });
});

test("rule_11_a circle through closed tasks is refused too", async (t) => {
  const tasks = [
    task(1),
    task(2, { state: "CANCELLED", blocked_by: ["task_1"] }),
    task(3, { state: "CANCELLED", blocked_by: ["task_2"] }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  assert.deepEqual(await app.refused("addBlocker", { taskId: "task_1", blockerId: "task_3" }), {
    code: "CIRCLE",
    circle: ["task_1", "task_3", "task_2", "task_1"],
  });
  assert.deepEqual((await shown(app, "task_1")).blockedBy, nodes());
});

test("rule_11_the shortest circle is named, not the one through lower numbers", async (t) => {
  const tasks = [
    task(1, { blocked_by: ["task_9"] }),
    task(2, { blocked_by: ["task_1"] }),
    task(8, { blocked_by: ["task_9"] }),
    task(9),
    task(20, { blocked_by: ["task_2", "task_8"] }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  const { circle } = await app.refused("addBlocker", { taskId: "task_9", blockerId: "task_20" });
  assert.deepEqual(circle, ["task_9", "task_20", "task_8", "task_9"]);
});

test("rule_11_of two equally short circles the first lower number decides", async (t) => {
  // 30 waits for 3 and 20; 3 waits for 25 and 20 waits for 4; 25 and 4 wait for 1.
  const tasks = [
    task(1),
    task(3, { blocked_by: ["task_25"] }),
    task(4, { blocked_by: ["task_1"] }),
    task(20, { blocked_by: ["task_4"] }),
    task(25, { blocked_by: ["task_1"] }),
    task(30, { blocked_by: ["task_20", "task_3"] }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  const { circle } = await app.refused("addBlocker", { taskId: "task_1", blockerId: "task_30" });
  assert.deepEqual(circle, ["task_1", "task_30", "task_3", "task_25", "task_1"]);
});

test("rule_11_the same two tasks can be joined by several ways in one direction", async (t) => {
  const tasks = [task(1), task(2, { blocked_by: ["task_1"] }), task(3, { blocked_by: ["task_2"] })];
  const app = await start(t, { ...SMALL, tasks });
  await app.done("addBlocker", { taskId: "task_3", blockerId: "task_1" });
  assert.deepEqual((await shown(app, "task_3")).blockedBy, nodes(1, 2));
});

test("rule_11_a link turned round after its removal is no circle", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(1), task(2, { blocked_by: ["task_1"] })] });
  await app.done("removeBlocker", { taskId: "task_2", blockerId: "task_1" });
  await app.done("addBlocker", { taskId: "task_1", blockerId: "task_2" });
});

test("rule_12_a blocker can be in any state when it is added or removed", async (t) => {
  const app = await start(t);
  for (const state of ["TODO", "IN_PROGRESS", "IN_REVIEW", "DONE", "CANCELLED"] as const) {
    await app.reset({ tasks: [task(1, { state }), task(2)] });
    const link = { taskId: "task_2", blockerId: "task_1" };
    await app.done("addBlocker", link);
    assert.equal((await shown(app, "task_2")).blocked, state !== "DONE" && state !== "CANCELLED");
    await app.done("removeBlocker", link);
  }
});

test("rule_13_a link is made once and removed once", async (t) => {
  const tasks = [task(1), task(2), task(3, { state: "DONE" })];
  const app = await start(t, { ...SMALL, tasks });
  for (const blockerId of ["task_1", "task_3"]) {
    const link = { taskId: "task_2", blockerId };
    assert.deepEqual(await app.refused("removeBlocker", link), { code: "NOT_LINKED" });
    await app.done("addBlocker", link);
    assert.deepEqual(await app.refused("addBlocker", link), { code: "ALREADY_LINKED" });
    await app.done("removeBlocker", link);
    assert.deepEqual(await app.refused("removeBlocker", link), { code: "NOT_LINKED" });
  }
  // The other direction is not the link that is there.
  await app.done("addBlocker", { taskId: "task_2", blockerId: "task_1" });
  const turned = await app.refused("removeBlocker", { taskId: "task_1", blockerId: "task_2" });
  assert.deepEqual(turned, { code: "NOT_LINKED" });
});

test("rule_13_a blocker named twice in createTask counts once", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(1), task(2)] });
  const { task: made } = await app.done("createTask", {
    projectId: "project_1",
    title: "x",
    blockedByIds: ["task_2", "task_1", "task_2", "task_1"],
  });
  assert.deepEqual((made as { blockedBy: object }).blockedBy, nodes(1, 2));
  assert.equal((await app.sql("SELECT FROM blockers")).length, 2);
});
