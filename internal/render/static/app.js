// Search, reveal and copy. Values are fetched one at a time from /api/reveal
// and held only in the DOM until the page is reloaded or hidden again.
(function () {
  "use strict";

  const search = document.getElementById("search");
  const noMatch = document.getElementById("no-match");
  const toast = document.getElementById("toast");
  const MASK = "••••••••";

  function filter() {
    const q = search.value.trim().toLowerCase();
    let shown = 0;
    document.querySelectorAll(".secret").forEach(function (sec) {
      const hit = !q || sec.dataset.search.includes(q);
      sec.hidden = !hit;
      if (hit) shown++;
      // Within a matching secret, narrow rows when the query matches keys.
      const rows = sec.querySelectorAll(".entry");
      const keyHits = q ? Array.from(rows).filter(r => r.dataset.key.includes(q)) : [];
      rows.forEach(function (r) {
        r.hidden = keyHits.length > 0 && !keyHits.includes(r);
      });
    });
    document.querySelectorAll(".group").forEach(function (g) {
      g.hidden = !g.querySelector(".secret:not([hidden])");
    });
    noMatch.hidden = shown > 0;
  }

  async function fetchValue(el) {
    const res = await fetch("/api/reveal", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Requested-With": "smw" },
      body: JSON.stringify({ project: el.dataset.project, secret: el.dataset.secret, key: el.dataset.key }),
      credentials: "same-origin",
      cache: "no-store",
    });
    if (!res.ok) throw new Error((await res.text()) || res.statusText);
    return (await res.json()).value;
  }

  function showToast(msg) {
    toast.textContent = msg;
    toast.hidden = false;
    clearTimeout(showToast.t);
    showToast.t = setTimeout(function () { toast.hidden = true; }, 1800);
  }

  document.addEventListener("click", async function (e) {
    const btn = e.target.closest("button.reveal, button.copy");
    if (!btn) return;
    const row = btn.closest(".entry");
    const val = row.querySelector(".val code");
    try {
      if (btn.classList.contains("reveal")) {
        if (val.classList.contains("masked")) {
          val.textContent = await fetchValue(val);
          val.classList.remove("masked");
          btn.textContent = "Hide";
        } else {
          val.textContent = MASK;
          val.classList.add("masked");
          btn.textContent = "Reveal";
        }
      } else {
        const v = val.classList.contains("masked") ? await fetchValue(val) : val.textContent;
        await navigator.clipboard.writeText(v);
        showToast("Copied " + val.dataset.key);
      }
    } catch (err) {
      showToast("Failed: " + err.message);
    }
  });

  search.addEventListener("input", filter);
  document.addEventListener("keydown", function (e) {
    if (e.key === "/" && document.activeElement !== search) {
      e.preventDefault();
      search.focus();
    } else if (e.key === "Escape" && document.activeElement === search) {
      search.value = "";
      filter();
    }
  });
})();
