/** The app stands up: a signed-in client makes tasks, a delay moves the one after, SQL sees it. */
import assert from "node:assert/strict";
import test from "node:test";
import { start } from "./app.ts";

test("a delay moves the task after it, in the API, the changes and the database", async (t) => {
  const app = await start(t);
  const project = { projectId: "project_1" };
  await app.done("createTask", { ...project, title: "Draw", dueDate: "2027-03-24" });
  const made = await app.done("createTask", {
    projectId: "project_2",
    title: "Build",
    dueDate: "2027-03-25",
    blockedByIds: ["task_1"],
  });
  assert.equal((made.task as { blocked: boolean }).blocked, true);

  const later = await app.done("updateTask", { taskId: "task_1", dueDate: "2027-03-25" });
  assert.deepEqual(later.moved, [{ task: { id: "task_2" }, from: "2027-03-25", to: "2027-03-30" }]);
  for (const state of ["IN_PROGRESS", "IN_REVIEW"]) {
    await app.done("moveTask", { taskId: "task_2", state });
  }
  const refused = await app.refused("moveTask", { taskId: "task_2", state: "DONE" });
  assert.deepEqual(refused, { code: "BLOCKED", openBlockers: ["task_1"] });

  assert.deepEqual(
    (await app.changes()).map((one) => [one.kind, one.id, one.change]),
    [
      ["task", "task_1", "added"],
      ["task", "task_2", "added"],
    ],
  );
  assert.deepEqual(await app.sql("SELECT id, due_date::text, state FROM tasks ORDER BY number"), [
    { id: "task_1", due_date: "2027-03-25", state: "TODO" },
    { id: "task_2", due_date: "2027-03-30", state: "IN_REVIEW" },
  ]);
});

test("a page in a browser may call, and reads the app's own date", async (t) => {
  const app = await start(t);
  const asked = await fetch(`${app.apiUrl}/graphql`, { method: "OPTIONS" });
  assert.equal(asked.status, 204);
  const allowed = asked.headers.get("access-control-allow-headers");
  assert.equal(allowed, "authorization, content-type");
  for (const path of ["/graphql", "/oauth/token", "/nothing"]) {
    const { headers } = await fetch(`${app.apiUrl}${path}`, { method: "POST" });
    assert.equal(headers.get("access-control-allow-origin"), "*");
    assert.equal(headers.get("date"), "Mon, 22 Mar 2027 08:00:00 GMT");
  }
});
