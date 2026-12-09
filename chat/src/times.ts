/** Moments, kept as UTC text to the second, so that they sort as text. */

import * as z from "zod";
import { Refused } from "./errors.ts";

const written = z.iso.datetime({ offset: true, precision: 0 });

export function shown(milliseconds: number): string {
  return `${new Date(milliseconds).toISOString().slice(0, 19)}Z`;
}

/** The UTC form of a time given with Z or an offset. */
export function moment(given: string, field: string): string {
  if (!written.safeParse(given).success) {
    throw new Refused(
      "bad_time",
      `${field}: '${given}' is not a date and time with an offset, like 2027-03-23T09:00:00+01:00 ` +
        "or 2027-03-23T08:00:00Z",
    );
  }
  return shown(Date.parse(given));
}

export function daysAfter(time: string, days: number): string {
  return shown(Date.parse(time) + days * 24 * 60 * 60 * 1000);
}
