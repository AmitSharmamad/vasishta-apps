/** Times are kept as UTC text to the second, such as 2027-03-22T08:00:00Z, so text order is time order. */

const DAY_AND_TIME = "2027-03-22T08:00:00".length;
const FIRST = "1971";
const LAST = "2999";

export function shown(milliseconds: number): string {
  return `${new Date(milliseconds).toISOString().slice(0, DAY_AND_TIME)}Z`;
}

export function later(time: string, seconds: number): string {
  return shown(Date.parse(time) + seconds * 1000);
}

/** The seconds from one time to another. */
export function between(start: string, end: string): number {
  return (Date.parse(end) - Date.parse(start)) / 1000;
}

/** An offset such as +02:00 in milliseconds; null when it is none. */
function offset(text: string): number | null {
  if (text === "Z") {
    return 0;
  }
  const minutes = Number(text.slice(1, 3)) * 60 + Number(text.slice(4));
  if (Number.isNaN(minutes)) {
    return null;
  }
  const sign = text.slice(0, 1);
  const written = `${sign}${shown(minutes * 60_000).slice(11, 16)}`;
  return (sign === "+" || sign === "-") && written === text
    ? Number(`${sign}1`) * minutes * 60_000
    : null;
}

/** A time with Z or an offset as UTC text; null when it is no real time of the years 1971 to 2998. */
export function parsed(text: string): string | null {
  const local = text.slice(0, DAY_AND_TIME);
  const milliseconds = Date.parse(`${local}Z`);
  if (Number.isNaN(milliseconds) || shown(milliseconds) !== `${local}Z`) {
    return null;
  }
  const away = offset(text.slice(DAY_AND_TIME));
  const time = away === null ? "" : shown(milliseconds - away);
  return time >= FIRST && time < LAST ? time : null;
}
