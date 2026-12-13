// Check the links a reader follows without using a logged-in browser.
import fs from "node:fs";
import path from "node:path";

const site = process.argv[2];
if (!site) throw new Error("usage: node scripts/check-links.mjs SITE");

// Review new destinations before allowing the CI runner to contact them.
const hosts = new Set([
  "antithesishq.github.io", "github.com", "go.dev", "hegel.dev",
  "pkg.go.dev", "sqlite.org", "www.sqlite.org",
]);
const links = new Map();
for (const file of fs.readdirSync(site, { recursive: true })) {
  if (!file.endsWith(".html")) continue;
  const html = fs.readFileSync(path.join(site, file), "utf8");
  for (const [, href] of html.matchAll(/<a\s[^>]*?\bhref="(https?:\/\/[^"]+)"/gi)) {
    const url = new URL(href.replaceAll("&amp;", "&"));
    url.hash = "";
    if (!links.has(url.href)) links.set(url.href, new Set());
    links.get(url.href).add(file);
  }
}
if (!links.size) throw new Error("no external links found in " + site);

async function check(url) {
  for (let i = 0; i < 6; i++) {
    if (url.protocol !== "https:" || url.port || !hosts.has(url.hostname)) {
      throw new Error("unapproved URL " + url.href);
    }
    const response = await fetch(url, {
      redirect: "manual",
      signal: AbortSignal.timeout(15000),
    });
    await response.body?.cancel();
    if (response.ok) return;
    const location = response.headers.get("location");
    if (!location || response.status < 300 || response.status >= 400) {
      throw new Error("HTTP " + response.status);
    }
    url = new URL(location, url);
  }
  throw new Error("too many redirects");
}

const pending = links.entries();
async function worker() {
  for (const [href, files] of pending) {
    try {
      await check(new URL(href));
    } catch (err) {
      console.error([...files].join(", "), href, err.cause?.message || err.message);
      process.exitCode = 1;
    }
  }
}
await Promise.all([worker(), worker(), worker()]);
console.log("Checked %d external destinations", links.size);
