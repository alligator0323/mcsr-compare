"use strict";

// Formatting mirrors FormatMs / FormatDiffMs in render.go.
function fmtMs(ms) {
  if (!isFinite(ms)) return "-";
  const tenths = Math.round(ms / 100);
  const m = Math.floor(tenths / 600);
  const s = Math.floor((tenths % 600) / 10);
  const t = tenths % 10;
  return m + ":" + String(s).padStart(2, "0") + "." + t;
}
function fmtDiff(ms) {
  if (Math.round(ms / 100) === 0) return "0:00.0";
  return (ms < 0 ? "-" : "+") + fmtMs(Math.abs(ms));
}
function pct(n, total) {
  return total === 0 ? 0 : (100 * n) / total;
}

function el(tag, cls, text) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined) e.textContent = text;
  return e;
}

const $ = (id) => document.getElementById(id);
let last = null;

function selectedStat() {
  return document.querySelector('input[name="stat"]:checked').value;
}

function render() {
  if (!last) return;
  const [a, b] = last.players;
  const stat = selectedStat();
  const key = stat === "median" ? "medianMs" : "meanMs";

  const title = $("title");
  title.textContent = "";
  title.append(el("span", "n1", a.nickname), " vs ", el("span", "n2", b.nickname));

  let meta =
    "Matches analysed: " + a.matchesAnalyzed + " and " + b.matchesAnalyzed +
    " (skipped " + a.matchesSkipped + " and " + b.matchesSkipped +
    "; own forfeits " + a.forfeits + " and " + b.forfeits + "). n is the number of matches that reached each event.";
  if (last.offline) meta += " Offline data.";
  $("meta").textContent = meta;

  // Head-to-head record this season
  const h2h = $("h2h");
  h2h.textContent = "";
  if (last.headToHead) {
    const h = last.headToHead;
    h2h.hidden = false;
    if (h.total === 0) {
      h2h.textContent = "Season " + h.season + " head-to-head (ranked): no matches between them yet.";
    } else {
      h2h.append(
        "Season " + h.season + " head-to-head (ranked): ",
        el("span", "n1", a.nickname + " " + h.winsA),
        " \u2013 ",
        el("span", "n2", h.winsB + " " + b.nickname)
      );
      if (h.draws) h2h.append(" (" + h.draws + (h.draws === 1 ? " draw" : " draws") + ")");
    }
  } else {
    h2h.hidden = true;
  }

  // Split times
  const ladder = $("splits");
  ladder.textContent = "";
  for (const info of last.metrics) {
    const sa = a.metrics[info.key];
    const sb = b.metrics[info.key];
    const row = el("div", "row");
    row.append(el("div", "label", info.label));

    const bars = el("div", "bars");
    const max = Math.max(sa.n ? sa[key] : 0, sb.n ? sb[key] : 0);
    [[sa, "a"], [sb, "b"]].forEach(([s, side]) => {
      const bar = el("div", "bar " + side);
      if (s.n === 0) {
        bar.append(el("span", "time", "no data"));
      } else {
        const fill = el("div", "fill");
        fill.style.width = Math.max(1, (s[key] / max) * 70) + "%";
        const time = el("span", "time", fmtMs(s[key]) + " ");
        time.append(el("small", "", "n=" + s.n));
        bar.append(fill, time);
      }
      bars.append(bar);
    });
    row.append(bars);

    const verdict = el("div", "verdict");
    if (sa.n && sb.n) {
      const d = sa[key] - sb[key];
      if (Math.round(d / 100) === 0) {
        verdict.textContent = "Tie";
      } else {
        const winner = d < 0 ? a : b;
        const cls = d < 0 ? "n1" : "n2";
        verdict.append(el("span", cls, winner.nickname), " is faster by ", el("b", "", fmtMs(Math.abs(d))));
      }
    }
    row.append(verdict);
    ladder.append(row);
  }

  const sumDeath = (p) => Object.values(p.metrics).reduce((n, m) => n + (m.excludedByDeath || 0), 0);
  const da = sumDeath(a);
  const db = sumDeath(b);
  const ea = a.fortressFirst + a.fortressSoon;
  const eb = b.fortressFirst + b.fortressSoon;
  const notes = [];
  if (da || db) {
    notes.push(
      "A split time is left out for a run that had a death in that split (values left out: " +
      a.nickname + " " + da + ", " + b.nickname + " " + db + ")."
    );
  }
  if (ea || eb) {
    notes.push(
      "Runs where the fortress came before the bastion, or within " + last.fortressWindowSec +
        "s after it, were left out of the fortress average (" + a.nickname + " " + ea + ", " + b.nickname + " " + eb +
        "); those where it came before the bastion were also left out of the bastion average."
    );
  }
  $("note").textContent = notes.join(" ");

  // Deaths: bar height is the raw number of deaths in the split, on one
  // scale shared by both players. Percentages are shown underneath.
  const deaths = $("deaths");
  deaths.textContent = "";
  let maxCount = 0;
  for (const s of last.splits) {
    maxCount = Math.max(maxCount, a.deaths[s.key], b.deaths[s.key]);
  }
  for (const s of last.splits) {
    const col = el("div", "col");
    const plot = el("div", "plot");
    [[a, "a"], [b, "b"]].forEach(([p, side]) => {
      const count = p.deaths[s.key];
      const pillar = el("div", "pillar " + side);
      pillar.title = p.nickname + ": " + count + " of " + p.deathTotal + " deaths (" + Math.round(pct(count, p.deathTotal)) + "%)";
      pillar.append(el("span", "pct", String(count)));
      const fill = el("div", "col-fill");
      fill.style.height = (maxCount ? (count / maxCount) * 85 : 0) + "%";
      pillar.append(fill);
      plot.append(pillar);
    });
    col.append(plot, el("div", "cap", s.label));
    col.append(
      el("div", "counts", Math.round(pct(a.deaths[s.key], a.deathTotal)) + "% / " + Math.round(pct(b.deaths[s.key], b.deathTotal)) + "%")
    );
    deaths.append(col);
  }
  $("deathnote").textContent =
    "Total deaths: " + a.nickname + " " + a.deathTotal + ", " + b.nickname + " " + b.deathTotal +
    ". Percentages under each column are the share of each player's own deaths (player 1 / player 2).";

  $("results").hidden = false;
}

async function compare(evt) {
  evt.preventDefault();
  const status = $("status");
  const go = $("go");
  status.className = "status";
  status.textContent = "Loading matches. The first run for a player can take a minute while match details are fetched and cached.";
  go.disabled = true;

  const params = new URLSearchParams({
    p1: $("p1").value.trim(),
    p2: $("p2").value.trim(),
    matches: $("matches").value || "50",
  });
  if ($("skip").checked) params.set("skipForfeits", "1");

  try {
    const resp = await fetch("/api/compare?" + params.toString());
    const body = await resp.json();
    if (!resp.ok) throw new Error(body.error || "Request failed (" + resp.status + ")");
    last = body;
    status.textContent = "";
    render();
  } catch (err) {
    status.className = "status error";
    status.textContent = err.message;
  } finally {
    go.disabled = false;
  }
}

let nextSlot = "p1";

// Put a name into the first empty box, otherwise alternate between the two.
function fillName(name) {
  const slot = !$("p1").value ? "p1" : !$("p2").value ? "p2" : nextSlot;
  $(slot).value = name;
  nextSlot = slot === "p1" ? "p2" : "p1";
}

async function loadSuggestions() {
  const hint = $("suggest-hint");
  const list = $("suggest-list");
  const shuffle = $("shuffle");
  shuffle.disabled = true;
  try {
    const resp = await fetch("/api/players/random");
    const body = await resp.json();
    if (!resp.ok) throw new Error(body.error || "Request failed (" + resp.status + ")");
    list.textContent = "";
    for (const p of body.players) {
      const li = el("li");
      const btn = el("button");
      btn.type = "button";
      if (p.eloRank) btn.append(el("span", "rank", "#" + p.eloRank));
      btn.append(el("span", "name", p.nickname));
      if (p.eloRate) btn.append(el("span", "elo", String(p.eloRate)));
      btn.addEventListener("click", () => fillName(p.nickname));
      li.append(btn);
      list.append(li);
    }
    hint.textContent = body.offline
      ? "Offline mode: these are the bundled sample players. Click one to fill a name box."
      : "Ten random players from the top " + body.poolSize + " of the ranked leaderboard. Click one to fill a name box, or shuffle for new ones.";
  } catch (err) {
    list.textContent = "";
    hint.textContent = "Could not load suggestions: " + err.message;
  } finally {
    shuffle.disabled = false;
  }
}

async function init() {
  $("shuffle").addEventListener("click", loadSuggestions);
  loadSuggestions();
  $("form").addEventListener("submit", compare);
  document.querySelectorAll('input[name="stat"]').forEach((r) => r.addEventListener("change", render));
  try {
    const info = await (await fetch("/api/info")).json();
    $("matches").value = info.defaultMatches;
    $("matches").max = info.maxMatches;
    $("matches").title = "At most " + info.maxMatches + " matches per player";
    if (info.offline) {
      const note = $("offline");
      note.hidden = false;
      note.textContent = "Offline mode: only the bundled sample players are available.";
      if (info.players && info.players.length >= 2) {
        $("p1").value = info.players[0];
        $("p2").value = info.players[1];
      }
    }
  } catch (e) {
    /* the page still works without /api/info */
  }
}
init();
