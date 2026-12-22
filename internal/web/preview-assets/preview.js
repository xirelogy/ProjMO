(() => {
  let current = document.querySelector(".preview");

  async function enhance(root) {
    readerUI.render(root);
    prepareTables(root);
    formatLocalTimes(root);
    for (const code of root.querySelectorAll('pre code[class^="language-"]')) {
      const lang = code.className.slice(9);
      if (window.hljs?.getLanguage(lang)) hljs.highlightElement(code);
    }
    const images = [...root.querySelectorAll("img[src]:not([src=''])")];
    await Promise.allSettled([renderDiagrams(root), ...images.map(image => image.decode())]);
  }

  function unavailable() {
    readerUI.write(document.querySelector("title"), "Previews · ProjMO");
    readerUI.write(current, "This preview has expired or was removed.");
    current.setAttribute("role", "status");
  }

  function expires(section) {
    return Date.parse(section.querySelector(".preview-meta span:last-child time").dateTime);
  }

  async function poll() {
    try {
      const {id, revision} = current.dataset;
      const response = await fetch(location.pathname, {
        headers: {"If-None-Match": '"' + id + '-' + revision + '"'},
        cache: "no-store", redirect: "error",
      });
      if (response.status === 410) return unavailable();
      if (response.status === 200) {
        const page = new DOMParser().parseFromString(await response.text(), "text/html");
        const next = page.querySelector(".preview");
        if (next?.dataset.id === id && Number(next.dataset.revision) > Number(revision)) {
          // Finish rendering the replacement before swapping the visible page.
          document.adoptNode(next);
          await enhance(next);
          if (Date.now() >= expires(next)) return unavailable();
          document.title = page.title;
          current.replaceWith(next);
          current = next;
        }
      }
    } catch {
      // Preserve the last complete revision across a reader restart.
    }
    const remaining = expires(current) - Date.now();
    if (remaining <= 0) return unavailable();
    setTimeout(poll, Math.min(2000, remaining));
  }

  if (current.hasAttribute("data-interactive")) {
    startQuestions(current, enhance, expires);
    return;
  }
  enhance(current);
  setTimeout(poll, Math.max(0, Math.min(2000, expires(current) - Date.now())));
})();
