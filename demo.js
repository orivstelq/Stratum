"use strict";
(() => {
  const cases = window.STRATUM_CASES;
  if (!Array.isArray(cases) || cases.length === 0) return;
  const byId = id => document.getElementById(id);
  const controls = byId("case-buttons");
  const views = Array.from(document.querySelectorAll("[data-view]"));
  let selected = cases[0];
  let format = "explanation";
  function render() {
    byId("case-title").textContent = selected.title;
    byId("question").textContent = selected.question;
    byId("rule").textContent = selected.policy;
    const status = byId("status");
    status.className = "status " + (selected.exit === 0 ? "allowed" : selected.exit === 1 ? "denied" : "error");
    status.textContent = selected.exit === 0 ? "Allowed · exit 0" : selected.exit === 1 ? "Denied · exit 1" : "Incomplete / error · exit 2";
    byId("output").textContent = format === "json" && selected.exit === 2 ? "(empty stdout)" : selected[format];
    byId("output-note").textContent = format === "json" && selected.exit === 2 ? "No JSON decision was emitted. Select Explanation to read the safe diagnostic." : "Exact recorded synthetic output. No review runs in this browser.";
    byId("command").textContent = selected.command;
    byId("copy-status").textContent = "";
    for (const btn of controls.querySelectorAll("button")) btn.setAttribute("aria-pressed", String(btn.dataset.case === selected.id));
    for (const btn of views) btn.setAttribute("aria-pressed", String(btn.dataset.view === format));
  }
  for (const item of cases) {
    const btn = document.createElement("button");
    btn.type = "button"; btn.dataset.case = item.id; btn.textContent = item.title;
    btn.addEventListener("click", () => { selected = item; render(); }); controls.append(btn);
  }
  for (const btn of views) btn.addEventListener("click", () => { format = btn.dataset.view; render(); });
  byId("copy-command").addEventListener("click", async () => {
    try { await navigator.clipboard.writeText(selected.command); byId("copy-status").textContent = "Command copied."; }
    catch { const selection = window.getSelection(); const range = document.createRange(); range.selectNodeContents(byId("command")); selection.removeAllRanges(); selection.addRange(range); byId("copy-status").textContent = "Command selected. Use your browser’s copy shortcut."; }
  });
  render();
})();
