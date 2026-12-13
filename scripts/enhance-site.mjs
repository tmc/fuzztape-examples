// Enhance a freshly rendered md2html tree. Keep links relative for offline use.
import fs from "node:fs";
import path from "node:path";

const dir = process.argv[2];
const groups = JSON.parse(fs.readFileSync("docs.json")).navigation.groups;
const first = new Map();
const keywords = {};
for (const group of groups) {
  first.set(group.group, group.pages[0] + ".html");
  for (const page of group.pages) {
    const md = fs.readFileSync(page + ".md", "utf8");
    keywords[page + ".html"] = md.split("\n")
      .filter(line => /^(description:|##+ )/.test(line)).join(" ").toLowerCase();
  }
}
keywords["index.html"] = keywords["README.html"];
const demos = new Map([
  ["index.html", "cache"], ["README.html", "cache"],
  ["docs/statechart-learn-walkthrough.html", "lock"],
  ["docs/bubbles-list-recovery.html", "list"],
  ...["browser", "terminal", "webcover"].map(name => ["docs/" + name + ".html", name]),
]);
// md2html copies the stylesheet and script along with the other assets.
const script = fs.readFileSync("scripts/site.js", "utf8");
fs.writeFileSync(path.join(dir, "scripts/site.js"), "const keywords = " + JSON.stringify(keywords) + ";\n" + script);
for (const file of fs.readdirSync(dir, { recursive: true })) {
  if (!file.endsWith(".html")) continue;
  const target = path.join(dir, file);
  const relative = name => path.relative(path.dirname(file), name);
  let html = fs.readFileSync(target, "utf8");
  html = html.replace(/<a href="">([^<]*)<\/a>/g, (_, label) => {
    const dest = first.get(label);
    if (!dest || dest === file || file === "index.html") return label;
    return `<a href="${relative(dest)}">${label}</a>`;
  });
  const demo = demos.get(file) || "";
  const src = relative("scripts/site.js");
  html = html.replace("</head>", `<link rel="stylesheet" href="${relative("scripts/site.css")}">\n</head>`);
  const tag = `<script defer src="${src}" data-demo="${demo}"></script>`;
  if (!html.includes("</body>")) throw new Error("missing body in " + file);
  fs.writeFileSync(target, html.replace("</body>", tag + "\n</body>"));
}
