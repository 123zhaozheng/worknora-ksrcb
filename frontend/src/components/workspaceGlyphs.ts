import type { IconGlyph, iconGlyphs } from './iconGlyphs'

// 24-unit drawings: the silhouette stays still while one meaningful detail moves.
// Existing TDesign names are accepted at the template boundary only. Aliases point
// directly to a rail glyph, never to another alias or a network font.
const pen = (base: string, detail: string, motion: IconGlyph['motion'] = 'draw'): IconGlyph =>
  ({ base, detail, motion })
const ring = 'M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0Z'
const lens = 'M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0ZM15 15l6 6'
const sheet = 'M13.5 2.75H6.25a1.5 1.5 0 0 0-1.5 1.5v15.5a1.5 1.5 0 0 0 1.5 1.5h11.5a1.5 1.5 0 0 0 1.5-1.5V8.5L13.5 2.75Zm0 .5v5h5'
const tray = 'M3.5 15.5V18a2 2 0 0 0 2 2h13a2 2 0 0 0 2-2v-2.5'
const box = 'M5 4h14a1.5 1.5 0 0 1 1.5 1.5v13A1.5 1.5 0 0 1 19 20H5a1.5 1.5 0 0 1-1.5-1.5v-13A1.5 1.5 0 0 1 5 4Z'
const portrait = 'M12.5 7.5a3.75 3.75 0 1 1-7.5 0 3.75 3.75 0 1 1 7.5 0ZM2.5 20v-1a5 5 0 0 1 5-5h2.75a5 5 0 0 1 4.75 3.5'
const folder = 'M3 8V6a1.5 1.5 0 0 1 1.5-1.5H10l2.5 2.75H19A2 2 0 0 1 21 9.25V18a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 18V8Z'
const question = 'M9.5 9a2.5 2.5 0 1 1 4 2c-1 .7-1.5 1-1.5 2.05M12 16h.01'
const bubble = 'M4.75 4h14.5A2.25 2.25 0 0 1 21.5 6.25v9.5A2.25 2.25 0 0 1 19.25 18H11l-5.5 3v-3h-.75a2.25 2.25 0 0 1-2.25-2.25v-9.5A2.25 2.25 0 0 1 4.75 4Z'
const more = pen('M4.5 12h.5M19 12h.5', 'M11.75 12h.5', 'rise')
const edit = pen('M4 20h16', 'M5 16l.75-4L15 2.75l3.75 3.75-9.25 9.25-4.5.5ZM13 5l3.5 3.5', 'rise')
const copy = pen('M8 5V4a1 1 0 0 1 1-1h10.5a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1h-1.25', 'M4.5 8h10a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1h-10a1 1 0 0 1-1-1V9a1 1 0 0 1 1-1Z', 'left')
const tag = pen('M3.5 4.5a1 1 0 0 1 1-1H12l9 9-8.5 8.5-9-9Z', 'M9.25 8A1.25 1.25 0 1 1 6.75 8a1.25 1.25 0 1 1 2.5 0Z', 'right')
const passed = pen(ring, 'M8 12.25l2.5 2.5L16 9.25')
const denied = pen(ring, 'M9 9l6 6M9 15l6-6', 'turn')
const warning = pen(ring, 'M12 7.25v5.5M12 16.25h.01', 'rise')
const info = pen(ring, 'M12 7.5h.01M11 11h1v5.5h1.5', 'rise')
const play = pen(ring, 'M10 8.25 16 12l-6 3.75Z', 'right')
const list = pen('M3 5.5h1M3 12h1M3 18.5h1M9 5.5h12M9 18.5h12','M9 12h12')
const tree = pen('M5 3v15h4M5 8h4M13 5.5h7V11h-7Z','M13 15h7v5h-7Z','right')
const grid = pen('M3.5 3.5H10V10H3.5ZM3.5 14H10v6.5H3.5ZM14 14h6.5v6.5H14Z','M14 3.5h6.5V10H14Z','rise')
const filter = pen('M3 5.5h18M6 12h12','M9.5 18.5h5')
const branch = pen('M8 5.5a2.5 2.5 0 1 1-5 0 2.5 2.5 0 1 1 5 0ZM5.5 8v8M8 18.5a2.5 2.5 0 1 1-5 0 2.5 2.5 0 1 1 5 0ZM21 5.5a2.5 2.5 0 1 1-5 0 2.5 2.5 0 1 1 5 0Z','M18.5 8v1.5a3.5 3.5 0 0 1-3.5 3.5h-3.5a4 4 0 0 0-4 3.5','open')
const link = pen('M9.5 8 13 4.5a4.6 4.6 0 1 1 6.5 6.5L16 14.5M8 9.5 4.5 13A4.6 4.6 0 1 0 11 19.5l3.5-3.5','M8.75 15.25l6.5-6.5')
const share = pen('M8 12a2.75 2.75 0 1 1-5.5 0A2.75 2.75 0 1 1 8 12ZM21.5 5a2.75 2.75 0 1 1-5.5 0 2.75 2.75 0 1 1 5.5 0ZM21.5 19a2.75 2.75 0 1 1-5.5 0 2.75 2.75 0 1 1 5.5 0Z','M7.75 10.75l8.5-4.5M7.75 13.25l8.5 4.5','open')
const cloud = 'M7 18.5H6a4.5 4.5 0 0 1-.3-9 6.75 6.75 0 0 1 13.2.75 4.25 4.25 0 0 1-.9 8.25h-1'
const down = 'M12 3.5V15m-4.5-4.5L12 15l4.5-4.5'
const graph = pen('M9 8a3 3 0 1 1-6 0 3 3 0 1 1 6 0ZM18 17a4 4 0 1 1-8 0 4 4 0 1 1 8 0Z','M21 5a2 2 0 1 1-4 0 2 2 0 1 1 4 0Z','left')
const swap = pen('M5 20V4l-3 3M5 4l3 3','M18 4v16l-3-3M18 20l3-3','fall')
const code = pen('M7.5 7 2.5 12l5 5M16.5 7l5 5-5 5','M14 4l-4 16','turn')
const layers = pen('M3 12.5l9 4.25 9-4.25M3 17l9 4.25L21 17','M3 7.5 12 3l9 4.5-9 4.25Z','rise')
const lock = pen('M5 10H19a1 1 0 0 1 1 1v8.5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V11a1 1 0 0 1 1-1ZM12 14v2.5','M7.5 10V7.5a4.5 4.5 0 0 1 9 0V10','rise')
const globe = pen(ring+'M3 12h18','M12 3C6 8 6 16 12 21 18 16 18 8 12 3Z','turn')
const sense = pen('M2 12Q6 5 12 5t10 7q-4 7-10 7T2 12Z','M15 12a3 3 0 1 1-6 0 3 3 0 1 1 6 0Z','right')

export const workspaceGlyphs = {
  assistant: pen(bubble, 'M12 7v8M8 11h8','turn'),
  add: 'plus', setting: 'settings', 'setting-1': 'settings', 'building-1': 'building',
  file: 'document', 'file-1': 'document', usergroup: 'users', 'task-checked': 'approval',
  'book-open': 'library', book: 'library', folder: pen(folder, 'M3 10.75h12'), 'folder-open': pen('M3 17V6a1.5 1.5 0 0 1 1.5-1.5H10l2.5 2.75h6A1.5 1.5 0 0 1 20 8.75','M3 19.5 5.5 11H22l-2.5 8.5Z','rise'),
  'folder-add': pen(folder, 'M12 10.5v6M9 13.5h6','turn'),
  chat: pen(bubble, 'M7 9h10M7 13h6','rise'), 'chat-bubble-help': pen(bubble, question,'rise'),
  // Model capabilities, simplified for 14–15px settings chips.
  'model-rank': pen('M3 5h10M3 12h7M3 19h4','M18 19V5l-3 3M18 5l3 3','rise'),
  'model-multimodal': pen('M3 16V5h14v3M6.5 8h.1M3 16l5-5 3 3','M13 15v3M17 11v10M21 14v4','extend'),
  'lock-on': lock, 'help-circle': pen(ring,question,'rise'),
  'info-circle': info, 'info-circle-filled': info, 'error-circle': warning, 'error-circle-filled': warning,
  'check-circle': passed, 'check-circle-filled': passed, 'close-circle': denied, 'close-circle-filled': denied,
  error: warning, 'play-circle': play, 'play-circle-stroke': play,
  'stop-circle': pen(ring, 'M9 9h6v6H9Z','turn'), 'pause-circle': pen(ring,'M10 8v8M14 8v8','rise'),
  'minus-circle': pen(ring,'M8 12h8'), remove: pen('M4 12h7','M11 12h9'),
  check: pen('M4 12.5l5 5','M9 17.5l11-11'), 'check-rectangle': pen(box,'M7.5 12l3 3L17 8.5'),
  'search-error': pen(lens,'M8 8l4 4m0-4-4 4','turn'), 'zoom-in': pen(lens,'M7 10h6M10 7v6','turn'), 'zoom-out': pen(lens,'M7 10h6'),
  secured: pen('M12 2.5 20 6v5.75c0 4.25-3.5 7.75-8 9.75-4.5-2-8-5.5-8-9.75V6Z','M8.5 11.75l2.5 2.5 4.75-5'),
  browse: sense, 'browse-off': pen('M4.75 8Q3.25 9.5 2 12q4 7 10 7 2 0 4-1M8 6q2-1 4-1 6 0 10 7-1 2-2.75 4M9 10.5A3 3 0 0 0 13.5 15','M3.5 3.5l17 17'),
  'user-add': pen(portrait,'M18 6v6m-3-3h6','turn'),
  'user-safety': pen(portrait,'M18 6l3 1.5V11q0 2-3 3.5-3-1.5-3-3.5V7.5Z','rise'),
  'user-search': pen(portrait,'M20 8.5a2.75 2.75 0 1 1-5.5 0 2.75 2.75 0 1 1 5.5 0ZM19.5 10.5l2 2','right'),
  'usergroup-add': pen('M10 7a3 3 0 1 1-6 0 3 3 0 1 1 6 0ZM2 20v-2c0-6 10-6 10 0v2M12.5 4.5a3 3 0 0 1 0 5M13 14q4 0 4 5','M19 7v6m-3-3h6','turn'),
  login: pen('M13 3h5a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2h-5','M3 12h12l-4-4m4 4-4 4','right'),
  link, 'link-unlink': pen('M12 5.5 13.5 4A4.6 4.6 0 0 1 20 10.5L18 12.5M5.5 12 4 13.5a4.6 4.6 0 0 0 6.5 6.5L12 18.5','M4 4l16 16'),
  share, 'share-1': share, copy, 'file-copy': copy, more, ellipsis: more, edit, 'edit-1': edit,
  delete: pen('M5.5 9l1 10a2 2 0 0 0 2 2h7a2 2 0 0 0 2-2l1-10M10 10v7M14 10v7','M3.5 6h17M9 6V3h6v3','rise'),
  tag, discount: tag, filter, 'filter-sort':filter, 'arrow-up-down-1':swap, swap,
  'arrow-up': pen('M12 20V6','M5.5 11 12 4.5l6.5 6.5','rise'),
  'arrow-left': pen('M20 12H5','M10 5.5 3.5 12l6.5 6.5','left'), 'arrow-right': pen('M4 12h15','M14 5.5l6.5 6.5-6.5 6.5','right'),
  'arrow-right-circle': pen(ring,'M8 12h8l-3.5-3.5M16 12l-3.5 3.5','right'),
  rollback: pen('M5 9h10a5.5 5.5 0 0 1 0 11h-3','M9 4 4 9l5 5','left'),
  enter: pen('M20 5v7a2 2 0 0 1-2 2H5','M8 9l-5 5 5 5','left'),
  jump: pen('M10 4H5.5A1.5 1.5 0 0 0 4 5.5v13A1.5 1.5 0 0 0 5.5 20h13a1.5 1.5 0 0 0 1.5-1.5V14','M11 13l9-9m-6 0h6v6','rise'),
  upload: pen(tray,'M12 15V3.5l-4.5 4.5M12 3.5l4.5 4.5','rise'), download: pen(tray,down,'fall'),
  refresh: pen('M4 10A8.5 8.5 0 0 1 18.75 6.5M20 14a8.5 8.5 0 0 1-14.75 3.5','M19 2.75V7h-4.25M5 21.25V17h4.25','turn'),
  rotation: pen('M16.5 4A9 9 0 1 0 21 11M16.5 4l-5.25-.25M16.5 4l-2 4.5', 'M8.5 9h6v7h-6Z','turn'),
  loading: pen('M21 12a9 9 0 1 1-9-9','M16 4l.01.01'),
  time: pen(ring,'M12 6.5V12l3.5 2.25','turn'),
  'root-list': tree, 'tree-list': tree, 'view-list': list, catalog: list, queue: list, app: grid, 'view-module': grid,
  'column-layout':pen(box,'M10 4v16','right'),
  'file-add': pen(sheet,'M12 11.5v6M9 14.5h6','turn'), 'file-unknown': pen(sheet,'M9.5 11.5a2.5 2.5 0 1 1 4 2L12 15M12 18h.01','rise'),
  'file-setting': pen(sheet,'M8.5 11.5h7M10 10v3M8.5 16h7M14 14.5v3','right'),
  'file-view': pen(sheet,'M7.5 14q4.5-6 9 0-4.5 6-9 0ZM12 14h.01','rise'),
  'file-paste': pen('M8 5H5.5A1.5 1.5 0 0 0 4 6.5v13A1.5 1.5 0 0 0 5.5 21h13a1.5 1.5 0 0 0 1.5-1.5v-13A1.5 1.5 0 0 0 18.5 5H16M8 3H16V7H8Z','M8 12h8M8 16h5'),
  'file-code': pen(sheet,'M10 11.5 7.5 14 10 16.5m4-5 2.5 2.5-2.5 2.5','rise'),
  'file-pdf': pen(sheet,'M8.5 17.5 12 10l3.5 7.5M9 15.75l6-1.25','rise'),
  'file-word': pen(sheet,'M8.5 11l1.75 6L12 13l1.75 4 1.75-6','rise'),
  'file-powerpoint': pen(sheet,'M10 17v-6h2.75a2 2 0 0 1 0 4H10','rise'),
  'file-excel': pen(sheet,'M9.5 11l5 6m0-6-5 6','turn'),
  'chart-bubble': graph, 'chart-bar': pen('M3 20h18M6 16v-4m12 4V8','M12 16V4'),
  'chart-line': pen('M3 4v16h18','M7 15l4-5 3 2.5L21 5'),
  'git-branch': branch, relation: branch, relativity: graph, layers, internet: globe, code, 'system-code': code,
  'data-base': pen('M20 6c0 4.5-16 4.5-16 0S20 1.5 20 6ZM4 6v12c0 4 16 4 16 0V6','M4 12c0 4 16 4 16 0','rise'),
  server: pen('M3.5 3.5h17v6.25h-17ZM3.5 14.25h17v6.25h-17Z','M7 6.5h2M7 17.5h2','right'),
  cloud: pen(cloud+'M7 18.5h10','M9 14h6'), 'cloud-download': pen(cloud,'M12 10v11l-3-3M12 21l3-3','fall'),
  education: pen('M3 8l9-4 9 4-9 4ZM21 8v7','M6 12v5q6 4 12 0v-5','rise'),
  focus: pen('M3 9V3h6m6 0h6v6M3 15v6h6m6 0h6v-6','M15 12a3 3 0 1 1-6 0 3 3 0 1 1 6 0Z','turn'),
  fullscreen: pen('M3 8V3h5M16 21h5v-5','M16 3h5v5M3 16v5h5','rise'),
  'fullscreen-exit':pen('M3 8h5V3M16 21v-5h5','M16 3v5h5M3 16h5v5','fall'),
  image: pen(box+'M6.5 9h.1','M4 17l5-5 4 3 3-3 4 4','rise'), 'image-error': pen(box,'M9 9l6 6M15 9l-6 6','turn'),
  video: pen('M3 6h12v12H3Z','M15 10l6-3v10l-6-3Z','right'),
  sound: pen('M3 9h4l5-5v16l-5-5H3Z','M16 8q3 4 0 8M19 5q5 7 0 14','right'),
  keyboard: pen('M2 5h20v14H2ZM6 9h.1M10 9h.1M14 9h.1M18 9h.1','M8 15h8'),
  calendar: pen(box+'M8 2v5m8-5v5M4 10h16','M8 15h4'),
  lightbulb: pen('M9 17v-2a6.5 6.5 0 1 1 6 0v2ZM10 21h4','M12 16v-5','rise'),
  tools: 'settings',
  'ai-edit-1': pen('M4 20h16M4 16l1-4 7-7 4 4-7 7Z','M19 2v5M16.5 4.5h5','turn'),
  'list-numbered': pen('M4 5h1v4m-1 6q3.5-2 1 2l-1 2h3M10 7h11','M10 17h11'),
  'textformat-bold': pen('M7 20V4h6a4 4 0 0 1 0 8h1a4 4 0 0 1 0 8H7Z','M14 12H7'),
  'textformat-italic': pen('M6 20h8M14 4l-4 16','M10 4h8'),
  'textformat-strikethrough': pen('M17 7c0-5-10-5-10 0 0 3 10 6 10 10s-10 4-10 0','M3 12h18'),
} satisfies Record<string, IconGlyph | keyof typeof iconGlyphs>
