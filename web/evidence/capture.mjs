// erv build で書き出したサイトを headless Chrome で開き、場面ごとに札と枠を描いた画像か、札を焼いた動画（mp4 と GIF）を撮る（#25）。
// node web/evidence/capture.mjs --site <書き出したフォルダ> --out <置き場所> --stage impl|before|after --round <見直しの回> [--scenes er,version-step]
// ブラウザは PLAYWRIGHT_BROWSERS_PATH（nix develop が Nix の chromium を指す）から、ffmpeg は PATH から使う。
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { parseArgs } from "node:util";

import { chromium } from "playwright-core";

import { drawOverlay, evidencePath, isStage, overlayFor, parseRound } from "./evidence.ts";
import { mainScenes, scenes } from "./scenes.mjs";

const viewport = { width: 1280, height: 800 };
const pauseMs = 1000;
const msPerSecond = 1000;
const secondDigits = 2;
const gifFps = 10;

function readArgs() {
  const { values } = parseArgs({
    options: {
      site: { type: "string" },
      out: { type: "string" },
      stage: { type: "string" },
      round: { type: "string" },
      scenes: { type: "string" },
    },
  });
  if (!values.site || !values.out || !values.stage || values.round === undefined) {
    throw new Error("capture: --site, --out, --stage and --round are required");
  }
  if (!isStage(values.stage)) {
    throw new Error(`capture: --stage must be impl, before or after: ${values.stage}`);
  }
  const names = values.scenes ? values.scenes.split(",") : mainScenes;
  const unknown = names.filter((n) => !Object.hasOwn(scenes, n));
  if (unknown.length > 0) {
    throw new Error(`capture: unknown scenes: ${unknown.join(", ")} (known: ${Object.keys(scenes).join(", ")})`);
  }
  return {
    site: pathToFileURL(`${resolve(values.site)}/`).href,
    out: resolve(values.out),
    stage: values.stage,
    round: parseRound(values.round),
    names,
  };
}

async function open(page, site, path) {
  await page.goto(new URL(path, site).href);
  await page.evaluate(() => document.fonts.ready);
}

function boxes(locators) {
  return Promise.all(
    locators.map(async (locator) => {
      const box = await locator.boundingBox();
      if (box === null) {
        throw new Error(`capture: mark is not visible: ${locator}`);
      }
      return box;
    }),
  );
}

function ffmpeg(args) {
  execFileSync("ffmpeg", ["-hide_banner", "-loglevel", "error", "-y", ...args], { stdio: "inherit" });
}

function target(args, ext) {
  const path = join(
    args.out,
    evidencePath({ round: args.round, stage: args.stage, seq: args.seq, scene: args.name, ext }),
  );
  mkdirSync(dirname(path), { recursive: true });
  return path;
}

async function shoot(browser, args, scene) {
  const context = await browser.newContext({
    viewport: scene.viewport ?? viewport,
    permissions: scene.permissions ?? [],
  });
  try {
    const page = await context.newPage();
    await open(page, args.site, scene.page);
    await scene.act?.(page, () => page.waitForTimeout(pauseMs));
    const rects = await boxes(scene.marks?.(page) ?? []);
    await page.evaluate(drawOverlay, overlayFor(args.stage, scene.corner ?? "top-right", rects));
    const path = target(args, "png");
    await page.screenshot({ path });
    return [path];
  } finally {
    await context.close();
  }
}

// 札は、最初のページで撮った札の画像を ffmpeg で全部のコマに焼く。ページを移るたびに DOM の札は消えるため
async function record(browser, args, scene) {
  const work = mkdtempSync(join(tmpdir(), "erv-evidence-"));
  try {
    const context = await browser.newContext({
      viewport,
      recordVideo: { dir: work, size: viewport },
      permissions: scene.permissions ?? [],
    });
    const page = await context.newPage();
    const started = performance.now();
    await open(page, args.site, scene.page);
    // 最初のページが出るまでの白いコマは切り落とす
    const ready = (performance.now() - started) / msPerSecond;
    await page.evaluate(drawOverlay, overlayFor(args.stage, scene.corner ?? "top-right", []));
    const badge = page.locator("[data-evidence-badge]");
    const box = await badge.boundingBox();
    const badgePng = join(work, "badge.png");
    await badge.screenshot({ path: badgePng });
    await page.evaluate(() => document.querySelector("#erv-evidence-overlay")?.remove());
    await scene.act(page, () => page.waitForTimeout(pauseMs));
    const video = page.video();
    await context.close();
    const webm = await video.path();

    const mp4 = target(args, "mp4");
    const gif = target(args, "gif");
    const overlay = `overlay=${Math.round(box.x)}:${Math.round(box.y)}`;
    const encode = ["-c:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "+faststart"];
    ffmpeg([
      "-ss",
      ready.toFixed(secondDigits),
      "-i",
      webm,
      "-i",
      badgePng,
      "-filter_complex",
      `[0:v][1:v]${overlay}`,
      ...encode,
      mp4,
    ]);
    ffmpeg(["-i", mp4, "-vf", `fps=${gifFps},split[a][b];[a]palettegen[p];[b][p]paletteuse`, gif]);
    return [mp4, gif];
  } finally {
    rmSync(work, { recursive: true, force: true });
  }
}

const args = readArgs();
const browser = await chromium.launch();
try {
  for (const [i, name] of args.names.entries()) {
    const scene = scenes[name];
    const at = { ...args, seq: i + 1, name };
    const take = scene.video ? record : shoot;
    // oxlint-disable-next-line eslint/no-await-in-loop -- 1 つのブラウザで場面を順に撮る
    const written = await take(browser, at, scene);
    process.stdout.write(written.map((p) => `${p}\n`).join(""));
  }
} finally {
  await browser.close();
}
