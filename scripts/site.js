const keywords = {"README.html":"description: find the sequence of calls that breaks your code and keep it as a go regression test. ## why did the cache delete a fresh entry? ## one test, two ways to search ## examples by problem ## explore an interface ## contributing","docs/how-it-works.html":"description: follow one cache failure from seven bytes to three calls and a saved go regression test. ## the tape ## the machine ## search and shrinking ## corpus and replay","docs/compare.html":"description: decide who chooses the next action, how you check the result and what you keep when a test fails. ## i want to vary inputs ## i want to describe rules ## i want to test what a user sees ## i want to vary timing","docs/quickstart.html":"description: find a stale timer with fuzztape v0.5.0 and replay one saved input in a go test and a fuzz target. ## set up a scratch module ## save the test ## read the failure ## fix the timer and replay ## use the examples checkout","docs/replay.html":"description: \"shrink a saved ttl cache regression with machine.shrink, replay its verified ft1_ token against a fix, and check the -fuzztape.report jsonl verdict.\" ## shrink the faulty case ## verify the fix ## require a verdict in ci","docs/ci.html":"description: check that the repaired v0.5.0 cache replays a saved input through both go entry points. ## check the saved input ## search separately","ttlcache/README.html":"description: a cache drops a fresh entry one tick early. reduce twelve calls to three and see why an empty string exposes the bug. ## why the empty string matters ## which timer owns the entry? ## keep the longer case too","framedstream/README.html":"description: inject a short write in a two-byte header and check exactly which bytes the writer must retry. ## find the smallest useful message ## follow the missing bytes ## catch the loss before the retry","walstore/README.html":"description: a crash leaves a partial record in a write-ahead log. find the later write it hides and check recovery with a go model and a tla+ spec. ## why the second open matters ## which losses are legal? ## check the same rule two ways ## keep the regression reproducible","workqueue/README.html":"description: replay two overlapping calls and use their return values to catch a bug that leaves the queue empty. ## replay the two calls ## put the schedule on the tape ## check the replies ## find a schedule from scratch","docs/native-coverage.html":"description: use a go test to check packet checksums and c coverage to guide the search for new cases. ## check the answer in go ## let c guide the search","docs/fuzzing-c-libraries.html":"description: compare four arrangements for fuzzing stateful c libraries from go with fuzztape, from native go test -fuzz to combined libfuzzer and pinned-overlay c coverage. ## module status & requirements ## the tape: bytes in, operation sequences out ## arrangement a: native `go test -fuzz`, go-side coverage only ## arrangement b: libfuzzer drives, c coverage only ## arrangement c: libfuzzer drives, combined go + c coverage ## arrangement d (research): native go fuzzer, c counters appended ## choosing ## feature coverage ## out-of-scope features for synchronous c targets","docs/field-guide/01-four-op-bug.html":"description: follow a torn log record through a crash, a new write and a reopen. see why the last call reveals the loss. ## follow the bytes ## keep the evidence","docs/field-guide/02-tautological-models.html":"description: derive a crash recovery rule from the order of writes and compare it with equality and subset checks. ## try three writes ## turn the rule into a model","docs/field-guide/03-negative-controls.html":"description: distinguish replay, fresh discovery and operation counts by checking a known defect against a clean implementation. ## ask two questions ## count what ran","docs/field-guide/04-synctest-dpor.html":"description: separate virtual time, worker selection and legal histories in a concurrent queue and snapshot cache. ## read the history ## choose what to control ## when to enumerate schedules","docs/browser.html":"description: click two profiles and deliver the replies in reverse order. once both requests finish, the profile should match the selection. ## control the order of replies ## replay the race ## when replay runs zero cases","docs/terminal.html":"description: open help with ? and press esc. a real terminal test catches the dialog that stays on screen. ## two keys, one operation ## find the failure ## inspect the screen yourself","docs/webcover.html":"description: trace the place order button through an http request to the line that records the order, then look up that line in reverse. ## read the timeline ## generate a report","docs/statechart-learn-walkthrough.html":"description: use mealy l* to learn a statechart from a go system. see which inputs expose a wrong prediction. ## why the learner needs four states ## how the learner checks a guess ## what a passing chart can miss ## reproduce the local experiment","docs/bubbles-list-recovery.html":"description: discover when help can open in bubbles/list, check a broken rule and try autoproj on a four-page paginator. ## read two parts of the model ## check the rules against a changed implementation ## try automatic discovery with autoproj ## reproduce the local list experiment","docs/api-reference.html":"description: choose an execution method, decode a tape, check outcomes, and look up fuzztape v0.5.0 packages and commands. ## execution ## operations ## values and tapes ## reports and search ## packages by task","docs/cli.html":"description: repeat a search, replay a saved case or list fuzz targets on fuzztape v0.5.0. ## test flags ## command line","docs/cheat-sheet.html":"description: copy a model-based test, keep candidate order deterministic, and verify what a passing result covers. ## start with a check you can falsify ## review a harness","docs/more-examples.html":"description: find a test to adapt, a driver for your system, or the measurements behind a native coverage example. ## when the test needs a linux guest ## drivers and coverage","docs/exp/README.html":"description: inspect a failure byte by byte, check how often it repeats, or drive a browser, terminal or service from a go test. ## inspect a failure offline ## drive an interface ## strengthen a test","docs/exp/oracles-and-tools.html":"description: pure-go root packages in fuzztape-ext for anti-vacuity, temporal properties, linearizability, flakiness, and synctest networking. ## `mutant`: anti-vacuity mutation checks ## `ltl`: linear temporal properties ## `linearize`: concurrent history linearizability ## `distribution`: generator distribution checks ## `flaky`: nondeterministic replay & shrinking ## `decay`: static suite-decay linting ## `suitehealth`: coverage stability & overlap ## `pipenet`: virtual-time http inside `testing/synctest` ## `timeline`: generic schedule-then-run primitive ## `difftest`, `runreport`, and `tapeview` ## `shims/hegel`: drop-in `hegel-go` compatibility shim ## run focused checks","docs/exp/app-and-cloud-drivers.html":"description: nested-module fuzztape-ext drivers for temporal workflows, openfga/rebac, kubernetes controllers, etcd raft + tla+, go clis, and machine scaffolding. ## the schedule-then-run pattern ## `temporaltest`: temporal workflows ## `authztest` (+ `openfgatest`): rebac & openfga models ## `controllertest`: kubernetes `controller-runtime` reconcilers ## `rafttest`: `etcd/raft` + tla+ trace validation ## `clitest`: coverage-guided go cli fuzzing & script synthesis ## `machinegen`: `machine` scaffolding from go types ## run a local proof","docs/exp/ui-net-and-gpu-drivers.html":"description: nested-module fuzztape-ext drivers for headless browsers, terminal tuis, macos accessibility, linux netem, cpu-only cuda mocks, and nvbit gpu coverage. ## `browsertest`: headless chromium/brave + fetch reordering ## `tuitest`: headless pty & vt100 terminal apps ## `macostest`: native macos accessibility (ax) driver ## `netemtest`: linux `tc netem` packet impairments ## `cudatest`: cpu-only in-memory mock cuda driver api ## `nvbitcover`: gpu kernel coverage via external nvbit ## run without special hardware","index.html":"description: find the sequence of calls that breaks your code and keep it as a go regression test. ## why did the cache delete a fresh entry? ## one test, two ways to search ## examples by problem ## explore an interface ## contributing"};
// Offline walkthroughs of recorded examples. No test process runs in the page.
(() => {
  const script = document.currentScript;
  const root = new URL("../", script.src);
  for (const table of document.querySelectorAll("main table")) {
    const headers = table.tHead?.rows[0]?.cells;
    if (!headers || headers.length < 3) continue;
    for (const row of table.tBodies[0].rows) {
      for (const cell of row.cells) {
        cell.dataset.label = headers[cell.cellIndex].textContent;
      }
    }
    table.classList.add("ft-stack");
  }
  const nav = document.querySelector(".site-nav");
  const search = document.createElement("div");
  search.className = "ft-search";
  search.innerHTML = `
    <input type="search" aria-label="Search navigation" placeholder="Find a guide…">
    <small hidden>No matching guides</small>
    <a href="https://github.com/tmc/fuzztape">GitHub ↗</a> ·
    <a href="${new URL("docs/quickstart.html", root)}">v0.5.0 tutorial</a>`;
  nav.before(search);
  const items = [...nav.querySelectorAll(".nav-item")].map(item => {
    const url = item.querySelector("a").href;
    const file = url.slice(root.href.length);
    return [item, item.textContent.trim().toLowerCase() + " " + (keywords[file] || "")];
  });
  search.querySelector("input").oninput = event => {
    const words = event.target.value.trim().toLowerCase().split(/\s+/);
    for (const [item, text] of items) item.hidden = !words.every(word => text.includes(word));
    for (const group of nav.querySelectorAll(".nav-group")) {
      group.hidden = !group.nextElementSibling?.querySelector(".nav-item:not([hidden])");
    }
    search.querySelector("small").hidden = items.some(([item]) => !item.hidden);
  };

  const demo = script.dataset.demo;
  if (!demo) return;
  const original = [
    'put("a", "x", 2)', 'advance(1)', 'update("a", "y", 3)', 'advance(1)',
    'get("a")', 'advance(1)', 'get("a")', 'advance(1)', 'get("a")',
    'put("b", "z", 2)', 'delete("b")', 'get("b")',
  ];
  const traces = {
    lock: [
      ["Reset lock", "Matched 0 of 4", "Compare the lock with a chart that has one wrong output."],
      ["Press a", "Matched a", "Lock closed · chart closed"],
      ["Press a", "Matched a a", "Lock closed · chart closed"],
      ["Press b", "Matched a a b", "Lock closed · chart closed"],
      ["Press a", "Code a a b a · lock opens", "FAIL · chart predicts closed", "PASS · chart predicts open"],
    ],
    list: [
      ["Open list", "Unfiltered · ShortHelp", "Help can expand while browsing."],
      ["Press /", "Filtering · ShortHelp", "The filter now owns the keyboard."],
      ["Press ?", "Filtering · chart expects ShortHelp", "FAIL · list shows FullHelp", "PASS · list keeps ShortHelp"],
    ],
    cache: [
      ["94 bytes · 12 calls", "The first timer fires after a refresh.", "A later write should survive."],
      ['put("a", "", 1)', "Tick 0 · key a expires at tick 1", "The cache schedules a timer."],
      ['put("a", "", 2)', "Tick 0 · key a now expires at tick 2", "The first timer is still queued."],
      ["advance(1)", "Tick 1 · the old timer fires", "FAIL · key a is missing", "PASS · key a survives until tick 2"],
    ],
    browser: [
      ["Open profiles", "Selected —    Profile —", "Both requests will pause at the server."],
      ["Click Alice", "Selected Alice    Profile —", "Pending · Alice"],
      ["Click Bob", "Selected Bob    Profile —", "Pending · Alice, Bob"],
      ["Deliver Bob", "Selected Bob    Profile Bob", "Pending · Alice"],
      ["Deliver Alice", "Selected Bob", "FAIL · profile Alice replaces Bob", "PASS · the page keeps Bob’s profile"],
    ],
    terminal: [
      ["Items", "› alpha\n  beta\n  gamma\n  delta", "Tape 01 · one operation sends two keys."],
      ["Press ?", "┌──────────────────────────┐\n│ HELP: press Esc to close │\n└──────────────────────────┘", "Help is open."],
      ["Press Esc", "After the terminal settles", "FAIL · HELP: press Esc to close", "PASS · Items\n› alpha\n  beta\n  gamma\n  delta"],
    ],
    webcover: [
      ["Step 11", "wait-visible '#place-order'", "The checkout button is ready."],
      ["Step 12", "click '#place-order'", "Request 9 · POST /api/checkout"],
      ["Server", "shop.go:257", "The handler appends an order."],
      ["Step 13", "wait-visible '#new-order'", "Request 9 completes. The new order appears."],
    ],
  };
  const steps = traces[demo];
  const panel = document.createElement("section");
  panel.className = "ft-demo";
  panel.setAttribute("aria-label", "Interactive walkthrough");
  panel.innerHTML = `
    <div class="ft-meta">Recorded walkthrough <span></span></div>
    <div aria-live="polite" aria-atomic="true"><strong></strong><div></div><div></div></div>
    <div class="ft-buttons">
      <button data-next></button><button data-back>Back</button>
      <button data-reset>Reset</button>
    </div>`;
  const [next, back, reset] = panel.querySelectorAll("button");
  const [action, state, result] = panel.querySelector("[aria-live]").children;
  let index = 0;
  let fixed = false;
  function render() {
    const [name, screen, observed, repaired] = steps[index];
    const last = index === steps.length - 1;
    panel.querySelector("span").textContent = demo === "cache" && index
      ? "26 bytes · " + index + " / 3" : index + " / " + (steps.length - 1);
    action.textContent = name;
    state.textContent = screen;
    result.textContent = fixed ? repaired : observed;
    result.className = repaired ? (fixed ? "ft-pass" : "ft-fail") : "";
    back.disabled = !index;
    next.textContent = last ? (repaired ? (fixed ? "Show bug" : "Replay fix") : "Replay")
      : demo === "cache" && !index ? "Shrink to 3 calls" : steps[index + 1][0];
  }
  next.onclick = () => {
    if (index < steps.length - 1) index++;
    else if (steps[index][3]) fixed = !fixed;
    else index = 0;
    render();
  };
  back.onclick = () => { fixed = false; index--; render(); };
  reset.onclick = () => { fixed = false; index = 0; render(); };
  if (demo === "cache") {
    const details = document.createElement("details");
    details.innerHTML = "<summary>Original 12 calls</summary><pre></pre>";
    details.querySelector("pre").textContent = original.join("\n");
    panel.append(details);
  }
  render();
  const anchor = demo === "cache" ? document.querySelector("main h2 + p") : document.querySelector("main h1 + p");
  anchor.after(panel);
})();
