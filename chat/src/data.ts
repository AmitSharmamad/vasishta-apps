/** Starting data, played in the order of its times through the rules, so a break of one is refused. */

import * as z from "zod";
import {
  cancel,
  counted,
  edit,
  forward,
  join,
  personWith,
  react,
  remove,
  schedule,
  send,
} from "./chat.ts";
import type { Draft } from "./chat.ts";
import { Refused } from "./errors.ts";
import { parse, placed } from "./parse.ts";
import { EMOJI, person } from "./shapes.ts";
import type { State } from "./shapes.ts";
import { moment } from "./times.ts";

const draft = {
  at: z.string(),
  /** A channel's name or a person's email. */
  to: z.string().optional(),
  /** The `key` of an earlier message in the data. */
  thread: z.string().optional(),
  text: z.string(),
  also_in_conversation: z.boolean().optional(),
};

const shape = z.strictObject({
  now: z.string(),
  user: z.string(),
  people: z.array(person),
  channels: z.array(
    z.strictObject({
      name: z.string().min(1),
      topic: z.string(),
      members: z.array(z.string()),
      /** Members until everything is played, who then leave. */
      left: z.array(z.string()).default([]),
    }),
  ),
  messages: z.array(
    placed(
      z.strictObject({
        ...draft,
        person: z.string(),
        key: z.string().optional(),
        edits: z.array(z.strictObject({ at: z.string(), text: z.string() })).default([]),
        deleted_at: z.string().optional(),
        reactions: z.partialRecord(z.enum(EMOJI), z.array(z.string())).default({}),
      }),
    ),
  ),
  scheduled: z.array(
    placed(z.strictObject({ ...draft, send_at: z.string(), cancelled_at: z.string().optional() })),
  ),
});

type Data = z.output<typeof shape>;

interface Action {
  at: string;
  act: () => void;
}

function wrong(message: string): Refused {
  return new Refused("malformed", `the data: ${message}`);
}

function once(values: string[], what: string): void {
  const twice = values.find((value, index) => values.indexOf(value) !== index);
  if (twice !== undefined) throw wrong(`${what} '${twice}' is there twice`);
}

function isTimeZone(name: string): boolean {
  try {
    return new Intl.DateTimeFormat("en", { timeZone: name }).resolvedOptions().timeZone !== "";
  } catch {
    return false;
  }
}

function checkPeople(data: Data): void {
  const emails = data.people.map((one) => one.email);
  once(
    emails.map((email) => email.slice(0, email.indexOf("@")).toLowerCase()),
    "the mention name",
  );
  once(
    data.channels.map((one) => one.name),
    "the channel",
  );
  for (const { name, members, left } of data.channels) {
    once([...members, ...left], `in ${name}, the member`);
  }
  const named = [data.user, ...data.channels.flatMap((one) => [...one.members, ...one.left])];
  const unknown = named.find((email) => !emails.includes(email));
  if (unknown !== undefined) throw wrong(`'${unknown}' is none of the people`);
  const zone = data.people.find((one) => !isTimeZone(one.time_zone))?.time_zone;
  if (zone !== undefined) throw wrong(`'${zone}' is no time zone`);
}

function empty(data: Data): State {
  const state: State = {
    now: "",
    user: data.user,
    people: data.people,
    conversations: [],
    messages: [],
    scheduled: [],
    webhooks: [],
    deliveries: [],
    holding: false,
    counts: {},
  };
  state.conversations = data.channels.map(({ name, topic, members, left }) => ({
    id: counted(state, "ch"),
    kind: "channel",
    name,
    topic,
    members: [...members, ...left],
  }));
  return state;
}

export function loaded(given: unknown): State {
  const data = parse(shape, given);
  checkPeople(data);
  const state = empty(data);
  /** The id each key got, filled while the messages are played. */
  const ids = new Map<string, string>();
  once(
    data.messages.flatMap((one) => one.key ?? []),
    "the key",
  );

  function idOf(key: string): string {
    const id = ids.get(key);
    if (id === undefined) throw wrong(`no message with the key '${key}' comes before its use`);
    return id;
  }

  function named({ to, thread, text, also_in_conversation }: Draft): Draft {
    if (thread !== undefined) return { thread: idOf(thread), text, also_in_conversation };
    const channel = state.conversations.find((one) => one.kind === "channel" && one.name === to);
    return { to: channel?.id ?? to, text, also_in_conversation };
  }

  const actions: Action[] = [];
  const reactions: (() => void)[] = [];
  for (const one of data.messages) {
    const { email: author } = personWith(state, one.person);
    let id = "";
    const sending = (): void => {
      id = send(state, author, named(one)).id;
      if (one.key !== undefined) ids.set(one.key, id);
    };
    actions.push({ at: moment(one.at, "at"), act: sending });
    for (const { at, text } of one.edits) {
      actions.push({ at: moment(at, "at"), act: () => edit(state, author, id, text) });
    }
    if (one.deleted_at !== undefined) {
      const at = moment(one.deleted_at, "deleted_at");
      actions.push({
        at,
        act: () => {
          remove(state, author, id);
        },
      });
    }
    for (const emoji of EMOJI) {
      for (const email of one.reactions[emoji] ?? []) {
        reactions.push(() => react(state, email, id, { emoji, reacted: true }));
      }
    }
  }
  for (const one of data.scheduled) {
    let id = "";
    const scheduling = (): void => {
      id = schedule(state, { ...named(one), send_at: one.send_at }).id;
    };
    actions.push({ at: moment(one.at, "at"), act: scheduling });
    if (one.cancelled_at !== undefined) {
      actions.push({ at: moment(one.cancelled_at, "cancelled_at"), act: () => cancel(state, id) });
    }
  }

  for (const { at, act } of actions.sort(
    (one, other) => Date.parse(one.at) - Date.parse(other.at),
  )) {
    forward(state, at);
    act();
  }
  forward(state, moment(data.now, "now"));
  for (const act of reactions) act();
  for (const [index, { left }] of data.channels.entries()) {
    for (const email of left) join(state, email, `ch_${index + 1}`, false);
  }
  return state;
}
