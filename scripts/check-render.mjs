import { spawn } from "node:child_process";
import fs from "node:fs";

const brave = process.env.BRAVE ||
  "/Applications/Brave Browser.app/Contents/MacOS/Brave Browser";
const base = process.env.DOCS_BASE || "http://127.0.0.1:8787";
const port = Number(process.env.CDP_PORT || 9336);
const screenshot = process.env.DOCS_SCREENSHOT;
const pages = [
  "/README.html",
  "/docs/how-it-works.html",
  "/docs/quickstart.html",
  "/docs/replay.html",
  "/docs/compare.html",
  "/ttlcache/README.html",
  "/framedstream/README.html",
  "/walstore/README.html",
  "/workqueue/README.html",
  "/docs/native-coverage.html",
  "/docs/more-examples.html",
  "/docs/api-reference.html",
  "/docs/field-guide/04-synctest-dpor.html",
  "/docs/exp/README.html",
  "/fullstackshop/README.html",
];
const views = [
  { name: "light-desktop", width: 1440, height: 900, mobile: false, dark: false },
  { name: "dark-desktop", width: 1440, height: 900, mobile: false, dark: true },
  { name: "light-mobile", width: 390, height: 844, mobile: true, dark: false },
  { name: "dark-mobile", width: 390, height: 844, mobile: true, dark: true },
];

const profile = fs.mkdtempSync("/tmp/fuzztape-brave-");
const browser = spawn(brave, [
  "--headless=new",
  "--disable-gpu",
  "--no-first-run",
  "--no-default-browser-check",
  `--user-data-dir=${profile}`,
  `--remote-debugging-port=${port}`,
  "about:blank",
], { stdio: "ignore" });

async function endpoint() {
  for (let i = 0; i < 80; i++) {
    try {
      const response = await fetch(`http://127.0.0.1:${port}/json/list`);
      const tabs = await response.json();
      const tab = tabs.find((entry) => entry.type === "page");
      if (tab) return tab.webSocketDebuggerUrl;
    } catch {
      // Brave has not opened its debugging socket yet.
    }
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  throw new Error("Brave CDP endpoint did not open");
}

class CDP {
  constructor(socket) {
    this.socket = socket;
    this.next = 0;
    this.pending = new Map();
    this.events = new Map();
    socket.onmessage = ({ data }) => {
      const message = JSON.parse(data);
      if (message.id) {
        const pending = this.pending.get(message.id);
        this.pending.delete(message.id);
        if (message.error) pending.reject(new Error(message.error.message));
        else pending.resolve(message.result);
        return;
      }
      for (const listener of this.events.get(message.method) || []) {
        listener(message.params);
      }
    };
  }

  send(method, params = {}) {
    const id = ++this.next;
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject });
      this.socket.send(JSON.stringify({ id, method, params }));
    });
  }

  once(method) {
    return new Promise((resolve) => this.events.set(method, [resolve]));
  }
}

let socket;
try {
  socket = new WebSocket(await endpoint());
  await new Promise((resolve, reject) => {
    socket.onopen = resolve;
    socket.onerror = reject;
  });
  const cdp = new CDP(socket);
  await cdp.send("Page.enable");
  await cdp.send("Runtime.enable");
  await cdp.send("Network.enable");

  const errors = [];
  cdp.events.set("Runtime.consoleAPICalled", [(event) => {
    if (event.type === "error") errors.push("console");
  }]);
  cdp.events.set("Runtime.exceptionThrown", [() => errors.push("exception")]);
  cdp.events.set("Network.responseReceived", [(event) => {
    if (event.response.status >= 400) {
      errors.push(`${event.response.status} ${event.response.url}`);
    }
  }]);
  cdp.events.set("Network.loadingFailed", [(event) => {
    if (!event.canceled) errors.push(event.errorText);
  }]);

  const results = [];
  for (const page of pages) {
    for (const view of views) {
      errors.length = 0;
      await cdp.send("Emulation.setDeviceMetricsOverride", {
        width: view.width,
        height: view.height,
        deviceScaleFactor: 1,
        mobile: view.mobile,
      });
      await cdp.send("Emulation.setEmulatedMedia", {
        features: [{
          name: "prefers-color-scheme",
          value: view.dark ? "dark" : "light",
        }],
      });
      const loaded = cdp.once("Page.loadEventFired");
      await cdp.send("Page.navigate", { url: base + page });
      await loaded;
      await new Promise((resolve) => setTimeout(resolve, 100));
      const evaluated = await cdp.send("Runtime.evaluate", {
        returnByValue: true,
        expression: `(() => ({
          title: document.title,
          h1: document.querySelector("main h1")?.textContent?.trim() || "",
          overflow: document.documentElement.scrollWidth > innerWidth + 1,
          scrollWidth: document.documentElement.scrollWidth,
          innerWidth,
          theme: getComputedStyle(document.documentElement).getPropertyValue("--accent").trim(),
        }))()`,
      });
      if (screenshot && page === pages[0] && view.name === "dark-desktop") {
        const proof = await cdp.send("Page.captureScreenshot", { format: "png" });
        fs.writeFileSync(screenshot, Buffer.from(proof.data, "base64"));
      }
      results.push({ page, view: view.name, ...evaluated.result.value, errors: [...errors] });
    }
  }

  const failed = results.filter((result) =>
    !result.h1 || result.overflow || result.errors.length > 0);
  console.log(JSON.stringify({ results, failed }, null, 2));
  if (failed.length) process.exitCode = 1;
} finally {
  socket?.close();
  browser.kill("SIGKILL");
  await new Promise((resolve) => setTimeout(resolve, 200));
  fs.rmSync(profile, { recursive: true, force: true });
}
