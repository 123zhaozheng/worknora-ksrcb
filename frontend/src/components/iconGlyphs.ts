// Kunxiaozhi / Paper + bridge. All coordinates are in a 24-unit square.
// Keep the object recognisable in base, and reserve a single gesture for detail.
export type IconGlyph = {
  base: string
  detail: string
  motion?: 'draw' | 'rise' | 'fall' | 'left' | 'right' | 'turn' | 'open' | 'extend'
  /** Optional, closed silhouette for the wash on a selected navigation item. */
  wash?: string
}

const front = 'M3 9.5 10.6 3.6Q12 2.5 13.4 3.6L21 9.5V19Q21 21 19 21H5Q3 21 3 19Z'
const paper = 'M6.5 2.75H14L19.5 8.25V19.25Q19.5 21.25 17.5 21.25H6.5Q4.5 21.25 4.5 19.25V4.75Q4.5 2.75 6.5 2.75Z'
const spread = 'M12 6.25Q8 3.25 2.5 4.5V18Q8 16.75 12 19.75Q16 16.75 21.5 18V4.5Q16 3.25 12 6.25Z'
const seal = 'M8 4.5H6Q4 4.5 4 6.5V19Q4 21 6 21H18Q20 21 20 19V6.5Q20 4.5 18 4.5H16'
const block = 'M5 20.5V5.5Q5 3.5 7 3.5H17Q19 3.5 19 5.5V20.5Z'
const head = 'M16 8A4 4 0 1 1 8 8A4 4 0 1 1 16 8Z'
const shoulder = 'M4.25 20C4.25 12.5 19.75 12.5 19.75 20'
const lens = 'M17.25 10.25A7 7 0 1 1 3.25 10.25A7 7 0 1 1 17.25 10.25Z'

export const iconGlyphs = {
  home: {
    base: front,
    detail: 'M9 21V15A3 3 0 0 1 15 15V21', motion: 'open', wash: front,
  },
  library: {
    base: spread + 'M12 6.25V19.75',
    detail: 'M15.25 9Q16.7 8.25 18.5 8.25M15.25 12.5Q16.7 11.75 18.5 11.75',
    motion: 'rise', wash: spread,
  },
  building: {
    base: block + 'M2.5 20.5H21.5M10 20.5V17A2 2 0 0 1 14 17V20.5',
    detail: 'M9 8H10M14 8H15M9 11.5H10M14 11.5H15', motion: 'rise', wash: block,
  },
  // A pair of roofs and the shared arch underneath, not a generic globe.
  plaza: {
    base: 'M2 10 6.5 5.5A1.5 1.5 0 0 1 8.5 5.5L12 9 15.5 5.5A1.5 1.5 0 0 1 17.5 5.5L22 10M4 11.5V19.5H20V11.5',
    detail: 'M8 19.5V16.5A4 4 0 0 1 16 16.5V19.5', motion: 'open',
    wash: 'M4 10 7.5 6 12 10 16.5 6 20 10V19.5H4Z',
  },
  document: {
    base: paper + 'M14 3V7Q14 8.25 15.25 8.25H19M8.5 12H15.5',
    detail: 'M8.5 16H15.5', wash: paper,
  },
  approval: {
    base: seal + 'M9.5 2.75H14.5Q16 2.75 16 4.25V5.25Q16 6.75 14.5 6.75H9.5Q8 6.75 8 5.25V4.25Q8 2.75 9.5 2.75Z',
    detail: 'M8.25 13.5 10.9 16.15 16.25 10.8', wash: seal + 'Z',
  },
  connector: {
    base: 'M6 8V12A6 6 0 0 0 18 12V8ZM12 18V21.5M9.75 11.5H14.25',
    detail: 'M9 8V3.75M15 8V3.75', motion: 'open',
    wash: 'M6 8V12A6 6 0 0 0 18 12V8Z',
  },
  users: {
    base: 'M12 8A3.5 3.5 0 1 1 5 8A3.5 3.5 0 1 1 12 8ZM2.5 19.5C2.5 12.5 14.5 12.5 14.5 19.5',
    detail: 'M15.5 4.75A3.5 3.5 0 0 1 15.5 11.5M17 14.6Q20.25 15.35 20.25 19.5',
    motion: 'right', wash: 'M12 8A3.5 3.5 0 1 1 5 8A3.5 3.5 0 1 1 12 8Z',
  },
  settings: {
    base: 'M15.25 12A3.25 3.25 0 1 1 8.75 12A3.25 3.25 0 1 1 15.25 12Z',
    detail: 'M10 2.75H14L14.8 5 16.75 6.1 19 5.7 21 9.2 19.5 11V13L21 14.8 19 18.3 16.75 17.9 14.8 19 14 21.25H10L9.2 19 7.25 17.9 5 18.3 3 14.8 4.5 13V11L3 9.2 5 5.7 7.25 6.1 9.2 5Z',
    motion: 'turn',
  },
  user: { base: shoulder, detail: head, motion: 'rise', wash: head },
  'user-checked': {
    base: 'M12 8A3.5 3.5 0 1 1 5 8A3.5 3.5 0 1 1 12 8ZM2.5 19.5C2.5 12.5 14.5 12.5 14.5 19.5',
    detail: 'M15 10.5 17.2 12.7 21.5 8.4',
  },
  'user-setting': {
    base: 'M12 8A3.5 3.5 0 1 1 5 8A3.5 3.5 0 1 1 12 8ZM2.5 19.5C2.5 12.5 14.5 12.5 14.5 19.5M18 3.5V5.5M18 15V20',
    detail: 'M20.5 11A2.5 2.5 0 1 1 15.5 11A2.5 2.5 0 1 1 20.5 11Z', motion: 'rise',
  },
  'control-platform': {
    base: 'M5.5 3.5V7M5.5 14V20.5M12 3.5V13M12 20V20.5M18.5 3.5V7M18.5 14V20.5',
    detail: 'M3.5 10.5H7.5M10 16.5H14M16.5 10.5H20.5', motion: 'rise',
  },
  history: {
    base: 'M4 8A9 9 0 1 1 3.5 15M3 3.75V8.75H8',
    detail: 'M12 7.5V12L15.5 14', motion: 'turn',
  },
  'file-search': {
    base: 'M10.5 21.25H6.5Q4.5 21.25 4.5 19.25V4.75Q4.5 2.75 6.5 2.75H14L19.5 8.25V10M14 3V7Q14 8.25 15.25 8.25H19',
    detail: 'M18.5 15.5A3.5 3.5 0 1 1 11.5 15.5A3.5 3.5 0 1 1 18.5 15.5ZM17.75 18.25 21 21.5',
    motion: 'left',
  },
  notification: {
    base: 'M5.5 10A6.5 6.5 0 0 1 18.5 10V12.5L20.5 16V17H3.5V16L5.5 12.5Z',
    detail: 'M10 20Q12 21.75 14 20', motion: 'right',
  },
  search: { base: lens, detail: 'M15.5 15.5 21 21' },
  plus: { base: 'M4 12H20', detail: 'M12 3.5V20.5', motion: 'extend' },
  close: { base: 'M5 5 19 19', detail: 'M5 19 19 5', motion: 'extend' },
  logout: { base: 'M10 3.5H5.5Q3.5 3.5 3.5 5.5V18.5Q3.5 20.5 5.5 20.5H10', detail: 'M9 12H20M15.5 7.5 20 12 15.5 16.5', motion: 'right' },
  menu: { base: 'M3.5 5.5H20.5M3.5 18.5H20.5', detail: 'M3.5 12H20.5' },
  'chevron-up': { base: '', detail: 'M5.5 15.25 12 8.75 18.5 15.25', motion: 'rise' },
  'chevron-down': { base: '', detail: 'M5.5 8.75 12 15.25 18.5 8.75', motion: 'fall' },
  'chevron-left': { base: '', detail: 'M15.25 5.5 8.75 12 15.25 18.5', motion: 'left' },
  'chevron-right': { base: '', detail: 'M8.75 5.5 15.25 12 8.75 18.5', motion: 'right' },
  'chevron-left-double': { base: 'M18.5 6 12.5 12 18.5 18', detail: 'M11.5 6 5.5 12 11.5 18', motion: 'left' },
  'chevron-right-double': { base: 'M5.5 6 11.5 12 5.5 18', detail: 'M12.5 6 18.5 12 12.5 18', motion: 'right' },
} satisfies Record<string, IconGlyph>
