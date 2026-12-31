import test from "node:test";
import assert from "node:assert/strict";
import { compareSchemas, inferJsonSchema, formatMarkdownReport } from "../site/diff-engine.mjs";

test("compareSchemas detects breaking and non-breaking changes", () => {
  const baseline = {
    id: "usr_1",
    amount: 100,
    status: "active",
    tags: ["pro"],
    meta: { region: "us-east-1" },
  };
  const current = {
    id: "usr_1",
    amount: "100",
    tags: [123],
    meta: { region: null, tier: "gold" },
    created_at: "2026-12-31T00:00:00Z",
  };

  const report = compareSchemas(baseline, current);
  assert.equal(report.hasBreaking, true);
  assert.equal(report.breakingCount, 4);
  assert.equal(report.nonBreakingCount, 2);

  const schema = inferJsonSchema(baseline);
  assert.equal(schema.$schema, "https://json-schema.org/draft/2020-12/schema");
  assert.equal(schema.type, "object");

  const md = formatMarkdownReport(report);
  assert.match(md, /BREAKING/);
  assert.match(md, /\$[.]status/);
});

test("compareSchemas handles nested object arrays and identical payloads", () => {
  const payload = { items: [{ id: 1, name: "a" }] };
  const same = compareSchemas(payload, payload);
  assert.equal(same.hasBreaking, false);
  assert.equal(same.changes.length, 0);

  const changed = compareSchemas(payload, { items: [{ id: "1", name: "a" }] });
  assert.equal(changed.breakingCount, 1);
  assert.equal(changed.changes[0].path, "$.items[].id");
});
