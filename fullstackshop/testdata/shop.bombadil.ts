// Side-by-side Bombadil specification for fullstackshop, expressing the same
// safety and liveness properties as testdata/shop.txtar.
import { always, eventually, extract, now } from "@antithesishq/bombadil";

const totalCents = extract((state) => {
  const s = (state.window as any).__shopState;
  return s ? s.total_cents : 0;
});

const statusText = extract((state) => {
  return state.document.getElementById("status")?.textContent ?? "";
});

const step = extract((state) => {
  const s = (state.window as any).__shopState;
  return s ? s.step : "browse";
});

// Safety: total never goes negative in state or rendered DOM.
export const nonNegativeTotal = always(now(() => totalCents.current >= 0));
export const noNegativeDomTotal = always(now(() => !statusText.current.includes("$-")));

// Liveness: reaching review eventually leads to confirmed.
export const reviewConfirms = always(
  now(() => step.current === "review").implies(
    eventually(now(() => step.current === "confirmed"))
  )
);
