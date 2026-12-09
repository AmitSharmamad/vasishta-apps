/** Who holds the sound and picture of the connected call at each end, and what they tell each other. */

import type { Client } from "./client.ts";
import { Refused } from "./errors.ts";
import type { Store } from "./store.ts";

type Side = "user" | "contact";

/** There is one call at a time, so there are two ends. Nothing of this is saved. */
export class Media {
  private ends: Partial<Record<Side, Client>> = {};
  private callId = "";
  /** Counts up each time both ends have to begin again. */
  private round = 0;

  constructor(store: Store) {
    const clear = (): void => {
      this.ends = {};
    };
    store.listeners.push({
      changed: (events) => {
        if (events.some((one) => one.type === "call_ended" && one.call.answered_at !== null)) {
          clear();
        }
      },
      reset: clear,
    });
  }

  take(side: Side, client: Client, callId: string): void {
    const holder = this.ends[side];
    if (holder && holder !== client) {
      const text = `another client holds the sound and picture of ${callId}; it has to leave first`;
      throw new Refused("media_taken", text);
    }
    this.ends[side] = client;
    this.callId = callId;
    const { user, contact } = this.ends;
    if (user && contact) {
      this.round += 1;
      const ready = { type: "media_ready", call_id: callId, round: this.round };
      user.send({ ...ready, offer: true });
      contact.send({ ...ready, offer: false });
    }
  }

  signal(side: Side, client: Client, round: number, signal: object): void {
    const other = this.ends[side === "user" ? "contact" : "user"];
    if (this.ends[side] !== client || !other || round !== this.round) {
      const text = "you don't hold this end, the other end is gone, or the round is over";
      throw new Refused("no_media", `${text}; wait for media_ready and use its round`);
    }
    other.send({ type: "signal", call_id: this.callId, round, signal });
  }

  /** The client gives up the end it holds, if any. */
  leave(client: Client): void {
    const { user, contact } = this.ends;
    if (client === user || client === contact) {
      const other = client === user ? contact : user;
      this.ends = client === user ? { ...(contact && { contact }) } : { ...(user && { user }) };
      other?.send({ type: "media_gone", call_id: this.callId });
    }
  }
}
