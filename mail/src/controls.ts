/** The test controls, on their own port: reset, time, changes, and what happens from outside. */

import { z } from "zod";

import { json, parsed, shaped, type Route } from "./http.ts";
import * as shapes from "./shapes.ts";
import type { SignIn } from "./signin.ts";
import type { Store } from "./store.ts";
import type { Sender } from "./webhooks.ts";

const Time = z.strictObject({ now: shapes.Moment });

const Happening = z.discriminatedUnion("name", [
  shapes.Arrival.extend({ name: z.literal("mail_arrives") }),
  z.strictObject({ name: z.literal("webhook_repeat") }),
  z.strictObject({
    name: z.literal("webhook_delay"),
    release: z.array(z.string()).optional(),
  }),
  z.strictObject({ name: z.literal("webhook_false") }),
  z.strictObject({ name: z.literal("expire_tokens") }),
  z.strictObject({ name: z.literal("revoke_sign_in") }),
]);

export function controls(store: Store, signin: SignIn, sender: Sender): Route[] {
  const health = (): object => ({ now: store.read((box) => box.state.now) });

  const happen = async (one: z.output<typeof Happening>): Promise<object> => {
    switch (one.name) {
      case "mail_arrives":
        return store.write((box) => box.arrive(one));
      case "webhook_repeat":
        await sender.repeat();
        break;
      case "webhook_delay":
        if (one.release) {
          sender.release(one.release);
        } else {
          sender.hold();
        }
        return { held: sender.shown().held };
      case "webhook_false":
        await sender.false();
        break;
      case "expire_tokens":
        signin.expire();
        break;
      case "revoke_sign_in":
        signin.revokeAll();
        break;
    }
    return { done: one.name };
  };

  return [
    { method: "GET", path: "/health", act: () => json(health()) },
    {
      method: "POST",
      path: "/reset",
      act: (asked) => {
        store.reset(shaped(shapes.Data.optional(), parsed(asked)));
        sender.clear();
        return json(health());
      },
    },
    {
      method: "PUT",
      path: "/time",
      act: (asked) => {
        const { now } = shaped(Time, parsed(asked));
        store.write((box) => {
          box.forward(now);
        });
        return json(health());
      },
    },
    { method: "GET", path: "/changes", act: () => json({ changes: store.changes() }) },
    { method: "GET", path: "/deliveries", act: () => json(sender.shown()) },
    {
      method: "POST",
      path: "/happen",
      act: async (asked) => json(await happen(shaped(Happening, parsed(asked)))),
    },
  ];
}
