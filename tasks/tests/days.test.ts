/** Days that exist, and working days around weekends and bank holidays. */
import assert from "node:assert/strict";
import test from "node:test";
import { isDay, isMoment, WorkingDays } from "../src/days.ts";
import { Refused } from "../src/errors.ts";

const days = new WorkingDays(["2027-03-26", "2027-03-29"]);

test("only a day that exists, written in full, is a day", () => {
  for (const day of ["2027-04-07", "2028-02-29", "0001-01-01", "9999-12-31"]) assert.ok(isDay(day));
  const wrong = ["2027-02-29", "2027-4-7", "07.04.2027", "", "0000-01-01", "+12027-01-01"];
  for (const day of wrong) assert.ok(!isDay(day), day);
});

test("only a UTC time with whole seconds is a moment", () => {
  assert.ok(isMoment("2027-03-22T08:00:00Z"));
  const wrong = ["2027-03-22T08:00:00", "2027-03-22T08:00:00.5Z", "2027-03-22T09:00:00+01:00"];
  for (const at of [...wrong, "2027-03-22", "2027-02-30T08:00:00Z"]) assert.ok(!isMoment(at), at);
});

test("counting skips weekends and bank holidays, from any day", () => {
  assert.equal(days.after("2027-03-22", 1), "2027-03-23");
  assert.equal(days.after("2027-03-25", 1), "2027-03-30");
  assert.equal(days.after("2027-03-27", 1), "2027-03-30");
  assert.equal(days.after("2027-04-21", 4), "2027-04-27");
});

test("a day off is refused with the working days around it", () => {
  assert.throws(
    () => {
      days.check("2027-03-28");
    },
    (error: Refused) => {
      assert.deepEqual(error.details, { before: "2027-03-25", after: "2027-03-30" });
      return error.code === "BAD_DATE";
    },
  );
  days.check("2028-12-29");
  for (const day of ["2025-12-31", "2029-01-01"]) {
    assert.throws(() => {
      days.check(day);
    }, Refused);
  }
  assert.throws(() => days.after("2028-12-29", 1), Refused);
});
