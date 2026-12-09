/** Thousands of random steps over REST, both WebSockets and the controls, each against the model. */

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import type { Call, Message } from "../src/forms.ts";
import { App, good, type Reply, type Said, SMALL, type Socket } from "./app.ts";
import { later, Model, No } from "./model.ts";
import { allIds, calls, chats, events, page, take } from "./wire.ts";

const app = new App();
before(() => app.start());
after(() => app.end());

/** Numbers that look random and are the same for the same seed. */
class Dice {
  private state: number;

  constructor(seed: number) {
    this.state = seed;
  }

  below(end: number): number {
    this.state = (Math.imul(this.state, 1_103_515_245) + 12_345) & 0x7fffffff;
    return Math.floor((this.state / 0x80000000) * end);
  }

  one<Value>(...values: Value[]): Value {
    return values[this.below(values.length)] as Value;
  }
}

type Fields = Record<string, string | number>;
/** The names a step has on the user's WebSocket, and those of the contact's end. */
const LIVE: Record<string, string> = {
  pick_up: "answer",
  turn_down: "decline",
  end: "end",
  call: "call",
};
const ENDS = ["ring", "cancel", "answer", "decline", "hang_up"];

class Run {
  readonly model = new Model(SMALL);
  readonly dice: Dice;
  user!: Socket;
  ends = new Map<string, Socket>();
  heard = 0;

  constructor(seed: number) {
    this.dice = new Dice(seed);
  }

  async connect(): Promise<void> {
    this.user = (await app.live(this.heard)).client;
    for (const id of ["con_1", "con_2", "con_3"]) {
      this.ends.set(id, (await app.contact(id)).client);
    }
  }

  step(): [string, Fields] {
    const { dice, model } = this;
    const contact_id = dice.one("con_1", "con_2", "con_3");
    const chat_id = dice.one("chat_1", "chat_2", "chat_3", "chat_4", "chat_4");
    const recent = (many: number, of: number): string =>
      String(Math.max(0, many + 1 - dice.below(of)));
    const message_id = `msg_${recent(model.notes.length, 9)}`;
    const call_id = `call_${recent(model.calls.length, 3)}`;
    const kind = dice.one("voice", "video");
    const answers = dice.below(3) ? {} : { answers_id: message_id };
    const request = dice.below(3) ? {} : { request_id: dice.one("a", "b", "c", "d") };
    const text = dice.one("one", "two ö", "😀");
    const gone = model.notes.find((one) => one.id === message_id)?.deleted_at;
    const reached = gone ? "msg_0" : message_id;
    return dice.one<[string, Fields]>(
      ["send", { chat_id, text, ...answers, ...request }],
      ["send", { chat_id, text }],
      ["message", { contact_id, text, ...(dice.below(2) ? { chat_id } : {}), ...answers }],
      ["delivered", { contact_id, message_id: reached }],
      ["read", { contact_id, message_id: reached }],
      ["delete", { message_id }],
      ["read_chat", { chat_id }],
      [
        "ring",
        { contact_id, kind, ...(dice.below(2) ? { ring_seconds: dice.one(1, 60, 600) } : {}) },
      ],
      ["call", { contact_id, kind }],
      ["pick_up", { call_id }],
      ["turn_down", { call_id }],
      ["end", { call_id }],
      [dice.one("cancel", "answer", "decline", "hang_up"), { contact_id }],
      ["time", { more: dice.one(0, 1, 29, 30, 31, 1799, 3600) }],
      ["wait", { more: dice.one(1, 999, 29_000, 30_000, 600_000) }],
    );
  }

  /** Does the step in the app; a refusal gives its code alone. */
  async act(name: string, fields: Fields): Promise<unknown> {
    const { chat_id, message_id, contact_id, ...rest } = fields;
    const live = LIVE[name];
    if (live !== undefined) {
      return this.told(await this.user.ask(live, fields));
    }
    const end = this.ends.get(String(contact_id));
    if (ENDS.includes(name) && end && this.dice.below(2)) {
      return this.told(await end.ask(name, rest));
    }
    if (name === "send") {
      return this.given(await app.call("POST", `/chats/${String(chat_id)}/messages`, rest));
    }
    if (name === "read_chat") {
      return this.given(await app.call("POST", `/chats/${String(chat_id)}/read`));
    }
    if (name === "delete") {
      return this.given(await app.call("DELETE", `/messages/${String(message_id)}`));
    }
    return this.given(await app.happen(name, fields));
  }

  given({ status, text }: Reply): unknown {
    const body = JSON.parse(text) as { error?: { code: string }; people?: object };
    delete body.people;
    return status < 300 ? body : body.error?.code;
  }

  told({ ok, call, error }: Said): unknown {
    return ok ? call : error?.code;
  }

  async one(): Promise<void> {
    const [name, fields] = this.step();
    const { model } = this;
    const said = `${name} ${JSON.stringify(fields)}`;
    if (name === "time") {
      model.time(later(model.now, Number(fields["more"])));
      await app.time(model.now);
    } else if (name === "wait") {
      model.wait(Number(fields["more"]));
      app.wait(Number(fields["more"]) / 1000);
    } else {
      let expected: Message | Call | object;
      try {
        expected = model.act(name, fields);
      } catch (error) {
        assert.ok(error instanceof No);
        const code = await this.act(name, fields);
        assert.ok(
          error.codes.includes(String(code)),
          `${said}: ${error.message}, not ${String(code)}`,
        );
        return;
      }
      assert.deepEqual(await this.act(name, fields), expected, said);
    }
  }

  async check(): Promise<void> {
    const { model } = this;
    assert.deepEqual(await app.changes(), model.changes());
    assert.deepEqual(await chats(app), model.chats());
    const more = model.events.length - this.heard;
    assert.deepEqual(await take(this.user, more), model.events.slice(this.heard));
    this.heard = model.events.length;
    assert.equal((await chats(app)).length, 4);
    assert.ok(model.calls.filter((one) => one.state !== "ended").length <= 1);
  }

  async pages(): Promise<void> {
    const { model } = this;
    for (const { id } of model.rooms) {
      const all = model.of(id);
      const path = `/chats/${id}/messages`;
      assert.deepEqual((await page(app, path)).messages, all.slice(0, 50));
      assert.deepEqual(
        await allIds(app, path),
        all.map((one) => one.id),
      );
    }
    const hits = model.notes.filter((one) => one.text === "two ö").map((one) => one.id);
    assert.deepEqual(await allIds(app, "/messages?q=O%20TWO"), hits.toReversed());
    const list = await calls(app);
    assert.deepEqual(list.calls, model.calls.toReversed().slice(0, 50));
    assert.deepEqual(await events(app), model.events);
  }
}

async function play(seed: number, steps: number): Promise<string> {
  await app.reset();
  const run = new Run(seed);
  await run.connect();
  for (let step = 1; step <= steps; step += 1) {
    await run.one();
    await run.check();
    if (step % 50 === 0) {
      await run.pages();
    }
    if (step % 90 === 0) {
      await app.stop();
      await app.start();
      await run.connect();
      await run.check();
    }
  }
  assert.ok(run.model.calls.length > 5 && run.model.notes.length > 20);
  return JSON.stringify([await app.changes(), await events(app)]);
}

for (const seed of [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12]) {
  test(`always holds 1 to 7: 400 random steps from seed ${String(seed)} follow the rules`, async () => {
    await play(seed, 400);
  });
}

test("always holds 8: the same steps from the same start give the same data", async () => {
  assert.equal(await play(99, 300), await play(99, 300));
  assert.deepEqual(good(await app.call("GET", "/contacts")), {
    contacts: new Model(SMALL).contacts.map(({ id, name, phone, note, chat_id }) => {
      return { id, name, phone, note, chat_id };
    }),
  });
});
