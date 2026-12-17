import assert from "node:assert/strict";
import test from "node:test";
import { createJiti } from "jiti";

const load = createJiti(import.meta.url);
const { activeMention, mentionSearch, mentionToken, selectedMentions } = load("./chat-mentions.ts");

test("mention trigger supports localized input and cursor placement without hijacking email", () => {
  assert.equal(activeMention("user@example.com", 16), null);
  assert.equal(activeMention("Selected @[Vulnerability#1 X]", 12), null);
  assert.deepEqual(activeMention("Go @Vulnerability and trailing text", 17), { start: 3, end: 17, query: "Vulnerability" });
  assert.equal(activeMention("@Vulnerability\nnext line", 15), null);
});

test("categories, aliases, IP and keyword search", () => {
  assert.equal(mentionSearch("").categories.length, 9);
  assert.equal(mentionSearch("vul").categories[0].kind, "finding");
  assert.equal(mentionSearch("Vulnerability").kind, "finding");
  assert.equal(mentionSearch("Vulnerability SQLInjection").query, "SQLInjection");
  assert.equal(mentionSearch("ip 192.0.2.1").kind, "ip");
  assert.equal(mentionSearch("API GET /api").query, "GET /api");
  assert.equal(mentionSearch("acme.com").kind, "");
});

test("tokens roundtrip labels and removing one reference preserves its neighbors", () => {
  const first = mentionToken({ kind: "finding", id: 12, label: "Title[1]\nDescription" });
  const second = mentionToken({ kind: "ip", id: 13, label: "192.0.2.1" });
  const value = `Analyze ${first} and ${second}`;
  const selected = selectedMentions(value);
  assert.equal(selected.length, 2);
  assert.equal(selected[0].label, "Vulnerability #12 · Title\uFF081\uFF09 Description");
  const next = value.slice(0, selected[0].start) + value.slice(selected[0].start + selected[0].token.length);
  assert.equal(selectedMentions(next)[0].token, second);
});
