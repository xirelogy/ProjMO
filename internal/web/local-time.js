// Keep the original instant in datetime and use the browser's locale and zone.
function formatLocalTimes(root) {
  const localTime = new Intl.DateTimeFormat(readerUI.locale, {
    year: "numeric", month: "short", day: "numeric",
    hour: "numeric", minute: "2-digit", second: "2-digit", timeZoneName: "short",
  });
  for (const element of root.querySelectorAll("time[datetime]")) {
    const instant = new Date(element.dateTime);
    if (Number.isNaN(instant.getTime())) continue;
    element.textContent = localTime.format(instant);
    element.title = localTime.resolvedOptions().timeZone;
  }
}
formatLocalTimes(document);
document.addEventListener("reader-language", () => formatLocalTimes(document));

// Style the Status column in Markdown registers without changing the source
// or interpreting its text as HTML. Leave empty cells and code samples alone.
const register = document.querySelector("article > .document[data-status-tones]");
const statusTones = JSON.parse(register?.dataset.statusTones ?? "{}");
for (const table of register?.querySelectorAll("table:not(.contributions)") ?? []) {
  for (const header of table.querySelectorAll("thead th")) {
    if (header.textContent.trim().toLowerCase() !== "status") continue;
    for (const row of table.querySelectorAll("tbody tr")) {
      const cell = row.cells[header.cellIndex];
      const label = cell?.textContent.trim();
      if (!label || label === "—" || cell.querySelector("code, img")) continue;
      const badge = document.createElement("span");
      badge.className = "status";
      badge.dataset.status = label;
      const key = label.toLowerCase();
      badge.dataset.tone = Object.hasOwn(statusTones, key) ? statusTones[key] : "gray";
      badge.dataset.category = "";
      badge.append(...cell.childNodes);
      cell.append(badge);
    }
  }
}

// The batch links also work as ordinary navigation. On a local switch,
// keep the rest of the document (including expanded effort details) intact.
function showMemberView() {
  const members = document.querySelector(".members");
  if (!members) return;
  const links = members.querySelectorAll(".views a");
  const selected = Array.from(links).find(link => link.pathname === location.pathname);
  if (!selected) return;
  const board = selected === links[1];
  for (const link of links) {
    if (link === selected) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
  }
  members.querySelector(".member-list").hidden = board;
  members.querySelector(".member-board").hidden = !board;
  members.querySelector(".grouping").hidden = !board;
  members.querySelector(".today-filter").href = selected.dataset.today;
  document.querySelector(".bar a").href = selected.href;
}

if (document.querySelector(".members")) {
  // Planned today can replace the entire section after a time zone change.
  document.addEventListener("click", event => {
    const link = event.target.closest(".members .views a");
    if (!link || event.defaultPrevented || event.button !== 0 ||
        event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    if (link.pathname === location.pathname) return;
    const top = link.getBoundingClientRect().top;
    history.pushState(null, "", link.href);
    showMemberView();
    link.focus({ preventScroll: true });
    // A wrapped toolbar or a shorter board can move the selector.
    window.scrollBy(0, link.getBoundingClientRect().top - top);
  });
  window.addEventListener("popstate", showMemberView);
}

// Calendar days are local to the reader. Recompute at midnight and on return
// from a sleeping tab, including after crossing a time zone.
let results = document.querySelector("[data-day]");
if (results) {
  let timer, pending;
  async function showPlan() {
    clearTimeout(timer);
    const now = new Date();
    const next = new Date(now);
    next.setHours(24, 0, 0, 0);
    timer = setTimeout(showPlan, next - now + 50);
    const month = String(now.getMonth() + 1).padStart(2, "0");
    const day = String(now.getDate()).padStart(2, "0");
    const date = now.getFullYear() + "-" + month + "-" + day;
    if (pending === date) return;
    pending = null;
    results.querySelector(".calendar-error")?.remove();
    // Usually the server already rendered the local day. When it differs,
    // have the same query recalculate counts, folders and pagination.
    if (results.dataset.day !== date) {
      pending = date;
      try {
        const response = await fetch(location.href, { headers: { "X-ProjMO-Day": date } });
        if (!response.ok) throw new Error("Failed to load schedule");
        const page = new DOMParser().parseFromString(await response.text(), "text/html");
        if (pending !== date) return;
        const updated = page.querySelector("[data-day]");
        if (updated?.dataset.day !== date) throw new Error("Unexpected schedule date");
        readerUI.render(updated);
        formatLocalTimes(updated);
        results.replaceWith(updated);
        results = updated;
        showMemberView();
      } catch {
        if (pending !== date) return;
        const warning = document.createElement("p");
        warning.className = "calendar-error";
        warning.setAttribute("role", "alert");
        readerUI.write(warning, "Could not load your local day. Showing " + results.dataset.day + ". Reload to retry.");
        results.prepend(warning);
      }
      pending = null;
    }
    results.removeAttribute("aria-busy");
  }
  showPlan();
  window.addEventListener("pageshow", showPlan);
  document.addEventListener("visibilitychange", showPlan);
}

// A temporary time limit stays in the tab. Compare the server's exact
// minute totals, independently of the rounded values shown in the reader.
for (const panel of document.querySelectorAll(".demand-limit")) {
  const input = panel.querySelector("input");
  const output = panel.querySelector("output");
  const known = Number(panel.dataset.known);
  const combined = Number(panel.dataset.combined);
  const knownMax = Number(panel.dataset.knownMax);
  const combinedMax = Number(panel.dataset.combinedMax);
  const chart = panel.closest(".demand").querySelector(".estimate-chart");
  const { t } = readerUI;
  const balance = minutes => {
    if (!minutes) return t("exact fit");
    const hours = Number((Math.abs(minutes) / 60).toFixed(2));
    return t(hours + (minutes < 0 ? "h over" : "h left"));
  };
  const compare = () => {
    if (chart) chart.hidden = true;
    output.classList.remove("warning");
    if (!input.value && !input.validity.badInput) {
      output.textContent = "";
      return;
    }
    const raw = input.valueAsNumber * 60;
    const minutes = Math.round(raw);
    if (!input.validity.valid || !Number.isSafeInteger(minutes) || Math.abs(raw - minutes) > 1e-8) {
      output.classList.add("warning");
      output.textContent = t("Enter nonnegative hours in whole minutes.");
      return;
    }
    const describe = (min, max) => {
      if (min === max) return balance(minutes - min);
      const fit = minutes >= max ? "Fits" : minutes < min ? "Exceeds" : "May fit";
      return t(fit) + " · " + balance(minutes - max) + " " + t("to") + " " + balance(minutes - min);
    };
    if (chart) {
      const scale = Math.max(minutes, combinedMax);
      const bar = chart.querySelector(".estimate-bar");
      bar.firstElementChild.style.width = (combinedMax / scale * 100) + "%";
      bar.style.setProperty("--lower", (combined / combinedMax * 100) + "%");
      bar.lastElementChild.style.left = (minutes / scale * 100) + "%";
      chart.hidden = false;
    }
    const parts = [describe(known, knownMax)];
    if (known !== combined || knownMax !== combinedMax) {
      parts[0] += " " + t("on known demand");
      parts.push(describe(combined, combinedMax) + " " + t("including approximations"));
    }
    if (panel.dataset.provisional === "yes") parts.push(t("provisional"));
    output.classList.toggle("warning", minutes < combinedMax);
    output.textContent = parts.join(" · ");
  };
  input.addEventListener("input", compare);
  document.addEventListener("reader-language", compare);
  compare();
  panel.hidden = false;
}

// Holder intent is a snapshot. Keep the countdown current without implying
// that a different process cannot have renewed or released the reservation.
for (const item of document.querySelectorAll(".local-activity li")) {
  const expires = Date.parse(item.querySelector("time").dateTime);
  const remaining = item.querySelector(".until");
  const update = () => {
    const minutes = Math.ceil((expires - Date.now()) / 60000);
    readerUI.write(remaining, minutes > 0 ? minutes + " min left · " : "Expiry reached · ");
    if (minutes > 0) setTimeout(update, Math.min(30000, expires - Date.now()));
  };
  update();
}
