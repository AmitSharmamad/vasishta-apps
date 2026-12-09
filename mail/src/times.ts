/** Times are kept as UTC text to the second, such as 2027-03-22T08:00:00Z, so text order is time order. */

export function shown(at: Date): string {
  return `${at.toISOString().slice(0, 19)}Z`;
}

export function later(time: string, seconds: number): string {
  return shown(new Date(Date.parse(time) + seconds * 1000));
}
