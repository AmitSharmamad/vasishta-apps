/** JSON as it comes in: UTF-8, no text with half a character, and not nested too deep. */

import { isUtf8 } from "node:buffer";

import { Refused } from "./errors.ts";

/** How many objects and lists may stand inside one another, the outermost counted. */
const MOST_LEVELS = 100;

/** Refuses half of a character, which could not be kept as it is, and what is too deep. */
function check(value: unknown, level = 1): void {
  if (typeof value === "string" && !value.isWellFormed()) {
    throw new Refused("malformed", "a text in it has half a character, such as \\ud83d alone");
  }
  if (typeof value === "object" && value !== null) {
    if (level > MOST_LEVELS) {
      const most = String(MOST_LEVELS);
      throw new Refused("malformed", `objects and lists may be nested ${most} levels deep at most`);
    }
    for (const [name, inner] of Object.entries(value)) {
      check(name);
      check(inner, level + 1);
    }
  }
}

function read(text: string): unknown {
  try {
    return JSON.parse(text);
  } catch {
    throw new Refused("malformed", "this is not JSON");
  }
}

export function parse(bytes: Buffer): unknown {
  if (!isUtf8(bytes)) {
    throw new Refused("malformed", "this is not UTF-8");
  }
  const value = read(bytes.toString());
  check(value);
  return value;
}
