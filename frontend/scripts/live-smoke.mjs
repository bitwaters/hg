import { chromium } from '@playwright/test';
import { mkdir, writeFile } from 'node:fs/promises';
import { resolve } from 'node:path';

const base = process.env.TEST_BASE_URL || 'http://127.0.0.1:17891';
const output = resolve('../.cache/ui'); await mkdir(output, { recursive: true });
const browser = await chromium.launch({ executablePath: process.env.BROWSER_PATH || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome', headless: true });
const page = await browser.newPage({ viewport: { width: 1440, height: 1050 } });
const errors = []; page.on('pageerror', e => errors.push(e.message));
try {
  await page.goto(base);
  await page.locator('.hero h1').waitFor({ timeout: 40000 });
  await page.locator('.drama-card').first().waitFor({ timeout: 40000 });
  await page.waitForFunction(() => { const img = document.querySelector('.hero-image'); return img && img.complete; }, { timeout: 30000 });
  await page.screenshot({ path: resolve(output, 'home-desktop.png'), fullPage: true });
  const hero = await page.locator('.hero h1').innerText();
  const cards = await page.locator('.drama-card').count();
  const cover = await page.locator('.hero-image').evaluate(img => ({ width: img.naturalWidth, height: img.naturalHeight }));
  await page.setViewportSize({ width: 390, height: 844 });
  await page.screenshot({ path: resolve(output, 'home-mobile.png'), fullPage: true });
  const mobileFits = await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth);
  await page.setViewportSize({ width: 1440, height: 1050 });
  await page.getByRole('textbox', { name: '搜索短剧或粘贴官方链接' }).fill('7710503618658454553');
  await page.getByRole('textbox', { name: '搜索短剧或粘贴官方链接' }).press('Enter');
  await page.locator('.detail-dialog #detail-title').waitFor({ timeout: 35000 });
  await page.locator('.detail-dialog').getByRole('button', { name: '播放第 6 集', exact: true }).click();
  const video = page.locator('.watch-view video');
  await video.waitFor({ timeout: 160000 });
  await page.waitForFunction(() => { const video = document.querySelector('.watch-view video'); return video && video.readyState >= 2 && video.currentTime > 0; }, { timeout: 40000 });
  const playback = await video.evaluate(v => ({ currentTime: v.currentTime, duration: v.duration, width: v.videoWidth, height: v.videoHeight, paused: v.paused }));
  await page.screenshot({ path: resolve(output, 'playback-desktop.png') });
  await page.getByRole('button', { name: '返回片库' }).click();
  const stored = await page.evaluate(() => JSON.parse(localStorage.getItem('hongguo.library.v1') || '{}'));
  const result = { base, hero, cards, cover, mobileFits, playback, savedEpisode: stored.history?.[0]?.episode, errors };
  await writeFile(resolve(output, 'live-result.json'), JSON.stringify(result, null, 2));
  console.log(JSON.stringify(result, null, 2));
  if (errors.length || !cover.width || !mobileFits || playback.width < 1) process.exitCode = 1;
} finally { await browser.close(); }
