/** A contact's end of calls, on the test controls: a WebSocket that acts as that contact. */

import { deed, type Client, type Deed } from "./client.ts";
import { happen } from "./deeds.ts";
import { happenings, type Happening } from "./forms.ts";
import { door, type Door } from "./http.ts";
import { Signal } from "./live.ts";
import type { Media } from "./media.ts";
import { form } from "./shapes.ts";
import type { Store } from "./store.ts";

/** The happenings a contact can ask for here; the contact is the one connected. */
const ON_CALLS = ["ring", "cancel", "answer", "decline", "hang_up"] as const;

function deeds(store: Store, media: Media, contactId: string): Record<string, Deed> {
  const onCalls = ON_CALLS.map((name): [string, Deed] => {
    const { must, may } = happenings[name];
    const others = Object.entries(must).filter(([field]) => field !== "contact_id");
    const act = (_: Client, given: object): object => {
      const one = { is: name, with: { contact_id: contactId, ...given } } as Happening;
      return { call: store.write((phone) => happen(phone, one)) };
    };
    return [name, deed(name, form(Object.fromEntries(others), may), act)];
  });
  return {
    ...Object.fromEntries(onCalls),
    take_media: deed("take_media", form({}), (client) => {
      const call = store.read((phone) => phone.callWith(contactId, "connected"));
      media.take("contact", client, call.id);
      return { call };
    }),
    signal: deed("signal", Signal, (client, { round, signal }) => {
      media.signal("contact", client, round, signal);
      return {};
    }),
  };
}

export function contactDoor(store: Store, media: Media): Door {
  /** Each client, and the contact it acts as. */
  const clients = new Map<Client, string>();
  store.listeners.push({
    changed: (events) => {
      for (const event of events) {
        for (const [client, id] of clients) {
          if ("call" in event && event.call.contact_id === id) {
            client.send(event);
          }
        }
      }
    },
    reset: () => {
      for (const client of clients.keys()) {
        client.closeAfterReset();
      }
      clients.clear();
    },
  });
  return door({
    path: "/as/{id}",
    open: ({ id }) => {
      store.read((phone) => phone.contact(id));
      return (client) => {
        const hello = store.read((phone) => {
          const call = phone.openCall();
          return {
            now: phone.state.now,
            contact: phone.contacts().find((one) => one.id === id),
            call: call?.contact_id === id ? call : null,
          };
        });
        client.send({ type: "hello", ...hello });
        clients.set(client, id);
        client.whenGone(() => {
          clients.delete(client);
          media.leave(client);
        });
        client.serve(deeds(store, media, id));
      };
    },
  });
}
