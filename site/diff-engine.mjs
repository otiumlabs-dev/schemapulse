export function jsonType(v) {
  if (v === null) return "null";
  if (Array.isArray(v)) return "array";
  if (typeof v === "boolean") return "boolean";
  if (typeof v === "number") return Number.isInteger(v) ? "integer" : "number";
  if (typeof v === "string") return "string";
  if (typeof v === "object") return "object";
  return "unknown";
}

function mergeObjects(arr) {
  const merged = {};
  for (const el of arr) {
    if (el && typeof el === "object" && !Array.isArray(el)) {
      for (const [k, v] of Object.entries(el)) {
        if (!(k in merged) || merged[k] === null) {
          merged[k] = v;
        }
      }
    }
  }
  return merged;
}

function arraySignature(arr) {
  return [...new Set(arr.map(jsonType))].sort().join("|");
}

function compareNode(path, oldVal, newVal, out) {
  const ot = jsonType(oldVal);
  const nt = jsonType(newVal);

  if (ot !== nt) {
    if (nt === "null" && ot !== "null") {
      out.push({
        path,
        kind: "became_nullable",
        severity: "breaking",
        oldType: ot,
        newType: nt,
        message: `${path} changed from ${ot} to null`,
      });
      return;
    }
    if (ot === "null" && nt !== "null") {
      out.push({
        path,
        kind: "no_longer_nullable",
        severity: "non_breaking",
        oldType: ot,
        newType: nt,
        message: `${path} changed from null to ${nt}`,
      });
      return;
    }
    out.push({
      path,
      kind: "type_changed",
      severity: "breaking",
      oldType: ot,
      newType: nt,
      message: `${path} type changed from ${ot} to ${nt}`,
    });
    return;
  }

  if (ot === "object") {
    const keys = [...new Set([...Object.keys(oldVal), ...Object.keys(newVal)])].sort();
    for (const k of keys) {
      const childPath = `${path}.${k}`;
      const hasOld = Object.prototype.hasOwnProperty.call(oldVal, k);
      const hasNew = Object.prototype.hasOwnProperty.call(newVal, k);
      if (hasOld && !hasNew) {
        out.push({
          path: childPath,
          kind: "field_removed",
          severity: "breaking",
          oldType: jsonType(oldVal[k]),
          message: `Field removed: ${childPath} (was ${jsonType(oldVal[k])})`,
        });
      } else if (!hasOld && hasNew) {
        out.push({
          path: childPath,
          kind: "field_added",
          severity: "non_breaking",
          newType: jsonType(newVal[k]),
          message: `Field added: ${childPath} (${jsonType(newVal[k])})`,
        });
      } else {
        compareNode(childPath, oldVal[k], newVal[k], out);
      }
    }
    return;
  }

  if (ot === "array") {
    if (oldVal.length === 0 || newVal.length === 0) return;
    const oldSig = arraySignature(oldVal);
    const newSig = arraySignature(newVal);
    if (oldSig === "object" && newSig === "object") {
      compareNode(`${path}[]`, mergeObjects(oldVal), mergeObjects(newVal), out);
      return;
    }
    if (oldSig !== newSig) {
      out.push({
        path: `${path}[]`,
        kind: "array_item_changed",
        severity: "breaking",
        oldType: oldSig,
        newType: newSig,
        message: `${path} item type changed from ${oldSig} to ${newSig}`,
      });
    }
  }
}

export function compareSchemas(baseline, current) {
  const changes = [];
  compareNode("$", baseline, current, changes);
  changes.sort((a, b) => {
    if (a.severity !== b.severity) return a.severity === "breaking" ? -1 : 1;
    if (a.path !== b.path) return a.path.localeCompare(b.path);
    return a.kind.localeCompare(b.kind);
  });

  const breakingCount = changes.filter((c) => c.severity === "breaking").length;
  const nonBreakingCount = changes.length - breakingCount;
  return {
    breakingCount,
    nonBreakingCount,
    hasBreaking: breakingCount > 0,
    changes,
  };
}

function inferNode(v) {
  const t = jsonType(v);
  if (t === "object") {
    const props = {};
    const required = Object.keys(v).sort();
    for (const k of required) {
      props[k] = inferNode(v[k]);
    }
    return { type: "object", properties: props, required };
  }
  if (t === "array") {
    if (v.length === 0) return { type: "array" };
    if (jsonType(v[0]) === "object") {
      return { type: "array", items: inferNode(mergeObjects(v)) };
    }
    return { type: "array", items: inferNode(v[0]) };
  }
  return { type: t };
}

export function inferJsonSchema(value) {
  return {
    $schema: "https://json-schema.org/draft/2020-12/schema",
    ...inferNode(value),
  };
}

export function formatMarkdownReport(report) {
  if (report.changes.length === 0) {
    return "### SchemaPulse Diff Report\n\nNo schema changes detected.";
  }
  const lines = [
    "### SchemaPulse Diff Report",
    "",
    `- **Breaking changes**: ${report.breakingCount}`,
    `- **Non-breaking changes**: ${report.nonBreakingCount}`,
    "",
    "| Severity | Path | Change |",
    "| :--- | :--- | :--- |",
  ];
  for (const c of report.changes) {
    lines.push(`| ${c.severity === "breaking" ? "BREAKING" : "non-breaking"} | \`${c.path}\` | ${c.message} |`);
  }
  return lines.join("\n");
}
