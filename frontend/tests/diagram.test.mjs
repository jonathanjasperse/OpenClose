import { test, before, after } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createServer } from "vite";

let server, diagram, flow, layout, pack;
before(async () => {
  server = await createServer({ configFile: false, server: { middlewareMode: true, hmr: false }, optimizeDeps: { noDiscovery: true } });
  ({ diagram } = await server.ssrLoadModule("/src/lib/diagram.ts"));
  flow = await server.ssrLoadModule("/src/lib/diagrams/flow.ts");
  pack = await server.ssrLoadModule("/src/lib/diagrams/pack.ts");
  layout = await server.ssrLoadModule("/src/lib/diagrams/layout.ts");
});
after(() => server.close());

const count = (s, re) => (s.match(re) ?? []).length;
const lines = (s) => s.split("\n").map((l) => l.trim()).filter(Boolean);
const sound = (html) => {
  assert.match(html, /^<figure class="diagram"[^>]*>(<svg [^>]*viewBox="0 0 \d+ \d+">.*<\/svg>)+<\/figure>$/s);
  // Letters keep their own shape: nothing may stretch or squeeze them.
  assert.doesNotMatch(html, /NaN|undefined|Infinity|textLength|lengthAdjust/);
};

test("paths, joins, cycles and bars in the short format", () => {
  const html = diagram("diagram", "Rain -> Plants\nRain -> Reservoir\nPlants + Reservoir -> Vapor -> Rain");
  sound(html);
  const f = flow.parseFlow(["Rain -> Plants", "Rain -> Reservoir", "Plants + Reservoir → Vapor -> Rain"], false);
  assert.deepEqual(f.nodes.map((n) => n.text), ["Rain", "Plants", "Reservoir", "Vapor"]);
  assert.equal(f.edges.length, 5);
  assert.equal(flow.parseFlow(["Heat (slow) -> C++ code -> f(x)"], false).nodes[0].text, "Heat (slow)");
  sound(diagram("chart", "Dec | -3\nJan | 5"));
  for (const [lang, body] of [["chart", "Jan | NaN"], ["diagram", "Start -> "], ["diagram", "x".repeat(4096)], ["diagram", ""], ["mermaid", "gantt\n title A plan"], ["mermaid", "hello"]]) {
    assert.equal(diagram(lang, body), "", body.slice(0, 20));
  }
});

test("labels are only ever text", () => {
  for (const body of ["<script>alert(1)<\/script> -> End", "flowchart TD\n A[\"<img src=x onerror=alert(1)>\"] --> B[<svg onload=x>]", "sequenceDiagram\n A->>B: <script>x<\/script>\"&"]) {
    const html = diagram(body.startsWith("<") ? "diagram" : "mermaid", body);
    sound(html);
    assert.doesNotMatch(html.replace(/<\/?(?:figure|svg|g|rect|path|text|circle|ellipse)[ >]/g, ""), /<[a-z]/i);
  }
});

test("Mermaid flowcharts", () => {
  const f = flow.parseFlow(lines(`subgraph one [Group one]
    A([Start]) -->|yes| B{Is it <br/> fine?}
    end
    B -- no --> C[(Store)]
    B -.-> D((Round)) & E["Quoted (with) [marks] --> here"]
    C ==> D
    D <--> one
    X@{ shape: diam, label: "New style" } --> C
    style A fill:#f9f
    classDef big font-size:40px
    click A "https://example.com"
    %% a remark`), true);
  assert.deepEqual(f.nodes.map((n) => [n.id, n.shape]), [["A", "pill"], ["B", "decision"], ["C", "store"], ["D", "circle"], ["E", "box"], ["X", "decision"]]);
  assert.equal(f.nodes[4].text, "Quoted (with) [marks] --> here");
  assert.equal(f.nodes[1].text.split("\n").length, 2);
  assert.deepEqual(f.groups, ["Group one"]);
  assert.deepEqual(f.nodes.map((n) => n.group), [0, 0, -1, -1, -1, -1]);
  assert.deepEqual(f.edges.map((e) => [e.text, e.dashed, e.thick, e.tail]), [["yes", false, false, false], ["no", false, false, false], ["", true, false, false], ["", true, false, false], ["", false, true, false], ["", false, false, true], ["", false, false, false]]);
  sound(diagram("mermaid", "graph LR; A[Slow-cooked e-mail]-->B; B-->C"));
});

test("sequences, states, mind maps and pies", () => {
  const s = diagram("mermaid", "sequenceDiagram\n actor U as You\n U->>App: Hello\n loop every second\n App-->>U: Tick\n end\n Note right of App: Runs here\n App->>App: Think");
  sound(s);
  for (const word of ["You", "Hello", "loop", "every second", "Tick", "Runs here", "Think"]) assert.ok(s.includes(`>${word}</text>`), word);
  const st = flow.parseStates(lines('[*] --> Off\nOff --> On : press\nstate "Very hot" as Hot\nOn --> Hot\nHot --> [*]'));
  assert.deepEqual(st.nodes.map((n) => n.text.trim()), ["", "Off", "On", "Very hot", ""]);
  assert.equal(st.edges[1].text, "press");
  const m = flow.parseMindmap(["  root((Tea))", "    Green", "      Sencha", "    Black"]);
  assert.deepEqual(m.edges.map((e) => [m.nodes[e.from].text, m.nodes[e.to].text]), [["Tea", "Green"], ["Green", "Sencha"], ["Tea", "Black"]]);
  // Lists, arrows and brackets as models write them in mind maps.
  const loose = flow.parseMindmap(["root((Shop))", "  :Backend (Core Logic)", "    - Orders", "    -->|Triggers| Stock", "Loose end"]);
  assert.deepEqual(loose.nodes.map((n) => n.text), ["Shop", "Backend (Core Logic)", "Orders", "Triggers Stock", "Loose end"]);
  assert.deepEqual(loose.edges.map((e) => [e.from, e.to]), [[0, 1], [1, 2], [1, 3], [0, 4]]);
  sound(diagram("mermaid", 'pie title Pets\n "Dogs" : 40\n "Cats" : 60'));
});

test("boxes never overlap, whatever is joined to what", () => {
  let seed = 7;
  const random = (n) => (seed = (seed * 48271) % 2147483647) % n;
  for (let round = 0; round < 400; round++) {
    const n = 2 + random(18), groups = random(4), across = round % 2 === 1;
    const boxes = Array.from({ length: n }, () => ({ w: 60 + random(120), h: 36 + random(40), group: groups ? random(groups + 1) - 1 : -1 }));
    const links = Array.from({ length: n + random(n) }, () => ({ from: random(n), to: random(n), label: random(3) ? undefined : { w: 20 + random(90), h: 20 } })).filter((l) => l.from !== l.to);
    const p = layout.layered(boxes, links, Array.from({ length: groups }, () => 60), across);
    const areas = boxes.map((b, i) => [p.at[i][0] - b.w / 2, p.at[i][1] - b.h / 2, p.at[i][0] + b.w / 2, p.at[i][1] + b.h / 2]);
    links.forEach((l, i) => { if (l.label) { const [x, y] = p.links[i].label; areas.push([x - l.label.w / 2, y - l.label.h / 2, x + l.label.w / 2, y + l.label.h / 2]); } });
    areas.forEach((a, i) => {
      assert.ok(a[0] > -1 && a[1] > -1 && a[2] < p.w + 1 && a[3] < p.h + 1, `round ${round}: ${i} is outside`);
      for (let j = i + 1; j < areas.length; j++) {
        const b = areas[j], by = Math.min(a[2], b[2]) - Math.max(a[0], b[0]), down = Math.min(a[3], b[3]) - Math.max(a[1], b[1]);
        assert.ok(by < 4 || down < 4, `round ${round}: ${i} and ${j} overlap by ${by.toFixed(1)} x ${down.toFixed(1)}`);
      }
    });
  }
});

test("packed groups stay apart, and arrows go around boxes", () => {
  let seed = 5, placed = 0, asked = 0;
  const random = (n) => (seed = (seed * 48271) % 2147483647) % n;
  for (let round = 0; round < 40; round++) {
    const n = 4 + random(14), groups = 2 + random(3);
    const boxes = Array.from({ length: n }, () => ({ w: 72 + random(110), h: 36 + random(40), group: random(groups + 1) - 1 }));
    const links = Array.from({ length: n }, () => ({ from: random(n), to: random(n), label: random(3) ? undefined : { w: 20 + random(90), h: 20 } })).filter((l) => l.from !== l.to);
    for (const way of pack.packed(boxes, links, Array.from({ length: groups }, () => 60), [300, 500], boxes.map(() => true))) {
      const p = way.place();
      asked++;
      if (!p) continue; // the next best way is used instead
      placed++;
      const areas = boxes.map((b, i) => [p.at[i][0] - b.w / 2, p.at[i][1] - b.h / 2, p.at[i][0] + b.w / 2, p.at[i][1] + b.h / 2]);
      const words = links.flatMap((l, i) => { if (!l.label) return []; const [x, y] = p.links[i].label; return [[x - l.label.w / 2, y - l.label.h / 2, x + l.label.w / 2, y + l.label.h / 2]]; });
      const all = [...areas, ...words];
      all.forEach((a, i) => {
        assert.ok(a[0] > -1 && a[1] > -1 && a[2] < p.w + 1 && a[3] < p.h + 1, `round ${round}: ${i} is outside`);
        for (const b of all.slice(i + 1)) assert.ok(Math.min(a[2], b[2]) - Math.max(a[0], b[0]) < 4 || Math.min(a[3], b[3]) - Math.max(a[1], b[1]) < 4, `round ${round}: ${i} overlaps`);
      });
      p.links.forEach((l) => {
        if (l.square) for (let j = 1; j < l.points.length; j++) {
          const [[x, y], [u, v]] = [l.points[j - 1], l.points[j]];
          for (const a of areas) assert.ok(Math.max(x, u) < a[0] + 1 || Math.min(x, u) > a[2] - 1 || Math.max(y, v) < a[1] + 1 || Math.min(y, v) > a[3] - 1, `round ${round}: an arrow goes through a box`);
        }
      });
    }
  }
  assert.ok(placed > asked * 0.7, `${placed} of ${asked} could be drawn`);
  console.log(`packed: ${placed} of ${asked}`);
});

test("groups fill the width instead of trailing off to one side", () => {
  const chain = "flowchart TD\n subgraph a[One]\n A1[Input text]\n A2[Tokenizer tables]\n A3[Cache backup]\n A4[System overhead]\n end\n subgraph b[Two]\n" +
    " B1[Weights]\n B2[Active cache]\n B3[Activations]\n B4[Runtime]\n end\n subgraph c[Three]\n C1[Layer 1] --> C2[Layer 2] --> C3[Layer 3] --> C4[Layer 4]\n end\n A1 --> B1\n A3 --> B2\n B1 --> C1\n C4 --> B1";
  const [, w, h] = /class="narrow" width="(\d+)" height="(\d+)"/.exec(diagram("mermaid", chain)).map(Number);
  assert.ok(Math.min(336 / w, 1250 / h) > 0.7, `${w} x ${h}`);
});

test("mind maps keep their branches apart on one side or two", () => {
  let seed = 11;
  const random = (n) => (seed = (seed * 48271) % 2147483647) % n;
  for (let round = 0; round < 200; round++) {
    const n = 1 + random(40), boxes = Array.from({ length: n }, () => ({ w: 60 + random(120), h: 30 + random(40), group: -1 }));
    const p = layout.tree(boxes, boxes.slice(1).map((_, i) => ({ from: random(i + 1), to: i + 1 })), 1 + (round % 2));
    const areas = boxes.map((b, i) => [p.at[i][0] - b.w / 2, p.at[i][1] - b.h / 2, p.at[i][0] + b.w / 2, p.at[i][1] + b.h / 2]);
    areas.forEach((a, i) => {
      assert.ok(a[0] > -1 && a[1] > -1 && a[2] < p.w + 1 && a[3] < p.h + 1, `round ${round}: ${i} is outside`);
      for (let j = i + 1; j < n; j++) {
        const b = areas[j];
        assert.ok(a[2] <= b[0] + 1 || b[2] <= a[0] + 1 || a[3] <= b[1] + 1 || b[3] <= a[1] + 1, `round ${round}: ${i} and ${j} overlap`);
      }
    });
  }
});

test("the example models are given can be drawn", () => {
  const prompt = readFileSync(new URL("../../internal/chat/prompt.go", import.meta.url), "utf8");
  const html = diagram("mermaid", /```mermaid\\n(flowchart.*?)\\n```/.exec(prompt)[1].replaceAll("\\n", "\n"));
  sound(html);
  for (const word of ["Shop", "Website", "new order", "In stock?", "kept for a year", "Email the customer"]) assert.ok(html.includes(`>${word}</text>`), word);
});

test("a reply being written draws what is there so far", () => {
  const whole = "flowchart TD\n  subgraph s[Side]\n  A[One] -->|go| B{Two?}\n  end\n  B --> C[(Three)]\n  B -- no --> A\n";
  for (const [lang, text] of [["mermaid", whole], ["mermaid", "sequenceDiagram\n A->>B: Hi\n alt fine\n B-->>A: Yes\n end\n"], ["mermaid", "mindmap\n  root((A))\n    B\n      C\n"], ["diagram", "A -> B\nB -> C\n"], ["chart", "A | 1\nB | 2\n"]]) {
    for (let i = 0; i <= text.length; i++) {
      const html = diagram(lang, text.slice(0, i), true);
      if (html && !html.includes("Drawing")) sound(html);
      diagram(lang, text.slice(0, i));
    }
    sound(diagram(lang, text, true));
  }
  // An unfinished line is left out rather than drawn as a wrong box.
  assert.ok(!diagram("mermaid", "flowchart TD\n A --> B\n B --> Unfin", true).includes("Unfin"));
});

test("a large diagram doesn't hold up the window", () => {
  let body = "flowchart TD\n";
  for (let i = 0; i < 100; i++) body += ` N${i % 55}[Step number ${i}] -->|because ${i}| N${(i * 17 + 5) % 55}\n`;
  const from = performance.now();
  sound(diagram("mermaid", body));
  const took = performance.now() - from;
  assert.ok(took < 1500, `took ${Math.round(took)} ms`);
  console.log(`large diagram: ${Math.round(took)} ms`);
});
