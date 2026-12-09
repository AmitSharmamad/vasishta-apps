/** A given value against its shape; what does not fit is refused as malformed, with every fault. */

import type * as z from "zod";
import type { Draft } from "./chat.ts";
import { Refused } from "./errors.ts";

export function parse<Shape extends z.ZodType>(shape: Shape, given: unknown): z.output<Shape> {
  const read = shape.safeParse(given, { reportInput: true });
  if (read.success) return read.data;
  const faults = read.error.issues.map((issue) => {
    const missing = issue.code === "invalid_type" && issue.input === undefined;
    const where = issue.path.length > 0 ? `${issue.path.join(".")}: ` : "";
    return where + (missing ? "is missing" : issue.message);
  });
  throw new Refused("malformed", faults.join("; "));
}

/** Refuses a draft with two places or none; every way to write a message uses it. */
export function placed<Shape extends z.ZodType<Draft>>(shape: Shape): Shape {
  return shape
    .refine(({ to, thread }) => (to === undefined) !== (thread === undefined), {
      error: "give either to, for a new message, or thread, for a reply",
    })
    .refine((given) => given.thread !== undefined || given.also_in_conversation !== true, {
      error: "also_in_conversation is only for a reply; give thread",
    });
}
