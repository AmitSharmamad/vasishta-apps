/** Sign-in from app to app: how a token is asked for, how long it works, and when it does not. */
import assert from "node:assert/strict";
import test from "node:test";
import { type App, CLIENT, start } from "./app.ts";
import { forward } from "./ask.ts";

const HOUR = 3_600_000;
const grant = { grant_type: "client_credentials" };
const client = { client_id: CLIENT.id, client_secret: CLIENT.secret };
const basic = (id = CLIENT.id, secret = CLIENT.secret) => ({
  authorization: `Basic ${btoa(`${id}:${secret}`)}`,
});

async function errorOf(answer: Response): Promise<unknown[]> {
  const body = (await answer.json()) as { error?: string };
  return [answer.status, body.error];
}

async function works(app: App, authorization?: string): Promise<boolean> {
  const answer = await fetch(`${app.apiUrl}/graphql`, {
    method: "POST",
    headers: authorization === undefined ? {} : { authorization },
    body: JSON.stringify({ query: "{ __schema { queryType { name } } }" }),
  });
  const body = (await answer.json()) as Awaited<ReturnType<App["graphql"]>>;
  if (answer.status === 200) return true;
  assert.equal(answer.status, 401);
  assert.equal(body.errors?.[0]?.extensions.code, "NOT_SIGNED_IN");
  assert.equal("data" in body, false);
  return false;
}

test("signin_the answer has a token for an hour and no refresh token", async (t) => {
  const app = await start(t);
  const asks = [
    await app.askToken({ ...grant, ...client }),
    await app.askToken(grant, basic()),
    await app.askToken({ ...grant, ...client, scope: "anything at all" }),
  ];
  for (const answer of asks) {
    assert.equal(answer.status, 200);
    const { access_token, ...rest } = (await answer.json()) as Record<string, unknown>;
    assert.deepEqual(rest, { token_type: "Bearer", expires_in: 3600 });
    assert.equal(await works(app, `Bearer ${String(access_token)}`), true);
  }
});

test("signin_what is wrong with the form is checked in order", async (t) => {
  const app = await start(t);
  const twice = (form: object, ...more: [string, string][]) =>
    fetch(`${app.apiUrl}/oauth/token`, {
      method: "POST",
      body: new URLSearchParams([...(Object.entries(form) as [string, string][]), ...more]),
    });
  const bad = { ...grant, ...client, client_secret: "wrong" };
  const asks: [Response, number, string][] = [
    [await app.askToken({}), 400, "invalid_request"],
    [await app.askToken(client), 400, "invalid_request"],
    [await app.askToken({}, basic()), 400, "invalid_request"],
    [await app.askToken({ ...grant, client_id: CLIENT.id }), 400, "invalid_request"],
    [await app.askToken({ ...grant, client_secret: CLIENT.secret }), 400, "invalid_request"],
    [await app.askToken({ ...grant, client_id: CLIENT.id }, basic()), 400, "invalid_request"],
    [await app.askToken({ ...bad, ...client }, basic("x", "y")), 400, "invalid_request"],
    [await twice({ ...grant, ...client }, ["client_id", CLIENT.id]), 400, "invalid_request"],
    [await twice(bad, ["client_secret", "wrong"]), 400, "invalid_request"],
    [
      await twice({ ...grant, ...client }, ["grant_type", "client_credentials"]),
      400,
      "invalid_request",
    ],
    [await app.askToken(bad), 401, "invalid_client"],
    [await app.askToken({ ...grant, ...client, client_id: "wrong" }), 401, "invalid_client"],
    [await app.askToken(grant, basic(CLIENT.id, "wrong")), 401, "invalid_client"],
    [await app.askToken(grant, basic("wrong")), 401, "invalid_client"],
    [await app.askToken({ ...bad, grant_type: "password" }), 401, "invalid_client"],
    [await app.askToken({ ...client, grant_type: "refresh_token" }), 400, "unsupported_grant_type"],
    [await app.askToken({ grant_type: "password" }, basic()), 400, "unsupported_grant_type"],
  ];
  for (const [place, [answer, status, error]] of asks.entries()) {
    assert.deepEqual(await errorOf(answer), [status, error], String(place));
  }
});

test("signin_a form that can't be read is refused in OAuth's own form", async (t) => {
  const app = await start(t);
  const bodies: [Uint8Array<ArrayBuffer>, number][] = [
    [Uint8Array.from(Buffer.from("grant_type=client_credentials&client_id=café", "latin1")), 400],
    [new Uint8Array(1_000_001).fill(97), 413],
  ];
  for (const [body, status] of bodies) {
    const answer = await fetch(`${app.apiUrl}/oauth/token`, { method: "POST", body });
    assert.equal(answer.status, status);
    assert.deepEqual(await answer.json(), { error: "invalid_request" });
  }
});

test("signin_a missing, wrong or misplaced token is refused, also for introspection", async (t) => {
  const app = await start(t);
  const wrong = [
    undefined,
    "",
    "Bearer",
    "Bearer ",
    "Bearer wrong",
    `Bearer ${app.token}x`,
    `Bearer ${app.token.slice(0, -1)}`,
    `Basic ${app.token}`,
    app.token,
    basic().authorization,
  ];
  for (const one of wrong) assert.equal(await works(app, one), false, one);
  assert.equal(await works(app, `Bearer ${app.token}`), true);
});

test("signin_each token runs out at its own hour of real time", async (t) => {
  const app = await start(t);
  const first = app.token;
  app.clock.at += HOUR / 2;
  await app.signIn();
  const second = app.token;
  assert.notEqual(first, second);
  const both = async () => [
    await works(app, `Bearer ${first}`),
    await works(app, `Bearer ${second}`),
  ];
  app.clock.at += HOUR / 2 - 1;
  assert.deepEqual(await both(), [true, true]);
  app.clock.at += 1;
  assert.deepEqual(await both(), [false, true]);
  app.clock.at += HOUR / 2;
  assert.deepEqual(await both(), [false, false]);
});

test("signin_the app's own time and a reset end no token, expire_tokens ends all", async (t) => {
  const app = await start(t);
  const tokens = [app.token];
  await app.signIn();
  tokens.push(app.token);
  await forward(app, "2028-03-22T08:00:00Z");
  await app.reset();
  for (const one of tokens) assert.equal(await works(app, `Bearer ${one}`), true);
  assert.deepEqual(await app.happen("expire_tokens"), {
    status: 200,
    body: { done: "expire_tokens" },
  });
  await app.reset();
  for (const one of tokens) assert.equal(await works(app, `Bearer ${one}`), false);
  await app.signIn();
  assert.equal(await works(app, `Bearer ${app.token}`), true);
});

test("signin_an id or secret in the Basic header with something added is wrong", async (t) => {
  const app = await start(t);
  for (const header of [basic(`${CLIENT.id}&x`), basic(CLIENT.id, `${CLIENT.secret}&x=1`)]) {
    assert.deepEqual(await errorOf(await app.askToken(grant, header)), [401, "invalid_client"]);
  }
});

test("signin_a token with something added after a space is wrong", async (t) => {
  const app = await start(t);
  assert.equal(await works(app, `Bearer ${app.token} x`), false);
});
