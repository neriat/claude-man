// The panel above the prompt: every session of this project, what it is doing
// or waiting for, and a jump to its tab. The data comes from `cman panel`.
// Also /cman:clear, which only code can do: a skill can't clear its own session.
import { atom, read, update } from 'claude-code'
import type { EngineInterface, Register } from 'claude-code'

import type { Panel, Row } from '../types'

const POLL_MS = 3000
const BLURRED_POLL_MS = 15_000 // while the terminal window or tab isn't focused
const panel = atom({ plugin: 'cman', key: 'panel' } as const, null, { shape: 'panel-1' })

type Output = {
  project: string
  now: number
  closed: number
  rows: {
    session_id: string
    name: string
    state: string
    needs_you: boolean
    detail: string
    since: number
    context_tokens: number
    self: boolean
  }[]
}

function age(ms: number): string {
  const minutes = Math.floor(ms / 60_000)
  if (minutes < 1) return '<1m'
  if (minutes < 60) return `${minutes}m`
  if (minutes < 24 * 60) return `${Math.floor(minutes / 60)}h ${minutes % 60}m`
  return `${Math.floor(minutes / 1440)}d`
}

function toPanel(out: Output): Panel | null {
  if (!out.project) return null
  const rows = out.rows.map((r): Row => {
    const parts = r.since > 0 ? [age(out.now - r.since)] : []
    if (r.context_tokens > 0) parts.push(`${Math.round(r.context_tokens / 1000)}k`)
    return {
      id: r.session_id,
      name: r.name,
      state: r.state,
      needsYou: r.needs_you,
      isSelf: r.self,
      detail: r.detail,
      right: parts.join(' · '),
    }
  })
  return { project: out.project, rows, closed: out.closed }
}

function fit(text: string, width: number): string {
  const chars = [...text]
  if (chars.length > width) return chars.slice(0, Math.max(0, width - 1)).join('') + '…'
  return text + ' '.repeat(width - chars.length)
}

function label(row: Row): string {
  if (row.needsYou) return 'needs you'
  if (row.state === 'busy') return 'working'
  return row.state === 'starting' ? 'new' : row.state // no message yet
}

let timer: { cancel: () => void } | undefined
let isRunning = false
let isClearing = false
let shown = ''
let polledAt = 0

async function cman($: EngineInterface, args: string[]) {
  const env = await $.process.hookEnv()
  return $.process.run([`${env.CLAUDE_PLUGIN_ROOT}/bin/cman`, ...args], { env, timeoutMs: 10_000 })
}

// Polls only while this session belongs to a project, so other sessions cost
// nothing between prompts.
async function refresh($: EngineInterface) {
  if (isRunning || isClearing) return
  isRunning = true
  try {
    polledAt = await $.clock.now()
    const ran = await cman($, ['panel', '--session', await $.session.id()])
    if (ran.exitCode !== 0) throw new Error(ran.stderr.trim())
    const next = toPanel(JSON.parse(ran.stdout) as Output)
    const text = JSON.stringify(next)
    if (text !== shown) {
      await update($, panel, () => next)
      shown = text
    }
    if (next && !timer) {
      timer = $.clock.every(POLL_MS, () => tick($))
    } else if (!next && timer) {
      timer.cancel()
      timer = undefined
    }
  } catch (err) {
    $.ui.log(`panel: ${String(err)}`, { to: 'debug' })
  } finally {
    isRunning = false
  }
}

async function tick($: EngineInterface) {
  const { value: focus } = await $.state.get({ plugin: 'engine', key: 'focus' })
  if (focus === 'blurred' && (await $.clock.now()) - polledAt < BLURRED_POLL_MS) return
  await refresh($)
}

async function jump($: EngineInterface, row: Row) {
  if (row.isSelf) return
  const ran = await cman($, ['focus', row.id])
  if (ran.exitCode !== 0) $.ui.toast(ran.stderr.trim() || `Couldn't switch to ${row.name}`)
}

type Place = { role: 'manager' | 'thread' | 'new'; project: string; slug?: string }

const reason = (stderr: string) => stderr.trim().replace(/^cman: /, '')

// Clears the tab, then gives the new session the old one's place. A command
// can't clear the conversation it is running in, so this runs just after it.
async function clearTab($: EngineInterface, from: string, place: Place, flags: string[]) {
  isClearing = true
  try {
    let to: string | undefined
    for (let tries = 1; to === undefined; tries++) {
      try {
        const loaded = await $.session.load({ messages: [] })
        if (loaded.id === undefined) {
          $.ui.toast(`Not cleared: ${loaded.skip}`)
          return
        }
        to = loaded.id
      } catch (err) {
        if (tries === 20) {
          $.ui.toast(`Not cleared: ${String(err)}`)
          return
        }
        await $.clock.sleep(250) // a turn or dialog is still finishing
      }
    }
    const args = ['rebind', '--from', from, '--to', to, ...flags]
    const ran = await cman($, args)
    if (ran.exitCode !== 0) {
      $.ui.log(`Cleared, but this tab is no longer in project ${place.project}: ${reason(ran.stderr)}. To fix it, run: cman ${args.join(' ')}`)
      return
    }
    if (place.role === 'manager') {
      void $.command.run({ command: 'cman:manage', args: place.project })
    } else {
      $.ui.log(`Fresh session in thread ${place.slug} of ${place.project}. The earlier one: claude --resume ${from}`)
    }
  } finally {
    isClearing = false
    while (isRunning) await $.clock.sleep(50)
    await refresh($)
  }
}

export const register: Register = on => {
  on('command.run', { command: 'cman:clear' }, async ($, e) => {
    const [project, slug, ...rest] = e.args.trim().split(/\s+/).filter(Boolean)
    if (project === 'help' || rest.length > 0) {
      return { text: 'In a thread or manager: /cman:clear\nIn any other session: /cman:clear <project> [thread name]\nNothing was cleared.' }
    }
    const flags = [...(project ? ['--project', project] : []), ...(slug ? ['--slug', slug] : [])]
    const from = await $.session.id()
    const checked = await cman($, ['rebind', '--from', from, ...flags])
    if (checked.exitCode !== 0) return { text: `Nothing was cleared: ${reason(checked.stderr)}` }
    const place = JSON.parse(checked.stdout) as Place
    // The check chose the name of a new thread; keep to it.
    const chosen = place.role === 'new' && place.slug ? ['--project', place.project, '--slug', place.slug] : flags
    $.clock.after(50, () => clearTab($, from, place, chosen))
    return { text: 'Clearing…' }
  })

  on('session.start', ($, e, next) => {
    if (e.isInteractive) void refresh($)
    return next(e)
  })

  // The session may have become a manager, or been switched with /resume.
  on('prompt.submit', ($, e, next) => {
    void refresh($)
    return next(e)
  })
  on('tool.call', { tool: 'Bash' }, async ($, e, next) => {
    const result = await next(e)
    if (/\bcman\b/.test(e.command)) void refresh($)
    return result
  })

  on('ui.render', { component: 'AbovePrompt' }, async ($, e, next) => {
    const now = await read($, panel)
    if (!now || now.rows.length < 2 || e.props.hasSurvey) return next(e)

    const { Box, Button, Text } = $.ui.resolve(e)
    const width = e.props.bodyColumns
    const nameWidth = Math.min(20, Math.max(...now.rows.map(r => [...r.name].length)))
    const rightWidth = Math.max(...now.rows.map(r => r.right.length))
    const detailWidth = Math.max(0, width - nameWidth - rightWidth - 17)
    const stuck = now.rows.filter(r => r.needsYou && !r.isSelf).length
    // Enter goes to whoever needs you first, else to the first other session.
    const first = now.rows.find(r => r.needsYou && !r.isSelf) ?? now.rows.find(r => !r.isSelf)

    return (
      <Box flexDirection="column">
        <Text dimColor wrap="truncate-end">
          {now.project}
          {stuck > 0 ? ` · ${stuck} need${stuck === 1 ? 's' : ''} you` : ''}
          {now.closed > 0 ? ` · ${now.closed} closed` : ''}
          {' · ctrl+x tab, then ↑/↓ and Enter to switch'}
        </Text>
        {now.rows.map(row => (
          <Button
            key={row.id}
            label={row.name}
            plain
            {...(row.id === first?.id ? { autoFocus: true as const } : {})}
            onPress={() => jump($, row)}
          >
            <Text color={row.needsYou ? 'warning' : row.state === 'busy' ? 'success' : undefined}>
              {row.isSelf ? '● ' : '○ '}
            </Text>
            <Text bold={row.isSelf}>{fit(row.name, nameWidth)}</Text>
            <Text color={row.needsYou ? 'warning' : undefined} dimColor={!row.needsYou && row.state !== 'busy'}>
              {`  ${fit(label(row), 11)}${fit(row.detail, detailWidth)}`}
            </Text>
            <Text dimColor>{`  ${row.right.padStart(rightWidth)}`}</Text>
          </Button>
        ))}
      </Box>
    )
  })
}
