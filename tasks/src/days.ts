/** Days as texts like 2027-04-07, so that they compare in order, and the working days in Berlin. */
import { Refused } from "./errors.ts";

export const FIRST_DAY = "2026-01-01";
export const LAST_DAY = "2028-12-31";
const DAY_MS = 86_400_000;

/** From the year 1 to 9999, since Postgres knows no year 0. */
export function isDay(text: string): boolean {
  if (text.length !== 10 || text < "0001") return false;
  const at = Date.parse(`${text}T00:00:00Z`);
  return !Number.isNaN(at) && new Date(at).toISOString() === `${text}T00:00:00.000Z`;
}

/** A UTC time with whole seconds, such as 2027-03-22T08:00:00Z, in the same years. */
export function isMoment(text: string): boolean {
  if (!isDay(text.slice(0, 10))) return false;
  const at = Date.parse(text);
  return !Number.isNaN(at) && shown(new Date(at)) === text;
}

export function shown(at: Date): string {
  return `${at.toISOString().slice(0, 19)}Z`;
}

function shifted(day: string, by: number): string {
  return new Date(Date.parse(`${day}T00:00:00Z`) + by * DAY_MS).toISOString().slice(0, 10);
}

export class WorkingDays {
  readonly holidays: ReadonlySet<string>;

  constructor(holidays: Iterable<string>) {
    this.holidays = new Set(holidays);
  }

  has(day: string): boolean {
    const weekday = new Date(`${day}T00:00:00Z`).getUTCDay();
    return weekday !== 0 && weekday !== 6 && !this.holidays.has(day);
  }

  /** The next working day in a direction, or null past the days the app knows. */
  next(day: string, by: 1 | -1): string | null {
    let found = shifted(day, by);
    while (!this.has(found)) found = shifted(found, by);
    return found < FIRST_DAY || found > LAST_DAY ? null : found;
  }

  after(day: string, count: number): string {
    let found = day;
    for (let left = count; left > 0; left -= 1) {
      const next = this.next(found, 1);
      if (next === null) {
        throw new Refused(
          "BAD_DATE",
          `a due date would move past ${LAST_DAY}, the last day allowed`,
        );
      }
      found = next;
    }
    return found;
  }

  check(day: string): void {
    if (day < FIRST_DAY || day > LAST_DAY) {
      throw new Refused("BAD_DATE", `${day} is not from ${FIRST_DAY} to ${LAST_DAY}`);
    }
    if (!this.has(day)) {
      const [before, after] = [this.next(day, -1), this.next(day, 1)];
      const near = [before, after].filter((one) => one !== null).join(" or ");
      throw new Refused(
        "BAD_DATE",
        `${day} is a weekend or a bank holiday in Berlin; give a working day, such as ${near}`,
        { before, after },
      );
    }
  }
}
