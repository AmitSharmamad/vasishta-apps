/** Long lists, 30 at a time. A cursor holds the place of the last item shown, and for which call. */

import { createHash } from "node:crypto";
import { Refused } from "./errors.ts";

const SIZE = 30;

export interface Page<Item> {
  items: Item[];
  next_cursor: string | null;
}

/** A place in a list, which stays right when items before or after it come and go. */
type Place = [number, number];

function isAfter(place: Place, last: Place): boolean {
  return place[0] > last[0] || (place[0] === last[0] && place[1] > last[1]);
}

/** Proves that a cursor was given for this very call. */
function sealed(call: string, place: string): string {
  return createHash("sha256").update(`${call} ${place}`).digest("hex").slice(0, 16);
}

function written(call: string, place: Place): string {
  const text = place.join("_");
  return `${text}_${sealed(call, text)}`;
}

function read(call: string, cursor: string): Place {
  const [first = "", second = "", seal] = cursor.split("_");
  if (
    cursor !== `${first}_${second}_${seal ?? ""}` ||
    seal !== sealed(call, `${first}_${second}`)
  ) {
    throw new Refused(
      "bad_cursor",
      "this cursor is not from this call; use next_cursor of the page before, with the same other values",
    );
  }
  return [Number(first), Number(second)];
}

/** The number in an id: 12 in msg_12. */
export function number(id: string): number {
  return Number(id.slice(id.indexOf("_") + 1));
}

/** The next items; `placeOf` must go up along the list, and `call` names the call and its values. */
export function page<Item>(
  items: Item[],
  placeOf: (item: Item) => Place,
  call: string,
  cursor: string | undefined,
): Page<Item> {
  const last = cursor === undefined ? undefined : read(call, cursor);
  const left = last === undefined ? items : items.filter((one) => isAfter(placeOf(one), last));
  const shown = left.slice(0, SIZE);
  const end = shown.at(-1);
  const more = left.length > SIZE && end !== undefined;
  return { items: shown, next_cursor: more ? written(call, placeOf(end)) : null };
}
