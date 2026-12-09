/** Mentions, words, accents and lengths. */

import assert from "node:assert/strict";
import { test } from "node:test";
import { Refused } from "../src/errors.ts";
import { checked, mentions, plain, words } from "../src/text.ts";

const MAYA = "maya@halden.example";
const SAM = "sam@halden.example";
const SAMI = "sam.i@halden.example";

test("a mention stands alone", () => {
  for (const text of [
    "@maya",
    "(@maya)",
    "@Maya, hi",
    "@maya's",
    "so @MAYA.",
    "@@maya",
    "é @maya",
  ]) {
    assert.deepEqual(mentions(text, [MAYA, SAM]), [MAYA], text);
  }
  for (const text of ["maya", "@mayas", "@maya@halden.example", "x@maya", "é@maya", "7@maya"]) {
    assert.deepEqual(mentions(text, [MAYA, SAM]), [], text);
  }
  for (const text of [
    "@maya_",
    "@maya-x",
    "@maya2",
    "@mayaé",
    "@maya𐐨",
    "𐐨@maya",
    "@ maya",
    "@",
    "",
  ]) {
    assert.deepEqual(mentions(text, [MAYA, SAM]), [], text);
  }
});

test("each person is mentioned once, in order, by the longest name", () => {
  assert.deepEqual(mentions("@sam and @maya and @sam", [MAYA, SAM]), [SAM, MAYA]);
  assert.deepEqual(mentions("@sam.i", [SAM, SAMI]), [SAMI]);
  assert.deepEqual(mentions("@sam. I", [SAM, SAMI]), [SAM]);
});

test("accents and capital letters go, and white space of any kind splits", () => {
  assert.equal(plain("Atlântico INÊS ê"), "atlantico ines e");
  assert.deepEqual(["ΟΔΟΣ", "οδος", "οδοσ"].map(plain), ["οδοσ", "οδοσ", "οδοσ"]);
  assert.deepEqual(["Straße", "STRASSE", "STRAẞE"].map(plain), ["strasse", "strasse", "strasse"]);
  assert.deepEqual(words("  a\tb\n c  d "), ["a", "b", "c", "d"]);
  assert.deepEqual(words(" \n"), []);
});

test("a text has 1 to 4000 code points and not only white space", () => {
  checked("😀".repeat(4000));
  for (const text of ["😀".repeat(4001), "", " \n\t"]) {
    assert.throws(() => {
      checked(text);
    }, Refused);
  }
});
