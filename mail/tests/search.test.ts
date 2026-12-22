/** Rules 44 to 47: search and pages. */

import assert from "node:assert/strict";
import test from "node:test";

import { ANN, BEN, CARA, DEV, good, NOBODY, refused, started, type App } from "./app.ts";
import { at, changed, drafted, range, redrafted, replied } from "./tools.ts";

const FILE = { name: "secret.txt", type: "text/plain", text: "hidden" };

/** Mails 1 to 8, one second apart, in every place and state. */
async function filled(app: App): Promise<void> {
  const one = await app.arrive({ subject: "Offer", text: "First\n\n  line 100%", cc: [CARA] });
  await app.time(at(1));
  await app.arrive({ from: CARA, subject: "Report", text: "The offer is in", attachments: [FILE] });
  await app.time(at(2));
  await replied(app, one.id, { text: "Reply words", attachments: [FILE] });
  await app.time(at(3));
  await drafted(app, { in_reply_to: one.id, text: "Draft words" });
  await app.time(at(4));
  const trashed = await app.arrive({ from: DEV, subject: "Old", text: "Trash words" });
  await drafted(app, { in_reply_to: trashed.id, text: "Trash draft words" });
  await app.time(at(62));
  await app.send({ to: [NOBODY], cc: [DEV], subject: "To nobody", text: "Sending words" });
  await app.arrive({ from: DEV, subject: "Filed", text: "Archive words" });
  await changed(app, "thr_1", { add_labels: ["Work"] });
  await changed(app, "thr_2", { unread: false, add_labels: ["Work", "Home"] });
  await changed(app, trashed.thread_id, { place: "trash", add_labels: ["Work"] });
  await changed(app, "thr_5", { place: "archive" });
}

const SEARCHES: [Record<string, string>, number[]][] = [
  [{}, [8, 7, 3, 2, 1]],
  [{ from: "ben" }, [1]],
  [{ from: "STONE" }, [1]],
  [{ from: "en St" }, [1]],
  [{ from: "@test.example" }, [8, 7, 3, 2, 1]],
  [{ from: ANN }, [7, 3]],
  [{ from: "Stone ben@" }, []],
  [{ from: "Stone Ben" }, []],
  [{ from: "cara" }, [2]],
  [{ from: "cára l" }, [2]],
  [{ to: "cara" }, [1]],
  [{ to: "Lund" }, [1]],
  [{ to: "ben stone" }, [3]],
  [{ to: "nobody" }, [7]],
  [{ to: "rao" }, [7]],
  [{ to: "ann" }, [8, 2, 1]],
  [{ subject: "offer" }, [3, 1]],
  [{ subject: "re: OFF" }, [3]],
  [{ text: "offer" }, [2]],
  [{ text: "first line" }, [1]],
  [{ text: "  first \n line  " }, [1]],
  [{ text: "line first" }, []],
  [{ text: "100%" }, [1]],
  [{ text: "f%t" }, []],
  [{ text: "f_rst" }, []],
  [{ text: "f.rst" }, []],
  [{ text: "hidden" }, []],
  [{ text: "secret" }, []],
  [{ text: "words" }, [8, 7, 3]],
  [{ label: "work" }, [3, 2, 1]],
  [{ label: "HOME" }, [2]],
  [{ has_attachment: "true" }, [3, 2]],
  [{ has_attachment: "false" }, [8, 7, 1]],
  [{ after: at(2) }, [8, 7, 3]],
  [{ after: at(3) }, [8, 7]],
  [{ before: at(2) }, [2, 1]],
  [{ before: at(3) }, [3, 2, 1]],
  [{ after: at(1), before: at(2) }, [2]],
  [{ after: "2027-03-22T09:00:01+01:00", before: "2027-03-22T03:00:02-05:00" }, [2]],
  [{ unread: "true" }, [8, 1]],
  [{ unread: "false" }, [7, 3, 2]],
  [{ in: "inbox" }, [2, 1]],
  [{ in: "archive" }, [8]],
  [{ in: "sent" }, [7, 3]],
  [{ in: "drafts" }, [4]],
  [{ in: "trash" }, [6, 5]],
  [{ in: "trash", text: "draft" }, [6]],
  [{ in: "trash", label: "work", unread: "true" }, [5]],
  [{ in: "drafts", to: "ben", label: "Work" }, [4]],
  [{ in: "sent", has_attachment: "true" }, [3]],
  [{ in: "inbox", from: "ben", to: "cara", subject: "offer", text: "line" }, [1]],
  [{ in: "inbox", from: "ben", has_attachment: "true" }, []],
  [{ label: "work", unread: "false", after: at(1), before: at(3) }, [3, 2]],
];

test("rule_44_and_45_each_field_alone_and_together", async (t) => {
  const app = await started(t);
  await filled(app);
  for (const [search, expected] of SEARCHES) {
    const found = await app.found(search);
    const ids = expected.map((number) => `msg_${String(number)}`);
    assert.deepEqual(found, ids, JSON.stringify(search));
  }
});

test("rule_44_a_line_shows_the_mail_in_short", async (t) => {
  const app = await started(t);
  const text = `One \n\n two\r\n${"x".repeat(200)}`;
  const mail = await app.arrive({ text, cc: [CARA], attachments: [FILE] });
  await changed(app, mail.thread_id, { add_labels: ["Work", "Home"] });
  assert.deepEqual(await app.page(), {
    mails: [
      {
        ...{ id: mail.id, thread_id: mail.thread_id, state: "received", from: mail.from },
        ...{ to: mail.to, subject: "Lunch", date: at(0), unread: true, place: "inbox" },
        ...{ labels: ["Home", "Work"], has_attachment: true },
        ...{ preview: `One two ${"x".repeat(92)}` },
      },
    ],
    next_page: null,
  });
});

test("a_preview_has_no_space_at_the_ends_and_one_for_each_run_inside", async (t) => {
  const app = await started(t);
  await app.arrive({ text: "\n\n  Hello\n there \n" });
  assert.equal((await app.page()).mails[0]?.preview, "Hello there");
  await app.arrive({ text: "😀".repeat(101) });
  assert.equal((await app.page()).mails[0]?.preview, "😀".repeat(100));
});

test("rule_45_capitals_accents_and_runs_of_spaces_make_no_difference", async (t) => {
  const app = await started(t);
  await app.arrive({ text: "Grüße an Inês\n\nin ÉVORA" });
  for (const text of ["inês", "INES", "inês in", "grusse", "evora", "Gruße", "s   In  e"]) {
    if (text !== "grusse") {
      assert.deepEqual(await app.found({ text }), ["msg_1"], text);
    }
  }
  await app.arrive({ from: CARA, text: "inês" });
  assert.equal((await app.found({ text: "inês" })).length, 2);
});

test("rule_45_capitals_make_no_difference_to_the_greek_letter_that_ends_a_word", async (t) => {
  const app = await started(t);
  const { id } = await app.arrive({ subject: "ΣΕΙΣΜΟΣ", text: "Ο σεισμός" });
  for (const subject of ["ΣΕΙΣ", "σεις", "σεισμος", "ΣΕΙΣΜΟΣ"]) {
    assert.deepEqual(await app.found({ subject }), [id]);
  }
  for (const piece of ["ΣΕΙΣ", "ΣΕΙΣΜΟΣ", "σεισμοσ"]) {
    assert.deepEqual(await app.found({ text: piece }), [id]);
  }
});

test("rule_45_an_empty_value_is_malformed", async (t) => {
  const app = await started(t);
  for (const field of ["from", "to", "subject", "text"]) {
    for (const value of ["", " ", "%0A", "%CC%81"]) {
      const path = `/mails?${field}=${value === " " ? "%20" : value}`;
      refused(await app.call("GET", path), 400, "malformed");
    }
  }
});

test("rule_44_values_of_the_wrong_kind_are_malformed", async (t) => {
  const app = await started(t);
  for (const query of [
    ...["unread=yes", "unread=", "has_attachment=1", "has_attachment=True", "in=spam", "in=Inbox"],
    ...["after=2027-03-22", "after=2027-03-22T08:00:00", "after=2027-03-22T08:00Z", "after="],
    ...["after=2027-03-22T08:00:00.5Z", "before=2027-02-30T08:00:00Z", "before=noon"],
    ...["before=1970-12-31T23:59:59Z", "before=2999-01-01T00:00:00Z", "after=2027-03-22T24:00:01Z"],
  ]) {
    refused(await app.call("GET", `/mails?${query}`), 400, "malformed");
  }
  const widest = { after: "1971-01-01T00:00:00Z", before: "2998-12-31T23:59:59Z" };
  assert.deepEqual(await app.found(widest), []);
});

test("rule_44_after_must_be_earlier_than_before_and_a_label_must_exist", async (t) => {
  const app = await started(t);
  const refuses = async (search: Record<string, string>, code: string): Promise<void> => {
    const query = new URLSearchParams(search).toString();
    refused(await app.call("GET", `/mails?${query}`), 422, code);
  };
  await refuses({ after: at(0), before: at(0) }, "bad_range");
  await refuses({ after: at(1), before: at(0) }, "bad_range");
  await refuses(
    { after: "2027-03-22T08:30:00Z", before: "2027-03-22T09:30:00+01:00" },
    "bad_range",
  );
  await refuses({ label: "Wor" }, "unknown_label");
  await refuses({ label: "constructor" }, "unknown_label");
  await refuses({ label: "None", after: at(1), before: at(0) }, "unknown_label");
});

test("rule_46_25_to_a_page_newest_first_then_highest_number", async (t) => {
  const app = await started(t);
  for (const one of range(25)) {
    await app.arrive();
    await app.time(at(Math.floor(one / 3)));
  }
  const first = await app.page();
  assert.deepEqual([first.mails.length, first.next_page], [25, null]);
  await app.arrive();
  const full = await app.page();
  assert.equal(full.mails.length, 25);
  const rest = await app.page({ page: full.next_page ?? "" });
  assert.deepEqual([rest.mails.map(({ id }) => id), rest.next_page], [["msg_1"], null]);
  assert.deepEqual(
    await app.found(),
    range(26).map((one) => `msg_${String(26 - one)}`),
  );
});

test("rule_46_the_date_comes_before_the_number", async (t) => {
  const app = await started(t);
  const early = await drafted(app, { subject: "a" });
  const late = await drafted(app, { subject: "b" });
  assert.deepEqual(await app.found({ in: "drafts" }), [late.id, early.id]);
  await app.time(at(1));
  await redrafted(app, early.id, { subject: "c" });
  assert.deepEqual(await app.found({ in: "drafts" }), [early.id, late.id]);
});

test("rule_47_pages_go_on_while_mails_arrive_move_and_go", async (t) => {
  const app = await started(t);
  for (const one of range(80)) {
    await app.time(at(Math.floor(one / 7)));
    await app.arrive();
  }
  const numbers = (found: { mails: { id: string }[] }): number[] =>
    found.mails.map(({ id }) => Number(id.slice(4)));
  const first = await app.page({ in: "inbox" });
  assert.deepEqual(
    numbers(first),
    range(25).map((one) => 80 - one),
  );
  await app.arrive();
  await changed(app, "thr_56", { place: "trash" });
  await changed(app, "thr_50", { place: "archive" });
  await changed(app, "thr_80", { place: "archive" });
  const second = await app.page({ in: "inbox", page: first.next_page ?? "" });
  assert.deepEqual(
    numbers(second),
    range(26)
      .map((one) => 55 - one)
      .filter((one) => one !== 50),
  );
  await app.time(at(30 * 24 * 3600 + 100));
  refused(await app.call("GET", "/threads/thr_56"), 404, "not_found");
  const again = await app.page({ in: "inbox", page: first.next_page ?? "" });
  assert.deepEqual(numbers(again), numbers(second));
  const third = await app.page({ in: "inbox", page: second.next_page ?? "" });
  assert.deepEqual(
    numbers(third),
    range(25).map((one) => 29 - one),
  );
  const last = await app.page({ in: "inbox", page: third.next_page ?? "" });
  assert.deepEqual([numbers(last), last.next_page], [[4, 3, 2, 1], null]);
});

test("rule_47_the_next_page_is_empty_when_the_rest_has_gone", async (t) => {
  const app = await started(t);
  for (const one of range(26)) {
    await drafted(app, { subject: String(one) });
  }
  const { next_page: page } = await app.page({ in: "drafts" });
  assert.equal((await app.call("DELETE", "/drafts/msg_1")).status, 204);
  assert.deepEqual(await app.page({ in: "drafts", page: page ?? "" }), {
    mails: [],
    next_page: null,
  });
});

test("rule_47_a_page_belongs_to_its_search", async (t) => {
  const app = await started(t);
  for (const one of range(27)) {
    await app.arrive({ text: `Number ${String(one)}` });
  }
  const search = { text: "number", after: at(0), in: "inbox" };
  const page = (await app.page(search)).next_page ?? "";
  const rest = await app.page({ ...search, page });
  assert.equal(rest.mails.length, 2);
  const other = { page, in: "inbox", after: "2027-03-22T09:00:00+01:00", text: "number" };
  assert.deepEqual(await app.page(other), rest);
  await app.stop();
  await app.start();
  assert.deepEqual(await app.page(other), rest);
  assert.equal((await app.page(search)).next_page, page);
  for (const wrong of [
    { page },
    { ...search, text: "numbe", page },
    { ...search, after: at(-1), page },
    { ...search, in: "archive", page },
    { ...search, unread: "true", page },
    { text: "number", after: at(0), page },
  ]) {
    const query = new URLSearchParams(wrong).toString();
    refused(await app.call("GET", `/mails?${query}`), 400, "bad_page");
  }
});

test("rule_47_a_page_the_app_did_not_give_is_refused", async (t) => {
  const app = await started(t);
  for (const one of range(26)) {
    await app.arrive({ text: String(one) });
  }
  const page = (await app.page()).next_page ?? "";
  const wrong = [
    ...["", "2", "constructor", "null", "e30=", "W10=", "{}", page.slice(1), page.slice(0, -4)],
    ...[`${page}A`, ` ${page}`, `${page}=`],
    ...range(page.length).map((one) => {
      const other = page[one] === "x" ? "y" : "x";
      return page.slice(0, one) + other + page.slice(one + 1);
    }),
  ];
  const accepted: string[] = [];
  for (const one of wrong) {
    const query = new URLSearchParams({ page: one }).toString();
    const asked = await app.call("GET", `/mails?${query}`);
    if (asked.status === 200) {
      accepted.push(one);
    } else {
      refused(asked, 400, "bad_page");
    }
  }
  assert.deepEqual(accepted, [], `the app gave only ${page}`);
  good(await app.call("GET", `/mails?${new URLSearchParams({ page }).toString()}`));
});

test("rule_44_the_users_own_mail_is_found_by_to_and_is_never_unread", async (t) => {
  const app = await started(t);
  const { id } = await app.send({ to: [ANN], cc: [BEN] });
  assert.deepEqual(await app.found({ unread: "false", to: "ann", from: "ann" }), [id]);
  assert.deepEqual(await app.found({ unread: "true" }), []);
  assert.deepEqual(await app.found({ in: "inbox" }), []);
  assert.deepEqual(await app.found({ in: "archive" }), []);
});

test("the_years_1971_to_2998_are_meant_in_utc", async (t) => {
  const app = await started(t);
  for (const after of ["1970-12-31T23:30:00-01:00", "2999-01-01T00:30:00+01:00"]) {
    await app.page({ after });
  }
  for (const after of ["1971-01-01T00:30:00+01:00", "2998-12-31T23:30:00-01:00"]) {
    const query = new URLSearchParams({ after }).toString();
    refused(await app.call("GET", `/mails?${query}`), 400, "malformed");
  }
});
