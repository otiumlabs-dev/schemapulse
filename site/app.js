import { compareSchemas, inferJsonSchema, formatMarkdownReport } from "./diff-engine.mjs";

const PRESETS = {
  breaking: {
    baseline: {
      id: "ord_1001",
      amount: 4200,
      currency: "USD",
      status: "paid",
      customer: { id: "cus_42", region: "us-east-1" },
      tags: ["priority"],
    },
    current: {
      id: "ord_1001",
      amount: "4200",
      currency: "USD",
      customer: { id: "cus_42", region: null, tier: "pro" },
      tags: [101],
      paid_at: "2026-12-31T12:00:00Z",
    },
  },
  payments: {
    baseline: {
      event: "invoice.paid",
      data: { invoice_id: "in_123", subtotal: 1900, tax: 190, paid: true },
    },
    current: {
      event: "invoice.paid",
      data: { invoice_id: "in_123", subtotal: 1900, paid: true, receipt_url: "https://example.com/r/123" },
    },
  },
  llm: {
    baseline: {
      id: "resp_1",
      model: "model-v1",
      usage: { input_tokens: 1200, cached_tokens: 600, output_tokens: 340 },
      choices: [{ finish_reason: "stop", text: "Hello" }],
    },
    current: {
      id: "resp_1",
      model: "model-v2",
      usage: { input_tokens: 1200, output_tokens: 340, reasoning_tokens: 80 },
      choices: [{ finish_reason: "stop", text: "Hello" }],
    },
  },
};

const baselineEl = document.getElementById("baseline-input");
const currentEl = document.getElementById("current-input");
const errorBox = document.getElementById("error-box");
const statusEl = document.getElementById("stat-status");
const breakingEl = document.getElementById("stat-breaking");
const nonBreakingEl = document.getElementById("stat-nonbreaking");
const changesList = document.getElementById("changes-list");
const schemaOut = document.getElementById("schema-output");
const copyStatus = document.getElementById("copy-status");

let lastReport = null;
let lastSchemaText = "";

function setPreset(name) {
  const p = PRESETS[name] || PRESETS.breaking;
  baselineEl.value = JSON.stringify(p.baseline, null, 2);
  currentEl.value = JSON.stringify(p.current, null, 2);
  runDiff();
}

function showError(msg) {
  errorBox.textContent = msg;
  errorBox.hidden = false;
}

function clearError() {
  errorBox.textContent = "";
  errorBox.hidden = true;
}

function runDiff() {
  clearError();
  let baseline;
  let current;
  try {
    baseline = JSON.parse(baselineEl.value);
  } catch (err) {
    showError(`Invalid Baseline JSON: ${err.message}`);
    return;
  }
  try {
    current = JSON.parse(currentEl.value);
  } catch (err) {
    showError(`Invalid Current JSON: ${err.message}`);
    return;
  }

  lastReport = compareSchemas(baseline, current);
  const inferred = inferJsonSchema(current);
  lastSchemaText = JSON.stringify(inferred, null, 2);

  breakingEl.textContent = String(lastReport.breakingCount);
  nonBreakingEl.textContent = String(lastReport.nonBreakingCount);
  statusEl.textContent = lastReport.hasBreaking ? "BREAKING DETECTED" : "Compatible";
  statusEl.style.color = lastReport.hasBreaking ? "#ff5d73" : "#3ddc97";

  changesList.replaceChildren();
  if (lastReport.changes.length === 0) {
    const li = document.createElement("li");
    li.className = "change-item non_breaking";
    li.textContent = "No structural differences detected.";
    changesList.appendChild(li);
  } else {
    for (const c of lastReport.changes) {
      const li = document.createElement("li");
      li.className = `change-item ${c.severity}`;
      const badge = document.createElement("span");
      badge.className = `pill ${c.severity}`;
      badge.textContent = c.severity === "breaking" ? "Breaking" : "Additive";
      li.appendChild(badge);
      li.appendChild(document.createTextNode(c.message));
      changesList.appendChild(li);
    }
  }
  schemaOut.textContent = lastSchemaText;
}

async function copyText(text, label) {
  try {
    await navigator.clipboard.writeText(text);
    copyStatus.textContent = `${label} copied.`;
  } catch {
    copyStatus.textContent = `Could not copy automatically.`;
  }
  setTimeout(() => {
    copyStatus.textContent = "";
  }, 2400);
}

document.getElementById("run-diff-btn").addEventListener("click", runDiff);
document.getElementById("copy-md-btn").addEventListener("click", () => {
  if (!lastReport) runDiff();
  if (lastReport) copyText(formatMarkdownReport(lastReport), "Markdown report");
});
document.getElementById("copy-schema-btn").addEventListener("click", () => {
  if (!lastSchemaText) runDiff();
  if (lastSchemaText) copyText(lastSchemaText, "JSON Schema");
});
for (const btn of document.querySelectorAll("[data-preset]")) {
  btn.addEventListener("click", () => setPreset(btn.dataset.preset));
}

// Automatically wire future Polar.sh checkout URLs when configured.
for (const link of document.querySelectorAll("[data-checkout-url]")) {
  const url = (link.dataset.checkoutUrl || "").trim();
  if (url) {
    link.href = url;
    link.target = "_blank";
    link.rel = "noopener";
  }
}

setPreset("breaking");
