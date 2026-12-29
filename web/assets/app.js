/* BatchSlip: the browser side. The server is the authority on every figure;
   this file shows targets and deviations as you type, using the same exact
   integer arithmetic, and never decides anything the server has not. */
(function () {
  "use strict";

  var S = null;            // the last /api/state
  var editing = null;      // the slip view being corrected, or null
  var shownRev = null;     // the mix revision the batched-quantity lines were drawn for
  var $ = function (id) { return document.getElementById(id); };

  // ---------- numbers: thousandths, never floats ----------
  function fmt(v, scale) {
    scale = scale === undefined ? 3 : scale;
    var neg = v < 0; if (neg) v = -v;
    var s = String(v);
    while (s.length <= scale) s = "0" + s;
    return (neg ? "-" : "") + s.slice(0, s.length - scale) + "." + s.slice(s.length - scale);
  }
  function group(text) { // 12345.678 -> 12,345.678 for display only, never written into an input
    var p = text.split("."); p[0] = p[0].replace(/\B(?=(\d{3})+(?!\d))/g, ","); return p.join(".");
  }
  function show3(v) { return group(fmt(v, 3)); }
  // Mirrors batch.ParseFixed: a comma only as a well-formed thousands separator.
  function parseFixed(raw, scale) {
    var t = String(raw).trim();
    if (t === "") return { err: "empty" };
    var parts = t.split(".");
    if (parts.length > 2 || (parts.length === 2 && parts[1] === "")) return { err: "not a number" };
    var whole = parts[0] === "" ? "0" : parts[0], frac = parts[1] || "";
    if (whole.indexOf(",") >= 0) {
      if (!/^\d{1,3}(,\d{3})+$/.test(whole) && !/^\d{1,2}(,\d{2})*,\d{3}$/.test(whole)) return { err: "comma" };
      whole = whole.replace(/,/g, "");
    }
    if (!/^\d+$/.test(whole) || (frac && !/^\d+$/.test(frac)) || frac.length > scale) return { err: "not a number" };
    while (frac.length < scale) frac += "0";
    return { v: parseInt(whole + frac, 10) };
  }
  function mulDivRound(a, b, d) { return Math.floor((a * b * 2 + d) / (2 * d)); }

  function esc(s) {
    return String(s === undefined || s === null ? "" : s).replace(/[&<>"']/g, function (c) {
      return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
    });
  }
  function clock(c) { return String(c || "").replace("T", " "); }
  function pad(n) { return (n < 10 ? "0" : "") + n; }
  function todayLocal() { var d = new Date(); return d.getFullYear() + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate()); }
  function daysAgo(n) { var d = new Date(); d.setDate(d.getDate() - n); return d.getFullYear() + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate()); }

  function flash(msg, level) {
    var f = $("flash"); f.textContent = msg; f.dataset.level = level || ""; f.hidden = false;
    if (level === "bad") f.scrollIntoView({ block: "nearest" });
  }
  function api(method, path, body) {
    var opt = { method: method, headers: {} };
    if (body !== undefined) { opt.headers["Content-Type"] = "application/json"; opt.body = JSON.stringify(body); }
    return fetch(path, opt).then(function (r) {
      return r.json().catch(function () { return { error: "the tool answered with something that is not JSON" }; })
        .then(function (data) { return { ok: r.ok, status: r.status, data: data }; });
    }, function () { return { ok: false, status: 0, data: { error: "the tool is not running: start it again and reload" } }; });
  }

  // ---------- tabs ----------
  var current = "issue";
  function showTab(name) {
    current = name;
    document.querySelectorAll("[data-tab]").forEach(function (b) { b.setAttribute("aria-pressed", String(b.dataset.tab === name)); });
    document.querySelectorAll("main > section.panel").forEach(function (p) { p.hidden = p.id !== "panel-" + name; });
    if (name === "day") loadDay();
    if (name === "customers") loadCustomers();
    if (name === "register") renderRegister();
    if (name === "audit") renderAudit();
  }
  document.querySelectorAll("[data-tab]").forEach(function (b) { b.addEventListener("click", function () { showTab(b.dataset.tab); }); });

  // ---------- state ----------
  function load() {
    return api("GET", "api/state").then(function (r) {
      if (!r.ok) { flash(r.data.error, "bad"); return; }
      S = r.data;
      $("data-file").textContent = S.dataFile;
      var v = S.verify, banner = $("chain-banner");
      banner.hidden = v.ok;
      if (!v.ok) banner.innerHTML = "<strong>The book does not verify at entry " + esc(v.brokenAt) + ".</strong>" + esc(v.problem) +
        ". Something changed the data file outside this tool. Keep a copy of the file as it is and compare it with your backup before trusting any total.";
      renderIssueForm(); renderRecent(); renderMixes(); renderMixFormSelect(); renderSettings();
      if (current === "register") renderRegister();
      if (current === "audit") renderAudit();
    });
  }

  function mixByCode(code) {
    for (var i = 0; i < S.mixes.length; i++) if (S.mixes[i].code === code) return S.mixes[i];
    return null;
  }
  // Mirrors batch.MixInForce: the highest revision approved on or before the day.
  function revisionInForce(code, day) {
    var m = mixByCode(code);
    if (!m) return { err: "choose a mix design" };
    if (m.retired && m.retired.from <= day) return { err: m.code + " was retired from " + m.retired.from };
    for (var i = m.revisions.length - 1; i >= 0; i--) if (m.revisions[i].mix.approvedOn <= day) return { rev: m.revisions[i] };
    return { err: "no revision of " + m.code + " was approved on or before " + day };
  }

  // ---------- issue / correct ----------
  function renderIssueForm() {
    var sel = $("s-mix"), keep = sel.value;
    var live = S.mixes.filter(function (m) { return !m.retired || editing; });
    sel.innerHTML = '<option value="">Choose a design</option>' + live.map(function (m) {
      var r = m.revisions[m.revisions.length - 1].mix;
      return '<option value="' + esc(m.code) + '">' + esc(m.code + " · " + r.grade + (m.retired ? " (retired)" : "")) + "</option>";
    }).join("");
    if (keep && mixByCode(keep)) sel.value = keep;
    $("customer-list").innerHTML = S.customers.map(function (c) { return '<option value="' + esc(c) + '"></option>'; }).join("");
    var blocked = !S.settings.plant ? "Set the plant's name or number under Settings first: it is printed on every ticket."
      : S.mixes.length === 0 ? "Record an approved mix design first, under Mix designs. A slip is always batched to one." : "";
    $("issue-blocked").textContent = blocked; $("issue-blocked").hidden = !blocked;
    $("slip-form").hidden = !!blocked && !editing;
    drawActuals();
  }

  function batchDay() { var at = $("s-at").value; return at ? at.slice(0, 10) : todayLocal(); }

  function drawActuals() {
    var code = $("s-mix").value, body = $("s-actuals").querySelector("tbody");
    var res = code ? revisionInForce(code, batchDay()) : { err: "" };
    if (res.err !== undefined) {
      shownRev = null;
      body.innerHTML = '<tr><td colspan="4" data-label="">' + esc(res.err || "Choose a mix design to see its lines.") + "</td></tr>";
      return;
    }
    var rev = res.rev, m = rev.mix;
    $("s-mixline").innerHTML = "Batched to <b>" + esc(m.code) + " revision " + esc(m.revision) + "</b>, " + esc(m.grade) +
      ", approved " + esc(m.approvedOn) + " by " + esc(m.approvedBy) + ". Design slump " + esc(m.targetSlumpMM) + " ± " + esc(m.slumpTolMM) + " mm.";
    if (shownRev !== rev.seq) {
      // The lines belong to one revision: quantities typed against another are cleared, never carried over.
      var keep = shownRev === null && editing && editing.slip.mixSeq === rev.seq ? editing.slip.actuals : null;
      body.innerHTML = m.materials.map(function (x, i) {
        var v = keep && keep[i] && keep[i].recorded ? fmt(keep[i].value) : "";
        return '<tr><td data-label="Material">' + esc(x.name) + '<span class="sub2">' + esc(x.class) + "</span></td>" +
          '<td class="num" data-label="Target for this load" id="t-' + i + '"></td>' +
          '<td class="num" data-label="Batched (' + esc(x.unit) + ')"><input type="text" inputmode="decimal" aria-label="Batched ' + esc(x.name) + " in " + esc(x.unit) + '" data-line="' + i + '" value="' + esc(v) + '" placeholder="not recorded"></td>' +
          '<td class="num" data-label="Deviation" id="d-' + i + '"></td></tr>';
      }).join("");
      if (shownRev !== null) flash("The time of loading falls under " + m.code + " revision " + m.revision + ": batched quantities were cleared, enter them against its lines.", "");
      shownRev = rev.seq;
    }
    updateTargets();
  }

  function updateTargets() {
    var res = $("s-mix").value ? revisionInForce($("s-mix").value, batchDay()) : {};
    if (!res.rev) return;
    var m3 = parseFixed($("s-m3").value, 3);
    res.rev.mix.materials.forEach(function (x, i) {
      var t = $("t-" + i), d = $("d-" + i);
      if (m3.v === undefined) { t.textContent = "enter the m3"; d.textContent = ""; return; }
      var target = mulDivRound(x.perM3, m3.v, 1000), exact = x.perM3 * m3.v; // exact: millionths, before rounding, as the server judges
      t.textContent = show3(target) + " " + x.unit;
      var a = parseFixed(document.querySelector('[data-line="' + i + '"]').value, 3);
      if (a.v === undefined || exact === 0) { d.textContent = a.err === "empty" ? "not recorded" : (a.err ? "check the number" : ""); d.className = "num st-notrecorded"; return; }
      var diff = a.v * 1000 - exact, bp = Math.round(diff * 10000 / exact);
      var tol = x.class === "cement" || x.class === "mineral" ? S.settings.tol.cementitiousBP : S.settings.tol.otherBP;
      var verdict = !S.tolConfirmed ? "not judged" : Math.abs(diff) * 10000 <= tol * exact ? "within" : "outside";
      d.textContent = (bp > 0 ? "+" : "") + fmt(bp, 2) + " % · " + verdict;
      d.className = "num st-" + verdict.replace(" ", "");
    });
  }

  $("s-mix").addEventListener("change", function () { shownRev = null; drawActuals(); });
  $("s-at").addEventListener("change", drawActuals);
  $("s-m3").addEventListener("input", updateTargets);
  $("s-actuals").addEventListener("input", updateTargets);
  $("s-customer").addEventListener("input", function () { $("lookalike").hidden = true; });

  function slipBody(newCustomer) {
    var res = revisionInForce($("s-mix").value, batchDay());
    return {
      mixCode: $("s-mix").value, mixSeq: res.rev ? res.rev.seq : 0,
      customer: $("s-customer").value, site: $("s-site").value, vehicle: $("s-vehicle").value, driver: $("s-driver").value,
      operator: $("s-operator").value, batchedAt: $("s-at").value, m3: $("s-m3").value, slumpMM: $("s-slump").value,
      actuals: Array.prototype.map.call(document.querySelectorAll("#s-actuals [data-line]"), function (i) { return i.value; }),
      remark: $("s-remark").value, newCustomer: !!newCustomer
    };
  }

  function submitSlip(newCustomer) {
    if (!$("s-mix").value) { flash("Choose the mix design this load was batched to.", "bad"); return; }
    var body = slipBody(newCustomer), path = "api/slip";
    if (editing) {
      path = "api/slip/correct";
      body.serial = editing.slip.serial; body.basedOn = editing.seq; body.reason = $("s-reason").value; body.by = $("s-by").value;
    }
    $("s-submit").disabled = true;
    api("POST", path, body).then(function (r) {
      $("s-submit").disabled = false;
      if (r.status === 409 && r.data.similar) { offerLookalikes(r.data); return; }
      if (!r.ok) { flash(r.data.error, "bad"); return; }
      var no = r.data.slip.number, serial = r.data.slip.serial, was = !!editing;
      flash((was ? "Slip " + no + " corrected." : "Slip " + no + " issued.") + " The ticket is below; print it for the driver.", "ok");
      resetSlipForm();
      load().then(function () { openTicket(serial); });
    });
  }

  function offerLookalikes(data) {
    $("lookalike-text").textContent = data.error;
    var box = $("lookalike-buttons");
    box.innerHTML = data.similar.map(function (n) { return '<button class="btn ghost" type="button" data-pick="' + esc(n) + '">Use "' + esc(n) + '"</button>'; }).join("") +
      '<button class="btn ghost" type="button" data-pick="">It is a different customer</button>';
    $("lookalike").hidden = false;
  }
  $("lookalike-buttons").addEventListener("click", function (e) {
    var b = e.target.closest("[data-pick]"); if (!b) return;
    $("lookalike").hidden = true;
    if (b.dataset.pick) { $("s-customer").value = b.dataset.pick; submitSlip(false); } else submitSlip(true);
  });

  $("slip-form").addEventListener("submit", function (e) { e.preventDefault(); submitSlip(false); });
  $("s-cancel").addEventListener("click", function () { resetSlipForm(); renderIssueForm(); });

  function resetSlipForm() {
    var op = $("s-operator").value;
    $("slip-form").reset(); $("s-operator").value = editing ? "" : op;
    editing = null; shownRev = null;
    $("lookalike").hidden = true;
    $("slip-form-title").textContent = "Issue a dispatch slip";
    $("s-submit").textContent = "Issue the slip";
    $("s-cancel").hidden = true; $("correct-banner").hidden = true;
    document.querySelectorAll(".correct-only").forEach(function (x) { x.hidden = true; });
  }

  function startCorrection(serial) {
    var v = S.slips[serial - 1]; if (!v) return;
    editing = v; shownRev = null;
    showTab("issue");
    renderIssueForm();
    var s = v.slip;
    $("s-mix").value = s.mix.code; $("s-at").value = s.batchedAt; $("s-customer").value = s.customer; $("s-site").value = s.site;
    $("s-m3").value = fmt(s.litres); $("s-slump").value = String(s.slumpMM); $("s-vehicle").value = s.vehicle;
    $("s-driver").value = s.driver; $("s-operator").value = s.operator; $("s-remark").value = s.remark;
    $("s-reason").value = ""; $("s-by").value = "";
    $("slip-form-title").textContent = "Correct slip " + s.number;
    $("s-submit").textContent = "Record the correction";
    $("s-cancel").hidden = false;
    $("correct-banner").innerHTML = "<strong>Correcting " + esc(s.number) + ".</strong> The slip keeps its number and the original stays in the book, marked as superseded. Change what was wrong, then say why.";
    $("correct-banner").hidden = false;
    document.querySelectorAll(".correct-only").forEach(function (x) { x.hidden = false; });
    drawActuals();
    $("slip-form-title").scrollIntoView({ block: "start" });
  }

  // ---------- slip cards ----------
  function chipFor(flag) {
    var cls = /outside|void|slump/.test(flag) ? "bad" : /not|entered|corrected/.test(flag) ? "warn" : "";
    return '<span class="chip ' + cls + '">' + esc(flag) + "</span>";
  }
  function slipCard(v, actions) {
    var s = v.slip, flagged = v.flags.some(function (f) { return /outside|slump/.test(f); });
    var hist = v.history.map(function (h) {
      return "<li>" + esc(h.kind) + " · entry " + esc(h.seq) + " · recorded " + esc(h.recordedAt) + " by " + esc(h.by) + (h.reason ? " · " + esc(h.reason) : "") + "</li>";
    }).join("");
    return '<article class="slip' + (v.void ? " void" : flagged ? " flagged" : "") + '">' +
      '<div class="head"><span class="no">' + esc(s.number) + "</span>" + (v.void ? '<span class="chip">VOID</span>' : "") +
      "<span>" + esc(s.mix.grade) + " · " + esc(s.mix.code) + " rev " + esc(s.mix.revision) + '</span><span class="m3">' + show3(s.litres) + " m3</span></div>" +
      '<p class="meta">' + esc(clock(s.batchedAt)) + " · " + esc(s.customer) + " · " + esc(s.site) + " · truck " + esc(s.vehicle) +
      " · slump " + esc(s.slumpMM) + " mm · operator " + esc(s.operator) + "</p>" +
      (v.flags.length ? '<div class="flags">' + v.flags.map(chipFor).join("") + "</div>" : "") +
      "<details><summary>History (" + v.history.length + ")</summary><ul>" + hist + "</ul></details>" +
      (actions ? '<div class="acts"><button type="button" data-ticket="' + s.serial + '">Ticket and batch record</button>' +
        (v.void ? "" : '<button type="button" data-correct="' + s.serial + '">Correct</button>' +
          '<button type="button" data-void="' + s.serial + '">Void</button>') + "</div>" +
        '<div class="voidform" hidden><div class="row2"><div class="field"><label>Why void it <input type="text" class="vr"></label></div>' +
        '<div class="field"><label>Your name <input type="text" class="vb"></label></div></div>' +
        '<button class="btn primary" type="button" data-dovoid="' + s.serial + '">Void ' + esc(s.number) + "</button></div>" : "") +
      "</article>";
  }

  function renderRecent() {
    var last = S.slips.slice(-5).reverse();
    $("recent").innerHTML = last.length ? last.map(function (v) { return slipCard(v, true); }).join("") : '<p class="empty">No slips yet.</p>';
  }

  function renderRegister() {
    if (!S) return;
    if (!$("r-from").value) $("r-from").value = daysAgo(30);
    if (!$("r-to").value) $("r-to").value = todayLocal();
    var from = $("r-from").value, to = $("r-to").value;
    $("r-export").href = "api/slips.csv?from=" + encodeURIComponent(from) + "&to=" + encodeURIComponent(to);
    var list = S.slips.filter(function (v) { var d = v.slip.batchedAt.slice(0, 10); return d >= from && d <= to; }).reverse();
    var outside = S.slips.length - list.length;
    $("register").innerHTML = (list.length ? list.map(function (v) { return slipCard(v, true); }).join("")
      : '<p class="empty">No slip was loaded between ' + esc(from) + " and " + esc(to) + ".</p>") +
      (outside ? '<p class="hint block">' + outside + " other slip(s) fall outside these dates.</p>" : "");
  }
  $("r-from").addEventListener("change", renderRegister);
  $("r-to").addEventListener("change", renderRegister);

  document.addEventListener("click", function (e) {
    var t = e.target.closest("[data-ticket],[data-correct],[data-void],[data-dovoid],[data-revise],[data-retire],[data-doretire],[data-rmline]");
    if (!t) return;
    if (t.dataset.ticket) openTicket(+t.dataset.ticket);
    else if (t.dataset.correct) startCorrection(+t.dataset.correct);
    else if (t.dataset.void) { var f = t.closest(".slip").querySelector(".voidform"); f.hidden = !f.hidden; }
    else if (t.dataset.dovoid) doVoid(+t.dataset.dovoid, t.closest(".slip"));
    else if (t.dataset.revise) startRevision(t.dataset.revise);
    else if (t.dataset.retire) { var g = t.closest(".mix").querySelector(".retireform"); g.hidden = !g.hidden; }
    else if (t.dataset.doretire) doRetire(t.dataset.doretire, t.closest(".mix"));
    else if (t.dataset.rmline !== undefined) { t.closest("tr").remove(); derived(); }
  });

  function doVoid(serial, card) {
    var v = S.slips[serial - 1];
    api("POST", "api/slip/void", { serial: serial, basedOn: v.seq, reason: card.querySelector(".vr").value, by: card.querySelector(".vb").value })
      .then(function (r) { if (!r.ok) { flash(r.data.error, "bad"); return; } flash("Slip " + v.slip.number + " is void. Its number stays used.", "ok"); load(); });
  }

  // ---------- ticket ----------
  var ticketFrom = "issue";
  function openTicket(serial) {
    var v = S.slips[serial - 1]; if (!v) return;
    var s = v.slip, m = s.mix, corrections = v.history.filter(function (h) { return h.kind === "correction"; });
    // IS 4926:2003 Annex G-1(p): the ticket names chemical AND mineral admixtures.
    var minerals = m.materials.filter(function (x) { return x.class === "mineral"; }).map(function (x) { return x.name; });
    var dl = function (rows) {
      return "<dl>" + rows.map(function (r) { return "<div><dt>" + esc(r[0]) + "</dt><dd" + (r[2] ? ' class="' + r[2] + '"' : "") + ">" + esc(r[1]) + "</dd></div>"; }).join("") + "</dl>";
    };
    var lines = v.lines.map(function (l) {
      return '<tr><td data-label="Material">' + esc(l.name) + '</td><td class="num" data-label="Target">' + show3(l.target) + " " + esc(l.unit) +
        '</td><td class="num" data-label="Batched">' + (l.actual.recorded ? show3(l.actual.value) + " " + esc(l.unit) : "not recorded") +
        '</td><td class="num" data-label="Deviation">' + (l.actual.recorded ? (l.devBP > 0 ? "+" : "") + fmt(l.devBP, 2) + " %" : "") +
        '</td><td data-label="Batching" class="st-' + esc(l.status.replace(" ", "")) + '">' + esc(l.status) + "</td></tr>";
    }).join("");
    $("ticket").innerHTML = '<div class="ticket-sheet">' +
      '<h3 id="t-title">' + esc(s.depot) + ': ready-mixed concrete delivery ticket</h3>' +
      '<p class="tno">No. ' + esc(s.number) + (v.void ? ' <span class="draft">VOID: ' + esc(v.voidReason) + "</span>" : "") + "</p>" +
      (corrections.length ? '<p class="small"><b>Corrected copy</b> (' + corrections.length + " correction(s); last: " + esc(corrections[corrections.length - 1].reason) + "). The first issue stays in the book.</p>" : "") +
      dl([
        ["Date", s.batchedAt.slice(0, 10)], ["Time of loading", s.batchedAt.slice(11)], ["Truck number", s.vehicle], ["Driver", s.driver || "-"],
        ["Purchaser", s.customer], ["Site", s.site],
        ["Grade / mix description", m.grade + " (" + m.code + " rev " + m.revision + ")"], ["Quantity", show3(s.litres) + " m3", "big"],
        ["Specified target workability", "slump " + m.targetSlumpMM + " mm ± " + m.slumpTolMM], ["Estimated slump at plant", s.slumpMM + " mm"],
        ["Type and grade of cement", m.cementType], ["Minimum cement content", m.minCementitious ? show3(m.minCementitious) + " kg/m3" : "not specified"],
        ["Maximum free w/c ratio", m.maxWC ? fmt(m.maxWC) : "not specified"], ["Nominal max. aggregate", m.maxAggMM + " mm"],
        ["Chemical admixture (generic)", m.admixtureType], ["Mineral admixture", minerals.length ? minerals.join(", ") : "none"],
        ["Plant operator", s.operator]
      ]) +
      '<p class="warning">' + esc(s.warning) + "</p>" +
      '<p class="small">Operator signature: ______________________</p>' +
      '<div class="site-fill"><p class="small"><b>On site</b> (filled in by hand)</p>' +
      dl([["Arrived on site", " "], ["Discharge completed", " "], ["Water / admixture added by supplier", " "],
        ["Extra water / admixture asked for by purchaser (sign)", " "], ["Pouring location", " "], ["Purchaser's signature, load received", " "]]) + "</div>" +
      '<h3 class="sub">Batch record (plant copy)</h3>' +
      '<div class="tablewrap" tabindex="0"><table class="breakdown stack"><thead><tr><th>Material</th><th class="num">Target</th><th class="num">Batched</th><th class="num">Deviation</th><th>Batching</th></tr></thead><tbody>' + lines + "</tbody></table></div>" +
      '<p class="small">Tolerances sealed into this slip: ' + (s.tol.confirmedBy ? "cement and mineral ±" + fmt(s.tol.cementitiousBP, 2) + " %, others ±" + fmt(s.tol.otherBP, 2) + " %, confirmed by " + esc(s.tol.confirmedBy) + " on " + esc(s.tol.confirmedOn) + " (" + esc(s.tol.source) + ")" : "none confirmed, so batching is not judged") + ".</p>" +
      '<p class="small">Issued ' + esc(v.issuedAt) + ". Book entry " + esc(v.seq) + ". Layout: BatchSlip's own working layout from the list in IS 4926:2003 Annex G (2003 printing), not a prescribed form.</p>" +
      "</div>";
    ticketFrom = current;
    document.querySelectorAll("main > section.panel").forEach(function (p) { p.hidden = p.id !== "panel-ticket"; });
    $("panel-ticket").scrollIntoView({ block: "start" });
  }
  $("t-close").addEventListener("click", function () { showTab(ticketFrom === "ticket" ? "issue" : ticketFrom); });
  $("t-print").addEventListener("click", function () { document.body.classList.add("print-ticket"); window.print(); });
  window.addEventListener("afterprint", function () { document.body.classList.remove("print-ticket", "print-day"); });

  // ---------- mix designs ----------
  function renderMixes() {
    $("mixes").innerHTML = S.mixes.length ? S.mixes.map(function (mv) {
      var last = mv.revisions[mv.revisions.length - 1], m = last.mix;
      var revs = mv.revisions.slice().reverse().map(function (r) {
        return "<details><summary>Revision " + esc(r.mix.revision) + ", approved " + esc(r.mix.approvedOn) + " by " + esc(r.mix.approvedBy) +
          (r.mix.change ? " · " + esc(r.mix.change) : "") + " · " + r.loads + " current load(s)</summary>" +
          '<div class="tablewrap" tabindex="0"><table class="breakdown stack"><thead><tr><th>Material</th><th>Class</th><th class="num">Per m3</th></tr></thead><tbody>' +
          r.mix.materials.map(function (x) { return '<tr><td data-label="Material">' + esc(x.name) + '</td><td data-label="Class">' + esc(x.class) + '</td><td class="num" data-label="Per m3">' + show3(x.perM3) + " " + esc(x.unit) + "</td></tr>"; }).join("") +
          "</tbody></table></div><p class=\"small\">Water/cementitious " + fmt(r.wc) + " · cementitious " + show3(r.cementitious) + " kg/m3 · all lines " + show3(r.massPerM3) + " per m3 · basis " + esc(r.mix.basis) + (r.mix.reference ? " · report " + esc(r.mix.reference) : "") + "</p></details>";
      }).join("");
      return '<article class="mix' + (mv.retired ? " retired" : "") + '"><h3>' + esc(mv.code) + " <span class=\"chip\">" + esc(m.grade) + "</span>" +
        (mv.retired ? '<span class="chip warn">retired from ' + esc(mv.retired.from) + "</span>" : "") + '<span class="chip">rev ' + esc(m.revision) + "</span></h3>" +
        '<p class="meta">' + esc(m.cementType) + " · " + esc(m.maxAggMM) + " mm aggregate · slump " + esc(m.targetSlumpMM) + " ± " + esc(m.slumpTolMM) + " mm · w/c " + fmt(last.wc) +
        (m.maxWC ? " (max " + fmt(m.maxWC) + ")" : "") + " · cementitious " + show3(last.cementitious) + " kg/m3 · admixture " + esc(m.admixtureType) + "</p>" + revs +
        (mv.retired ? '<p class="meta">Retired by ' + esc(mv.retiredBy) + ": " + esc(mv.reason) + "</p>" :
          '<div class="acts"><button type="button" data-revise="' + esc(mv.code) + '">Record a revision</button><button type="button" data-retire="' + esc(mv.code) + '">Retire</button></div>' +
          '<div class="retireform" hidden><div class="row3"><div class="field"><label>Retire from <input type="date" class="rt-from"></label></div>' +
          '<div class="field"><label>Why <input type="text" class="rt-reason"></label></div><div class="field"><label>Your name <input type="text" class="rt-by"></label></div></div>' +
          '<button class="btn primary" type="button" data-doretire="' + esc(mv.code) + '">Retire ' + esc(mv.code) + "</button></div>") +
        "</article>";
    }).join("") : '<p class="empty">No mix design recorded yet. Record the one your engineer approved below; every slip is batched to one.</p>';
  }

  function doRetire(code, card) {
    api("POST", "api/mix/retire", { code: code, from: card.querySelector(".rt-from").value, reason: card.querySelector(".rt-reason").value, by: card.querySelector(".rt-by").value })
      .then(function (r) { if (!r.ok) { flash(r.data.error, "bad"); return; } flash(code + " is retired. Loads already issued keep it.", "ok"); load(); });
  }

  var CLASSES = [["cement", "Cement"], ["mineral", "Mineral admixture"], ["fine", "Fine aggregate"], ["coarse", "Coarse aggregate"], ["water", "Water"], ["chemical", "Chemical admixture"]];
  var HINTS = { cement: "e.g. OPC 53", mineral: "e.g. fly ash", fine: "e.g. M-sand", coarse: "e.g. 20 mm", water: "Water", chemical: "e.g. PCE" };
  var lineNo = 0;
  function materialRow(x) {
    x = x || {}; var id = "ml" + (lineNo++), cls = x.class || "cement", unit = x.unit || (cls === "water" ? "L" : "kg");
    return '<tr><td data-label="Material"><input type="text" aria-label="Material name" class="ml-name" placeholder="' + esc(HINTS[cls]) + '" value="' + esc(x.name || "") + '"></td>' +
      '<td data-label="Class"><select aria-label="Class" class="ml-class">' + CLASSES.map(function (c) { return '<option value="' + c[0] + '"' + (c[0] === cls ? " selected" : "") + ">" + c[1] + "</option>"; }).join("") + "</select></td>" +
      '<td data-label="Unit"><select aria-label="Unit" class="ml-unit"><option value="kg"' + (unit === "kg" ? " selected" : "") + '>kg</option><option value="L"' + (unit === "L" ? " selected" : "") + ">L</option></select></td>" +
      '<td class="num" data-label="Per m3"><input type="text" inputmode="decimal" aria-label="Quantity per m3" class="ml-qty" placeholder="0.000" value="' + esc(x.perM3 !== undefined ? fmt(x.perM3) : "") + '"></td>' +
      '<td data-label=""><button class="linkbtn" type="button" data-rmline="' + id + '">Remove</button></td></tr>';
  }
  function blankMaterials() {
    $("m-materials").querySelector("tbody").innerHTML = ["cement", "mineral", "fine", "coarse", "coarse", "water", "chemical"].map(function (c) { return materialRow({ class: c }); }).join("");
  }
  function materialsFromForm() {
    return Array.prototype.map.call($("m-materials").querySelectorAll("tbody tr"), function (tr) {
      return { name: tr.querySelector(".ml-name").value, class: tr.querySelector(".ml-class").value, unit: tr.querySelector(".ml-unit").value, perM3: tr.querySelector(".ml-qty").value };
    });
  }
  function derived() {
    var cem = 0, water = 0, all = 0, bad = "";
    materialsFromForm().forEach(function (x) {
      if (!x.name.trim() && !x.perM3.trim()) return;
      var q = parseFixed(x.perM3, 3); if (q.v === undefined) { bad = x.name || "a line"; return; }
      all += q.v; if (x.class === "cement" || x.class === "mineral") cem += q.v; if (x.class === "water") water += q.v;
    });
    $("m-derived").innerHTML = bad ? "Check the quantity of " + esc(bad) + "." : cem ? "Water/cementitious <b>" + fmt(mulDivRound(water, 1000, cem)) + "</b> · cementitious <b>" + show3(cem) + "</b> kg/m3 · all lines " + show3(all) + " per m3 (from the quantities entered; free water also depends on aggregate moisture)." : "";
  }
  $("m-materials").addEventListener("input", derived);
  $("m-materials").addEventListener("change", function (e) {
    if (e.target.classList.contains("ml-class")) { var tr = e.target.closest("tr"); tr.querySelector(".ml-name").placeholder = HINTS[e.target.value]; if (e.target.value === "water") tr.querySelector(".ml-unit").value = "L"; }
    derived();
  });
  $("m-addline").addEventListener("click", function () { $("m-materials").querySelector("tbody").insertAdjacentHTML("beforeend", materialRow({ class: "coarse" })); });
  $("m-slumprule").addEventListener("click", function () {
    var t = parseInt($("m-slump").value, 10);
    if (!(t > 0)) { flash("Enter the target slump first.", "bad"); return; }
    $("m-slumptol").value = String(Math.min(25, Math.floor(t / 3))); // a third rounded down: the tighter band
  });

  function renderMixFormSelect() {
    var sel = $("m-revise"), keep = sel.value;
    sel.innerHTML = '<option value="">A new design</option>' + S.mixes.filter(function (m) { return !m.retired; })
      .map(function (m) { return '<option value="' + esc(m.code) + '">A revision of ' + esc(m.code) + "</option>"; }).join("");
    if (keep && mixByCode(keep) && !mixByCode(keep).retired) sel.value = keep;
    if (!$("m-materials").querySelector("tbody tr")) blankMaterials();
    mixMode();
  }
  function mixMode() {
    var rev = $("m-revise").value;
    $("m-change-field").hidden = !rev;
    $("m-code").disabled = !!rev;
    if (rev) $("m-code").value = rev;
    $("mix-form-title").textContent = rev ? "Record a revision of " + rev : "Record a new design";
    $("m-submit").textContent = rev ? "Record the revision" : "Record the design";
  }
  $("m-revise").addEventListener("change", function () {
    var rev = $("m-revise").value;
    if (rev) startRevision(rev); else { $("mix-form").reset(); blankMaterials(); mixMode(); derived(); }
  });
  function startRevision(code) {
    var mv = mixByCode(code), m = mv.revisions[mv.revisions.length - 1].mix;
    showTab("mixes");
    $("m-revise").value = code; mixMode();
    $("m-grade").value = m.grade; $("m-basis").value = m.basis; $("m-cement").value = m.cementType; $("m-agg").value = String(m.maxAggMM);
    $("m-slump").value = String(m.targetSlumpMM); $("m-slumptol").value = String(m.slumpTolMM);
    $("m-maxwc").value = m.maxWC ? fmt(m.maxWC) : ""; $("m-mincem").value = m.minCementitious ? fmt(m.minCementitious) : "";
    $("m-admix").value = m.admixtureType; $("m-ref").value = ""; $("m-change").value = "";
    $("m-on").value = todayLocal(); $("m-by").value = "";
    $("m-materials").querySelector("tbody").innerHTML = m.materials.map(materialRow).join("");
    derived();
    $("mix-form-title").scrollIntoView({ block: "start" });
  }
  $("mix-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var body = {
      reviseOf: $("m-revise").value, code: $("m-code").value, grade: $("m-grade").value, basis: $("m-basis").value, cementType: $("m-cement").value,
      maxAggMM: $("m-agg").value, targetSlumpMM: $("m-slump").value, slumpTolMM: $("m-slumptol").value, maxWC: $("m-maxwc").value,
      minCementitious: $("m-mincem").value, admixtureType: $("m-admix").value, materials: materialsFromForm(),
      approvedBy: $("m-by").value, approvedOn: $("m-on").value, reference: $("m-ref").value, change: $("m-change").value
    };
    api("POST", "api/mix", body).then(function (r) {
      if (!r.ok) { flash(r.data.error, "bad"); return; }
      var m = r.data.mix;
      flash(m.code + " revision " + m.revision + " recorded. Slips already issued keep the revision they were batched to.", "ok");
      $("mix-form").reset(); $("m-revise").value = ""; blankMaterials(); derived();
      load();
    });
  });

  // ---------- daily production ----------
  var dayTouched = false;
  $("d-date").addEventListener("change", function () { dayTouched = true; loadDay(); });
  function loadDay() {
    if (!dayTouched) $("d-date").value = todayLocal(); // "today" is read when you look, not when the page was opened
    var d = $("d-date").value; if (!d) return;
    api("GET", "api/day?date=" + encodeURIComponent(d)).then(function (r) {
      if (!r.ok) { flash(r.data.error, "bad"); return; }
      var R = r.data;
      if (!R.loads && !R.void.length) {
        $("day").innerHTML = '<p class="empty">No slip in this book was loaded on ' + esc(d) + ". That is not the same as no production: check the paper slips and the batching panel log for the day.</p>";
        return;
      }
      var counts = '<div class="counts"><div class="c"><div class="n">' + show3(R.litres) + '</div><div class="l">m3 dispatched</div></div>' +
        '<div class="c"><div class="n">' + R.loads + '</div><div class="l">loads</div></div>' +
        '<div class="c' + (R.void.length ? " warn" : "") + '"><div class="n">' + R.void.length + '</div><div class="l">void slips</div></div>' +
        '<div class="c' + (R.flagged ? " warn" : "") + '"><div class="n">' + R.flagged + '</div><div class="l">loads flagged</div></div></div>';
      var t = function (head, rows) {
        return '<div class="tablewrap" tabindex="0"><table class="breakdown stack"><thead><tr>' + head.map(function (h) { return "<th" + (h[1] ? ' class="num"' : "") + ">" + esc(h[0]) + "</th>"; }).join("") +
          "</tr></thead><tbody>" + rows.map(function (r) { return "<tr" + (r.cls ? ' class="' + r.cls + '"' : "") + ">" + r.cells.map(function (c, i) { return "<td" + (head[i][1] ? ' class="num"' : "") + ' data-label="' + esc(head[i][0]) + '">' + c + "</td>"; }).join("") + "</tr>"; }).join("") + "</tbody></table></div>";
      };
      var mixes = t([["Mix"], ["Grade"], ["Loads", 1], ["m3", 1]], R.mixes.map(function (m) { return { cells: [esc(m.code + " rev " + m.revision), esc(m.grade), m.loads, show3(m.litres)] }; }));
      var custs = t([["Customer"], ["Loads", 1], ["m3", 1]], R.customers.map(function (c) {
        return { cells: [esc(c.name) + spellings(c), c.loads, show3(c.litres)] };
      }));
      var mats = t([["Material"], ["Target, all loads", 1], ["Batched", 1], ["Target of those loads", 1], ["Loads not recorded", 1]], R.materials.map(function (m) {
        return { cells: [esc(m.name), show3(m.target) + " " + esc(m.unit), m.recorded ? show3(m.actual) + " " + esc(m.unit) + '<span class="sub2">' + m.recorded + " load(s)</span>" : "none recorded",
          m.recorded ? show3(m.targetOfThem) + " " + esc(m.unit) : "-", m.missing ? '<span class="st-notrecorded">' + m.missing + "</span>" : "0"] };
      }));
      var slips = t([["Slip"], ["Time"], ["Customer"], ["Mix"], ["m3", 1], ["Truck"], ["Checks"]], R.slips.concat(R.void).map(function (v) {
        return { cls: v.void ? "void" : "", cells: [esc(v.slip.number), esc(v.slip.batchedAt.slice(11)), esc(v.slip.customer), esc(v.slip.mix.grade + " · " + v.slip.mix.code + " r" + v.slip.mix.revision),
          v.void ? "void" : show3(v.slip.litres), esc(v.slip.vehicle), v.flags.length ? v.flags.map(chipFor).join(" ") : "none"] };
      }));
      $("day").innerHTML = '<p class="mixline">Plant: <b>' + esc(S.settings.plant || "not set") + "</b> · day of loading <b>" + esc(R.date) + "</b></p>" + counts + "<h3 class=\"sub\">Mixes supplied</h3>" + mixes + "<h3 class=\"sub\">Customers supplied</h3>" + custs +
        "<h3 class=\"sub\">Materials used</h3>" + mats + "<h3 class=\"sub\">Tickets dispatched</h3>" + slips +
        '<p class="hint block">Book head at ' + esc(clock(S.now)) + ': <span class="hash">' + esc(S.verify.head) + "</span> (" + (S.verify.ok ? "the chain verifies" : "THE CHAIN IS BROKEN at entry " + S.verify.brokenAt) + "). Write it down to anchor this record.</p>";
    });
  }
  function spellings(c) {
    var out = "";
    if (c.spellings.length > 1) out += '<span class="sub2">typed as ' + c.spellings.map(function (s) { return "\u201c" + esc(s.name) + "\u201d (" + s.loads + ")"; }).join(", ") + "</span>";
    if (c.lookAlikes.length) out += '<span class="sub2 st-notjudged">looks like ' + c.lookAlikes.map(function (n) { return "\u201c" + esc(n) + "\u201d"; }).join(", ") + ": same customer?</span>";
    return out;
  }
  $("d-print").addEventListener("click", function () { document.body.classList.add("print-day"); window.print(); });

  // ---------- customers ----------
  var custTouched = false;
  $("c-from").addEventListener("change", function () { custTouched = true; loadCustomers(); });
  $("c-to").addEventListener("change", function () { custTouched = true; loadCustomers(); });
  function loadCustomers() {
    if (!custTouched) { $("c-from").value = todayLocal().slice(0, 8) + "01"; $("c-to").value = todayLocal(); }
    api("GET", "api/customers?from=" + encodeURIComponent($("c-from").value) + "&to=" + encodeURIComponent($("c-to").value)).then(function (r) {
      if (!r.ok) { flash(r.data.error, "bad"); return; }
      var R = r.data;
      if (!R.customers.length) { $("customers").innerHTML = '<p class="empty">No current slip was loaded between ' + esc(R.from) + " and " + esc(R.to) + "." + (R.voidLoads ? " " + R.voidLoads + " void slip(s) fall in the range." : "") + "</p>"; return; }
      $("customers").innerHTML = '<div class="tablewrap" tabindex="0"><table class="breakdown stack"><thead><tr><th>Customer</th><th>By grade</th><th class="num">Loads</th><th class="num">m3</th></tr></thead><tbody>' +
        R.customers.map(function (c) {
          return '<tr><td data-label="Customer">' + esc(c.name) + spellings(c) + '<span class="sub2">' + esc(c.slips.join(", ")) + "</span></td>" +
            '<td data-label="By grade">' + c.grades.map(function (g) { return esc(g.grade) + ": " + show3(g.litres) + " m3 (" + g.loads + ")"; }).join("<br>") + "</td>" +
            '<td class="num" data-label="Loads">' + c.loads + '</td><td class="num" data-label="m3">' + show3(c.litres) + "</td></tr>";
        }).join("") +
        '<tr class="total"><td data-label="Customer">All customers</td><td data-label="By grade"></td><td class="num" data-label="Loads">' + R.loads + '</td><td class="num" data-label="m3">' + show3(R.litres) + "</td></tr></tbody></table></div>" +
        (R.voidLoads ? '<p class="hint block">' + R.voidLoads + " void slip(s) in this range are not counted.</p>" : "");
    });
  }

  // ---------- audit ----------
  function renderAudit() {
    if (!S) return;
    var v = S.verify;
    $("verify").innerHTML = '<div class="verify ' + (v.ok ? "ok" : "bad") + '"><p class="v">' +
      (v.ok ? "All " + v.entries + " entries verify." : "Broken at entry " + esc(v.brokenAt) + ": " + esc(v.problem)) + "</p>" +
      '<p class="small">' + (v.ok ? "Head hash" : "Hash of the last entry that verifies") + ': <span class="hash">' + esc(v.head) + "</span></p>" +
      (v.ok ? '<p class="small">This says the file agrees with itself. It does not say every entry is true: a wrong figure typed in stays wrong, and a correction is how to answer it.</p>' : "") + "</div>";
    var rows = S.slips.length || S.mixes.length ? "" : '<p class="empty">The book is empty.</p>';
    $("log").innerHTML = rows || logTable();
  }
  function logTable() {
    // Built from the views the state carries; the full log with hashes is the CSV download.
    var items = [];
    S.mixes.forEach(function (mv) { mv.revisions.forEach(function (r) { items.push({ seq: r.seq, at: r.recordedAt, what: "mix " + r.mix.code + " rev " + r.mix.revision + " (" + r.mix.grade + "), approved " + r.mix.approvedOn + " by " + r.mix.approvedBy }); }); });
    S.slips.forEach(function (v) { v.history.forEach(function (h) { items.push({ seq: h.seq, at: h.recordedAt, what: h.kind + " " + v.slip.number + (h.reason ? ": " + h.reason : "") + " · by " + h.by }); }); });
    items.sort(function (a, b) { return a.seq - b.seq; });
    return '<div class="tablewrap" tabindex="0"><table class="breakdown stack"><thead><tr><th class="num">Entry</th><th>Recorded</th><th>What</th></tr></thead><tbody>' +
      items.map(function (i) { return '<tr><td class="num" data-label="Entry">' + i.seq + '</td><td data-label="Recorded">' + esc(i.at) + '</td><td data-label="What">' + esc(i.what) + "</td></tr>"; }).join("") +
      "</tbody></table></div><p class=\"hint block\">Retirements are listed under Mix designs. Every entry, with its hashes, is in the CSV.</p>";
  }
  $("a-verify").addEventListener("click", function () {
    api("GET", "api/verify").then(function (r) { if (!r.ok) { flash(r.data.error, "bad"); return; } S.verify = r.data; renderAudit(); flash(r.data.ok ? "The chain verifies." : "The chain is broken at entry " + r.data.brokenAt + ".", r.data.ok ? "ok" : "bad"); });
  });

  // ---------- settings ----------
  function renderSettings() {
    var st = S.settings;
    $("g-plant").value = st.plant; $("g-market").value = st.market; $("g-prefix").value = st.prefix; $("g-warning").value = st.warning;
    $("g-tolcem").value = st.tol.cementitiousBP ? fmt(st.tol.cementitiousBP, 2) : ""; $("g-tolother").value = st.tol.otherBP ? fmt(st.tol.otherBP, 2) : "";
    $("g-tolsource").value = st.tol.source; $("g-confirm").value = "";
    $("g-tol-state").innerHTML = S.tolConfirmed
      ? "Confirmed by " + esc(st.tol.confirmedBy) + " on " + esc(st.tol.confirmedOn) + ". New slips are judged against these figures."
      : '<b class="st-notjudged">Not confirmed.</b> Until somebody confirms both figures, batched quantities are recorded and their deviation shown, but no load is judged within or outside tolerance.';
    $("g-preset-text").textContent = "IS 4926:2003 Annex E-1(a), as first printed: cement and mineral admixtures within ±2 % of the quantity, aggregate, chemical admixture and water within ±3 %. The standard has one amendment this tool's author has not read, and a Philippine plant works to its own specification (often ASTM C94). Check before confirming.";
  }
  $("g-preset").addEventListener("click", function () {
    $("g-tolcem").value = fmt(S.preset.cementitiousBP, 2); $("g-tolother").value = fmt(S.preset.otherBP, 2); $("g-tolsource").value = S.preset.source; $("g-confirm").value = "";
    flash("Filled in, not confirmed. Check the figures against the current standard or your specification, then confirm them with your name.", "");
  });
  $("settings-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("PUT", "api/settings", { plant: $("g-plant").value, market: $("g-market").value, prefix: $("g-prefix").value, warning: $("g-warning").value,
      tolCementitious: $("g-tolcem").value, tolOther: $("g-tolother").value, tolSource: $("g-tolsource").value, confirmBy: $("g-confirm").value })
      .then(function (r) { if (!r.ok) { flash(r.data.error, "bad"); return; } flash("Settings saved. Slips already issued keep what they were issued with.", "ok"); load(); });
  });

  blankMaterials();
  load();
})();
