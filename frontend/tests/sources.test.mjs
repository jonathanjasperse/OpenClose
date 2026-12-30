// Run with: node --test tests/
import { test } from "node:test";
import assert from "node:assert/strict";
import { eachSite, iconURL, nameCites } from "../src/mobile/sources.ts";

test("a website's icon is asked for by the website's name alone", () => {
  assert.equal(iconURL("c1", "https://www.tomshardware.com/news/ddr5?x=1#a"), "/icon/c1/www.tomshardware.com");
  assert.equal(iconURL("c1", "http://bücher.example/a"), "/icon/c1/xn--bcher-kva.example");
  assert.equal(iconURL("", "https://a.com/"), "", "a chat that isn't there yet");
  for (const none of ["", "nonsense", "javascript:alert(1)", "https://127.0.0.1/", "https://localhost/", "https://[::1]/", "https://a.com:8443/", "file:///c:/a.com"])
    assert.equal(iconURL("c1", none), "", none);
});

const sources = [
  { n: 1, title: "A", url: "https://www.a.com/x", site: "a.com", snippet: "" },
  { n: 2, title: "B", url: "https://b.com/y", site: 'b"<i>.com', snippet: "" },
  { n: 3, title: "A again", url: "https://www.a.com/z", site: "a.com", snippet: "" },
];
const cite = (n) => `<a class="cite" data-cite="${n}">${n}</a>`;

test("citations show the website's icon and name", () => {
  const html = nameCites(`<p>One ${cite(1)}${cite(2)} two ${cite(3)} ${cite(9)}</p>`, sources, "c1", new Set());
  assert.match(html, /One <a class="cite site" data-cite="1"[^>]*><span class="site-icon">A<img src="\/icon\/c1\/www\.a\.com"[^>]*><\/span><span class="site-name">a\.com<\/span><\/a>/);
  assert.match(html, /<a class="cite site short" data-cite="2"/, "the next in a row is only an icon");
  assert.match(html, / two <a class="cite site" data-cite="3"/, "after other words it has its name again");
  assert.ok(html.includes(cite(9)), "one without a source stays a number");
  assert.ok(!html.includes("<i>"), "a name can't bring anything into the page");
  assert.match(nameCites(cite(1) + " " + cite(2), sources, "c1", new Set(["2"])), /<a class="cite site" data-cite="2"/, "tapped, it shows its name");
  assert.equal(nameCites(cite(1), undefined, "c1", new Set()), cite(1));
});

test("each website is there once", () => assert.deepEqual(eachSite(sources).map((s) => s.n), [1, 2]));
