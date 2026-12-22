// The link fragment never travels in the request URL. Keep the
// fragment intact when navigating between headings inside a prompt.
function startQuestions(current, enhance, expires) {
  const token = location.hash.slice(1);
  if (!token) return;
  const endpoint = location.pathname + "/answers";
  const headers = { "X-Preview-Token": token };
  const request = { cache: "no-store", redirect: "error", credentials: "omit" };
  let tag = "",
    dirty = false,
    sharing = false,
    conflict = false,
    stopped = false;

  function unavailable() {
    stopped = true;
    readerUI.write(document.querySelector("title"), "Previews · ProjMO");
    readerUI.write(current, "This preview expired, was removed or the link is invalid.");
    current.setAttribute("role", "status");
  }

  function warnChanged() {
    conflict = true;
    const alert = current.querySelector("[role=alert]");
    const link = document.createElement("a");
    link.href = location.href;
    link.target = "_blank";
    link.rel = "noopener";
    readerUI.write(link, "Review the latest version in another tab");
    alert.replaceChildren(
      "This preview changed. Your edits are still here. ",
      link,
      " and copy over any edits you want to keep.",
    );
    alert.dataset.ui = "";
    readerUI.render(current);
    current.querySelector(".share").disabled = true;
  }

  function edited() {
    dirty = true;
    readerUI.write(current.querySelector(".share-bar small"), "Unsaved changes in this tab");
    current.querySelector(".share").disabled = sharing || conflict;
  }

  function collect() {
    const answers = Object.create(null);
    for (const q of current.querySelectorAll("[data-question]")) {
      const text = q.querySelector("textarea").value;
      const choice = q.querySelector("input[type=radio]:checked");
      const answer = {};
      if (text.trim()) answer.text = text;
      if (choice) answer.option_id = choice.value;
      if (choice || text.trim()) answers[q.dataset.question] = answer;
    }
    return {
      revision: Number(current.dataset.revision),
      answer_revision: Number(current.dataset.answerRevision),
      answers,
    };
  }

  async function share() {
    if (sharing || conflict || !dirty) return;
    const button = current.querySelector(".share");
    const alert = current.querySelector("[role=alert]");
    const body = JSON.stringify(collect());
    readerUI.write(alert, "");
    sharing = button.disabled = true;
    try {
      const response = await fetch(endpoint, {
        ...request,
        method: "POST",
        body,
        headers: { ...headers, "Content-Type": "application/json" },
      });
      if (response.status === 410) return unavailable();
      if (response.status === 409) return warnChanged();
      if (response.status === 400) {
        readerUI.write(alert, "Check the answers and keep feedback under 256 KiB in total.");
        return;
      }
      if (!response.ok) throw Error();
      const result = await response.json();
      dirty = JSON.stringify(collect()) !== body;
      current.dataset.answerRevision = result.answer_revision;
      tag = response.headers.get("ETag");
      readerUI.write(
        current.querySelector("strong[data-count]"),
        result.answered + " of " + result.total + " saved",
      );
      if (!dirty)
        readerUI.write(
          current.querySelector(".share-bar small"),
          "Saved. Ask the agent to check your answers.",
        );
    } catch {
      readerUI.write(
        alert,
        "Could not confirm that your answers were saved. Check the reader and try again.",
      );
    } finally {
      sharing = false;
      button.disabled = !dirty || conflict;
    }
  }

  async function loadImage(img, revision) {
    const url = location.pathname + "/assets/" + revision + "/" + img.dataset.asset;
    const response = await fetch(url, { ...request, headers });
    if (!response.ok) return;
    const blob = URL.createObjectURL(await response.blob());
    try {
      img.src = blob;
      await img.decode();
    } finally {
      URL.revokeObjectURL(blob);
    }
  }

  function show(next) {
    next.querySelector(".share").addEventListener("click", share);
    next.addEventListener("input", edited);
    next.addEventListener("click", (event) => {
      const link = event.target.closest('a[href^="#"]');
      if (link && link.closest("article")) {
        event.preventDefault();
        if (link.hash) {
          let id = link.hash.slice(1);
          try {
            id = decodeURIComponent(id);
          } catch {
            return;
          }
          document.getElementById(id)?.scrollIntoView();
        }
      }
      if (event.target.matches(".clear")) {
        const radio = event.target.parentElement.querySelector("input:checked");
        if (radio) {
          radio.checked = false;
          edited();
        }
      }
    });
    current.replaceWith(next);
    current = next;
    document.title = next.querySelector("h1").textContent + " · ProjMO";
    Promise.allSettled(
      [...next.querySelectorAll("img[data-asset]")].map((img) =>
        loadImage(img, next.dataset.revision),
      ),
    );
    enhance(next);
  }

  async function poll() {
    if (stopped) return;
    try {
      if (sharing) return;
      const previous = tag;
      const response = await fetch(endpoint, {
        ...request,
        headers: { ...headers, "If-None-Match": tag },
      });
      if (response.status === 410) return unavailable();
      if (response.status === 304) {
        if (current.dataset.offline) {
          delete current.dataset.offline;
          readerUI.write(
            current.querySelector(".share-bar small"),
            dirty ? "Unsaved changes in this tab" : "Ask the agent to check after saving.",
          );
        }
        return;
      }
      if (!response.ok) throw Error();
      const html = await response.text();
      if (previous !== tag || sharing) return;
      tag = response.headers.get("ETag");
      if (dirty) return warnChanged();
      const page = new DOMParser().parseFromString(html, "text/html");
      show(page.querySelector(".preview"));
    } catch {
      if (!tag) {
        readerUI.write(current, "Unable to load questions. Check the reader and the full link.");
      } else if (!conflict && !sharing) {
        current.dataset.offline = "yes";
        readerUI.write(
          current.querySelector(".share-bar small"),
          "Reader unreachable. Replies cannot be confirmed.",
        );
      }
    } finally {
      if (!stopped) {
        const remaining = tag ? expires(current) - Date.now() : Infinity;
        if (remaining <= 0) unavailable();
        else setTimeout(poll, Math.min(2000, remaining));
      }
    }
  }

  poll();
}
