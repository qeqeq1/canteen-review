#!/usr/bin/env node
/**
 * 界面截图脚本。
 *
 * 前置：服务以开发模式启动，且配置了 DEV_LOGIN_SECRET 与演示数据。
 * 用法：npm run shot
 * 输出：仓库根目录 shots/ 下的一组 PNG（已在 .gitignore 中忽略）
 */
const puppeteer = require('puppeteer-core')
const fs = require('fs')
const path = require('path')

const BASE = process.env.SHOT_BASE || 'http://127.0.0.1:18080'
const DEV_SECRET = process.env.SHOT_DEV_SECRET || 'devpass'
const CHROME =
  process.env.SHOT_CHROME || 'C:/Program Files/Google/Chrome/Application/chrome.exe'
const OUT = path.join(__dirname, '..', '..', 'shots')

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const file = (n) => path.join(OUT, n)

async function devLogin() {
  const res = await fetch(BASE + '/api/auth/dev-login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-Dev-Secret': DEV_SECRET },
    body: JSON.stringify({ user_id: 'u1', nickname: '2023210101' }),
  })
  if (!res.ok) throw new Error('开发登录失败，确认服务以 APP_ENV=dev 启动')
  const data = await res.json()
  return data.token
}

async function clickByText(page, texts) {
  return page.evaluate((list) => {
    const nodes = Array.from(document.querySelectorAll('button, a, label'))
    const hit = nodes.find((n) => list.some((t) => n.textContent.trim().includes(t)))
    if (!hit) return null
    hit.click()
    return hit.textContent.trim().slice(0, 24)
  }, texts)
}

;(async () => {
  fs.mkdirSync(OUT, { recursive: true })
  const token = await devLogin()

  const browser = await puppeteer.launch({
    executablePath: CHROME,
    headless: true,
    args: ['--no-sandbox', '--disable-dev-shm-usage', '--hide-scrollbars'],
  })

  const page = await browser.newPage()
  await page.setViewport({
    width: 390,
    height: 844,
    deviceScaleFactor: 2,
    isMobile: true,
    hasTouch: true,
  })

  await page.goto(BASE, { waitUntil: 'networkidle2' })
  await page.evaluate((t) => localStorage.setItem('canteen_token', t), token)
  // 必须 reload：登录态在应用挂载时读取一次，
  // 只改 hash 的导航不会重新挂载，组件会一直认为未登录。
  await page.reload({ waitUntil: 'networkidle2' })
  await sleep(1200)

  // 首页
  await page.goto(BASE + '/#/', { waitUntil: 'networkidle2' })
  await sleep(1400)
  await page.screenshot({ path: file('01-home.png') })
  await page.screenshot({ path: file('02-home-full.png'), fullPage: true })

  // 窗口详情：评分分布与现场相册
  await page.goto(BASE + '/#/stall/1', { waitUntil: 'networkidle2' })
  await sleep(1400)
  await page.screenshot({ path: file('03-stall.png') })
  await page.screenshot({ path: file('04-stall-full.png'), fullPage: true })

  // 图库展开
  const opened = await clickByText(page, ['查看全部'])
  await sleep(900)
  if (opened) await page.screenshot({ path: file('05-gallery.png') })

  // 灯箱：点图库里的第一张
  const clickedImg = await page.evaluate(() => {
    const btn = document.querySelector('.grid button')
    if (!btn) return false
    btn.click()
    return true
  })
  await sleep(700)
  if (clickedImg) await page.screenshot({ path: file('06-lightbox.png') })
  await page.keyboard.press('Escape')
  await sleep(400)

  // 评价抽屉。先回首页再进窗口页：同 hash 导航不会重新挂载组件，
  // 图库面板会一直留在展开状态，导致找不到「去评价」按钮。
  await page.goto(BASE + '/#/', { waitUntil: 'networkidle2' })
  await sleep(600)
  await page.goto(BASE + '/#/stall/1', { waitUntil: 'networkidle2' })
  await sleep(1400)
  await clickByText(page, ['去评价', '修改评价'])
  await sleep(900)
  await page.screenshot({ path: file('07-review-sheet.png') })

  // 食堂页：平面图与食堂评分
  await page.goto(BASE + '/#/canteen/1', { waitUntil: 'networkidle2' })
  await sleep(1400)
  await page.screenshot({ path: file('08-canteen.png') })
  await page.screenshot({ path: file('09-canteen-full.png'), fullPage: true })

  // 桌面端
  const desktop = await browser.newPage()
  await desktop.setViewport({ width: 1280, height: 900, deviceScaleFactor: 1 })
  await desktop.goto(BASE, { waitUntil: 'networkidle2' })
  await desktop.evaluate((t) => localStorage.setItem('canteen_token', t), token)
  await desktop.reload({ waitUntil: 'networkidle2' })
  await sleep(1400)
  await desktop.screenshot({ path: file('10-desktop.png') })

  await browser.close()

  fs.readdirSync(OUT)
    .sort()
    .forEach((f) => {
      const size = fs.statSync(path.join(OUT, f)).size
      console.log(f, Math.round(size / 1024) + 'KB')
    })
  console.log('输出目录:', OUT)
})().catch((err) => {
  console.error('截图失败:', err.message)
  process.exit(1)
})
