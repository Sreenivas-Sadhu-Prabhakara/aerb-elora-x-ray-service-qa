/* AERB e-LORA X-ray Service & QA Register — client logic.
   Talks only to /api on the same loopback origin. No inline styles are built
   through innerHTML: every node is created with classes, so a strict CSP can
   never silently drop a size. User text is set with textContent, never HTML. */
(function () {
  "use strict";

  var state = null;      // last /api/state
  var selectedMachine = 0;

  // ---- tiny DOM helper ----
  function h(tag, attrs, kids) {
    var e = document.createElement(tag);
    if (attrs) for (var k in attrs) {
      if (k === "class") e.className = attrs[k];
      else if (k === "text") e.textContent = attrs[k];
      else if (k === "html") e.innerHTML = attrs[k]; // only ever used with our own static strings
      else if (attrs[k] != null) e.setAttribute(k, attrs[k]);
    }
    if (kids) kids.forEach(function (c) { if (c != null) e.appendChild(typeof c === "string" ? document.createTextNode(c) : c); });
    return e;
  }
  function $(id) { return document.getElementById(id); }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }

  function flash(msg, bad) {
    var f = $("flash");
    f.textContent = msg;
    f.hidden = false;
    f.classList.toggle("flash-bad", !!bad);
    clearTimeout(flash._t);
    flash._t = setTimeout(function () { f.hidden = true; }, bad ? 7000 : 3500);
  }

  function api(method, path, body) {
    var opts = { method: method, headers: {} };
    if (body !== undefined) { opts.headers["Content-Type"] = "application/json"; opts.body = JSON.stringify(body); }
    return fetch(path, opts).then(function (r) {
      return r.text().then(function (t) {
        var data = t ? JSON.parse(t) : {};
        if (!r.ok) throw new Error(data.error || ("request failed (" + r.status + ")"));
        return data;
      });
    });
  }

  // ---- level labels ----
  var LEVEL_LABEL = { overdue: "OVERDUE", nodate: "UNKNOWN", d30: "\u226430d", d60: "\u226460d", d90: "\u226490d", ok: "OK", info: "INFO" };
  function badge(level, textOverride) {
    return h("span", { class: "badge " + level, text: textOverride || LEVEL_LABEL[level] || level });
  }
  function dueLabel(item) {
    if (!item.due) return "";
    var d = item.daysLeft;
    if (d < 0) return (-d) + " days overdue \u00b7 " + item.due;
    if (d === 0) return "today \u00b7 " + item.due;
    return d + " days \u00b7 " + item.due;
  }

  // ---- tabs ----
  function setTab(name) {
    document.querySelectorAll("[data-tab]").forEach(function (b) {
      b.setAttribute("aria-pressed", b.getAttribute("data-tab") === name ? "true" : "false");
    });
    document.querySelectorAll("[data-panel]").forEach(function (p) {
      p.hidden = p.getAttribute("data-panel") !== name;
    });
  }
  document.querySelectorAll("[data-tab]").forEach(function (b) {
    b.addEventListener("click", function () { setTab(b.getAttribute("data-tab")); });
  });

  // ---- load state ----
  function loadState() {
    return api("GET", "/api/state").then(function (s) {
      state = s;
      $("data-file").textContent = s.dataFile;
      $("foot-file").textContent = s.dataFile;
      // draft bar
      var db = $("draftbar");
      if (s.draft) {
        db.hidden = false;
        db.innerHTML = "<strong>DRAFT</strong> — the governing figures have not been confirmed. Reports are not clinic-ready until someone confirms them under Settings &amp; data.";
      } else { db.hidden = true; }
      fillModalities(s.modalities);
      fillClinics(s.clinics);
      fillSettings(s.settings);
      renderConfirmState(s.settings);
      renderVerify(s.verify);
      renderLookAlikes(s.lookAlikeClinics);
      renderMachines();
      // keep as-of at today unless the user set it
      if (!$("asof").value) $("asof").value = s.today;
    });
  }

  function fillModalities(mods) {
    var sel = $("m-modality");
    clear(sel);
    mods.forEach(function (m) { sel.appendChild(h("option", { value: m.code, text: m.label })); });
  }
  function fillClinics(clinics) {
    var dl = $("clinic-list"); clear(dl);
    clinics.forEach(function (c) { dl.appendChild(h("option", { value: c })); });
    var filt = $("m-filter");
    var cur = filt.value;
    clear(filt);
    filt.appendChild(h("option", { value: "", text: "All clinics" }));
    clinics.forEach(function (c) { filt.appendChild(h("option", { value: c, text: c })); });
    if (cur) filt.value = cur;
  }

  function fillSettings(s) {
    $("s-engineer").value = s.engineer || "";
    $("s-qamonths").value = s.qaMonths;
    $("s-act").value = s.actAndRules || "";
    var L = s.limits;
    var mSv = function (u) { return (u / 1000); };
    $("l-wy").value = mSv(L.workerYearUSv);
    $("l-w5").value = mSv(L.workerFiveYearUSv);
    $("l-wl").value = mSv(L.workerLensUSv);
    $("l-ws").value = mSv(L.workerSkinUSv);
    $("l-we").value = mSv(L.workerExtremityUSv);
    $("l-pub").value = mSv(L.publicYearUSv);
    $("l-ty").value = mSv(L.traineeYearUSv);
    $("l-preg").value = mSv(L.pregnancyUSv);
    $("l-tl").value = mSv(L.traineeLensUSv);
    $("l-tse").value = mSv(L.traineeSkinUSv);
  }

  function renderConfirmState(s) {
    var box = $("confirm-state"); clear(box);
    if (s.figuresConfirmedOn) {
      box.appendChild(h("p", { class: "rep-meta" }, [
        h("strong", { text: "Confirmed" }), " by " + (s.figuresConfirmedBy || "—") + " on " + s.figuresConfirmedOn + "."
      ]));
    } else {
      box.appendChild(h("p", { class: "note", text: "Not confirmed. Every compliance report is stamped DRAFT." }));
    }
  }

  function renderVerify(v) {
    var box = $("verify-state"); clear(box);
    if (v.ok) {
      box.appendChild(h("p", {}, [badge("ok", "CHAIN OK"), " " + v.count + " record(s). " + v.detail]));
    } else {
      box.appendChild(h("p", {}, [badge("overdue", "BROKEN"), " " + v.detail]));
    }
  }

  function renderLookAlikes(look) {
    var p = $("lookalike");
    var groups = Object.keys(look || {});
    if (groups.length === 0) { p.hidden = true; return; }
    p.hidden = false;
    clear(p);
    p.appendChild(h("strong", { text: "Look-alike clinic names: " }));
    p.appendChild(document.createTextNode(groups.map(function (k) { return look[k].join(" / "); }).join("; ") + ". These were treated as the same clinic — fix the spelling if they are different places."));
  }

  // ---- machines list ----
  function renderMachines() {
    var box = $("machine-list"); clear(box);
    var filter = $("m-filter").value;
    var ms = state.machines.filter(function (m) { return !filter || m.clinic === filter; });
    if (ms.length === 0) {
      box.appendChild(h("p", { class: "empty" }, [h("strong", { text: "No machines yet." }), " Add one with the form."]));
      return;
    }
    // group by clinic
    var byClinic = {};
    ms.forEach(function (m) { (byClinic[m.clinic] = byClinic[m.clinic] || []).push(m); });
    Object.keys(byClinic).sort().forEach(function (clinic) {
      box.appendChild(h("div", { class: "clinic-group", text: clinic || "(no clinic)" }));
      byClinic[clinic].forEach(function (m) {
        var meta = [modalityLabel(m.modality)];
        if (m.serial) meta.push("S/N " + m.serial);
        if (m.decommissioned) meta.push("decommissioned");
        var row = h("div", {
          class: "mrow", role: "button", tabindex: "0",
          "aria-selected": m.id === selectedMachine ? "true" : "false"
        }, [
          h("div", {}, [
            h("div", { class: "nm", text: m.label || modalityLabel(m.modality) }),
            h("div", { class: "meta", text: meta.join(" \u00b7 ") })
          ]),
          h("div", { class: "mbadges" })
        ]);
        row.addEventListener("click", function () { openMachine(m.id); });
        row.addEventListener("keydown", function (e) { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); openMachine(m.id); } });
        box.appendChild(row);
      });
    });
  }

  function modalityLabel(code) {
    var m = (state.modalities || []).filter(function (x) { return x.code === code; })[0];
    return m ? m.label : code;
  }

  // ---- machine form ----
  function editMachine(m) {
    $("machine-form-title").textContent = "Edit machine";
    $("m-id").value = m.id;
    $("m-clinic").value = m.clinic || "";
    $("m-label").value = m.label || "";
    $("m-modality").value = m.modality;
    $("m-make").value = m.make || "";
    $("m-model").value = m.model || "";
    $("m-serial").value = m.serial || "";
    $("m-elora").value = m.eloraRegNo || "";
    $("m-licno").value = m.licenceNo || "";
    $("m-licissued").value = m.licenceIssued || "";
    $("m-licexpiry").value = m.licenceExpiry || "";
    $("m-qamonths").value = m.qaMonths || 0;
    $("m-decomm").checked = !!m.decommissioned;
    $("m-decomm-on").value = m.decommissionedOn || "";
    $("m-decomm-wrap").hidden = !m.decommissioned;
    $("m-note").value = m.note || "";
    setTab("machines");
    window.scrollTo(0, 0);
  }
  function resetMachineForm() {
    $("machine-form").reset();
    $("m-id").value = "0";
    $("m-qamonths").value = "0";
    $("machine-form-title").textContent = "Add a machine";
    $("m-decomm-wrap").hidden = true;
  }
  $("m-reset").addEventListener("click", resetMachineForm);
  $("m-decomm").addEventListener("change", function () { $("m-decomm-wrap").hidden = !this.checked; });
  $("m-filter").addEventListener("change", renderMachines);

  $("machine-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var m = {
      id: parseInt($("m-id").value, 10) || 0,
      clinic: $("m-clinic").value,
      label: $("m-label").value,
      modality: $("m-modality").value,
      make: $("m-make").value,
      model: $("m-model").value,
      serial: $("m-serial").value,
      eloraRegNo: $("m-elora").value,
      licenceNo: $("m-licno").value,
      licenceIssued: $("m-licissued").value,
      licenceExpiry: $("m-licexpiry").value,
      qaMonths: parseInt($("m-qamonths").value, 10) || 0,
      decommissioned: $("m-decomm").checked,
      decommissionedOn: $("m-decomm").checked ? $("m-decomm-on").value : "",
      note: $("m-note").value
    };
    api("PUT", "/api/machine", m).then(function (saved) {
      flash("Saved " + saved.clinic + " \u00b7 " + (saved.label || modalityLabel(saved.modality)));
      resetMachineForm();
      return loadState().then(function () { openMachine(saved.id); });
    }).then(reloadBoard).catch(function (err) { flash(err.message, true); });
  });

  // ---- report + record ----
  function asOf() { return $("asof").value || (state && state.today) || ""; }

  function openMachine(id) {
    selectedMachine = id;
    renderMachines();
    return api("GET", "/api/report?machine=" + id + "&asOf=" + encodeURIComponent(asOf())).then(renderReport)
      .catch(function (err) { flash(err.message, true); });
  }

  function renderReport(rep) {
    var card = $("report-card");
    card.hidden = false;
    var box = $("report"); clear(box);
    var m = rep.machine;

    var title = $("report-title"); clear(title);
    title.appendChild(document.createTextNode(m.clinic + " \u00b7 " + (m.label || modalityLabel(m.modality))));
    if (rep.draft) title.appendChild(h("span", { class: "report-draft", text: "DRAFT" }));

    // three status cells
    var grid = h("div", { class: "rep-grid" });
    grid.appendChild(statusCell("e-LORA licence", rep.licence.level,
      m.licenceExpiry ? dueLabel(rep.licence) : "No expiry recorded",
      m.licenceNo ? ("Licence " + m.licenceNo) : "No licence number recorded"));
    var qa = rep.qa;
    grid.appendChild(statusCell("Quality assurance", rep.qaLevel,
      qa.noQa ? "No QA on record" : (qa.dueNow ? "Due now" : dueLabel({ due: qa.due, daysLeft: daysBetween(asOf(), qa.due) })),
      qa.why));
    var sv = rep.survey;
    grid.appendChild(statusCell("Radiation survey",
      sv.none ? "nodate" : (sv.lastResult === "fail" ? "overdue" : "info"),
      sv.none ? "None on record" : ("Last " + sv.last),
      sv.why));
    box.appendChild(grid);

    // machine meta
    var dl = h("dl", { class: "rep-meta" });
    metaRow(dl, "Equipment", modalityLabel(m.modality) + (m.make || m.model ? " \u2014 " + [m.make, m.model].filter(Boolean).join(" ") : ""));
    if (m.serial) metaRow(dl, "Serial", m.serial);
    if (m.eloraRegNo) metaRow(dl, "e-LORA registration", m.eloraRegNo);
    metaRow(dl, "As of", rep.asOf);
    if (rep.engineer) metaRow(dl, "Service engineer", rep.engineer);
    box.appendChild(dl);

    // history
    box.appendChild(h("h3", { class: "subhead", text: "Record history" }));
    box.appendChild(renderHistory(rep.history));

    // reference + sources
    var det = h("details", { class: "assumptions" }, [h("summary", { text: "Rules, sources and reference dose limits" })]);
    det.appendChild(h("p", { class: "src", text: "QA: " + rep.sources.qa }));
    det.appendChild(h("p", { class: "src", text: "Licence: " + rep.sources.licence }));
    det.appendChild(h("p", { class: "src", text: "Governing law: " + rep.actAndRules }));
    det.appendChild(h("p", { class: "tiny", text: "AERB general dose limits (reference only; this tool does not measure or compute dose):" }));
    det.appendChild(limitsTable(rep.limits));
    det.appendChild(h("p", { class: "src", text: "Dose limits: " + rep.sources.doseLimits }));
    box.appendChild(det);

    if (rep.draft) box.appendChild(h("p", { class: "note", text: "This report is a DRAFT: the governing figures have not been confirmed against current AERB documents. Confirm them under Settings & data before giving it to a clinic." }));

    // set record form target
    $("r-machine").value = m.id;
    cancelCorrection();
    if (!$("r-date").value) $("r-date").value = rep.asOf;
  }

  function statusCell(k, level, v, detail) {
    return h("div", { class: "rep-cell" }, [
      h("div", { class: "k", text: k }),
      h("div", { class: "v" }, [badge(level), " ", h("span", { text: v })]),
      h("div", { class: "d", text: detail || "" })
    ]);
  }
  function metaRow(dl, k, v) { dl.appendChild(h("dt", { text: k })); dl.appendChild(h("dd", { text: v })); }

  function renderHistory(hist) {
    if (!hist || hist.length === 0) return h("p", { class: "empty", text: "No records yet for this unit. Its QA and survey status are unknown." });
    var wrap = h("div", { class: "scrollbox", tabindex: "0" });
    var t = h("table", { class: "histtable" });
    var head = h("tr", {}, [th("Date"), th("What"), th("Result"), th("By"), th("Reference / note"), th("")]);
    t.appendChild(h("thead", {}, [head]));
    var body = h("tbody");
    hist.forEach(function (line) {
      var r = line.record;
      var cls = line.superseded ? "superseded" : (r.supersedes ? "correction" : "");
      var kindLabel = { qa: "QA test", survey: "Survey", service: "Service/repair", void: "Cancelled" }[r.kind] || r.kind;
      var note = [];
      if (r.reportRef) note.push(r.reportRef);
      if (r.note) note.push(r.note);
      if (r.reason) note.push("[correction: " + r.reason + "]");
      if (line.supersededBy) note.push("(corrected by #" + line.supersededBy + ")");
      var actions = h("td", { "data-label": "" });
      if (!line.superseded && r.kind !== "void") {
        var b = h("button", { class: "btn ghost btn-sm", type: "button", text: "Correct" });
        b.addEventListener("click", function () { startCorrection(r); });
        actions.appendChild(b);
      }
      body.appendChild(h("tr", { class: cls }, [
        tdL("Date", r.eventDate || "\u2014"),
        tdL("What", kindLabel),
        tdL("Result", r.result ? resultLabel(r.result) : "\u2014"),
        tdL("By", r.agency || "\u2014"),
        tdL("Reference / note", note.join(" \u00b7 ") || "\u2014"),
        actions
      ]));
    });
    t.appendChild(body);
    wrap.appendChild(t);
    return wrap;
  }
  function th(t) { return h("th", { text: t }); }
  function td(t) { return h("td", { text: t }); }
  function tdL(label, t) { return h("td", { "data-label": label, text: t }); }
  function resultLabel(r) { return { pass: "Pass", observations: "Pass w/ observations", fail: "Fail" }[r] || r; }

  function limitsTable(L) {
    var t = h("table", { class: "limits-table" });
    var rows = [
      ["Worker, any one year", L.workerYearUSv], ["Worker, any five years", L.workerFiveYearUSv],
      ["Worker, lens", L.workerLensUSv], ["Worker, skin", L.workerSkinUSv], ["Worker, hands/feet", L.workerExtremityUSv],
      ["Trainee (16\u201318), a year", L.traineeYearUSv], ["Trainee, lens", L.traineeLensUSv],
      ["Trainee, skin", L.traineeSkinUSv], ["Trainee, hands/feet", L.traineeExtremityUSv],
      ["Public, a year", L.publicYearUSv], ["Declared pregnancy", L.pregnancyUSv]
    ];
    rows.forEach(function (r) {
      t.appendChild(h("tr", {}, [h("td", { text: r[0] }), h("td", { class: "num", text: (r[1] / 1000) + " mSv" })]));
    });
    return t;
  }

  // crude client-side days-between for the QA cell (server owns the real rule;
  // this is display only). Both are YYYY-MM-DD.
  function daysBetween(a, b) {
    if (!a || !b) return 0;
    return Math.round((Date.parse(b + "T00:00:00Z") - Date.parse(a + "T00:00:00Z")) / 86400000);
  }

  // ---- correction ----
  function startCorrection(r) {
    $("r-supersedes").value = r.id;
    $("r-kind").value = r.kind;
    onKindChange();
    $("r-date").value = r.eventDate || "";
    if (r.result) $("r-result").value = r.result;
    $("r-agency").value = r.agency || "";
    $("r-ref").value = r.reportRef || "";
    $("r-note").value = r.note || "";
    $("r-reason-wrap").hidden = false;
    $("r-cancel-correct").hidden = false;
    var cn = $("r-correct-note"); cn.hidden = false;
    cn.textContent = "Correcting record #" + r.id + ". The original stays in the log, struck through; this new entry supersedes it.";
    window.scrollTo(0, document.body.scrollHeight);
  }
  function cancelCorrection() {
    $("r-supersedes").value = "0";
    $("r-reason-wrap").hidden = true;
    $("r-reason").value = "";
    $("r-cancel-correct").hidden = true;
    $("r-correct-note").hidden = true;
  }
  $("r-cancel-correct").addEventListener("click", cancelCorrection);

  function onKindChange() {
    var kind = $("r-kind").value;
    $("r-result-wrap").hidden = (kind === "service");
    $("r-agency-label").textContent = kind === "qa" ? "AERB-authorised QA agency" : (kind === "survey" ? "Surveyor / agency" : "Service engineer");
    $("r-note-label").textContent = kind === "service" ? "What was done (required)" : "Observations / note";
  }
  $("r-kind").addEventListener("change", onKindChange);

  $("record-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var kind = $("r-kind").value;
    var rec = {
      machineId: parseInt($("r-machine").value, 10) || 0,
      kind: kind,
      eventDate: $("r-date").value,
      result: kind === "service" ? "" : $("r-result").value,
      agency: $("r-agency").value,
      reportRef: $("r-ref").value,
      note: $("r-note").value,
      supersedes: parseInt($("r-supersedes").value, 10) || 0,
      reason: $("r-reason").value
    };
    api("POST", "/api/record", rec).then(function () {
      flash("Added to the log.");
      $("record-form").reset();
      cancelCorrection();
      onKindChange();
      return loadState();
    }).then(function () {
      reloadBoard();
      return openMachine(selectedMachine);
    }).catch(function (err) { flash(err.message, true); });
  });

  $("report-print").addEventListener("click", function () { window.print(); });

  // ---- settings ----
  function readLimits() {
    var u = function (id) { return Math.round(parseFloat($(id).value || "0") * 1000); };
    var tse = u("l-tse");
    return {
      workerYearUSv: u("l-wy"), workerFiveYearUSv: u("l-w5"), workerLensUSv: u("l-wl"),
      workerSkinUSv: u("l-ws"), workerExtremityUSv: u("l-we"),
      traineeYearUSv: u("l-ty"), traineeLensUSv: u("l-tl"), traineeSkinUSv: tse, traineeExtremityUSv: tse,
      publicYearUSv: u("l-pub"), pregnancyUSv: u("l-preg")
    };
  }
  $("settings-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var s = {
      engineer: $("s-engineer").value,
      actAndRules: $("s-act").value,
      qaMonths: parseInt($("s-qamonths").value, 10) || 0,
      limits: readLimits(),
      figuresConfirmedBy: state.settings.figuresConfirmedBy || "",
      figuresConfirmedOn: state.settings.figuresConfirmedOn || ""
    };
    api("PUT", "/api/settings", s).then(function () {
      flash("Settings saved. If a figure changed, the confirmation was cleared.");
      return loadState();
    }).then(reloadBoard).catch(function (err) { flash(err.message, true); });
  });
  $("confirm-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var by = $("c-by").value.trim();
    if (!by) { flash("Enter who is confirming the figures.", true); return; }
    var s = {
      engineer: state.settings.engineer || "",
      actAndRules: state.settings.actAndRules,
      qaMonths: state.settings.qaMonths,
      limits: state.settings.limits,
      figuresConfirmedBy: by,
      figuresConfirmedOn: "" // server stamps today
    };
    api("PUT", "/api/settings", s).then(function () {
      flash("Figures confirmed. Reports are no longer DRAFT.");
      $("c-by").value = "";
      return loadState();
    }).then(function () { if (selectedMachine) openMachine(selectedMachine); reloadBoard(); })
      .catch(function (err) { flash(err.message, true); });
  });

  // ---- board ----
  function reloadBoard() {
    return api("GET", "/api/board?asOf=" + encodeURIComponent(asOf())).then(renderBoard)
      .catch(function (err) { flash(err.message, true); });
  }
  function renderBoard(b) {
    var counts = $("counts"); clear(counts);
    var defs = [
      ["Overdue", (b.counts.overdue || 0), "overdue"],
      ["Unknown", (b.counts.nodate || 0), "nodate"],
      ["Due \u226490d", (b.counts.d30 || 0) + (b.counts.d60 || 0) + (b.counts.d90 || 0), ""],
      ["OK", (b.counts.ok || 0), ""]
    ];
    defs.forEach(function (d) {
      var c = h("div", { class: "count" + (d[2] === "overdue" && d[1] ? " has-overdue" : "") + (d[2] === "nodate" && d[1] ? " has-nodate" : "") }, [
        h("div", { class: "n", text: String(d[1]) }), h("div", { class: "k", text: d[0] })
      ]);
      counts.appendChild(c);
    });

    var box = $("board"); clear(box);
    if (b.empty) {
      box.appendChild(h("p", { class: "empty" }, [h("strong", { text: "No active machines." }), " Add one under Machines & reports. An empty register is shown as empty, never as \u201cnothing due\u201d."]));
      return;
    }
    if (b.items.length === 0) { box.appendChild(h("p", { class: "empty", text: "Nothing to show." })); return; }
    var list = h("div", { class: "scrollbox", tabindex: "0" });
    b.items.forEach(function (it) {
      var row = h("div", { class: "item" + (it.machineId ? " clickable" : "") }, [
        badge(it.level),
        h("div", {}, [
          h("div", { class: "subject", text: it.subject }),
          h("div", { class: "clinic", text: areaLabel(it.area) })
        ]),
        h("div", { class: "when", text: dueLabel(it) }),
        h("div", { class: "what", text: it.what })
      ]);
      if (it.machineId) row.addEventListener("click", function () { openMachine(it.machineId); setTab("machines"); });
      list.appendChild(row);
    });
    box.appendChild(list);
  }
  function areaLabel(a) { return { licence: "e-LORA licence", qa: "Quality assurance", survey: "Radiation survey" }[a] || a; }

  $("asof").addEventListener("change", function () {
    reloadBoard();
    if (selectedMachine) openMachine(selectedMachine);
  });

  // ---- go ----
  onKindChange();
  loadState().then(reloadBoard).catch(function (err) {
    flash("Could not load the register: " + err.message, true);
  });
})();
