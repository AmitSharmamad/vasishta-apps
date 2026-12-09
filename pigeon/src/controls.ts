/** The test controls, on their own port: reset, time, changes, and what happens from outside. */

import { contactDoor } from "./contact.ts";
import { happen } from "./deeds.ts";
import { Happening } from "./forms.ts";
import { route, type Serving } from "./http.ts";
import type { Media } from "./media.ts";
import { form, time, type Shape } from "./shapes.ts";
import type { Store } from "./store.ts";

/** Data for a reset, which the store itself reads; nothing means the app's own. */
const given: Shape<unknown> = { schema: {}, read: (data) => data };

export function controls(store: Store, media: Media): Pick<Serving, "routes" | "doors"> {
  const health = (): object => ({ now: store.read((phone) => phone.state.now) });
  return {
    doors: [contactDoor(store, media)],
    routes: [
      route({ method: "GET", path: "/health", act: health }),
      route({
        method: "POST",
        path: "/reset",
        body: given,
        act: ({ body }) => {
          store.reset(body);
          return health();
        },
      }),
      route({
        method: "PUT",
        path: "/time",
        body: form({ now: time }),
        act: ({ body }) => {
          store.write((phone) => {
            phone.forward(body.now);
          });
          return health();
        },
      }),
      route({ method: "GET", path: "/changes", act: () => ({ changes: store.changes() }) }),
      route({
        method: "POST",
        path: "/happen",
        body: Happening,
        act: ({ body }) => store.write((phone) => happen(phone, body)),
      }),
    ],
  };
}
