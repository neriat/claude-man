export type Row = {
  id: string
  name: string
  state: string
  needsYou: boolean
  isSelf: boolean
  detail: string
  right: string
}

export type Panel = { project: string; rows: Row[]; closed: number }

declare module 'claude-code' {
  interface PluginState {
    cman: { panel: Shaped<Panel | null> }
  }
}
