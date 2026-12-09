/** The errors: which comes first, what each carries, and the status of each request. */
import assert from "node:assert/strict";
import test from "node:test";
import { type App, type Fields, SMALL, start, task } from "./app.ts";
import { ANN, BEN, reader, stored, THREE } from "./ask.ts";

const GONE = "task_99";
const OFF = "2027-03-27";

type Ask = [name: "createProject" | "createTask" | "updateTask" | "moveTask", input: Fields];

/** Asks with one thing wrong less each time; each is refused for the first that is left. */
async function refusedInOrder(app: App, asks: [string, string, Fields][]): Promise<void> {
  for (const [code, name, input] of asks) {
    const refused = await app.refused(name as Ask[0], input);
    assert.equal(refused.code, code, `${name} ${JSON.stringify(input)}`);
  }
}

test("errors_order_of createTask and createProject", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE });
  await app.done("createProject", { name: "Gamma", requestId: "used" });
  const wrong = {
    projectId: "project_9",
    title: "",
    workDays: 0,
    blockedByIds: ["task_1", GONE],
    ownerEmail: "nobody",
    dueDate: OFF,
  };
  const project = { projectId: "project_1" };
  const texts = { ...wrong, title: "x", workDays: 1 };
  const links = { ...texts, ...project };
  const people = { ...links, blockedByIds: ["task_1"] };
  const day = { ...people, ownerEmail: BEN };
  await refusedInOrder(app, [
    ["MALFORMED", "createTask", { ...wrong, requestId: "" }],
    ["REQUEST_ID_USED", "createTask", { ...wrong, requestId: "used" }],
    ["MALFORMED", "createTask", wrong],
    ["MALFORMED", "createTask", { ...wrong, title: "x" }],
    ["NOT_FOUND", "createTask", texts],
    ["NOT_FOUND", "createTask", links],
    ["UNKNOWN_PERSON", "createTask", people],
    ["BAD_DATE", "createTask", day],
    ["TOO_EARLY", "createTask", { ...day, dueDate: "2027-03-23" }],
    ["MALFORMED", "createProject", { name: "Alpha", description: "\u0000", leadEmail: "nobody" }],
    ["UNKNOWN_PERSON", "createProject", { name: "Alpha", leadEmail: "nobody" }],
    ["NAME_TAKEN", "createProject", { name: "Alpha", leadEmail: BEN }],
  ]);
});

test("errors_order_of updateTask", async (t) => {
  const tasks = [
    ...THREE,
    task(4, { due_date: "2028-12-29", blocked_by: ["task_2"] }),
    task(5, { state: "CANCELLED" }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  const all = { projectId: "project_9", ownerEmail: "nobody", dueDate: OFF };
  const person = { ...all, projectId: "project_2" };
  const day = { ...person, ownerEmail: BEN };
  await refusedInOrder(app, [
    ["MALFORMED", "updateTask", { taskId: GONE, ...all, title: "" }],
    ["MALFORMED", "updateTask", { taskId: "task_5", title: null }],
    ["NOT_FOUND", "updateTask", { taskId: GONE, ...all }],
    ["TASK_CLOSED", "updateTask", { taskId: "task_3", ...all }],
    ["NOT_FOUND", "updateTask", { taskId: "task_2", ...all }],
    ["UNKNOWN_PERSON", "updateTask", { taskId: "task_2", ...person }],
    ["BAD_DATE", "updateTask", { taskId: "task_2", ...day }],
    ["TOO_EARLY", "updateTask", { taskId: "task_2", ...day, dueDate: "2027-03-23" }],
    ["BAD_DATE", "updateTask", { taskId: "task_2", ...day, dueDate: "2028-12-29" }],
  ]);
});

test("errors_order_of moves and links", async (t) => {
  const tasks = [
    task(1),
    task(2, { state: "CANCELLED", blocked_by: ["task_1"], due_date: "2028-12-29" }),
    task(4, { state: "DONE", blocked_by: ["task_2"] }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  await refusedInOrder(app, [
    ["NOT_FOUND", "moveTask", { taskId: GONE, state: "DONE" }],
    ["WRONG_STEP", "moveTask", { taskId: "task_2", state: "DONE" }],
    ["FOLLOWER_DONE", "moveTask", { taskId: "task_2", state: "TODO" }],
    ["NOT_FOUND", "addBlocker", { taskId: "task_4", blockerId: GONE }],
    ["TASK_CLOSED", "addBlocker", { taskId: "task_2", blockerId: "task_2" }],
    ["TASK_CLOSED", "addBlocker", { taskId: "task_2", blockerId: "task_1" }],
    ["TASK_CLOSED", "removeBlocker", { taskId: "task_2", blockerId: "task_4" }],
    ["NOT_FOUND", "addComment", { taskId: GONE, text: "x" }],
    ["MALFORMED", "addComment", { taskId: GONE, text: "" }],
  ]);
});

test("errors_an id that is close to one is not one", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE });
  const close = ["TASK_1", " task_1", "task_01", "task_1 ", "1", "", "project_1", "task_1\ud83d"];
  for (const taskId of close) {
    const { code } = await app.refused("addComment", { taskId, text: "x" });
    assert.equal(code, "NOT_FOUND", taskId);
    const { data, errors } = await app.graphql("query ($id: ID!) { task(id: $id) { id } }", {
      id: taskId,
    });
    assert.deepEqual([data, errors?.[0]?.extensions.code], [{ task: null }, "NOT_FOUND"]);
  }
});

test("errors_a refused request leaves all as it was, with a message that helps", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE });
  const client = await reader(t, app);
  const before = await stored(client);
  const answer = await app.change("createTask", { projectId: "project_9", title: "x" });
  assert.deepEqual([answer.status, answer.data], [200, { createTask: null }]);
  assert.ok((answer.errors?.[0]?.message.length ?? 0) > 10);
  assert.deepEqual(answer.errors?.[0]?.path, ["createTask"]);
  assert.deepEqual(await stored(client), before);
  assert.deepEqual(await app.changes(), []);
});

async function post(app: App, body: string | Uint8Array<ArrayBuffer>, token = app.token) {
  const answer = await fetch(`${app.apiUrl}/graphql`, {
    method: "POST",
    headers: { authorization: `Bearer ${token}`, "content-type": "application/json" },
    body,
  });
  const { data, errors } = (await answer.json()) as Awaited<ReturnType<App["graphql"]>>;
  return { status: answer.status, data, code: errors?.[0]?.extensions.code };
}

test("errors_a body of 1,000,000 bytes is read, one more is refused", async (t) => {
  const app = await start(t);
  const query = JSON.stringify({ query: "{ me { email } }" });
  const data = { me: { email: ANN } };
  const full = query.padEnd(1_000_000);
  assert.deepEqual(await post(app, full), { status: 200, data, code: undefined });
  const refused = { status: 413, data: undefined, code: "MALFORMED" };
  assert.deepEqual(await post(app, `${full} `), refused);
  // Two bytes each: fewer letters than the limit, but more bytes.
  assert.deepEqual(await post(app, "é".repeat(500_001)), refused);
});

test("errors_the sign-in is checked before the body", async (t) => {
  const app = await start(t);
  const refused = { status: 401, data: undefined, code: "NOT_SIGNED_IN" };
  for (const body of ["{", " ".repeat(1_000_001), JSON.stringify({ query: "{ nothing }" })]) {
    assert.deepEqual(await post(app, body, "wrong"), refused);
  }
});

test("errors_what is no GraphQL request is 400", async (t) => {
  const app = await start(t);
  const bodies = [
    ...["", "null", "5", '"{ me { email } }"', "{}", '{"query": 5}', '{"query": null}'],
    '{"query": "{ me { email } }", "variables": 5}',
    '{"query": "query ($id: ID!) { task(id: $id) { id } }"}',
    '{"query": "query A { me { email } }", "operationName": "B"}',
  ];
  for (const body of bodies) {
    const wanted = { status: 400, data: undefined, code: "MALFORMED" };
    assert.deepEqual(await post(app, body), wanted, body);
  }
  const query = "query A { me { email } } query B { me { name } }";
  const named = await post(app, JSON.stringify({ query, operationName: "B", variables: null }));
  assert.deepEqual(named.data, { me: { name: "Ann" } });
});

test("errors_a body that is not UTF-8 is 400, and no letter of it is replaced", async (t) => {
  const app = await start(t);
  const query = 'mutation { createProject(input: {name: "Café"}) { id } }';
  const body = Uint8Array.from(Buffer.from(JSON.stringify({ query }), "latin1"));
  assert.deepEqual(await post(app, body), { status: 400, data: undefined, code: "MALFORMED" });
  assert.deepEqual(await app.changes(), []);
});

test("errors_another method than POST is 405, another path 404", async (t) => {
  const app = await start(t);
  const headers = { authorization: `Bearer ${app.token}` };
  const asks = [
    ["GET", "/graphql?query={me{email}}", 405, "MALFORMED"],
    ["PUT", "/graphql", 405, "MALFORMED"],
    ["DELETE", "/graphql", 405, "MALFORMED"],
    ["POST", "/", 404, "NOT_FOUND"],
    ["POST", "/graphql/x", 404, "NOT_FOUND"],
    ["POST", "/reset", 404, "NOT_FOUND"],
    ["GET", "/changes", 404, "NOT_FOUND"],
  ] as const;
  for (const [method, path, status, code] of asks) {
    const answer = await fetch(app.apiUrl + path, { method, headers });
    const body = (await answer.json()) as { data?: unknown; errors: { extensions: Fields }[] };
    assert.deepEqual([answer.status, body.errors[0]?.extensions.code], [status, code], path);
    assert.equal("data" in body, false);
  }
});

test("errors_a kind of operation that the schema does not have is 400", async (t) => {
  const app = await start(t);
  const wanted = { status: 400, data: undefined, code: "MALFORMED" };
  const query = JSON.stringify({ query: "subscription { tasks { totalCount } }" });
  assert.deepEqual(await post(app, query), wanted);
});

test("errors_a document nested without end is 400, not a fault of the app", async (t) => {
  const app = await start(t);
  const wanted = { status: 400, data: undefined, code: "MALFORMED" };
  assert.deepEqual(await post(app, JSON.stringify({ query: "{ a".repeat(20_000) })), wanted);
  assert.equal((await post(app, JSON.stringify({ query: "{ me { email } }" }))).status, 200);
});
