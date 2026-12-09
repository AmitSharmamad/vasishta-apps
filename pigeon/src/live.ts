/** The user's WebSocket: everything that happens, in order, and acting on calls. */

import { deed, type Client, type Deed } from "./client.ts";
import { Refused } from "./errors.ts";
import { Kind, type Call } from "./forms.ts";
import { door, type Door } from "./http.ts";
import type { Media } from "./media.ts";
import type { Phone } from "./phone.ts";
import { anything, form, said, text, whole, written } from "./shapes.ts";
import type { SignIn } from "./signin.ts";
import type { Store } from "./store.ts";

export const Address = form(
  { ticket: said("From POST /live-ticket; it opens one connection within 30 seconds", text()) },
  {
    after: said(
      "The last position you have seen: every event after it is sent first. 0 gives all that " +
        "are kept. Leave it out to get only new events",
      written(whole(0)),
    ),
    reset_id: said(
      "The reset_id of the hello message, to give back with after: if the data was reset since, " +
        "the connection is refused as bad_position. Leave it out to skip this check",
      text(),
    ),
  },
);

const OfCall = form({ call_id: said("Such as call_12", text()) });

/** What a client that holds one end of the sound and picture passes on to the other. */
export const Signal = form({
  round: said("The one of the last media_ready", whole(1)),
  signal: said(
    "A WebRTC description or candidate, or any other JSON object; it is passed on as it is. " +
      "Objects and lists in it may be nested 99 levels deep at most, itself counted",
    anything,
  ),
});

export function deeds(store: Store, media: Media): Record<string, Deed> {
  const onCall = (summary: string, act: (phone: Phone, id: string) => Call): Deed =>
    deed(summary, OfCall, (_, { call_id }) => ({
      call: store.write((phone) => act(phone, call_id)),
    }));
  return {
    answer: onCall("Pick up an incoming call while it rings", (phone, id) => phone.pickUp(id)),
    decline: onCall("Decline an incoming call while it rings", (phone, id) => phone.turnDown(id)),
    end: onCall(
      "Hang up a connected call, or take back a call the user started that still rings",
      (phone, id) => phone.end(id),
    ),
    call: deed(
      "Ring a contact, when no other call rings or is connected. It is connected once " +
        "call_answered comes",
      form({ contact_id: said("Such as con_3, from GET /contacts", text()), kind: Kind }),
      (_, { contact_id, kind }) => ({
        call: store.write((phone) => phone.start(contact_id, kind)),
      }),
    ),
    take_media: deed(
      "Only for clients that play sound and show pictures: take the user's end of a connected " +
        "call. When the other end is there, media_ready comes, and again when it has to be set " +
        "up anew",
      OfCall,
      (client, { call_id }) => {
        const call = store.read((phone) => phone.connected(call_id));
        media.take("user", client, call_id);
        return { call };
      },
    ),
    signal: deed(
      "Only after take_media and media_ready: pass a WebRTC signal to the other end",
      Signal,
      (client, { round, signal }) => {
        media.signal("user", client, round, signal);
        return {};
      },
    ),
  };
}

export function live(store: Store, signin: SignIn, media: Media): Door {
  const clients = new Set<Client>();
  const all = deeds(store, media);
  store.listeners.push({
    changed: (events) => {
      for (const text of events.map((one) => JSON.stringify(one))) {
        for (const client of clients) {
          client.sendText(text);
        }
      }
    },
    reset: () => {
      for (const client of clients) {
        client.closeAfterReset();
      }
      clients.clear();
    },
  });

  /** Between the hello, what was missed and the first new event nothing else can run. */
  const enter = (client: Client, after: number | undefined): void => {
    const hello = store.read((phone) => {
      const { position, now, user } = phone.state;
      const { name, phone: number, time_zone } = user;
      return { position, now, user: { name, phone: number, time_zone }, call: phone.openCall() };
    });
    client.send({ type: "hello", reset_id: store.resetId(), ...hello });
    if (after !== undefined) {
      client.sendMissed(store.after(after));
    }
    clients.add(client);
    client.whenGone(() => {
      clients.delete(client);
      media.leave(client);
    });
    client.serve(all);
  };

  return door({
    path: "/live",
    query: Address,
    guard: (query) => {
      signin.checkTicket(new URLSearchParams(query).get("ticket") ?? "");
    },
    open: ({ query: { ticket, after, reset_id } }) => {
      const last = store.read((phone) => phone.state.position);
      const now = store.resetId();
      if ((reset_id ?? now) !== now || (after ?? 0) > last) {
        const text =
          `after or reset_id is not of the data as it is now, which is ${now} with the last ` +
          `position ${String(last)}; read everything again and connect without both`;
        throw new Refused("bad_position", text, { position: last, reset_id: now });
      }
      return (client) => {
        signin.use(ticket);
        enter(client, after);
      };
    },
  });
}
