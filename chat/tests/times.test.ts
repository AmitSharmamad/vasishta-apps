/** Times are written one way and come back in UTC. */

import assert from "node:assert/strict";
import { test } from "node:test";
import { daysAfter, moment } from "../src/times.ts";

test("an offset is turned into UTC", () => {
  assert.equal(moment("2027-03-23T09:00:00+01:00", "t"), "2027-03-23T08:00:00Z");
  assert.equal(moment("2027-01-01T01:00:00+05:30", "t"), "2026-12-31T19:30:00Z");
  assert.equal(moment("2028-02-29T00:00:00Z", "t"), "2028-02-29T00:00:00Z");
  assert.equal(daysAfter("2027-03-22T08:00:00Z", 120), "2027-07-20T08:00:00Z");
});

test("anything else is refused", () => {
  const wrong = [
    "2027-03-23T09:00:00",
    "2027-03-23T09:00Z",
    "2027-03-23T09:00:00.5Z",
    "2027-03-23 09:00:00Z",
    "2027-03-23T09:00:00 01:00",
    "2027-02-29T09:00:00Z",
    "2027-04-31T09:00:00Z",
    "2027-03-23T24:00:00Z",
    "2027-03-23T09:60:00Z",
    "2027-03-23",
    "tomorrow",
    "",
  ];
  for (const given of wrong) {
    assert.throws(() => moment(given, "t"), { code: "bad_time" }, given);
  }
});
