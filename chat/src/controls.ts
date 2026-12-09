/** The test controls, on their own port: reset, time, changes, and what happens from outside. */

import type { Server } from "node:http";
import * as z from "zod";
import * as chat from "./chat.ts";
import { Refused } from "./errors.ts";
import { server } from "./http.ts";
import { parse, placed } from "./parse.ts";
import { EMOJI } from "./shapes.ts";
import type { EventType, Person, ShownMessage, State } from "./shapes.ts";
import type { Store } from "./store.ts";
import { moment } from "./times.ts";
import { release, tell } from "./webhooks.ts";
import type { Sender, Told } from "./webhooks.ts";

const LARGEST = 20_000_000;

const happening = z.discriminatedUnion("name", [
  placed(
    z.strictObject({
      name: z.literal("message"),
      person: z.string(),
      to: z.string().optional(),
      thread: z.string().optional(),
      text: z.string(),
      also_in_conversation: z.boolean().optional(),
    }),
  ),
  z.strictObject({ name: z.literal("edit"), message: z.string(), text: z.string() }),
  z.strictObject({ name: z.literal("delete"), message: z.string() }),
  z.strictObject({
    name: z.literal("react"),
    person: z.string(),
    message: z.string(),
    emoji: z.enum(EMOJI),
    reacted: z.boolean().default(true),
  }),
  z.strictObject({
    name: z.literal("webhook_delay"),
    release: z
      .array(z.string())
      .refine((ids) => new Set(ids).size === ids.length, "names a delivery twice")
      .optional(),
  }),
  z.strictObject({
    name: z.enum(["webhook_repeat", "webhook_false", "revoke_sign_in", "restore_sign_in"]),
  }),
]);

type Happening = z.output<typeof happening>;

function other(state: State, given: string): Person {
  const person = chat.personWith(state, given);
  if (person.email === state.user) {
    throw new Refused("malformed", "this is for other people; the user acts through the API");
  }
  return person;
}

function shown(state: State, id: string): ShownMessage {
  return chat.showMessage(state, chat.found(state.messages, id, "message"));
}

/** Another person acts, by the same rules as the user, and the webhooks are told of it. */
function act(
  state: State,
  one: Extract<Happening, { name: "message" | "edit" | "delete" | "react" }>,
): object {
  const told = (type: EventType, more: Told): void => {
    tell(state, type, more);
  };
  if (one.name === "message") {
    const message = shown(state, chat.send(state, other(state, one.person).email, one).id);
    told("message.added", { message });
    return { message };
  }
  const before = shown(state, one.message);
  if (one.name === "react") {
    const { email: person, name: person_name } = other(state, one.person);
    const isNew = chat.react(state, person, one.message, one) && one.reacted;
    const message = shown(state, one.message);
    if (isNew && message.author === state.user) {
      told("reaction.added", { message, emoji: one.emoji, person, person_name });
    }
    return { message };
  }
  const { email: author } = other(state, before.author);
  if (one.name === "delete") {
    chat.remove(state, author, one.message);
    told("message.deleted", { message: before });
    return { done: one.name };
  }
  const isChanged = chat.edit(state, author, one.message, one.text);
  const message = shown(state, one.message);
  if (isChanged) told("message.edited", { message });
  return { message };
}

function held(state: State): string[] {
  return state.deliveries.filter((one) => one.status === "held").map((one) => one.id);
}

async function happen(store: Store, sender: Sender, one: Happening): Promise<object> {
  switch (one.name) {
    case "message":
    case "edit":
    case "delete":
    case "react": {
      const answer = store.write((state) => act(state, one));
      sender.wake();
      return answer;
    }
    case "webhook_delay": {
      const { release: named } = one;
      if (named === undefined) {
        store.write((state) => {
          state.holding = true;
        });
      } else {
        void sender.inOrder(store.write((state) => release(state, named)));
      }
      return { held: store.read(held) };
    }
    case "webhook_repeat":
      await sender.repeat();
      break;
    case "webhook_false":
      await sender.false();
      break;
    case "revoke_sign_in":
    case "restore_sign_in":
      store.revoke(one.name === "revoke_sign_in");
      break;
  }
  return { done: one.name };
}

function json(body: Buffer): unknown {
  try {
    return JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(body));
  } catch {
    throw new Refused("malformed", "the body is not JSON in UTF-8");
  }
}

export function controls(store: Store, sender: Sender): Server {
  const health = (): object => ({ now: store.read((state) => state.now) });
  return server(
    LARGEST,
    400,
    () => store.read((state) => state.now),
    ({ method, path, body }) => {
      if (body === null) throw new Refused("malformed", `the body is over ${LARGEST} bytes`);
      switch (`${method} ${path}`) {
        case "GET /health":
          return health();
        case "POST /reset":
          store.reset(body.length === 0 ? undefined : json(body));
          sender.clear();
          return health();
        case "PUT /time": {
          const { now } = parse(z.strictObject({ now: z.string() }), json(body));
          store.write((state) => {
            chat.forward(state, moment(now, "now"));
          });
          return health();
        }
        case "GET /changes":
          return { changes: store.changes() };
        case "GET /deliveries":
          return store.read((state) => ({ deliveries: state.deliveries, held: held(state) }));
        case "POST /happen":
          return happen(store, sender, parse(happening, json(body)));
        default:
          throw new Refused("not_found", `there is no ${method} ${path}`);
      }
    },
  );
}
