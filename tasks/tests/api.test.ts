/** Sign-in, the statuses of HTTP, several mutations in one request, and the test controls. */
import assert from "node:assert/strict";
import test from "node:test";
import { getIntrospectionQuery } from "graphql";
import { type App, CLIENT, SMALL, start, task } from "./app.ts";

const FORM = {
  grant_type: "client_credentials",
  client_id: CLIENT.id,
  client_secret: CLIENT.secret,
};

async function status(app: App, init: RequestInit, path = "/graphql") {
  const answer = await fetch(app.apiUrl + path, init);
  const { errors } = (await answer.json()) as { errors: { extensions: { code: string } }[] };
  return [answer.status, errors[0]?.extensions.code];
}

test("a token is given only for the right client and lasts an hour", async (t) => {
  const app = await start(t);
  const basic = (text: string) => ({ authorization: `Basic ${btoa(text)}` });
  const grant = { grant_type: "client_credentials" };
  const asks = [
    [await app.askToken(FORM), 200, undefined],
    [await app.askToken(grant, basic(`${CLIENT.id}:${CLIENT.secret}`)), 200, undefined],
    [await app.askToken(FORM, basic(`${CLIENT.id}:${CLIENT.secret}`)), 400, "invalid_request"],
    [await app.askToken(grant), 400, "invalid_request"],
    [await app.askToken({ ...FORM, client_secret: "x" }), 401, "invalid_client"],
    [await app.askToken(grant, basic("x:y")), 401, "invalid_client"],
    [await app.askToken({ ...FORM, grant_type: "password" }), 400, "unsupported_grant_type"],
  ] as const;
  for (const [answer, code, error] of asks) {
    assert.equal(answer.status, code);
    assert.equal(((await answer.json()) as { error?: string }).error, error);
  }
  app.clock.at += 3_599_999;
  assert.equal((await app.graphql("{ me { email } }")).status, 200);
  app.clock.at += 1;
  assert.equal((await app.graphql("{ me { email } }")).status, 401);
  await app.signIn();
  await app.happen("expire_tokens");
  assert.equal((await app.graphql("{ me { email } }")).status, 401);
});

test("what is wrong with a request decides its status", async (t) => {
  const app = await start(t);
  const headers = { authorization: `Bearer ${app.token}` };
  const method = "POST";
  assert.deepEqual(await status(app, { method }), [401, "NOT_SIGNED_IN"]);
  assert.deepEqual(await status(app, { headers }), [405, "MALFORMED"]);
  assert.deepEqual(await status(app, { method, headers }, "/x"), [404, "NOT_FOUND"]);
  assert.deepEqual(await status(app, { method, headers, body: "{" }), [400, "MALFORMED"]);
  assert.deepEqual(await status(app, { method, headers, body: "[]" }), [400, "MALFORMED"]);
  const long = " ".repeat(1_000_001);
  assert.deepEqual(await status(app, { method, headers, body: long }), [413, "MALFORMED"]);
  for (const query of ["{", "{ nothing }", "", "query A { me { name } } query B { me { name } }"]) {
    const { errors, ...rest } = await app.graphql(query);
    assert.deepEqual([rest, errors?.[0]?.extensions.code], [{ status: 400 }, "MALFORMED"], query);
  }
  const wrong = await app.change("createTask", { projectId: "project_1", title: "x", size: 3 });
  assert.equal(wrong.status, 400);
  assert.equal((await app.graphql(getIntrospectionQuery())).errors, undefined);
  const missing = await app.graphql('{ task(id: "task_1\\u0000") { id } me { email } }');
  assert.equal(missing.status, 200);
  assert.equal(missing.errors?.[0]?.extensions.code, "NOT_FOUND");
  assert.deepEqual(missing.data, { task: null, me: { email: "ann@test.example" } });
});

test("a refused mutation undoes none before it and stops none after it", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(1)] });
  const { data, errors } = await app.graphql(`mutation {
    a: moveTask(input: {taskId: "task_1", state: IN_PROGRESS}) { task { state } }
    b: moveTask(input: {taskId: "task_1", state: DONE}) { task { state } }
    c: moveTask(input: {taskId: "task_1", state: IN_REVIEW}) { task { state } }
  }`);
  assert.deepEqual(data, {
    a: { task: { state: "IN_PROGRESS" } },
    b: null,
    c: { task: { state: "IN_REVIEW" } },
  });
  assert.deepEqual(
    errors?.map((one) => one.extensions),
    [{ code: "WRONG_STEP", allowed: ["TODO", "IN_REVIEW", "CANCELLED"] }],
  );
});

test("another person's change shows that person, at the app's own time", async (t) => {
  const tasks = [
    task(1, { due_date: "2027-03-23" }),
    task(2, { due_date: "2027-03-24", blocked_by: ["task_1"] }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  await app.control("PUT", "/time", { now: "2027-03-23T10:00:00Z" });
  const back = await app.control("PUT", "/time", { now: "2027-03-23T09:59:59Z" });
  assert.equal(back.status, 400);
  const delay = { person: "ben@test.example", taskId: "task_1", dueDate: "2027-03-24" };
  assert.deepEqual((await app.happen("update_task", delay)).body, {
    id: "task_1",
    moved: [{ id: "task_2", from: "2027-03-24", to: "2027-03-25" }],
  });
  const [, second] = await app.changes();
  assert.deepEqual(second?.after, {
    ...tasks[1],
    due_date: "2027-03-25",
    changed_by: "ben@test.example",
    changed_at: "2027-03-23T10:00:00Z",
  });
  const asUser = await app.happen("update_task", { ...delay, person: "ann@test.example" });
  assert.equal((asUser.body.error as { code: string }).code, "MALFORMED");
});

test("data that breaks a rule is refused whole", async (t) => {
  const app = await start(t);
  const open = task(1, { due_date: "2027-03-25" });
  const wrong = {
    BLOCKED: [open, task(2, { state: "DONE", blocked_by: ["task_1"] })],
    TOO_EARLY: [open, task(2, { due_date: "2027-03-25", blocked_by: ["task_1"] })],
    CIRCLE: [task(1, { blocked_by: ["task_2"] }), task(2, { blocked_by: ["task_1"] })],
    BAD_DATE: [task(1, { due_date: "2027-03-26" })],
    NOT_FOUND: [task(1, { blocked_by: ["task_3"] })],
    UNKNOWN_PERSON: [task(1, { owner_email: "x@test.example" })],
    MALFORMED: [task(1, { changed_at: "2027-03-22T08:00:01Z" })],
  };
  for (const [code, tasks] of Object.entries(wrong)) {
    const { status: got, body } = await app.control("POST", "/reset", { ...SMALL, tasks });
    assert.deepEqual([got, (body.error as { code: string }).code], [400, code]);
  }
  const twins = SMALL.projects.map((one) => ({ ...one, name: one.id === "project_1" ? "É" : "e" }));
  const { body } = await app.control("POST", "/reset", { ...SMALL, projects: twins });
  assert.equal((body.error as { code: string }).code, "NAME_TAKEN");
  assert.deepEqual(await app.changes(), []);
});

test("an error anywhere in a mutation's answer undoes that mutation alone", async (t) => {
  const tasks = [
    task(1, { due_date: "2027-03-23" }),
    task(2, { due_date: "2027-03-24", blocked_by: ["task_1"] }),
    task(3),
  ];
  const app = await start(t, { ...SMALL, tasks });
  const wrong = [
    ["createTask", 'projectId: "project_1", title: "x"', "task { ...Page }"],
    ["updateTask", 'taskId: "task_1", dueDate: "2027-03-24"', "moved { task { ...Page } }"],
    ["moveTask", 'taskId: "task_1", state: IN_PROGRESS', "task { id ...Page }"],
    ["addBlocker", 'taskId: "task_1", blockerId: "task_3"', "task { ...Page }"],
    ["removeBlocker", 'taskId: "task_2", blockerId: "task_1"', "task { ...Page }"],
    ["addComment", 'taskId: "task_1", text: "x"', "task { title ...Page }"],
  ] as const;
  const page = "fragment Page on Task { list: blockedBy(first: $none) { nodes { id } } }";
  for (const [name, input, answer] of wrong) {
    const {
      status: got,
      data,
      errors,
    } = await app.graphql(
      `mutation ($none: Int) { a: ${name}(input: {${input}, requestId: "r"}) { ${answer} } } ${page}`,
      { none: 0 },
    );
    assert.deepEqual([got, errors?.[0]?.extensions.code], [200, "MALFORMED"], name);
    assert.deepEqual([data, errors?.length], [{ a: null }, 1], name);
    assert.deepEqual(await app.changes(), [], name);
  }
  const mixed = await app.graphql(
    `mutation Mixed($none: Int, $yes: Boolean!) {
      __typename
      first: updateTask(input: {taskId: "task_1", title: "One", requestId: "r"}) {
        __typename same: task { name: title title @skip(if: $yes) step: state }
      }
      first: updateTask(input: {taskId: "task_1", title: "One", requestId: "r"}) { moved { from } }
      second: updateTask(input: {taskId: "task_1", title: "Two"}) { task { ...Page } }
      third: addComment(input: {taskId: "task_1", text: "Said"}) { task { title } }
    } ${page}`,
    { none: 0, yes: true },
  );
  assert.deepEqual(mixed.data, {
    __typename: "Mutation",
    first: { __typename: "TaskChange", same: { name: "One", step: "TODO" }, moved: [] },
    second: null,
    third: { task: { title: "One" } },
  });
  assert.deepEqual(
    mixed.errors?.map((one) => one.path),
    [["second", "task", "list"]],
  );
});

test("null goes up to the nearest field that may be null", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(1)] });
  const inside = await app.graphql(
    '{ me { name } task(id: "task_1") { id comments(first: 0) { totalCount } } }',
  );
  assert.deepEqual([inside.status, inside.data], [200, { me: { name: "Ann" }, task: null }]);
  assert.deepEqual(inside.errors?.[0]?.path, ["task", "comments"]);
  const whole = await app.graphql("{ me { name } tasks(first: 0) { totalCount } }");
  assert.deepEqual([whole.status, whole.data], [200, null]);
});

test("a document may be 50 brackets deep and 10,000 tokens long", async (t) => {
  const app = await start(t);
  // `{ __schema { types {` is 3 deep, and each `ofType {` one more.
  const deep = (count: number) =>
    `{ __schema { types { ${"ofType { ".repeat(count)} name ${"}".repeat(count)} } } }`;
  assert.equal((await app.graphql(deep(47))).status, 200);
  assert.equal((await app.graphql(deep(48))).status, 400);
  // 16 tokens around the states.
  const long = (count: number) =>
    `{ tasks(filter: {states: [${"TODO ".repeat(count)}]}) { totalCount } }`;
  assert.equal((await app.graphql(long(9_984))).status, 200);
  assert.equal((await app.graphql(long(9_985))).status, 400);
  const chain = Array.from({ length: 1_000 }, (...[, place]) => {
    const next = place < 999 ? `...F${String(place + 1)}` : "name";
    return `fragment F${String(place)} on Person { ${next} }`;
  });
  assert.equal((await app.graphql(`{ me { ...F0 } } ${chain.join(" ")}`)).status, 200);
});

test("a request id is one for all people, and lists in errors go by number", async (t) => {
  const tasks = [
    task(2, { state: "IN_REVIEW", blocked_by: ["task_10", "task_9"] }),
    ...[9, 10].map((number) => task(number)),
    task(3, { state: "CANCELLED" }),
    ...[11, 8].map((number) => task(number, { state: "DONE", blocked_by: ["task_3"] })),
  ];
  const app = await start(t, { ...SMALL, tasks });
  const blocked = await app.refused("moveTask", { taskId: "task_2", state: "DONE" });
  assert.deepEqual(blocked.openBlockers, ["task_9", "task_10"]);
  const done = await app.refused("moveTask", { taskId: "task_3", state: "TODO" });
  assert.deepEqual(done.doneTasks, ["task_8", "task_11"]);
  const input = { taskId: "task_2", text: "x", requestId: "r" };
  await app.done("addComment", input);
  const { body } = await app.happen("add_comment", { ...input, person: "ben@test.example" });
  assert.equal((body.error as { code: string }).code, "REQUEST_ID_USED");
});

test("a date that no day can satisfy is BAD_DATE", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(1, { due_date: "2028-12-29" })] });
  const input = { projectId: "project_1", title: "x", blockedByIds: ["task_1"] };
  const refused = await app.refused("createTask", { ...input, dueDate: "2028-12-29" });
  assert.deepEqual(refused, { code: "BAD_DATE" });
});
