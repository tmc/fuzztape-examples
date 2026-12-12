(() => {
  let state = null;
  let orderSeq = 1;

  function fmtCents(c) {
    const sign = c < 0 ? "-" : "";
    const abs = Math.abs(c);
    return `${sign}$${(abs / 100).toFixed(2)}`;
  }

  function render() {
    if (!state) return;
    window.__shopState = state;
    const status = document.getElementById("status");
    status.textContent = `Step: ${state.step} | Items: ${state.items} | Total: ${fmtCents(state.total_cents)}`;

    for (const name of ["browse", "shipping", "promo", "review", "confirmed"]) {
      const el = document.getElementById(`step-${name}`);
      if (el) el.hidden = state.step !== name;
    }

    const sel = document.getElementById("shipping-select");
    if (sel) sel.value = state.shipping;

    // Deep-UI planted bug: reachable only after Add -> Shipping(express) -> Promo("VIP50") -> Review.
    if (
      state.bug_deep_ui &&
      state.step === "review" &&
      state.shipping === "express" &&
      state.promo === "VIP50" &&
      state.items > 0
    ) {
      status.textContent = `Step: review | Items: ${state.items} | Total: $-5.00`;
      console.error("checkout invariant violation: negative total on express VIP50 review");
      throw new Error("negative total on express VIP50 review");
    }
  }

  async function post(url, body) {
    const resp = await fetch(url, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
    if (resp.ok) {
      state = await resp.json();
      render();
    }
  }

  document.getElementById("add-widget").addEventListener("click", () => post("/api/cart/add", { price_cents: 4000 }));
  document.getElementById("add-pro").addEventListener("click", () => post("/api/cart/add", { price_cents: 10000 }));
  document.getElementById("to-shipping").addEventListener("click", () => post("/api/step", { step: "shipping" }));
  document.getElementById("shipping-select").addEventListener("change", (e) => post("/api/shipping", { method: e.target.value }));
  document.getElementById("to-promo").addEventListener("click", () => post("/api/step", { step: "promo" }));
  document.getElementById("apply-promo").addEventListener("click", () => {
    const code = document.getElementById("promo-input").value;
    return post("/api/promo", { code });
  });
  document.getElementById("to-review").addEventListener("click", () => post("/api/step", { step: "review" }));
  document.getElementById("place-order").addEventListener("click", () => post("/api/checkout", { token: `ord-${orderSeq++}` }));
  document.getElementById("back-browse").addEventListener("click", () => post("/api/step", { step: "browse" }));
  document.getElementById("new-order").addEventListener("click", () => post("/api/reset", {}));

  fetch("/api/state").then((r) => r.json()).then((s) => { state = s; render(); });
})();
