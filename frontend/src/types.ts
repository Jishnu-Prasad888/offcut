export type Media = { id: string; name: string; path: string; kind: 'video' | 'audio' | 'image'; duration: number; width?: number; height?: number; fps?: number; hasAudio?: boolean; codec?: string }
export type Color = { brightness: number; contrast: number; saturation: number; temperature: number; sepia: number; blur: number; hue: number; gamma: number; shadows: number; highlights: number }
export type Key = { t: number; v: number; ease: string }
export type Effect = { type: string; amount: number; color?: string; color2?: string; off?: boolean }
export type Mask = { shape: 'none' | 'rectangle' | 'ellipse'; x: number; y: number; w: number; h: number; radius: number; feather: number; rotation: number; invert: boolean }
export type Crop = { left: number; top: number; right: number; bottom: number }
export type ChromaKey = { on: boolean; color: string; similarity: number; smooth: number; spill: number }
export type Graphic = { svg: string; values: Record<string, string>; template?: string; length?: number }
export type Field = { name: string; default: string; kind: 'text' | 'color' | 'number' | 'media'; min?: number; max?: number }
export type Template = { id: string; about: string; svg: string; fields: Field[] }
export type Text = { content: string; font: string; size: number; bold: boolean; color: string; align: 'left' | 'center' | 'right'; lineHeight: number; outline: number; outlineColor: string; shadow: boolean; box: boolean; boxColor: string; boxOpacity: number }
export type Clip = {
  id: string; kind: 'media' | 'text' | 'color' | 'graphic' | 'adjust'; mediaId?: string; name: string; start: number; duration: number; in: number; speed: number; ramp?: number[]
  volume: number; muted: boolean; denoise: boolean; normalize: boolean; fadeIn: number; fadeOut: number
  fit: 'contain' | 'cover' | 'stretch'; x: number; y: number; scale: number; rotation: number; opacity: number; flipH: boolean; motion: string
  reverse: boolean; freeze: boolean; blend: string; crop: Crop; mask: Mask; key: ChromaKey; effects: Effect[]; keys: Record<string, Key[]>; lut: string; graphic?: Graphic
  bass: number; treble: number; pan: number; voice: boolean; group?: string
  color: Color; fill?: string; text?: Text; transition: { type: string; duration: number }
}
export type Track = { id: string; kind: 'video' | 'audio'; name: string; muted: boolean; hidden: boolean; locked: boolean; clips: Clip[] }
export type Marker = { id: string; time: number; label: string }
export type Project = { name: string; width: number; height: number; fps: number; media: Media[]; tracks: Track[]; markers: Marker[] }
export type Entry = { id: number; actor: { name: string; task?: string }; label: string; undone: boolean; rev: number; clips?: string[] }
export type Update = { rev: number; project: Project; history: Entry[] | null }
export type Strip = { interval: number; count: number; cols: number; w: number; h: number }
export type Assets = { media: string; missing: boolean; proxy: boolean; progress: number; strip?: Strip; peaks: boolean; error?: string; key: string; drawing: boolean; listening: boolean; copying: '' | 'waiting' | 'running' }
export type Region = { X: number; Y: number; W: number; H: number }
export type Scope = { clips?: string[]; from?: number; to?: number; at?: number; region?: Region }
export type Task = { id: string; agent: string; prompt: string; scope: Scope; status: 'running' | 'done' | 'failed' | 'stopped'; now: string; log: { kind: 'you' | 'say' | 'do' | 'error'; text: string }[]; resume?: string; created: string }
export type Export = { id: string; out: string; preset: string; status: 'running' | 'done' | 'failed' | 'stopped'; step: string; progress: number; error?: string; stats?: { seconds: number; took: number; pieces: number; reused: number; bytes: number } }
export type Settings = { agent: 'claude' | 'codex'; claudePath: string; codexPath: string; claudeModel: string; codexModel: string; allowShell: boolean; proxyUrl: string; proxyKey: string; theme: string; advanced: boolean; started: boolean; recents: string[] }
export type Tool = { id: string; ready: boolean; source: string; available: boolean; size: number; busy: boolean; progress: number; error?: string }
export type Font = { id: string; name: string; regular: number[]; bold?: number[] }
export type Preset = { id: string; name: string; about: string; ext: string; short: number }
export type Op = { op: string; [k: string]: unknown }
