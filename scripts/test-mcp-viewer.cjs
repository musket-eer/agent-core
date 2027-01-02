// Uses the frontend's Playwright installation and actual RPC payloads from Go.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { execFileSync } = require("node:child_process");
const { chromium } = require(
  require.resolve("playwright", {
    paths: [
      process.env.ML_FRONTEND ||
        path.resolve("../ai-university-landing-page/ai-university-frontend"),
    ],
  }),
);
async function test() {
  const dir = fs.mkdtempSync(
    path.join(require("node:os").tmpdir(), "ml-view-"),
  );
  const file = path.join(dir, "samples.json");
  let browser;
  try {
    execFileSync(
      "go",
      [
        "test",
        "./internal/chatgpt",
        "-count=1",
        "-run",
        "^TestViewerResourceAndScenes$",
      ],
      { env: { ...process.env, MCP_VIEWER_FIXTURE: file }, stdio: "inherit" },
    );
    const { html, samples } = JSON.parse(fs.readFileSync(file, "utf8"));
    browser = await chromium.launch({
      channel: process.env.ML_BROWSER || undefined,
    });
    const page = await browser.newPage();
    const failures = [];
    page.on("pageerror", (e) => failures.push(e.message));
    page.on("request", (req) => failures.push(req.url()));
    await page.setContent(
      '<iframe sandbox="allow-scripts" style="border:0;width:100%;height:960px"></iframe>',
    );
    await page.evaluate((html) => {
      const frame = document.querySelector("iframe");
      window.messages = [];
      addEventListener("message", (e) => {
        if (e.source !== frame.contentWindow) return;
        messages.push(e.data.method);
        if (e.data.method === "ui/initialize")
          frame.contentWindow.postMessage(
            {
              jsonrpc: "2.0",
              id: e.data.id,
              result: { protocolVersion: "2026-01-26" },
            },
            "*",
          );
      });
      frame.srcdoc = html;
    }, html);
    await page.waitForFunction(
      () => messages.includes("ui/notifications/initialized"),
      null,
      { timeout: 5000 },
    );
    const frame = page.frames()[1];
    for (const width of [375, 820]) {
      await page.setViewportSize({ width, height: 1000 });
      for (const [kind, params] of Object.entries(samples)) {
        await page.evaluate(
          (params) =>
            document.querySelector("iframe").contentWindow.postMessage(
              {
                jsonrpc: "2.0",
                method: "ui/notifications/tool-result",
                params,
              },
              "*",
            ),
          params,
        );
        await frame.waitForFunction(
          (view) => document.querySelector("h1")?.textContent === view,
          {
            list_course_lessons: "Lesson guide",
            list_courses: "My courses",
            get_learning_progress: "Learning progress",
          }[kind] || "Motion and models",
          { timeout: 4000 },
        );
        await frame.evaluate(
          () =>
            new Promise((resolve) =>
              requestAnimationFrame(() => requestAnimationFrame(resolve)),
            ),
        );
        assert.equal(await frame.locator("img").count(), 0);
        assert(
          await frame.evaluate(
            () => document.documentElement.scrollWidth <= innerWidth,
          ),
          kind + " overflow",
        );
        if (kind === "list_course_lessons") {
          await frame.locator("summary").first().click();
          assert(await frame.locator("details p").isVisible());
          continue;
        }
        if (kind.startsWith("list") || kind.startsWith("get")) {
          assert.equal(await frame.locator("progress").count(), 2);
          await frame.locator("input[type=search]").fill("physics");
          assert.equal(await frame.locator("article:visible").count(), 1);
          assert.equal(
            await frame.locator("article:visible strong").textContent(),
            "Physics",
          );
          continue;
        }
        assert.equal(
          await frame.locator("svg").getAttribute("aria-label"),
          "Explore " + kind,
        );
        assert(
          await frame.evaluate(() =>
            Array.from(document.querySelectorAll("svg text")).every((n) => {
              const b = n.getBBox();
              return (
                b.x >= -1 &&
                b.y >= -1 &&
                b.x + b.width <= 801 &&
                b.y + b.height <= 401
              );
            }),
          ),
          kind + " labels clipped",
        );
        assert(
          await frame
            .locator(".canvas")
            .evaluate((c) => c.scrollWidth <= c.clientWidth),
          "visual clipped",
        );
        const zoom = frame.getByRole("button", { name: "Zoom", exact: true });
        await zoom.click();
        assert(
          await frame
            .locator(".canvas")
            .evaluate((c) => c.scrollWidth > c.clientWidth),
          "zoom failed",
        );
        await frame.getByRole("button", { name: "Fit", exact: true }).click();
        if (process.env.ML_SCREENSHOTS)
          await frame.locator("main").screenshot({
            path: path.join(
              process.env.ML_SCREENSHOTS,
              kind + "-" + width + ".png",
            ),
          });
        await frame.locator("button").first().click();
        await frame.waitForFunction(
          () => document.querySelector("button").textContent === "Pause",
        );
        await frame.locator("input").evaluate((e) => {
          e.value = e.max / 2;
          e.dispatchEvent(new Event("input"));
        });
        assert.equal(
          await frame.locator("button").first().textContent(),
          "Play",
        );
        if (["projectile", "function_plot", "calculation"].includes(kind)) {
          const before = await frame.locator("svg").innerHTML();
          await frame.selectOption("select", { index: 1 });
          assert.notEqual(await frame.locator("svg").innerHTML(), before);
          await frame.selectOption("select", { index: 0 });
        }
      }
      console.log("Viewer passed at " + width + "px");
    }
    assert.deepEqual(failures, []);
  } finally {
    if (browser) await browser.close();
    fs.rmSync(dir, { recursive: true, force: true });
  }
}
test().catch((err) => {
  console.error(err);
  process.exitCode = 1;
});
