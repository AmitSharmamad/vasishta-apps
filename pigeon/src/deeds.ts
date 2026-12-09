/** What contacts and the user do, by name: for /happen and for the history of the starting data. */

import { Refused } from "./errors.ts";
import type { Data, Deed, Happening } from "./forms.ts";
import { Phone, type State } from "./phone.ts";

/** Makes it happen, and gives the message or the call it was about. */
export function happen(phone: Phone, one: Happening): object {
  switch (one.is) {
    case "message": {
      const { contact_id, text, chat_id, answers_id } = one.with;
      return phone.message(phone.arrive(contact_id, text, chat_id, answers_id));
    }
    case "delivered":
    case "read":
      phone.receive(one.with.contact_id, one.with.message_id, one.is === "read");
      return phone.message(one.with.message_id);
    case "ring":
      return phone.ringUser(one.with.contact_id, one.with.kind, one.with.ring_seconds);
    case "cancel":
      return phone.cancel(one.with.contact_id);
    case "answer":
      return phone.answer(one.with.contact_id);
    case "decline":
      return phone.decline(one.with.contact_id);
    case "hang_up":
      return phone.hangUp(one.with.contact_id);
  }
}

function play(phone: Phone, one: Deed): void {
  switch (one.is) {
    case "send":
      phone.send(one.with.chat_id, one.with);
      break;
    case "delete":
      phone.delete(one.with.message_id);
      break;
    case "read_chat":
      phone.readChat(one.with.chat_id);
      break;
    case "call":
      phone.start(one.with.contact_id, one.with.kind);
      break;
    case "pick_up":
      phone.pickUp(one.with.call_id);
      break;
    case "turn_down":
      phone.turnDown(one.with.call_id);
      break;
    case "end":
      phone.end(one.with.call_id);
      break;
    default:
      happen(phone, one);
  }
}

/** The people and chats of the data, before anything was said. */
function empty(data: Data): State {
  const contacts = data.contacts.map((one, index) => ({ id: `con_${String(index + 1)}`, ...one }));
  const known = new Set(contacts.map((one) => one.id));
  for (const { name, contact_ids } of data.groups) {
    const { size } = new Set(contact_ids);
    if (size < 2 || size < contact_ids.length || !contact_ids.every((id) => known.has(id))) {
      throw new Refused("bad_data", `the group ${name} needs two or more contacts, each once`);
    }
  }
  const chats = [
    ...contacts.map(({ id, name }) => ({ kind: "direct" as const, name, contact_ids: [id] })),
    ...data.groups.map((one) => ({ kind: "group" as const, ...one })),
  ];
  return {
    now: data.history[0]?.at ?? data.now,
    user: data.user,
    contacts,
    chats: chats.map((one, index) => ({ id: `chat_${String(index + 1)}`, ...one })),
    messages: [],
    calls: [],
    position: 0,
    rings_out: null,
  };
}

/** The starting data, its history played by the rules, so that data which breaks one is refused. */
export function loaded(data: Data, clock: () => number): State {
  const phone = new Phone(empty(data), clock);
  for (const [index, { at, deed }] of data.history.entries()) {
    try {
      if (at > data.now) {
        throw new Refused("bad_time", `this is after now, which is ${data.now}`);
      }
      phone.forward(at);
      play(phone, deed);
    } catch (error) {
      if (error instanceof Refused) {
        throw new Refused("bad_data", `history.${String(index)} at ${at}: ${error.message}`);
      }
      throw error;
    }
  }
  phone.forward(data.now);
  return { ...phone.state, position: 0 };
}
