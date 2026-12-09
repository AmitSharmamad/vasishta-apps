/** The inner parts on their own: times, words, shapes, and the two API files. */

import assert from "node:assert/strict";
import { test } from "node:test";

import fc from "fast-check";

import { messages } from "../src/asyncapi.ts";
import { live, deeds } from "../src/live.ts";
import { Media } from "../src/media.ts";
import { choice, filled, flag, form, oneOf, text, whole, written } from "../src/shapes.ts";
import { SignIn } from "../src/signin.ts";
import { Store } from "../src/store.ts";
import { plain, words } from "../src/text.ts";
import { parsed, shown } from "../src/times.ts";
import { SMALL } from "./app.ts";

const malformed = { code: "malformed" };

test("the same moment in every offset is one time", () => {
  const written = [
    "2027-03-22T08:00:00Z",
    "2027-03-22T09:00:00+01:00",
    "2027-03-22T00:30:00-07:30",
    "2027-03-23T07:59:00+23:59",
  ];
  assert.deepEqual([...new Set(written.map(parsed))], ["2027-03-22T08:00:00Z"]);
});

test("what is no exact time is none", () => {
  const wrong = [
    "",
    "2027-03-22",
    "2027-03-22T08:00",
    "2027-03-22T08:00:00",
    "2027-02-29T08:00:00Z",
    "2027-03-22T24:00:00Z",
    "2027-03-22T08:00:60Z",
    "2027-03-22 08:00:00Z",
    "2027-03-22T08:00:00z",
    "2027-03-22T08:00:00.5Z",
    "2027-03-22T08:00:00+1:00",
    "2027-03-22T08:00:00+24:00",
    "2027-03-22T08:00:00+01:60",
    "2027-03-22T08:00:00+0100",
    "2027-03-22T08:00:00 01:00",
    "+002027-03-22T08:00Z",
    "1970-12-31T23:59:59Z",
    "2999-01-01T00:00:00Z",
    "1971-01-01T00:00:00+00:01",
  ];
  assert.deepEqual(
    wrong.filter((one) => parsed(one) !== null),
    [],
  );
});

test("every time that is shown is read back, and no text breaks the reader", () => {
  const range = { min: Date.UTC(1971, 0), max: Date.UTC(2999, 0) - 1 };
  fc.assert(
    fc.property(fc.integer(range), (one) => {
      assert.equal(parsed(shown(one)), shown(one));
    }),
  );
  fc.assert(
    fc.property(fc.string({ unit: "binary" }), (end) => {
      parsed(end);
      parsed(`2027-03-22T08:00:00${end}`);
    }),
  );
});

test("words are cut at any white space and compared without capitals and accents", () => {
  assert.deepEqual(words(plain("  Ça  va,\n\tJOSÉ? ok ")), ["ca", "va,", "jose?", "ok"]);
  assert.deepEqual(words(" \n"), []);
});

test("a text is counted in characters, not in halves of them", () => {
  assert.equal(filled(2).read("😀😀", "x"), "😀😀");
  assert.throws(() => filled(2).read("😀😀😀", "x"), malformed);
  assert.throws(() => filled(2).read(" ", "x"), malformed);
});

test("values in an address are written in one way only", () => {
  const number = written(whole(0));
  assert.equal(number.read("12", "x"), 12);
  for (const wrong of ["", "012", "1.0", "1e1", "-1", " 1", "+1", "99999999999999999999", "true"]) {
    assert.throws(() => number.read(wrong, "x"), malformed, wrong);
  }
  assert.equal(written(flag).read("false", "x"), false);
  assert.throws(() => written(flag).read("False", "x"), malformed);
});

test("a form takes its own fields and no others, inherited names included", () => {
  const shape = form({ a: text() }, { b: choice("x", "y") });
  assert.deepEqual(shape.read({ a: "1", b: "y" }, "body"), { a: "1", b: "y" });
  for (const wrong of ['{"a":"1","toString":1}', '{"a":"1","__proto__":{}}', "{}", "[]", "null"]) {
    assert.throws(() => shape.read(JSON.parse(wrong), "body"), malformed, wrong);
  }
  const either = oneOf("name", { one: shape, two: form({}) });
  assert.deepEqual(either.read({ name: "two" }, "body"), { is: "two", with: {} });
  assert.throws(() => either.read({ name: "toString" }, "body"), malformed);
});

test("every example in the AsyncAPI file has the form it shows", () => {
  const store = new Store(":memory:", SMALL);
  const media = new Media(store);
  assert.equal(live(store, new SignIn("x"), media).path, "/live");
  const { sent, taken } = messages(deeds(store, media));
  for (const [name, { shape, example }] of Object.entries({ ...sent, ...taken })) {
    assert.deepEqual(shape.read(example, name), example);
  }
  store.close();
});
