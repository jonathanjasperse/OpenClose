import { test, before, after } from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";

let server, d;
before(async () => {
  globalThis.window = { addEventListener() {} };
  server = await createServer({configFile:false, server:{middlewareMode:true, hmr:false}, optimizeDeps:{noDiscovery:true}});
  d = await server.ssrLoadModule("/src/mobile/files.ts");
});
after(async () => { delete globalThis.window; await server.close(); });

const file = (name, size=1, modified=1) => ({name, path:name, kind:"text", size, modified});
const folder = (name, modified=1) => ({...file(name, 0, modified), dir:true, kind:"folder"});

test("folders come first and numbers in names count up", () => {
  const items = [file("Photo 10", 5, 3), folder("Work", 9), file("photo 2", 50, 1), folder("Art", 2)];
  const names = order => d.sorted(items, order).map(i => i.name);
  assert.deepEqual(names({by:"name", down:false}), ["Art", "Work", "photo 2", "Photo 10"]);
  assert.deepEqual(names({by:"name", down:true}), ["Work", "Art", "Photo 10", "photo 2"]);
  assert.deepEqual(names({by:"modified", down:true}), ["Work", "Art", "Photo 10", "photo 2"]);
  assert.deepEqual(names({by:"size", down:true}), ["Art", "Work", "photo 2", "Photo 10"]);
  assert.equal(items[0].name, "Photo 10");
});

test("a rename leaves the ending alone", () => {
  assert.equal(d.stem(file("trip.plan.docx")), "trip.plan");
  assert.equal(d.stem(file(".env")), ".env");
  assert.equal(d.stem(file("README")), "README");
  assert.equal(d.stem(folder("v1.2")), "v1.2");
});

test("paths know their folders, and a name that only starts the same is not inside", () => {
  assert.equal(d.parent("Work/Plans/a.txt"), "Work/Plans");
  assert.equal(d.parent("a.txt"), "");
  assert.equal(d.leaf("Work/a.txt"), "a.txt");
  assert.deepEqual(d.crumbs("Work/Plans"), [{name:"Work", path:"Work"}, {name:"Plans", path:"Work/Plans"}]);
  assert.deepEqual(d.crumbs(""), []);
  assert.ok(d.inside("Work/a", "Work") && d.inside("Work", "Work"));
  assert.ok(!d.inside("Workshop/a", "Work"));
});

test("addresses carry names with any characters in them", () => {
  const url = new URL(d.fileURL(file("50% & more #1?.txt", 1, 7)), "https://x");
  assert.equal(url.searchParams.get("path"), "50% & more #1?.txt");
  assert.equal(url.searchParams.get("v"), "7");
  assert.match(d.pictureURL(file("a.HEIC")), /^\/drive\/view/);
  assert.match(d.pictureURL(file("a.png")), /^\/drive\/file/);
});

test("sizes read the way people say them", () => {
  assert.deepEqual([0, 1, 999, 1000, 1.5e6, 245e9, 9.996e11, 2e12].map(d.room),
    ["0 bytes", "1 byte", "999 bytes", "1 KB", "1.5 MB", "245 GB", "1.0 TB", "2.0 TB"]);
});

test("the line above the modes sums up the transfers", () => {
  const t = (state, done, total, up=true) => ({state, done, total, up});
  assert.equal(d.progress([t("running", 25, 100), t("waiting", 0, 100), t("done", 9, 9)]).text, "Uploading 2 files · 12%");
  assert.equal(d.progress([t("running", 1, 2, false)]).text, "Downloading 1 file · 50%");
  assert.equal(d.progress([t("running", 0, 0), t("running", 0, 0, false)]).text, "Moving 2 files");
  assert.equal(d.progress([t("failed", 0, 9), t("done", 9, 9)]).text, "1 file didn’t arrive");
  assert.equal(d.progress([t("done", 9, 9)]).text, "1 file done");
  assert.equal(d.progress([]).text, "");
});

test("text in the same look counts as equal however it is cut up", () => {
  const a = [{text:"Bring the "}, {text:"big", b:true}, {text:" tent"}];
  const b = [{text:"Bring "}, {text:""}, {text:"the ", b:false}, {text:"b", b:true}, {text:"ig", b:true}, {text:" tent"}];
  assert.ok(d.equal(a, b));
  assert.ok(!d.equal(a, [{text:"Bring the big tent"}]));
  assert.ok(!d.equal([{text:"x", link:"https://a"}], [{text:"x"}]));
});

test("a copy that starts from nothing keeps the words of tables", () => {
  const cell = text => [{id:1, kind:"p", runs:[{text}]}];
  const out = d.loose([{id:0, kind:"h1", runs:[{text:"Trip", font:3, link:"https://a"}]}, {id:1, kind:"table", rows:[[cell("Day"), cell("Place")]]}]);
  assert.equal(out[0].kind, "h1");
  assert.ok(!("link" in out[0].runs[0]) && !("font" in out[0].runs[0]));
  assert.equal(out[1].runs[0].text, "Day\tPlace");
});

test("numbered lists go on after other text only when they are the same list", () => {
  const ol = (list="", level=0) => ({kind:"ol", level, list}), p = {kind:"p", level:0, list:""};
  assert.deepEqual(d.numbers([ol("4"), ol("4"), p, ol("4"), ol("5")]), [1, 2, 0, 3, 1]);
  assert.deepEqual(d.numbers([ol(), ol(), p, ol()]), [1, 2, 0, 1]);
  assert.deepEqual(d.numbers([ol("4"), ol("4", 1), ol("4", 1), ol("4"), ol("4", 1)]), [1, 1, 2, 2, 1]);
});

test("cells are named as in a spreadsheet", () => {
  assert.deepEqual([0, 25, 26, 51, 52, 701, 702].map(d.column), ["A", "Z", "AA", "AZ", "BA", "ZZ", "AAA"]);
  assert.equal(d.cellName(9, 27), "AB10");
});
