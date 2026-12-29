import { expect, mock, test } from 'claude-code/testing'

const BAND = {
  plugin: 'cman',
  component: 'AbovePrompt',
  requestId: 'above-prompt',
  props: {
    hasSurvey: false,
    isCollapsed: false,
    isFocused: false,
    isWorking: false,
    maxRows: 20,
    bodyColumns: 100,
    scroll: { offset: 0, bodyRows: 20 },
    view: {},
  },
} as const

const row = (over: object) => ({
  session_id: 'a', name: 'manager', state: 'idle', needs_you: false, detail: '',
  since: 0, context_tokens: 0, self: false, ...over,
})
const PROJECT = {
  project: 'demo', now: 7_500_000, closed: 1,
  rows: [
    row({ self: true }),
    row({ session_id: 'b', name: 'api', state: 'busy', detail: 'Run tests', since: 300_000, context_tokens: 174_154 }),
    row({ session_id: 'c', name: 'db', state: 'waiting', needs_you: true, detail: 'Merge it?', since: 7_490_000 }),
  ],
}

function engine(on: any, out: object, runs: string[][]) {
  const clock = mock.clock(on)
  on('session.start', (_: unknown, e: any) => ({ cwd: e.cwd }))
  on('session.id', () => ({ value: 'a' }))
  on('process.hookEnv', () => ({ value: { CLAUDE_PLUGIN_ROOT: '/p' } }))
  on('process.run', (_: unknown, e: any) => {
    runs.push([...e.argv])
    return { value: { exitCode: 0, stdout: JSON.stringify(out), stderr: '' } }
  })
  on('ui.log', () => ({ value: undefined }))
  on('ui.render', ($: any, e: any) => {
    const { Text } = $.ui.resolve(e)
    return <Text>engine</Text>
  })
  return clock
}

test('lists the sessions and jumps to one', async ($, on) => {
  const runs: string[][] = []
  const clock = engine(on, PROJECT, runs)
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  await clock.advance(3000)
  expect(runs.length).toBe(2) // at the start, then once per period

  for (const surface of ['terminal', 'desktop', 'vscode', 'mobile'] as const) {
    const ui = await $.ui.mount({ ...BAND, surface })
    expect((await ui.find({ type: 'Text', text: /demo · 1 needs you · 1 closed/ }))).toBeDefined()
    expect((await ui.find({ key: 'b' }))?.text).toMatch(/api .*working .*Run tests .*2h 0m · 174k/)
    expect((await ui.find({ key: 'c' }))?.text).toMatch(/db .*needs you .*Merge it\?/)
    await ui.press({ key: 'c' })
    expect(runs.at(-1)).toEqual(['/p/bin/cman', 'focus', 'c'])
    const before = runs.length
    await ui.press({ key: 'a' })
    expect(runs.length).toBe(before)
    await ui.unmount()
  }
})

// Answers the rebind check with `check`, and records what happens after it.
function clearing(on: any, check: { exitCode: number; stdout: string; stderr: string }, loads: unknown[]) {
  const runs: string[][] = []
  const commands: string[] = []
  const logs: string[] = []
  const clock = mock.clock(on)
  on('session.id', () => ({ value: 'old' }))
  on('process.hookEnv', () => ({ value: { CLAUDE_PLUGIN_ROOT: '/p' } }))
  on('ui.log', (_: unknown, e: any) => { logs.push(e.text); return { value: undefined } })
  on('ui.toast', (_: unknown, e: any) => { logs.push(e.text); return { value: undefined } })
  on('session.load', () => {
    const next = loads.shift()
    if (next instanceof Error) throw next
    return next
  })
  on('command.run', { command: 'cman:manage' }, (_: unknown, e: any) => {
    commands.push(`${e.command} ${e.args}`)
    return { text: '' }
  })
  on('process.run', (_: unknown, e: any) => {
    if (e.argv[1] !== 'rebind') return { value: { exitCode: 0, stdout: JSON.stringify(PROJECT), stderr: '' } }
    runs.push(e.argv.slice(2))
    return { value: check }
  })
  return { runs, commands, logs, clock }
}
const ok = (place: object) => ({ exitCode: 0, stdout: JSON.stringify(place), stderr: '' })
const run = ($: any, args: string) =>
  $.command.run({ command: 'cman:clear', args, origin: { kind: 'composer' }, presentation: { isFullscreen: true, columns: 100 } })

// The kit can't answer a successful clear: only the engine may give the new
// session's ID. What follows one is tested live (specs/05-panel.md).
test('a refused clear changes nothing in the project', async ($, on) => {
  const t = clearing(on, ok({ role: 'thread', project: 'demo', slug: 'api' }), [{ skip: 'on hold' }])
  await run($, '')
  expect(t.runs).toEqual([['--from', 'old']])
  await t.clock.advance(1000)
  expect(t.runs.length).toBe(1)
  expect(t.logs).toEqual(['Not cleared: on hold'])
})

test('waits out a busy moment, then gives up', async ($, on) => {
  const loads = Array.from({ length: 30 }, () => new Error('a turn is running'))
  const t = clearing(on, ok({ role: 'new', project: 'demo', slug: 'session' }), loads)
  await run($, 'demo')
  expect(t.runs).toEqual([['--from', 'old', '--project', 'demo']])
  for (let i = 0; i < 40; i++) await t.clock.advance(250)
  expect(loads.length).toBe(10) // 20 tries
  expect(t.runs.length).toBe(1)
  expect(t.logs.at(-1)).toMatch(/^Not cleared: /)
})

test('clears nothing when the check fails or help is asked', async ($, on) => {
  const loads = [{ id: 'new' }]
  const t = clearing(on, { exitCode: 1, stdout: '', stderr: 'cman: no project "x"\n' }, loads)
  expect((await run($, 'x')).text).toBe('Nothing was cleared: no project "x"')
  expect((await run($, 'help')).text).toMatch(/Nothing was cleared/)
  await t.clock.advance(1000)
  expect(loads.length).toBe(1)
})

test('draws nothing outside a project', async ($, on) => {
  const runs: string[][] = []
  const clock = engine(on, { project: '', now: 0, closed: 0, rows: [] }, runs)
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  await clock.advance(60_000)
  expect(runs.length).toBe(1) // no polling
  const ui = await $.ui.mount({ ...BAND, surface: 'terminal' })
  expect((await ui.find({ type: 'Text' }))?.text).toBe('engine')
  await ui.unmount()
})
