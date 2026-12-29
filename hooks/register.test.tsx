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
