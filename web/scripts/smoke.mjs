#!/usr/bin/env node
// 端到端冒烟（定版本前跑，CLAUDE.md"测试"）：一条命令搭好整套、跑 scripts/shots 下的 5 个脚本、拆掉。
//
//   cd web && npm run smoke [-- --only review,export] [--keep]
//   cd web && npm run smoke -- --base http://127.0.0.1:24183 [--only viewer]     # 用已经在跑的一套（不搭、不拆）
//
// 只要 Docker 开着（server/dev/compose.yml 的 test-pg 和 s3）。搭的东西都是这一次自己的，不碰别的库和对象：
// - test-pg（127.0.0.1:55432）上新建库 doclite_smoke_<随机>；S3 用 server/.env 的桶、key 前缀 smoke-<随机>/；
// - 编译 server（worktree 的 server/，读 server/.env，下面的环境变量优先）在 127.0.0.1:29080 启动（执行迁移、建管理员、
//   登记默认存储；JOB_CONCURRENCY=1：导出要后台任务；LAYOUT_MODEL_PATH：印章用的版面模型，有就设），再 npm run seed；
// - npm run build 后 vite preview 在 24173（/api 转给 29080），devshell（client/cmd/devshell）在 24183（界面转给 vite）；
// - 依次跑脚本（各自建自己的文件夹；devshell 的修图桥只有一份，不并行），打印每个的结果和总耗时；
// - 最后（失败、Ctrl-C 也）停掉进程、删库、删 S3 前缀下的对象、删临时目录。--keep 不拆，打印地址和拆的办法。
//
// 环境变量：SMOKE_TMP（临时目录的上级，默认系统临时目录）、SMOKE_PG（test-pg 的连接串，连 postgres 库建删库）、
// SMOKE_SERVER_PORT / SMOKE_WEB_PORT / SMOKE_SHELL_PORT（默认 29080 / 24173 / 24183）、LAYOUT_MODEL_PATH、CHROME_PATH、
// INIT_ADMIN_USERNAME / INIT_ADMIN_PASSWORD（新库的管理员，默认 admin / change-me-now）。

import { execFile, spawn } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { closeSync, existsSync, mkdirSync, openSync, readFileSync, readdirSync, rmSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { parseArgs, promisify } from 'node:util'

import puppeteer from 'puppeteer-core'

import { ADMIN, ADMIN_PASSWORD, createSmoke, findProject } from './lib/harness.mjs'

const run = promisify(execFile)
const WEB = fileURLToPath(new URL('..', import.meta.url))
const ROOT = path.dirname(WEB.replace(/\/$/, ''))
const SHOTS = path.join(WEB, 'scripts/shots')
const SPECS = ['review', 'scan', 'viewer', 'image-edit', 'export']

const { values: args } = parseArgs({
  options: {
    only: { type: 'string' },
    keep: { type: 'boolean', default: false },
    base: { type: 'string' },
    out: { type: 'string' },
  },
})

const only = args.only ? args.only.split(',') : SPECS
for (const n of only) if (!SPECS.includes(n)) throw new Error(`没有脚本 ${n}（有 ${SPECS.join('、')}）`)

const id = randomBytes(4).toString('hex')
const tmp = path.join(process.env.SMOKE_TMP ?? os.tmpdir(), `doclite-smoke-${id}`)
const out = path.resolve(args.out ?? path.join(tmp, 'shots'))
const ports = {
  server: Number(process.env.SMOKE_SERVER_PORT ?? 29080),
  web: Number(process.env.SMOKE_WEB_PORT ?? 24173),
  shell: Number(process.env.SMOKE_SHELL_PORT ?? 24183),
}
const PG = process.env.SMOKE_PG ?? 'postgres://doclite:doclite-test@127.0.0.1:55432/postgres'
const DB = `doclite_smoke_${id}`
const PREFIX = `smoke-${id}/`
const MODEL = process.env.LAYOUT_MODEL_PATH ?? path.join(ROOT, 'server/models/PP-DocLayoutV3.onnx')
const S3_CONTAINER = 'doclite-dev-s3-1'
const PG_CONTAINER = 'doclite-dev-test-pg-1'

const procs = []
const stack = { db: false, s3: false }
let tornDown = false

function sec(ms) {
  return `${(ms / 1000).toFixed(1)} s`
}

// ---------- 进程 ----------

/** 起一个后台进程（自己的进程组，输出写到 tmp/logs/<名字>.log）。 */
function start(name, cmd, argv, { cwd, env = {} } = {}) {
  mkdirSync(path.join(tmp, 'logs'), { recursive: true })
  const log = path.join(tmp, 'logs', `${name}.log`)
  const fd = openSync(log, 'a')
  const child = spawn(cmd, argv, { cwd, env: { ...process.env, ...env }, stdio: ['ignore', fd, fd], detached: true })
  closeSync(fd)
  const p = { name, child, log, exited: null }
  child.on('exit', (code) => (p.exited = code ?? 'signal'))
  procs.push(p)
  return p
}

function tail(p, n = 30) {
  try {
    return readFileSync(p.log, 'utf8').trim().split('\n').slice(-n).join('\n')
  } catch {
    return ''
  }
}

/** 跑一个命令到结束（输出写日志，失败时打出最后几行）。 */
async function step(name, cmd, argv, opts) {
  const p = start(name, cmd, argv, opts)
  const code = await new Promise((r) => p.child.on('exit', (c) => r(c)))
  procs.splice(procs.indexOf(p), 1)
  if (code !== 0) throw new Error(`${name} 失败（退出码 ${code}）：\n${tail(p)}`)
}

/** 等地址能访问（2xx），进程中途退出了就报错。 */
async function ready(p, url, timeout = 120000) {
  const t0 = Date.now()
  for (;;) {
    if (p.exited !== null) throw new Error(`${p.name} 退出了（${p.exited}）：\n${tail(p)}`)
    try {
      const res = await fetch(url)
      if (res.ok) return
    } catch {
      // 还没起来
    }
    if (Date.now() - t0 > timeout) throw new Error(`${p.name} ${timeout / 1000} 秒内没起来：\n${tail(p)}`)
    await new Promise((r) => setTimeout(r, 200))
  }
}

// ---------- 库、S3 ----------

/** 在 test-pg 上执行一句 SQL（建库、删库）：本机有 psql 就用它，没有就用容器里的。 */
async function psql(sql) {
  try {
    await run('psql', [PG, '-v', 'ON_ERROR_STOP=1', '-qAtc', sql])
  } catch (e) {
    if (e.code !== 'ENOENT' || process.env.SMOKE_PG) throw e
    await run('docker', ['exec', PG_CONTAINER, 'psql', '-U', 'doclite', '-d', 'postgres', '-v', 'ON_ERROR_STOP=1', '-qAtc', sql])
  }
}

/** server/.env 里的一项（只读不打印；没有就用默认）。 */
function dotenv(key, def) {
  const file = path.join(ROOT, 'server/.env')
  if (!existsSync(file)) return def
  const line = readFileSync(file, 'utf8').split('\n').find((l) => l.startsWith(`${key}=`))
  return line ? line.slice(key.length + 1).trim().replace(/^["']|["']$/g, '') : def
}

/** 删掉这一次的 S3 前缀（SeaweedFS 的 weed shell；只删 /buckets/<桶>/smoke-<随机>）。 */
async function dropPrefix() {
  const dir = `/buckets/${dotenv('S3_BUCKET', 'doclite')}/${PREFIX.replace(/\/$/, '')}`
  const child = spawn('docker', ['exec', '-i', S3_CONTAINER, 'weed', 'shell'], { stdio: ['pipe', 'ignore', 'pipe'] })
  let err = ''
  child.stderr.on('data', (b) => (err += b))
  child.stdin.end(`fs.rm -r ${dir}\n`)
  const code = await new Promise((r) => child.on('exit', r))
  if (code !== 0) throw new Error(`weed shell 退出码 ${code}：${err.slice(-300)}`)
}

// ---------- 搭、拆 ----------

async function setup() {
  const t0 = Date.now()
  mkdirSync(tmp, { recursive: true })
  const bin = path.join(tmp, 'bin')
  console.log(`搭环境（临时目录 ${tmp}）`)
  await psql(`CREATE DATABASE ${DB}`)
  stack.db = true
  // 编译 server、devshell 和 web 同时做。
  await Promise.all([
    step('build-server', 'go', ['build', '-o', path.join(bin, 'doclite-server'), './cmd/server'], { cwd: path.join(ROOT, 'server') }),
    step('build-devshell', 'go', ['build', '-o', path.join(bin, 'devshell'), './cmd/devshell'], { cwd: path.join(ROOT, 'client') }),
    step('build-web', 'npm', ['run', 'build'], { cwd: WEB }),
  ])
  console.log(`  编译 server、devshell、web（${sec(Date.now() - t0)}）`)

  const serverUrl = `http://127.0.0.1:${ports.server}`
  const server = start('server', path.join(bin, 'doclite-server'), [], {
    cwd: path.join(ROOT, 'server'),
    env: {
      LISTEN_ADDR: `127.0.0.1:${ports.server}`,
      DATABASE_URL: `postgres://doclite:doclite-test@127.0.0.1:55432/${DB}?pool_max_conns=10`,
      TMP_DIR: path.join(tmp, 'server'),
      S3_PATH_PREFIX: PREFIX,
      JOB_CONCURRENCY: '1',
      INIT_ADMIN_USERNAME: ADMIN,
      INIT_ADMIN_PASSWORD: ADMIN_PASSWORD,
      ...(existsSync(MODEL) ? { LAYOUT_MODEL_PATH: MODEL } : {}),
    },
  })
  stack.s3 = true
  await ready(server, `${serverUrl}/api/health`)
  const base = `http://127.0.0.1:${ports.shell}`
  const vite = start('vite', path.join(WEB, 'node_modules/.bin/vite'), ['preview', '--port', String(ports.web), '--strictPort', '--host', '127.0.0.1'], {
    cwd: WEB,
    env: { DOCLITE_SERVER: serverUrl },
  })
  const devshell = start('devshell', path.join(bin, 'devshell'), ['-web', `http://127.0.0.1:${ports.web}`, '-listen', `127.0.0.1:${ports.shell}`, '-cache', path.join(tmp, 'devshell')])
  await Promise.all([
    step('seed', process.execPath, [path.join(WEB, 'scripts/seed.mjs'), '--base', serverUrl], { cwd: WEB }),
    ready(vite, `http://127.0.0.1:${ports.web}/login`),
    ready(devshell, `${base}/login`),
  ])
  console.log(`搭好了（${sec(Date.now() - t0)}）：server ${serverUrl}（库 ${DB}，S3 前缀 ${PREFIX}），vite http://127.0.0.1:${ports.web}，devshell ${base}`)
  return { base, ms: Date.now() - t0 }
}

async function teardown() {
  if (tornDown) return
  tornDown = true
  const t0 = Date.now()
  const problems = []
  const tryDo = async (what, fn) => {
    try {
      await fn()
    } catch (e) {
      problems.push(`${what}：${e.message}`)
    }
  }
  for (const p of procs) {
    if (p.exited === null) {
      try {
        process.kill(-p.child.pid, 'SIGTERM')
      } catch {
        // 已经退出了
      }
    }
  }
  await Promise.all(
    procs.map(
      (p) =>
        p.exited !== null ||
        new Promise((r) => {
          const timer = setTimeout(() => {
            try {
              process.kill(-p.child.pid, 'SIGKILL')
            } catch {
              // 已经退出了
            }
            r()
          }, 5000)
          p.child.on('exit', () => {
            clearTimeout(timer)
            r()
          })
        }),
    ),
  )
  if (stack.db) await tryDo(`删库 ${DB}`, () => psql(`DROP DATABASE IF EXISTS ${DB} WITH (FORCE)`))
  if (stack.s3) await tryDo(`删 S3 前缀 ${PREFIX}`, dropPrefix)
  await tryDo('删临时目录', async () => rmSync(tmp, { recursive: true, force: true }))
  if (problems.length) console.error(`拆环境没拆干净：\n  ${problems.join('\n  ')}`)
  else console.log(`拆掉了（${sec(Date.now() - t0)}）：进程、库 ${DB}、S3 前缀 ${PREFIX}、临时目录`)
}

// ---------- 跑脚本 ----------

function findChrome() {
  const found = [
    process.env.CHROME_PATH,
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    'C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe',
    '/usr/bin/google-chrome',
    '/usr/bin/chromium',
  ].find((p) => p && existsSync(p))
  if (!found) throw new Error('找不到 Chrome，用 CHROME_PATH 指定')
  return found
}

async function runSpecs(base) {
  const browser = await puppeteer.launch({
    executablePath: findChrome(),
    headless: true,
    // 本机地址不走代理；界面语言用中文；后台标签页不节流（几个账号的页面同时开着，等实时推送）。
    args: ['--no-proxy-server', '--lang=zh-CN', '--hide-scrollbars', '--disable-background-timer-throttling', '--disable-backgrounding-occluded-windows', '--disable-renderer-backgrounding'],
    defaultViewport: { width: 1440, height: 900 },
  })
  const results = []
  try {
    for (const name of only) {
      const spec = (await import(pathToFileURL(path.join(SHOTS, `${name}.mjs`)).href)).default
      console.log(`\n▶ ${name}：${spec.title}`)
      const t = createSmoke({ browser, base, out, name })
      const t0 = Date.now()
      let error = null
      try {
        await findProject(t)
        await spec.run(t)
      } catch (e) {
        error = e
        console.error(`  ✗ ${e.stack ?? e.message}`)
        await t.failShots()
      } finally {
        await t.close()
      }
      results.push({ name, ok: !error, ms: Date.now() - t0, error: error?.message })
    }
  } finally {
    await browser.close()
  }
  return results
}

// ---------- 主流程 ----------

process.on('SIGINT', async () => {
  console.error('\n中断，拆环境…')
  if (!args.base && !args.keep) await teardown()
  process.exit(130)
})

const t0 = Date.now()
let results = []
let setupMs = 0
let failed = false
try {
  let base = args.base?.replace(/\/$/, '')
  if (!base) ({ base, ms: setupMs } = await setup())
  const t1 = Date.now()
  results = await runSpecs(base)
  console.log(`\n结果（脚本共 ${sec(Date.now() - t1)}${setupMs ? `，搭环境 ${sec(setupMs)}` : ''}）：`)
  for (const r of results) console.log(`  ${r.ok ? '✓' : '✗'} ${r.name.padEnd(11)} ${sec(r.ms).padStart(7)}${r.ok ? '' : `  ${r.error.split('\n')[0]}`}`)
  if (existsSync(out) && readdirSync(out).length) console.log(`截图：${out}${args.base || args.keep || args.out ? '' : '（随临时目录删掉；要留着用 --out <目录>）'}`)
  failed = results.some((r) => !r.ok)
} catch (e) {
  failed = true
  console.error(`\n✗ ${e.message}`)
} finally {
  if (args.keep && !args.base) {
    for (const p of procs) p.child.unref()
    console.log(`\n--keep：没拆。devshell http://127.0.0.1:${ports.shell}，日志在 ${path.join(tmp, 'logs')}。拆的办法：`)
    console.log(`  kill -- ${procs.filter((p) => p.exited === null).map((p) => `-${p.child.pid}`).join(' ')}`)
    console.log(`  psql '${PG}' -c 'DROP DATABASE ${DB} WITH (FORCE)'`)
    console.log(`  echo 'fs.rm -r /buckets/${dotenv('S3_BUCKET', 'doclite')}/${PREFIX.replace(/\/$/, '')}' | docker exec -i ${S3_CONTAINER} weed shell`)
    console.log(`  rm -rf ${tmp}`)
  } else if (!args.base) {
    await teardown()
  }
}
console.log(`总耗时 ${sec(Date.now() - t0)}`)
process.exit(failed ? 1 : 0)
