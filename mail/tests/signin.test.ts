/** The sign-in: codes, tokens, how they end and how they are revoked. */

import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import test from "node:test";

import { App, good, refused, started, type Reply, type Tokens } from "./app.ts";
import { at, range } from "./tools.ts";

const VERIFIER = "w".repeat(64);
const BACK = "http://127.0.0.1:9/back";

function denied(answer: Reply, status: number, error: string): void {
  assert.equal(answer.status, status, answer.text);
  assert.equal((answer.body as { error: string }).error, error);
}

async function tokens(app: App): Promise<Tokens> {
  return good(await app.exchange(await app.code(VERIFIER), VERIFIER)) as Tokens;
}

function renew(app: App, refresh_token: string): Promise<Reply> {
  return app.form("/oauth/token", { grant_type: "refresh_token", refresh_token });
}

async function revoke(app: App, token: string): Promise<void> {
  const answer = await app.form("/oauth/revoke", { token });
  assert.deepEqual([answer.status, answer.text], [200, ""]);
}

async function works(app: App, token: string): Promise<boolean> {
  const answer = await app.call("GET", "/labels", undefined, token);
  if (answer.status !== 200) {
    refused(answer, 401, "not_signed_in");
  }
  return answer.status === 200;
}

/** The page's answer to these fields in place of the right ones. */
function page(app: App, more: Record<string, string>): Promise<Response> {
  const query = new URLSearchParams({
    ...{ response_type: "code", client_id: "test-client", redirect_uri: BACK, state: "s1" },
    code_challenge: createHash("sha256").update(VERIFIER).digest("base64url"),
    ...{ code_challenge_method: "S256", ...more },
  });
  return fetch(`${app["api"]}/oauth/authorize?${query.toString()}`, { redirect: "manual" });
}

test("a_missing_or_wrong_token_is_refused_by_every_operation", async (t) => {
  const app = await started(t);
  const { refresh_token: refresh } = app.tokens;
  for (const token of ["", "wrong", `${app.tokens.access_token}x`, refresh, "constructor"]) {
    for (const [method, path] of [
      ...[
        ["GET", "/mails"],
        ["GET", "/threads/thr_1"],
        ["PATCH", "/threads/thr_1"],
      ],
      ...[
        ["POST", "/mails"],
        ["POST", "/mails/msg_1/reply"],
        ["POST", "/mails/msg_1/undo"],
      ],
      ...[
        ["POST", "/drafts"],
        ["PATCH", "/drafts/msg_1"],
        ["DELETE", "/drafts/msg_1"],
      ],
      ...[
        ["POST", "/drafts/msg_1/send"],
        ["GET", "/labels"],
        ["POST", "/labels"],
      ],
      ...[
        ["GET", "/attachments/att_1"],
        ["POST", "/webhooks"],
        ["DELETE", "/webhooks/1"],
      ],
    ] as [string, string][]) {
      refused(await app.call(method, path, undefined, token), 401, "not_signed_in");
    }
  }
});

test("the_page_sends_back_a_code_only_for_s256_and_the_right_client", async (t) => {
  const app = await started(t);
  const right = await page(app, {});
  assert.ok(right.status >= 300 && right.status < 400);
  const back = new URL(right.headers.get("location") ?? "");
  assert.ok(back.href.startsWith(BACK));
  assert.notEqual(back.searchParams.get("code") ?? "", "");
  for (const wrong of [
    { code_challenge_method: "plain" },
    { code_challenge_method: "" },
    { code_challenge: "" },
    { client_id: "other" },
    { response_type: "token" },
  ]) {
    const sent = await page(app, wrong);
    assert.ok(sent.status >= 300, JSON.stringify(wrong));
    assert.ok(!(sent.headers.get("location") ?? "").includes("code="), JSON.stringify(wrong));
  }
});

test("the_page_sends_back_a_state_only_when_it_got_one", async (t) => {
  const app = await started(t);
  const query = new URLSearchParams({
    ...{ response_type: "code", client_id: "test-client", redirect_uri: BACK },
    ...{ code_challenge: "c".repeat(43), code_challenge_method: "S256" },
  });
  const url = `${app["api"]}/oauth/authorize?${query.toString()}`;
  const sent = await fetch(url, { redirect: "manual" });
  const back = new URL(sent.headers.get("location") ?? "");
  assert.deepEqual([...back.searchParams.keys()], ["code"]);
});

test("a_field_given_twice_or_a_body_too_large_gets_an_error_in_oauths_own_form", async (t) => {
  const app = await started(t);
  for (const [method, path, body] of [
    ["GET", "/oauth/authorize?state=a&state=b", null],
    ["POST", "/oauth/token", "grant_type=refresh_token&grant_type=refresh_token"],
    ["POST", "/oauth/revoke", "token=a&token=b"],
    ["POST", "/oauth/token", "a".repeat(1_000_001)],
  ] as const) {
    const sent = await fetch(`${app["api"]}${path}`, { method, body });
    assert.equal(sent.status, 400);
    assert.deepEqual(await sent.json(), { error: "invalid_request" });
  }
});

test("a_code_works_once", async (t) => {
  const app = await started(t);
  const code = await app.code(VERIFIER);
  const answers = await Promise.all(range(10).map(() => app.exchange(code, VERIFIER)));
  assert.equal(answers.filter(({ status }) => status === 200).length, 1);
  denied(await app.exchange(code, VERIFIER), 400, "invalid_grant");
});

test("a_code_works_for_5_minutes", async (t) => {
  const app = await started(t);
  const [early, late] = [await app.code(VERIFIER), await app.code(VERIFIER)];
  app.clock += 299;
  good(await app.exchange(early, VERIFIER));
  app.clock += 2;
  denied(await app.exchange(late, VERIFIER), 400, "invalid_grant");
});

test("a_try_with_a_wrong_verifier_or_address_uses_the_code_up", async (t) => {
  const app = await started(t);
  const first = await app.code(VERIFIER);
  denied(await app.exchange(first, "x".repeat(64)), 400, "invalid_grant");
  denied(await app.exchange(first, VERIFIER), 400, "invalid_grant");
  const second = await app.code(VERIFIER);
  const given = { grant_type: "authorization_code", code: second, code_verifier: VERIFIER };
  const elsewhere = { ...given, redirect_uri: `${BACK}/x` };
  denied(await app.form("/oauth/token", elsewhere), 400, "invalid_grant");
  denied(await app.exchange(second, VERIFIER), 400, "invalid_grant");
});

test("a_token_lasts_one_hour_of_real_time", async (t) => {
  const app = await started(t);
  const { access_token: token, expires_in } = app.tokens;
  assert.equal(expires_in, 3600);
  await app.time(at(100_000));
  assert.ok(await works(app, token), "the app's own time does not count");
  app.clock += 3599;
  assert.ok(await works(app, token));
  app.clock += 2;
  assert.ok(!(await works(app, token)));
});

test("a_refresh_token_stays_the_same_and_has_no_end", async (t) => {
  const app = await started(t);
  const { refresh_token: refresh } = app.tokens;
  for (const wait of [10, 3601, 400 * 24 * 3600]) {
    app.clock += wait;
    const next = good(await renew(app, refresh)) as Partial<Tokens>;
    assert.ok(next.refresh_token === undefined || next.refresh_token === refresh);
    assert.equal(next.expires_in, 3600);
    assert.ok(await works(app, next.access_token ?? ""));
  }
});

test("a_wrong_client_gets_invalid_client_and_changes_nothing", async (t) => {
  const app = await started(t);
  const { access_token: token, refresh_token } = app.tokens;
  for (const client of [
    { client_id: "other" },
    { client_secret: "other" },
    { client_secret: "" },
  ]) {
    const given = { grant_type: "refresh_token", refresh_token, ...client };
    denied(await app.form("/oauth/token", given), 401, "invalid_client");
    const taken = { token: refresh_token, ...client };
    denied(await app.form("/oauth/revoke", taken), 401, "invalid_client");
  }
  assert.ok(await works(app, token));
  good(await renew(app, refresh_token));
});

test("only_a_refresh_token_renews", async (t) => {
  const app = await started(t);
  for (const wrong of ["wrong", app.tokens.access_token]) {
    denied(await renew(app, wrong), 400, "invalid_grant");
  }
});

test("a_revoked_access_token_goes_alone", async (t) => {
  const app = await started(t);
  const first = await tokens(app);
  const second = good(await renew(app, first.refresh_token)) as Tokens;
  await revoke(app, first.access_token);
  assert.ok(!(await works(app, first.access_token)));
  assert.ok(await works(app, second.access_token));
  good(await renew(app, first.refresh_token));
});

test("a_revoked_refresh_token_takes_every_token_that_came_from_it", async (t) => {
  const app = await started(t);
  const first = await tokens(app);
  const second = good(await renew(app, first.refresh_token)) as Tokens;
  const third = good(await renew(app, first.refresh_token)) as Tokens;
  await revoke(app, first.refresh_token);
  for (const { access_token: token } of [first, second, third]) {
    assert.ok(!(await works(app, token)));
  }
  denied(await renew(app, first.refresh_token), 400, "invalid_grant");
  assert.ok(await works(app, app.tokens.access_token), "another sign-in stays");
  good(await renew(app, app.tokens.refresh_token));
  await revoke(app, first.refresh_token);
  await revoke(app, "never heard of");
});

test("sign_ins_and_revocations_are_kept_through_a_restart_and_a_reset", async (t) => {
  const app = await started(t);
  const [kept, half, gone] = [app.tokens, await tokens(app), await tokens(app)];
  await revoke(app, half.access_token);
  await revoke(app, gone.refresh_token);
  const code = await app.code(VERIFIER);
  await app.stop();
  await app.start();
  await app.reset();
  assert.ok(await works(app, kept.access_token));
  good(await renew(app, kept.refresh_token));
  assert.ok(!(await works(app, half.access_token)));
  good(await renew(app, half.refresh_token));
  assert.ok(!(await works(app, gone.access_token)));
  denied(await renew(app, gone.refresh_token), 400, "invalid_grant");
  good(await app.exchange(code, VERIFIER));
});

test("expire_tokens_ends_access_tokens_only", async (t) => {
  const app = await started(t);
  const other = await tokens(app);
  good(await app.happen("expire_tokens"));
  for (const one of [app.tokens, other]) {
    assert.ok(!(await works(app, one.access_token)));
    const next = good(await renew(app, one.refresh_token)) as Tokens;
    assert.ok(await works(app, next.access_token));
  }
});

test("revoke_sign_in_ends_everything_and_one_can_sign_in_again", async (t) => {
  const app = await started(t);
  const other = await tokens(app);
  const code = await app.code(VERIFIER);
  good(await app.happen("revoke_sign_in"));
  for (const one of [app.tokens, other]) {
    assert.ok(!(await works(app, one.access_token)));
    denied(await renew(app, one.refresh_token), 400, "invalid_grant");
  }
  denied(await app.exchange(code, VERIFIER), 400, "invalid_grant");
  await app.signIn();
  assert.ok(await works(app, app.tokens.access_token));
});
